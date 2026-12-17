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
// delta on top of it. Delta payloads are versioned (v=1); unknown
// versions are rejected, never guessed.
const (
	snapshotDeltaVersion = 1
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
	OrderIDs    []string          `json:"order_ids,omitempty"` // appended ids
	Trades      []Trade           `json:"trades,omitempty"`    // appended
	Events      []Event           `json:"events,omitempty"`    // appended
	ClientIndex map[string]string `json:"client_index,omitempty"`
	ClientHash  map[string]string `json:"client_hash,omitempty"`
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
	primed       bool
	epoch        int64
	baseSeq      int64
	seq          int64 // snapshot tip (base + deltas)
	chain        int   // deltas on the base
	tradeCount   int
	eventCount   int
	orderIDCount int
	// Read-model counts persisted up to the snapshot tip; PostgreSQL
	// SaveState upserts only rows past these plus dirtySave orders.
	savedTradeCount int
	savedEventCount int
	readPrimed      bool
}

func primeCache(epoch int64, baseSeq int64, chain int, st *engineState) snapshotCache {
	return snapshotCache{
		primed: true, epoch: epoch, baseSeq: baseSeq, seq: st.Seq,
		chain: chain, tradeCount: len(st.Trades), eventCount: len(st.Events),
		orderIDCount:    len(st.OrderIDs),
		savedTradeCount: len(st.Trades), savedEventCount: len(st.Events),
		readPrimed: true,
	}
}

// countsRegressed reports whether st is shorter than the cached
// snapshot chain (diverged state): delta building is unsafe, rebase.
func (c snapshotCache) countsRegressed(st *engineState) bool {
	return len(st.Trades) < c.tradeCount || len(st.Events) < c.eventCount ||
		len(st.OrderIDs) < c.orderIDCount
}

// buildDelta constructs the delta from the cached snapshot tip to st.
// Orders are the dirty set plus any appended order ids (safety net:
// a new order is always dirty via addOrder, but including the tail
// explicitly keeps reconstruction correct even if a future path
// inserts without touching).
func buildDelta(symbol string, cache snapshotCache, st *engineState) snapshotDelta {
	d := snapshotDelta{
		Version: snapshotDeltaVersion, Symbol: symbol,
		Seq: st.Seq, PrevSeq: cache.seq, Halted: st.Halted,
	}
	ids := map[string]bool{}
	for id := range st.dirtyDelta {
		ids[id] = true
	}
	if cache.orderIDCount < len(st.OrderIDs) {
		d.OrderIDs = append(d.OrderIDs, st.OrderIDs[cache.orderIDCount:]...)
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
	if cache.tradeCount < len(st.Trades) {
		d.Trades = append(d.Trades, st.Trades[cache.tradeCount:]...)
	}
	if cache.eventCount < len(st.Events) {
		d.Events = append(d.Events, st.Events[cache.eventCount:]...)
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
	return d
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
	if d.Version != snapshotDeltaVersion {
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
// base state). Orders upsert by id; trades/events/order-ids append.
func applyDelta(st *engineState, d snapshotDelta) {
	st.Halted = d.Halted
	st.Seq = d.Seq
	if st.orderIDSet == nil {
		st.orderIDSet = make(map[string]bool, len(st.OrderIDs))
		for _, id := range st.OrderIDs {
			st.orderIDSet[id] = true
		}
	}
	known := st.orderIDSet
	for _, o := range d.Orders {
		if o == nil {
			continue
		}
		cp := *o
		st.Orders[cp.ID] = &cp
	}
	for _, id := range d.OrderIDs {
		if !known[id] {
			st.OrderIDs = append(st.OrderIDs, id)
			known[id] = true
		}
	}
	st.Trades = append(st.Trades, d.Trades...)
	st.Events = append(st.Events, d.Events...)
	for k, v := range d.ClientIndex {
		st.ClientIndex[k] = v
	}
	for k, v := range d.ClientHash {
		st.ClientHash[k] = v
	}
	st.indexed = false
	st.dirtyDelta, st.dirtySave = nil, nil
}
