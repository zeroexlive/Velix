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

// defaultJournalRetention bounds command-journal growth (V28): at
// each snapshot compaction, journal entries at or below
// snapshotTip-defaultJournalRetention are pruned, in the same
// transaction/locked swap as the snapshot write that durably covers
// them, so a crash can never leave a pruned journal without the
// snapshot that replaces it. Recovery only ever replays commands
// after the snapshot tip, so pruning at/below tip-retention cannot
// remove anything recovery needs; the retained window keeps a
// bounded replay/audit tail (Service.Commands) instead of deleting
// history the moment it is covered. The journal floor (highest
// pruned seq) is tracked explicitly so AppendCommand seq-continuity
// checks stay exact even if retention is configured to 0 and the
// whole journal is pruned. See docs/engine-persistence.md V28.
const defaultJournalRetention = 16384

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
	// LoadState reconstructs the snapshot tip directly as engine
	// state (V28 recovery fast path: LoadSnapshot's canonical-JSON
	// round trip marshalled and re-unmarshalled total history on
	// every restart). Same verification as LoadSnapshot; the
	// returned state is freshly built and owned by the caller.
	LoadState(ctx context.Context, symbol string) (*engineState, bool, error)
	// InsertMarket persists a runtime-created market row (V21; the
	// markets table is otherwise a seed/FK anchor for the modelled
	// registry). ListMarkets returns every stored market row.
	InsertMarket(ctx context.Context, m Market) error
	ListMarkets(ctx context.Context) ([]Market, error)
	// Archive queries (V29): records evicted from hot state.
	// PostgreSQL answers from the read models, a superset that
	// includes hot rows; the service merge dedups with hot
	// winning. The memory store answers the exact evicted set.
	// Orders are placement order; trades chronological unless the
	// name says otherwise.
	ArchivedOrders(ctx context.Context, symbol, ownerUID string) ([]*Order, error)
	ArchivedOrder(ctx context.Context, symbol, orderID string) (*Order, bool, error)
	ArchivedClientOrder(ctx context.Context, symbol, ownerUID, clientOrderID string) (*Order, string, bool, error)
	ArchivedTrades(ctx context.Context, symbol string) ([]Trade, error)
	ArchivedOwnTrades(ctx context.Context, symbol, ownerUID string, limit int) ([]Trade, error) // newest first
	ArchivedRecentTrades(ctx context.Context, symbol string, limit int) ([]Trade, error)        // newest first
	ArchivedTradesSince(ctx context.Context, symbol string, since time.Time) ([]Trade, error)
	ArchivedEventsAfter(ctx context.Context, symbol string, afterSeq int64) ([]Event, error)
	// V31 indexed/aggregate archive queries. Fills are archived
	// trades involving the order at/after minOrdinal,
	// chronological. CandleBuckets/TickerStats aggregate the
	// evicted set only; ok=false means the store cannot prove
	// the evicted set (unprimed PostgreSQL cache) and the caller
	// falls back to the merge path. OrdersPage pages the full
	// order record (archived + hot read model) newest first by
	// seq with status/date filters pushed down; the service
	// overlays hot payloads on the returned page.
	ArchivedFills(ctx context.Context, symbol, orderID string, minOrdinal int64) ([]Trade, error)
	ArchivedCandleBuckets(ctx context.Context, symbol string, intervalSeconds int64, limit int) ([]CandleBucket, bool, error)
	ArchivedTickerStats(ctx context.Context, symbol string, since time.Time) (TickerStats, bool, error)
	OrdersPage(ctx context.Context, symbol, ownerUID, status string, from, to time.Time, limit, offset int) (page []*Order, hasMore, supported bool, err error)
}

