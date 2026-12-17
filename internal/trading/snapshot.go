package trading

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Delta snapshot segments (V27, docs/engine-persistence.md).
//
// V25 compaction wrote a full snapshot every snapshotEvery seqs:
// O(total history) JSON marshal + checksum (+ a full jsonb write on
// PostgreSQL) on one placement, so mean latency grew with history
// even though p50 stayed flat. V27 keeps the same journal-first
// semantics and the same replay bound (snapshot tip lags state by at
// most snapshotEvery-1 commands) but a compaction now writes only a
// delta segment: orders mutated since the previous compaction
// (dirty tracking, engineState.touch), appended trades/events/order
// ids, client-index entries for those orders, and the halt flag.
// Recovery loads the base snapshot, verifies and applies the delta
// chain in seq order, then replays the journal tail exactly as
// before. After maxDeltaChain deltas the next compaction rebases:
// one full snapshot replaces base+chain atomically (single
// transaction on PostgreSQL, single locked swap in memory), so a
// crash mid-compaction can never tear base and chain apart.
//
// Compatibility: a V26 snapshot is a base with no deltas and loads
// unchanged; the first V27 compaction after loading one appends a
// delta on top of it. Delta payloads are versioned; unknown
// versions are rejected, never guessed. V29 bumps the version to
// 2: a v2 segment also carries hot-state archival evictions and
// absolute archive bases/totals (docs/engine-persistence.md V29).
// v1 segments load unchanged (no evictions, bases unchanged).
const (
	snapshotDeltaVersion   = 2
	snapshotDeltaVersionV1 = 1
	// maxDeltaChain bounds recovery work and storage: at most this
	// many delta segments sit on a base before a rebase. With
	// snapshotEvery=256 a rebase happens at most once per
	// 256*256 = 65536 seqs. V28 raised this from 64: the V28 soak
	// showed the rebase full marshal is the dominant tail spike at
	// large history (multi-second at ~100 MB bases), while delta
	// apply is O(delta) after the orderIDSet fix, so a 4x longer
	// chain costs bounded extra recovery work for a 4x rarer spike
	// (docs/engine-persistence.md V28).
	maxDeltaChain = 256
)

// snapshotDelta is one compaction segment: the state change between
// PrevSeq (previous snapshot tip) and Seq.
type snapshotDelta struct {
	Version     int               `json:"v"`
	Symbol      string            `json:"symbol"`
	Seq         int64             `json:"seq"`
	PrevSeq     int64             `json:"prev_seq"`
	Halted      bool              `json:"halted,omitempty"`
	Orders      []*Order          `json:"orders,omitempty"`    // mutated/new, placement order
	OrderIDs    []string          `json:"order_ids,omitempty"` // appended ids retained hot
	Trades      []Trade           `json:"trades,omitempty"`    // appended retained hot
	Events      []Event           `json:"events,omitempty"`    // appended retained hot
	ClientIndex map[string]string `json:"client_index,omitempty"`
	ClientHash  map[string]string `json:"client_hash,omitempty"`

	// V29 archival (v2 only): records evicted from hot state at
	// this compaction, absolute archive bases/totals after it, and
	// absolute index of the first appended record above (appended
	// records evicted in the same window are not carried; the
	// archive holds them).
	EvictedOrderIDs   []string `json:"evicted_order_ids,omitempty"`
	EvictedClientKeys []string `json:"evicted_client_keys,omitempty"`
	TradeBase         int64    `json:"trade_base,omitempty"`
	EventBase         int64    `json:"event_base,omitempty"`
	OrderIDBase       int64    `json:"order_id_base,omitempty"`
	TradeTotal        int64    `json:"trade_total,omitempty"`
	EventTotal        int64    `json:"event_total,omitempty"`
	OrderIDTotal      int64    `json:"order_id_total,omitempty"`
	TradesFrom        int64    `json:"trades_from,omitempty"`
	EventsFrom        int64    `json:"events_from,omitempty"`
	OrderIDsFrom      int64    `json:"order_ids_from,omitempty"`
}

