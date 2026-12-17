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

// snapshotEvery bounds snapshot lag: SaveState compacts only when
// state has advanced at least this many seqs past the snapshot tip.
// Between compactions SaveState is a cheap checkpoint — the command
// journal, appended durably before apply, is the record recovery
// replays (docs/engine-persistence.md, V25). V27 compaction writes a
// delta segment (changed records only), not a full snapshot.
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
	snapshots map[string]Snapshot // base snapshot per symbol
	deltas    map[string][]storedDelta
	caches    map[string]snapshotCache
	// checkpoints is the last seq SaveState accepted per symbol; it
	// may run ahead of the snapshot seq by up to snapshotEvery-1.
	checkpoints map[string]int64
	markets     map[string]Market // runtime-created markets (V21); modelled registry not stored here
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		epochs: map[string]int64{}, tokens: map[string]string{},
		commands: map[string][]Command{}, snapshots: map[string]Snapshot{},
		deltas: map[string][]storedDelta{}, caches: map[string]snapshotCache{},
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

// SaveState is a checkpoint (V25/V27): the journal is already
// durable, so this writes only at compaction points (no snapshot
// yet, or >= snapshotEvery seqs past the snapshot tip). A compaction
// writes a delta segment of changed records (V27); a full base
// snapshot is written only for the first snapshot, after
// maxDeltaChain deltas (rebase), or when the delta cache cannot be
// trusted for this writer/state. Epoch fencing and seq-regression
// checks run on every call.
func (s *MemoryStore) SaveState(_ context.Context, symbol string, epoch int64, st *engineState, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch != s.epochs[symbol] {
		return ErrFenced
	}
	if last, ok := s.checkpoints[symbol]; ok && st.Seq < last {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	base, hasBase := s.snapshots[symbol]
	tip := base.Seq
	if ds := s.deltas[symbol]; len(ds) > 0 {
		tip = ds[len(ds)-1].Seq
	}
	if hasBase && tip > st.Seq {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	s.checkpoints[symbol] = st.Seq
	if hasBase && st.Seq-tip < snapshotEvery {
		st.dirtySave = nil
		return nil // journal tail covers recovery; no marshal
	}
	cache := s.caches[symbol]
	if hasBase && cache.primed && cache.epoch == epoch && cache.seq == tip &&
		cache.chain < maxDeltaChain && !cache.countsRegressed(st) {
		// Delta compaction: changed records only.
		raw, err := buildDelta(symbol, cache, st).marshal()
		if err != nil {
			return err
		}
		s.deltas[symbol] = append(s.deltas[symbol], storedDelta{
			Seq: st.Seq, PrevSeq: tip, Payload: raw,
			Checksum: checksum(raw), UpdatedAt: now,
		})
		cache.seq = st.Seq
		cache.chain++
		cache.tradeCount = len(st.Trades)
		cache.eventCount = len(st.Events)
		cache.orderIDCount = len(st.OrderIDs)
		cache.savedTradeCount = len(st.Trades)
		cache.savedEventCount = len(st.Events)
		s.caches[symbol] = cache
	} else {
		// First snapshot or rebase: full base, chain dropped, in one
		// locked swap so base and chain can never tear apart.
		raw, err := st.marshal()
		if err != nil {
			return err
		}
		s.snapshots[symbol] = Snapshot{Symbol: symbol, Seq: st.Seq, State: raw,
			Checksum: checksum(raw), UpdatedAt: now}
		delete(s.deltas, symbol)
		s.caches[symbol] = primeCache(epoch, st.Seq, 0, st)
	}
	st.dirtyDelta, st.dirtySave = nil, nil
	return nil
}

// LoadSnapshot reconstructs the snapshot tip: base (checksum
// verified) plus every delta segment in chain order (each checksum
// and prev_seq verified). A V26 base with no deltas loads unchanged.
// The returned State is the canonical full-state JSON at the tip.
func (s *MemoryStore) LoadSnapshot(_ context.Context, symbol string) (Snapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base, ok := s.snapshots[symbol]
	if !ok {
		if len(s.deltas[symbol]) > 0 {
			return Snapshot{}, false, fmt.Errorf("%w: snapshot deltas without base", ErrValidation)
		}
		return Snapshot{}, false, nil
	}
	if checksum(base.State) != base.Checksum {
		return Snapshot{}, false, fmt.Errorf("%w: snapshot checksum mismatch", ErrValidation)
	}
	ds := s.deltas[symbol]
	if len(ds) == 0 {
		if st, err := unmarshalState(symbol, base.State); err == nil {
			s.caches[symbol] = primeCache(s.epochs[symbol], base.Seq, 0, st)
		}
		return base, true, nil
	}
	st, err := unmarshalState(symbol, base.State)
	if err != nil {
		return Snapshot{}, false, err
	}
	if st.Seq != base.Seq {
		return Snapshot{}, false, fmt.Errorf("%w: snapshot base seq mismatch", ErrValidation)
	}
	for _, sd := range ds {
		d, err := parseDelta(symbol, st.Seq, sd)
		if err != nil {
			return Snapshot{}, false, err
		}
		applyDelta(st, d)
	}
	raw, err := st.marshal()
	if err != nil {
		return Snapshot{}, false, err
	}
	s.caches[symbol] = primeCache(s.epochs[symbol], base.Seq, len(ds), st)
	return Snapshot{Symbol: symbol, Seq: st.Seq, State: raw,
		Checksum: checksum(raw), UpdatedAt: ds[len(ds)-1].UpdatedAt}, true, nil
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