func checksum(raw string) string {
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

// MemoryStore is the in-memory Store (sandbox dev/tests).
// V33: state is sharded per symbol (memSymbol.mu), so one
// symbol's checkpoint marshal/archive append no longer
// serializes another symbol's commands. regMu guards only the
// shard/markets maps.
type MemoryStore struct {
	regMu   sync.RWMutex
	symbols map[string]*memSymbol
	markets map[string]Market // runtime-created markets (V21); modelled registry not stored here
	// journalRetention is the retained window behind the snapshot
	// tip (tests shrink it). Hot-state archival windows likewise.
	journalRetention int64
	archive          *memoryArchive
	hotOrderWindow   int64
	hotTradeWindow   int64
	hotEventWindow   int64
}

// memSymbol is one symbol's memory-store shard.
type memSymbol struct {
	mu         sync.Mutex
	epoch      int64
	token      string
	commands   []Command
	snapshot   Snapshot // base snapshot
	hasBase    bool
	deltas     []storedDelta
	cache      snapshotCache
	checkpoint int64 // last seq SaveState accepted; may run ahead of snapshot tip
	hasCheck   bool
	// journalFloor is the highest pruned command seq (V28).
	journalFloor int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		symbols:          map[string]*memSymbol{},
		markets:          map[string]Market{},
		journalRetention: defaultJournalRetention,
		archive:          newMemoryArchive(),
		hotOrderWindow:   defaultHotOrderWindow,
		hotTradeWindow:   defaultHotTradeWindow,
		hotEventWindow:   defaultHotEventWindow,
	}
}

func (s *MemoryStore) shard(symbol string) *memSymbol {
	s.regMu.RLock()
	ms := s.symbols[symbol]
	s.regMu.RUnlock()
	if ms != nil {
		return ms
	}
	s.regMu.Lock()
	defer s.regMu.Unlock()
	if ms = s.symbols[symbol]; ms == nil {
		ms = &memSymbol{}
		s.symbols[symbol] = ms
	}
	return ms
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) ClaimWriter(_ context.Context, symbol, token string) (int64, error) {
	ms := s.shard(symbol)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.epoch++
	ms.token = token
	return ms.epoch, nil
}

func (s *MemoryStore) AppendCommand(_ context.Context, cmd Command, epoch int64) error {
	ms := s.shard(cmd.Symbol)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if epoch != ms.epoch {
		return ErrFenced
	}
	last := ms.journalFloor
	if n := len(ms.commands); n > 0 && ms.commands[n-1].Seq > last {
		last = ms.commands[n-1].Seq
	}
	if cmd.Seq != last+1 {
		return fmt.Errorf("%w: want seq %d got %d", ErrSequenceGap, last+1, cmd.Seq)
	}
	ms.commands = append(ms.commands, cmd)
	return nil
}

func (s *MemoryStore) CommandsAfter(_ context.Context, symbol string, afterSeq int64) ([]Command, error) {
	ms := s.shard(symbol)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	// Retained commands are in seq order (append-only, pruned from
	// the front); binary-search the tail instead of scanning and
	// re-sorting total retained history on every recovery.
	from := sort.Search(len(ms.commands), func(i int) bool { return ms.commands[i].Seq > afterSeq })
	out := append([]Command(nil), ms.commands[from:]...)
	return out, nil
}