// storedDelta is a persisted delta segment with its checksum.
type storedDelta struct {
	Seq       int64
	PrevSeq   int64
	Payload   string // JSON snapshotDelta
	Checksum  string
	UpdatedAt time.Time
}

// snapshotCache is a store's per-symbol view of the persisted
// snapshot chain, primed by LoadSnapshot or by a full base write.
// It lets SaveState build a delta (and incremental read-model rows)
// without scanning total history. epoch binds the cache to the
// writer that loaded/wrote the chain: a different epoch must reload
// (or rebase) before delta writes are trusted.
type snapshotCache struct {
	primed  bool
	epoch   int64
	baseSeq int64
	seq     int64 // snapshot tip (base + deltas)
	chain   int   // deltas on the base
	// Absolute totals (archived + hot) at the snapshot tip (V29).
	tradeCount   int64
	eventCount   int64
	orderIDCount int64
	// Read-model counts persisted up to the snapshot tip; PostgreSQL
	// SaveState upserts only rows past these plus dirtySave orders.
	savedTradeCount int64
	savedEventCount int64
	readPrimed      bool
	// Archive bases at the snapshot tip (V29); PostgreSQL archive
	// queries filter read-model rows below these to the exact
	// evicted set.
	tradeBase   int64
	eventBase   int64
	orderIDBase int64
}

func primeCache(epoch int64, baseSeq int64, chain int, st *engineState) snapshotCache {
	return snapshotCache{
		primed: true, epoch: epoch, baseSeq: baseSeq, seq: st.Seq,
		chain: chain, tradeCount: st.tradeTotal(), eventCount: st.eventTotal(),
		orderIDCount:    st.orderIDTotal(),
		savedTradeCount: st.tradeTotal(), savedEventCount: st.eventTotal(),
		readPrimed: true, tradeBase: st.TradeBase, eventBase: st.EventBase, orderIDBase: st.OrderIDBase,
	}
}

// countsRegressed reports whether st is shorter than the cached
// snapshot chain (diverged state): delta building is unsafe, rebase.
func (c snapshotCache) countsRegressed(st *engineState) bool {
	return st.tradeTotal() < c.tradeCount || st.eventTotal() < c.eventCount ||
		st.orderIDTotal() < c.orderIDCount
}

