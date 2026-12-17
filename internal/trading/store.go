package trading

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"
)

// snapshotEvery bounds snapshot lag: SaveState writes a full snapshot
// (compaction) only when state has advanced at least this many seqs
// past the last snapshot. Between compactions SaveState is a cheap
// checkpoint — the command journal, appended durably before apply, is
// the record recovery replays (docs/engine-persistence.md, V25).
const snapshotEvery = 256

// Store is the trading persistence port (memory + PostgreSQL, same
// semantics). Single-writer fencing: ClaimWriter increments the symbol's
// epoch; AppendCommand/SaveState with a stale epoch are refused
// (ErrFenced), so a partitioned old writer cannot commit.
type Store interface {
	Ping(ctx context.Context) error
	ClaimWriter(ctx context.Context, symbol, token string) (epoch int64, err error)
	AppendCommand(ctx context.Context, cmd Command, epoch int64) error
	CommandsAfter(ctx context.Context, symbol string, afterSeq int64) ([]Command, error)
	SaveState(ctx context.Context, symbol string, epoch int64, st *engineState, now time.Time) error
	LoadSnapshot(ctx context.Context, symbol string) (Snapshot, bool, error)
	// InsertMarket persists a runtime-created market row (V21; the
	// markets table is otherwise a seed/FK anchor for the modelled
	// registry). ListMarkets returns every stored market row.
	InsertMarket(ctx context.Context, m Market) error
	ListMarkets(ctx context.Context) ([]Market, error)
}

func checksum(raw string) string {
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

// MemoryStore is the in-memory Store (sandbox dev/tests).
type MemoryStore struct {
	mu        sync.Mutex
	epochs    map[string]int64
	tokens    map[string]string
	commands  map[string][]Command
	snapshots map[string]Snapshot
	// checkpoints is the last seq SaveState accepted per symbol; it
	// may run ahead of the snapshot seq by up to snapshotEvery-1.
	checkpoints map[string]int64
	markets     map[string]Market // runtime-created markets (V21); modelled registry not stored here
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		epochs: map[string]int64{}, tokens: map[string]string{},
		commands: map[string][]Command{}, snapshots: map[string]Snapshot{},
		checkpoints: map[string]int64{},
		markets:     map[string]Market{},
	}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) ClaimWriter(_ context.Context, symbol, token string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epochs[symbol]++
	s.tokens[symbol] = token
	return s.epochs[symbol], nil
}

func (s *MemoryStore) AppendCommand(_ context.Context, cmd Command, epoch int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch != s.epochs[cmd.Symbol] {
		return ErrFenced
	}
	cmds := s.commands[cmd.Symbol]
	var last int64
	if len(cmds) > 0 {
		last = cmds[len(cmds)-1].Seq
	}
	if cmd.Seq != last+1 {
		return fmt.Errorf("%w: want seq %d got %d", ErrSequenceGap, last+1, cmd.Seq)
	}
	s.commands[cmd.Symbol] = append(cmds, cmd)
	return nil
}

func (s *MemoryStore) CommandsAfter(_ context.Context, symbol string, afterSeq int64) ([]Command, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Command
	for _, c := range s.commands[symbol] {
		if c.Seq > afterSeq {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

// SaveState is a checkpoint (V25): the journal is already durable, so
// this marshals and stores a full snapshot only at compaction points
// (no snapshot yet, or >= snapshotEvery seqs past the last one).
// Epoch fencing and seq-regression checks run on every call.
func (s *MemoryStore) SaveState(_ context.Context, symbol string, epoch int64, st *engineState, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch != s.epochs[symbol] {
		return ErrFenced
	}
	if last, ok := s.checkpoints[symbol]; ok && st.Seq < last {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	existing, ok := s.snapshots[symbol]
	if ok && existing.Seq > st.Seq {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	s.checkpoints[symbol] = st.Seq
	if ok && st.Seq-existing.Seq < snapshotEvery {
		return nil // journal tail covers recovery; no marshal
	}
	raw, err := st.marshal()
	if err != nil {
		return err
	}
	s.snapshots[symbol] = Snapshot{Symbol: symbol, Seq: st.Seq, State: raw,
		Checksum: checksum(raw), UpdatedAt: now}
	return nil
}

func (s *MemoryStore) LoadSnapshot(_ context.Context, symbol string) (Snapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, ok := s.snapshots[symbol]
	if ok && checksum(snap.State) != snap.Checksum {
		return Snapshot{}, false, fmt.Errorf("%w: snapshot checksum mismatch", ErrValidation)
	}
	return snap, ok, nil
}

// InsertMarket stores a runtime-created market (V21). Duplicates are
// refused; the modelled registry is never stored here.
func (s *MemoryStore) InsertMarket(_ context.Context, m Market) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := lookupMarket(m.Symbol); ok {
		return fmt.Errorf("%w: market %s already exists", ErrValidation, m.Symbol)
	}
	if _, ok := s.markets[m.Symbol]; ok {
		return fmt.Errorf("%w: market %s already exists", ErrValidation, m.Symbol)
	}
	s.markets[m.Symbol] = m
	return nil
}

// ListMarkets returns runtime-created markets only, sorted by symbol.
func (s *MemoryStore) ListMarkets(_ context.Context) ([]Market, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Market, 0, len(s.markets))
	for _, m := range s.markets {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out, nil
}

// commandHash binds a command payload for tamper evidence in the log.
func commandHash(cmd Command) string {
	raw, _ := json.Marshal(struct {
		Kind    string
		Order   *Order
		OrderID string
		Owner   string
		Halted  *bool
	}{cmd.Kind, cmd.Order, cmd.OrderID, cmd.OwnerUID, cmd.Halted})
	return checksum(string(raw))
}