// pruneJournalLocked drops retained commands at or below
// tip-journalRetention and records the floor. Caller holds ms.mu
// and has just durably written the snapshot tip in the same
// locked section, so pruning and covering snapshot are atomic
// here.
func (s *MemoryStore) pruneJournalLocked(ms *memSymbol, tip int64) {
	through := tip - s.journalRetention
	if through <= ms.journalFloor {
		return
	}
	from := sort.Search(len(ms.commands), func(i int) bool { return ms.commands[i].Seq > through })
	if from > 0 {
		// Copy the retained tail so the pruned prefix's backing
		// array (and the order copies in it) can be GC'd.
		ms.commands = append([]Command(nil), ms.commands[from:]...)
	}
	ms.journalFloor = through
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
	ms := s.shard(symbol)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if epoch != ms.epoch {
		return ErrFenced
	}
	if ms.hasCheck && st.Seq < ms.checkpoint {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	base, hasBase := ms.snapshot, ms.hasBase
	tip := base.Seq
	if n := len(ms.deltas); n > 0 {
		tip = ms.deltas[n-1].Seq
	}
	if hasBase && tip > st.Seq {
		return fmt.Errorf("%w: snapshot seq regresses", ErrSequenceGap)
	}
	ms.checkpoint, ms.hasCheck = st.Seq, true
	if hasBase && st.Seq-tip < snapshotEvery {
		st.dirtySave = nil
		return nil // journal tail covers recovery; no marshal
	}
	// Hot-state archival (V29): evict terminal history beyond the
	// hot windows and append it to the archive before writing the
	// snapshot, all under this lock. On any failure the eviction
	// is undone so hot state never diverges from the durable
	// snapshot+archive.
	ev := evictHistory(st, s.hotOrderWindow, s.hotTradeWindow, s.hotEventWindow,
		st.tradeTotal(), st.eventTotal())
	if err := s.archive.appendEviction(symbol, ev); err != nil {
		ev.undo(st)
		return err
	}
	cache := ms.cache
	if hasBase && cache.primed && cache.epoch == epoch && cache.seq == tip &&
		cache.chain < maxDeltaChain && !cache.countsRegressed(st) {
		// Delta compaction: changed records only.
		raw, err := buildDelta(symbol, cache, st, ev).marshal()
		if err != nil {
			ev.undo(st)
			return err
		}
		ms.deltas = append(ms.deltas, storedDelta{
			Seq: st.Seq, PrevSeq: tip, Payload: raw,
			Checksum: checksum(raw), UpdatedAt: now,
		})
		cache.seq = st.Seq
		cache.chain++
		cache.tradeCount = st.tradeTotal()
		cache.eventCount = st.eventTotal()
		cache.orderIDCount = st.orderIDTotal()
		cache.savedTradeCount = st.tradeTotal()
		cache.savedEventCount = st.eventTotal()
		ms.cache = cache
	} else {
		// First snapshot or rebase: full base, chain dropped, in one
		// locked swap so base and chain can never tear apart.
		raw, err := st.marshal()
		if err != nil {
			ev.undo(st)
			return err
		}
		ms.snapshot = Snapshot{Symbol: symbol, Seq: st.Seq, State: raw,
			Checksum: checksum(raw), UpdatedAt: now}
		ms.hasBase = true
		ms.deltas = nil
		ms.cache = primeCache(epoch, st.Seq, 0, st)
	}
	// The compaction above durably covers everything up to st.Seq;
	// prune the journal behind the retention window in the same
	// locked section (V28).
	s.pruneJournalLocked(ms, st.Seq)
	st.dirtyDelta, st.dirtySave = nil, nil
	return nil
}

// loadStateLocked reconstructs the snapshot tip as engine state:
// base (checksum verified) plus every delta segment in chain order
// (each checksum and prev_seq verified). A V26 base with no deltas
// loads unchanged. Caller holds ms.mu.
func (s *MemoryStore) loadStateLocked(ms *memSymbol, symbol string) (*engineState, time.Time, bool, error) {
	base, ok := ms.snapshot, ms.hasBase
	if !ok {
		if len(ms.deltas) > 0 {
			return nil, time.Time{}, false, fmt.Errorf("%w: snapshot deltas without base", ErrValidation)
		}
		return nil, time.Time{}, false, nil
	}
	if checksum(base.State) != base.Checksum {
		return nil, time.Time{}, false, fmt.Errorf("%w: snapshot checksum mismatch", ErrValidation)
	}
	st, err := unmarshalState(symbol, base.State)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if st.Seq != base.Seq {
		return nil, time.Time{}, false, fmt.Errorf("%w: snapshot base seq mismatch", ErrValidation)
	}
	ds := ms.deltas
	for _, sd := range ds {
		d, err := parseDelta(symbol, st.Seq, sd)
		if err != nil {
			return nil, time.Time{}, false, err
		}
		if err := applyDelta(st, d); err != nil {
			return nil, time.Time{}, false, err
		}
	}
	ms.cache = primeCache(ms.epoch, base.Seq, len(ds), st)
	updated := base.UpdatedAt
	if len(ds) > 0 {
		updated = ds[len(ds)-1].UpdatedAt
	}
	return st, updated, true, nil
}

// LoadState is the recovery fast path (V28): the reconstructed
// snapshot tip without LoadSnapshot's canonical-JSON round trip.
func (s *MemoryStore) LoadState(_ context.Context, symbol string) (*engineState, bool, error) {
	ms := s.shard(symbol)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	st, _, ok, err := s.loadStateLocked(ms, symbol)
	return st, ok, err
}

// LoadSnapshot reconstructs the snapshot tip and returns it as
// canonical full-state JSON (see loadStateLocked for verification).
func (s *MemoryStore) LoadSnapshot(_ context.Context, symbol string) (Snapshot, bool, error) {
	ms := s.shard(symbol)
	ms.mu.Lock()
	defer ms.mu.Unlock()
	st, updated, ok, err := s.loadStateLocked(ms, symbol)
	if err != nil || !ok {
		return Snapshot{}, ok, err
	}
	raw, err := st.marshal()
	if err != nil {
		return Snapshot{}, false, err
	}
	return Snapshot{Symbol: symbol, Seq: st.Seq, State: raw,
		Checksum: checksum(raw), UpdatedAt: updated}, true, nil
}

// InsertMarket stores a runtime-created market (V21). Duplicates are
// refused; the modelled registry is never stored here.
func (s *MemoryStore) InsertMarket(_ context.Context, m Market) error {
	s.regMu.Lock()
	defer s.regMu.Unlock()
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
	s.regMu.RLock()
	defer s.regMu.RUnlock()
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

// Archive queries (V29) over the memory store's evicted-record
// archive. Exact evicted set; see archive.go.
func (s *MemoryStore) ArchivedOrders(_ context.Context, symbol, ownerUID string) ([]*Order, error) {
	return s.archive.orders(symbol, ownerUID)
}

func (s *MemoryStore) ArchivedOrder(_ context.Context, symbol, orderID string) (*Order, bool, error) {
	return s.archive.order(symbol, orderID)
}

func (s *MemoryStore) ArchivedClientOrder(_ context.Context, symbol, ownerUID, clientOrderID string) (*Order, string, bool, error) {
	return s.archive.clientOrder(symbol, ownerUID, clientOrderID)
}

func (s *MemoryStore) ArchivedTrades(_ context.Context, symbol string) ([]Trade, error) {
	return s.archive.trades(symbol, nil)
}

func (s *MemoryStore) ArchivedOwnTrades(_ context.Context, symbol, ownerUID string, limit int) ([]Trade, error) {
	return s.archive.ownTrades(symbol, ownerUID, limit)
}

func (s *MemoryStore) ArchivedRecentTrades(_ context.Context, symbol string, limit int) ([]Trade, error) {
	return s.archive.recentTrades(symbol, limit)
}

func (s *MemoryStore) ArchivedFills(_ context.Context, symbol, orderID string, minOrdinal int64) ([]Trade, error) {
	return s.archive.fills(symbol, orderID, minOrdinal)
}

func (s *MemoryStore) ArchivedCandleBuckets(_ context.Context, symbol string, intervalSeconds int64, limit int) ([]CandleBucket, bool, error) {
	buckets, err := s.archive.candleBuckets(symbol, intervalSeconds, limit)
	return buckets, true, err
}

func (s *MemoryStore) ArchivedTickerStats(_ context.Context, symbol string, since time.Time) (TickerStats, bool, error) {
	stats, err := s.archive.tickerStats(symbol, since)
	return stats, true, err
}

// OrdersPage is not implemented on the memory store: it has no
// read model, so the service pages the merged archive+hot set
// itself (exact evicted set, owner-indexed). ok=false signals
// that fallback.
func (s *MemoryStore) OrdersPage(_ context.Context, symbol, ownerUID, status string, from, to time.Time, limit, offset int) ([]*Order, bool, bool, error) {
	return nil, false, false, nil
}

func (s *MemoryStore) ArchivedTradesSince(_ context.Context, symbol string, since time.Time) ([]Trade, error) {
	return s.archive.trades(symbol, func(tr Trade) bool {
		return !tr.CreatedAt.Before(since)
	})
}

func (s *MemoryStore) ArchivedEventsAfter(_ context.Context, symbol string, afterSeq int64) ([]Event, error) {
	return s.archive.eventsAfter(symbol, afterSeq)
}

// newestTrades reverses chronological trades to newest-first and
// applies limit (<=0 = all).
func newestTrades(chronological []Trade, limit int) []Trade {
	out := make([]Trade, 0, len(chronological))
	for i := len(chronological) - 1; i >= 0; i-- {
		out = append(out, chronological[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