// buildDelta constructs the delta from the cached snapshot tip to
// st, after eviction ev has been applied to st (V29). Orders are
// the dirty set plus appended order ids still hot (safety net: a
// new order is always dirty via addOrder, but including the tail
// explicitly keeps reconstruction correct even if a future path
// inserts without touching). Evicted orders are excluded: the
// archive holds their final form and reconstruction deletes them.
func buildDelta(symbol string, cache snapshotCache, st *engineState, ev *eviction) snapshotDelta {
	d := snapshotDelta{
		Version: snapshotDeltaVersion, Symbol: symbol,
		Seq: st.Seq, PrevSeq: cache.seq, Halted: st.Halted,
		TradeBase: st.TradeBase, EventBase: st.EventBase, OrderIDBase: st.OrderIDBase,
		TradeTotal: st.tradeTotal(), EventTotal: st.eventTotal(), OrderIDTotal: st.orderIDTotal(),
	}
	ids := map[string]bool{}
	for id := range st.dirtyDelta {
		ids[id] = true
	}
	// Appended order ids retained hot: new orders sit at the tail
	// of the retained list (placement order; eviction only drops
	// older terminal ids).
	d.OrderIDsFrom = st.orderIDTotal()
	if appended := st.orderIDTotal() - cache.orderIDCount; appended > 0 {
		from := int64(len(st.OrderIDs)) - appended
		if from < 0 {
			from = 0
		}
		d.OrderIDs = append(d.OrderIDs, st.OrderIDs[from:]...)
		d.OrderIDsFrom = st.orderIDTotal() - int64(len(d.OrderIDs))
		for _, id := range d.OrderIDs {
			ids[id] = true
		}
	}
	orders := make([]*Order, 0, len(ids))
	for id := range ids {
		if o := st.Orders[id]; o != nil {
			orders = append(orders, o)
		}
	}
	sort.Slice(orders, func(i, j int) bool {
		if orders[i].Seq != orders[j].Seq {
			return orders[i].Seq < orders[j].Seq
		}
		return orders[i].ID < orders[j].ID
	})
	d.Orders = orders
	// Appended trades/events retained hot, by absolute index.
	d.TradesFrom = st.tradeTotal()
	if from := max64(cache.tradeCount, st.TradeBase); from < st.tradeTotal() {
		d.Trades = append(d.Trades, st.Trades[from-st.TradeBase:]...)
		d.TradesFrom = from
	}
	d.EventsFrom = st.eventTotal()
	if from := max64(cache.eventCount, st.EventBase); from < st.eventTotal() {
		d.Events = append(d.Events, st.Events[from-st.EventBase:]...)
		d.EventsFrom = from
	}
	for _, o := range orders {
		key := o.OwnerUID + "|" + o.ClientOrderID
		if v, ok := st.ClientIndex[key]; ok {
			if d.ClientIndex == nil {
				d.ClientIndex = map[string]string{}
			}
			d.ClientIndex[key] = v
		}
		if v, ok := st.ClientHash[key]; ok {
			if d.ClientHash == nil {
				d.ClientHash = map[string]string{}
			}
			d.ClientHash[key] = v
		}
	}
	if ev != nil {
		for _, o := range ev.orders {
			d.EvictedOrderIDs = append(d.EvictedOrderIDs, o.ID)
		}
		d.EvictedClientKeys = append(d.EvictedClientKeys, ev.clientKeys...)
	}
	return d
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (d snapshotDelta) marshal() (string, error) {
	b, err := json.Marshal(d)
	return string(b), err
}

// parseDelta verifies a stored delta's checksum and chain position
// and returns it parsed. The checksum is over the canonical
// re-marshal (PostgreSQL jsonb normalizes whitespace/key order, the
// same reason base snapshots verify canonically) or the raw payload.
func parseDelta(symbol string, wantPrevSeq int64, sd storedDelta) (snapshotDelta, error) {
	var d snapshotDelta
	if err := json.Unmarshal([]byte(sd.Payload), &d); err != nil {
		return d, fmt.Errorf("%w: snapshot delta at seq %d unreadable: %v", ErrValidation, sd.Seq, err)
	}
	canonical, err := d.marshal()
	if err != nil {
		return d, err
	}
	if checksum(canonical) != sd.Checksum && checksum(sd.Payload) != sd.Checksum {
		return d, fmt.Errorf("%w: snapshot delta checksum mismatch at seq %d", ErrValidation, sd.Seq)
	}
	if d.Version != snapshotDeltaVersion && d.Version != snapshotDeltaVersionV1 {
		return d, fmt.Errorf("%w: snapshot delta version %d unsupported", ErrValidation, d.Version)
	}
	if d.Symbol != symbol || d.Seq != sd.Seq || d.PrevSeq != sd.PrevSeq {
		return d, fmt.Errorf("%w: snapshot delta header mismatch at seq %d", ErrValidation, sd.Seq)
	}
	if d.PrevSeq != wantPrevSeq || d.Seq <= d.PrevSeq {
		return d, fmt.Errorf("%w: snapshot delta chain gap: prev_seq %d after %d", ErrSequenceGap, d.PrevSeq, wantPrevSeq)
	}
	return d, nil
}

// applyDelta folds one verified delta into st (the reconstructed
// base state). Orders upsert by id, evicted orders/client keys are
// deleted, trades/events/order-ids merge by absolute index and
// trim to the delta's archive bases. A gap in absolute coverage is
// rejected, never silently reconstructed wrong.
func applyDelta(st *engineState, d snapshotDelta) error {
	st.Halted = d.Halted
	st.Seq = d.Seq
	if st.orderIDSet == nil {
		st.orderIDSet = make(map[string]bool, len(st.OrderIDs))
		for _, id := range st.OrderIDs {
			st.orderIDSet[id] = true
		}
	}
	for _, o := range d.Orders {
		if o == nil {
			continue
		}
		cp := *o
		st.Orders[cp.ID] = &cp
	}
	for _, id := range d.EvictedOrderIDs {
		delete(st.Orders, id)
		delete(st.orderIDSet, id)
	}
	for k, v := range d.ClientIndex {
		st.ClientIndex[k] = v
	}
	for k, v := range d.ClientHash {
		st.ClientHash[k] = v
	}
	for _, k := range d.EvictedClientKeys {
		delete(st.ClientIndex, k)
		delete(st.ClientHash, k)
	}
	if d.Version == snapshotDeltaVersionV1 {
		// v1: append-only, no eviction, bases unchanged.
		for _, id := range d.OrderIDs {
			if !st.orderIDSet[id] {
				st.OrderIDs = append(st.OrderIDs, id)
				st.orderIDSet[id] = true
			}
		}
		st.Trades = append(st.Trades, d.Trades...)
		st.Events = append(st.Events, d.Events...)
		st.indexed = false
		st.dirtyDelta, st.dirtySave = nil, nil
		return nil
	}
	trades, err := mergeAbsolute(st.Trades, st.TradeBase, d.Trades, d.TradesFrom, d.TradeBase, d.TradeTotal)
	if err != nil {
		return fmt.Errorf("%w: snapshot delta trades: %v", ErrValidation, err)
	}
	events, err := mergeAbsolute(st.Events, st.EventBase, d.Events, d.EventsFrom, d.EventBase, d.EventTotal)
	if err != nil {
		return fmt.Errorf("%w: snapshot delta events: %v", ErrValidation, err)
	}
	// Order ids: retained list = previous retained minus evicted,
	// plus appended retained ids (placement order).
	evicted := make(map[string]bool, len(d.EvictedOrderIDs))
	for _, id := range d.EvictedOrderIDs {
		evicted[id] = true
	}
	kept := make([]string, 0, len(st.OrderIDs)+len(d.OrderIDs))
	for _, id := range st.OrderIDs {
		if !evicted[id] {
			kept = append(kept, id)
		}
	}
	for _, id := range d.OrderIDs {
		if !st.orderIDSet[id] {
			kept = append(kept, id)
			st.orderIDSet[id] = true
		}
	}
	if int64(len(kept)) != d.OrderIDTotal-d.OrderIDBase {
		return fmt.Errorf("%w: snapshot delta order ids: retained %d, want %d",
			ErrValidation, len(kept), d.OrderIDTotal-d.OrderIDBase)
	}
	st.Trades, st.Events, st.OrderIDs = trades, events, kept
	st.TradeBase, st.EventBase, st.OrderIDBase = d.TradeBase, d.EventBase, d.OrderIDBase
	st.indexed = false
	st.dirtyDelta, st.dirtySave = nil, nil
	return nil
}

// mergeAbsolute merges an existing hot suffix [base, base+len) with
// appended records [from, total) into the retained suffix
// [newBase, total). Coverage must be gapless.
func mergeAbsolute[T any](existing []T, base int64, appended []T, from, newBase, total int64) ([]T, error) {
	if newBase < 0 || total < newBase || from < 0 || from > total {
		return nil, fmt.Errorf("bad absolute range base=%d from=%d newBase=%d total=%d", base, from, newBase, total)
	}
	if int64(len(appended)) != total-from {
		return nil, fmt.Errorf("appended %d records from %d, want total %d", len(appended), from, total)
	}
	existingTotal := base + int64(len(existing))
	if existingTotal > total {
		return nil, fmt.Errorf("existing total %d past delta total %d", existingTotal, total)
	}
	// Gap check: [newBase,total) must be covered by existing
	// [base,existingTotal) union appended [from,total).
	if newBase < existingTotal && from > existingTotal {
		return nil, fmt.Errorf("gap %d..%d", existingTotal, from)
	}
	if newBase >= existingTotal && from > newBase {
		return nil, fmt.Errorf("gap %d..%d", newBase, from)
	}
	if total == newBase {
		return nil, nil // preserve nil vs empty in canonical JSON
	}
	out := make([]T, 0, total-newBase)
	for abs := newBase; abs < total; abs++ {
		switch {
		case abs >= from:
			out = append(out, appended[abs-from])
		case abs >= base && abs < existingTotal:
			out = append(out, existing[abs-base])
		default:
			return nil, fmt.Errorf("gap at %d", abs)
		}
	}
	return out, nil
}
