package trading

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Hot-state history archival (V29, docs/engine-persistence.md).
//
// Hot engine state retains a bounded window: terminal orders placed
// more than hotOrderWindow seqs ago and trades/events beyond the
// most recent hotTradeWindow/hotEventWindow are evicted at snapshot
// compaction, in the same transaction/locked swap as the snapshot
// write. Active orders are never evicted. The full record remains
// queryable: PostgreSQL read models (orders/trades) plus
// engine_archived_events, or the memory store's append-only archive
// file. Service history reads merge archive + hot with hot winning,
// so API responses are identical to pre-archival responses.
const (
	defaultHotOrderWindow = 8192 // seqs behind tip
	defaultHotTradeWindow = 8192 // most recent trades kept hot
	defaultHotEventWindow = 8192 // most recent events kept hot
)

// eviction is one compaction's archival set, computed by
// evictHistory (which mutates st). It carries everything needed to
// write the archive, encode the delta, and undo the mutation if the
// durable write fails (a failed compaction must not leave hot state
// evicted without a durable archive/snapshot).
type eviction struct {
	orders       []*Order // evicted, placement order
	clientKeys   []string
	clientHashes map[string]string
	trades       []Trade // evicted prefix, chronological
	tradeBase    int64   // absolute index of trades[0]
	events       []Event // evicted prefix, chronological
	eventBase    int64   // absolute ordinal of events[0]

	// Undo state.
	prevTradeBase, prevEventBase, prevOrderIDBase int64
	prevOrderIDs                                  []string
}

func (ev *eviction) empty() bool {
	return len(ev.orders) == 0 && len(ev.trades) == 0 && len(ev.events) == 0
}

// evictHistory evicts terminal history beyond the hot windows from
// st. Pure function of state + windows: replay/recovery evict
// identically at the same compaction points. tradeLimit/eventLimit
// cap eviction at records already persisted to the archive/read
// models (absolute totals); pass st totals when the archive write
// happens in the same transaction/swap.
func evictHistory(st *engineState, orderWindow, tradeWindow, eventWindow, tradeLimit, eventLimit int64) *eviction {
	ev := &eviction{
		clientHashes:    map[string]string{},
		prevTradeBase:   st.TradeBase,
		prevEventBase:   st.EventBase,
		prevOrderIDBase: st.OrderIDBase,
		prevOrderIDs:    st.OrderIDs,
	}
	cutoff := st.Seq - orderWindow
	if cutoff > 0 {
		for _, o := range st.Orders {
			if o.Status.Terminal() && o.Seq <= cutoff {
				ev.orders = append(ev.orders, o)
			}
		}
		sort.Slice(ev.orders, func(i, j int) bool { return ev.orders[i].Seq < ev.orders[j].Seq })
		for _, o := range ev.orders {
			key := o.OwnerUID + "|" + o.ClientOrderID
			ev.clientKeys = append(ev.clientKeys, key)
			ev.clientHashes[key] = st.ClientHash[key]
			delete(st.Orders, o.ID)
			delete(st.ClientIndex, key)
			delete(st.ClientHash, key)
			if st.orderIDSet != nil {
				delete(st.orderIDSet, o.ID)
			}
		}
		if len(ev.orders) > 0 {
			// OrderIDs retains ids of hot orders only, placement
			// order preserved. OrderIDBase is the dropped count
			// (total - retained), not necessarily a prefix.
			kept := make([]string, 0, len(st.OrderIDs))
			for _, id := range st.OrderIDs {
				if _, ok := st.Orders[id]; ok {
					kept = append(kept, id)
				}
			}
			st.OrderIDs = kept
			st.OrderIDBase = ev.prevOrderIDBase + int64(len(ev.prevOrderIDs)) - int64(len(kept))
		}
	}
	if excess := int64(len(st.Trades)) - tradeWindow; excess > 0 {
		if maxEvict := tradeLimit - st.TradeBase; excess > maxEvict {
			excess = maxEvict
		}
		if excess > 0 {
			ev.trades = append([]Trade(nil), st.Trades[:excess]...)
			ev.tradeBase = st.TradeBase
			st.Trades = append([]Trade(nil), st.Trades[excess:]...)
			st.TradeBase += excess
		}
	}
	if excess := int64(len(st.Events)) - eventWindow; excess > 0 {
		if maxEvict := eventLimit - st.EventBase; excess > maxEvict {
			excess = maxEvict
		}
		if excess > 0 {
			ev.events = append([]Event(nil), st.Events[:excess]...)
			ev.eventBase = st.EventBase
			st.Events = append([]Event(nil), st.Events[excess:]...)
			st.EventBase += excess
		}
	}
	return ev
}

// undo reverses evictHistory after a failed durable write.
func (ev *eviction) undo(st *engineState) {
	for _, o := range ev.orders {
		st.Orders[o.ID] = o
		key := o.OwnerUID + "|" + o.ClientOrderID
		st.ClientIndex[key] = o.ID
		if h := ev.clientHashes[key]; h != "" {
			st.ClientHash[key] = h
		}
		if st.orderIDSet != nil {
			st.orderIDSet[o.ID] = true
		}
	}
	if len(ev.trades) > 0 {
		st.Trades = append(append([]Trade(nil), ev.trades...), st.Trades...)
	}
	if len(ev.events) > 0 {
		st.Events = append(append([]Event(nil), ev.events...), st.Events...)
	}
	st.OrderIDs = ev.prevOrderIDs
	st.TradeBase, st.EventBase, st.OrderIDBase = ev.prevTradeBase, ev.prevEventBase, ev.prevOrderIDBase
}

// tradeFillIndex extracts the fill index from a trade id
// (trd_<symbol>_<takerSeq>_<fillIndex>), the chronological
// tie-break for trades sharing a seq. IDs have had this format
// since Phase 4; unknown shapes sort first within their seq.
func tradeFillIndex(id string) int64 {
	i := strings.LastIndexByte(id, '_')
	if i < 0 {
		return 0
	}
	n, err := strconv.ParseInt(id[i+1:], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// sortTradesChronological orders trades by (seq, fill index), the
// order they were appended to hot state.
func sortTradesChronological(trades []Trade) {
	sort.SliceStable(trades, func(i, j int) bool {
		if trades[i].Seq != trades[j].Seq {
			return trades[i].Seq < trades[j].Seq
		}
		return tradeFillIndex(trades[i].ID) < tradeFillIndex(trades[j].ID)
	})
}

// mergeTrades merges archived + hot trades, dedup by id with hot
// winning, chronological. Either side may be a superset (PostgreSQL
// read models include hot rows).
func mergeTrades(archived, hot []Trade) []Trade {
	seen := make(map[string]bool, len(hot))
	out := make([]Trade, 0, len(archived)+len(hot))
	for _, tr := range hot {
		seen[tr.ID] = true
	}
	for _, tr := range archived {
		if !seen[tr.ID] {
			out = append(out, tr)
		}
	}
	out = append(out, hot...)
	sortTradesChronological(out)
	return out
}

// --- Memory-store archive ---
//
// The memory store has no read models, so evicted records append to
// a JSON-lines file per symbol in a lazily created temp directory.
// An in-memory offset index serves order/client lookups; history
// merges scan the file. Archive lifetime is the store instance,
// exactly like every other memory-store record. If the temp
// directory cannot be created the archive falls back to in-memory
// slices (heap then grows linearly again; documented in
// docs/engine-persistence.md V29, never silent: archiveFallback is
// set and tests assert the file path is used).

type archiveRecord struct {
	Kind       string `json:"kind"` // order | trade | event
	Ordinal    int64  `json:"ordinal,omitempty"`
	ClientHash string `json:"client_hash,omitempty"`
	Order      *Order `json:"order,omitempty"`
	Trade      *Trade `json:"trade,omitempty"`
	Event      *Event `json:"event,omitempty"`
}

type symbolArchive struct {
	file   *os.File // nil in fallback mode
	path   string
	orders map[string]int64 // order id -> file offset (or slice index)
	client map[string]int64 // owner|client -> offset/index
	// Absolute totals archived; appends at/below these are skipped
	// so a retried compaction after an unknown-outcome failure
	// never duplicates records.
	tradeTotal  int64
	eventTotal  int64
	maxEventSeq int64
	records     []archiveRecord // fallback mode only
}

type memoryArchive struct {
	dir      string
	fallback bool
	bySymbol map[string]*symbolArchive
}

func newMemoryArchive() *memoryArchive {
	return &memoryArchive{bySymbol: map[string]*symbolArchive{}}
}

func (a *memoryArchive) symbol(symbol string) (*symbolArchive, error) {
	if sa, ok := a.bySymbol[symbol]; ok {
		return sa, nil
	}
	sa := &symbolArchive{orders: map[string]int64{}, client: map[string]int64{}}
	if !a.fallback {
		if a.dir == "" {
			dir, err := os.MkdirTemp("", "velix-archive-")
			if err != nil {
				a.fallback = true
			} else {
				a.dir = dir
			}
		}
		if !a.fallback {
			sa.path = filepath.Join(a.dir, symbol+".jsonl")
			f, err := os.OpenFile(sa.path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
			if err != nil {
				a.fallback = true
			} else {
				sa.file = f
			}
		}
	}
	a.bySymbol[symbol] = sa
	return sa, nil
}

// appendEviction durably appends one eviction set. Idempotent:
// records already archived (retry after unknown outcome) are
// skipped by id/absolute ordinal.
func (a *memoryArchive) appendEviction(symbol string, ev *eviction) error {
	if ev.empty() {
		return nil
	}
	sa, err := a.symbol(symbol)
	if err != nil {
		return err
	}
	var recs []archiveRecord
	for _, o := range ev.orders {
		if _, ok := sa.orders[o.ID]; ok {
			continue
		}
		cp := *o
		key := o.OwnerUID + "|" + o.ClientOrderID
		recs = append(recs, archiveRecord{Kind: "order", ClientHash: ev.clientHashes[key], Order: &cp})
	}
	for i, tr := range ev.trades {
		ord := ev.tradeBase + int64(i)
		if ord < sa.tradeTotal {
			continue
		}
		cp := tr
		recs = append(recs, archiveRecord{Kind: "trade", Ordinal: ord, Trade: &cp})
	}
	for i, e := range ev.events {
		ord := ev.eventBase + int64(i)
		if ord < sa.eventTotal {
			continue
		}
		cp := e
		recs = append(recs, archiveRecord{Kind: "event", Ordinal: ord, Event: &cp})
	}
	if sa.file == nil {
		for _, r := range recs {
			idx := int64(len(sa.records))
			sa.records = append(sa.records, r)
			sa.index(r, idx)
		}
		return nil
	}
	// Append all lines, fsync, then index: a crash before fsync
	// loses the whole memory store anyway (process lifetime), but
	// ordering keeps index and file consistent within the process.
	var buf []byte
	offsets := make([]int64, len(recs))
	info, err := sa.file.Stat()
	if err != nil {
		return err
	}
	pos := info.Size()
	for i, r := range recs {
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		offsets[i] = pos
		buf = append(buf, raw...)
		buf = append(buf, '\n')
		pos += int64(len(raw)) + 1
	}
	if len(buf) > 0 {
		if _, err := sa.file.Write(buf); err != nil {
			return err
		}
		if err := sa.file.Sync(); err != nil {
			return err
		}
	}
	for i, r := range recs {
		sa.index(r, offsets[i])
	}
	return nil
}

func (sa *symbolArchive) index(r archiveRecord, at int64) {
	switch r.Kind {
	case "order":
		sa.orders[r.Order.ID] = at
		sa.client[r.Order.OwnerUID+"|"+r.Order.ClientOrderID] = at
	case "trade":
		if r.Ordinal+1 > sa.tradeTotal {
			sa.tradeTotal = r.Ordinal + 1
		}
	case "event":
		if r.Ordinal+1 > sa.eventTotal {
			sa.eventTotal = r.Ordinal + 1
		}
		if r.Event.Seq > sa.maxEventSeq {
			sa.maxEventSeq = r.Event.Seq
		}
	}
}

func (sa *symbolArchive) recordAt(at int64) (archiveRecord, bool, error) {
	if sa.file == nil {
		if at < 0 || at >= int64(len(sa.records)) {
			return archiveRecord{}, false, nil
		}
		return sa.records[at], true, nil
	}
	if _, err := sa.file.Seek(at, 0); err != nil {
		return archiveRecord{}, false, err
	}
	line, err := bufio.NewReader(sa.file).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return archiveRecord{}, false, err
	}
	var r archiveRecord
	if err := json.Unmarshal(line, &r); err != nil {
		return archiveRecord{}, false, fmt.Errorf("archive record at %d unreadable: %w", at, err)
	}
	return r, true, nil
}

// scan visits every archived record in append order.
func (sa *symbolArchive) scan(fn func(archiveRecord)) error {
	if sa.file == nil {
		for _, r := range sa.records {
			fn(r)
		}
		return nil
	}
	if _, err := sa.file.Seek(0, 0); err != nil {
		return err
	}
	sc := bufio.NewScanner(sa.file)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var r archiveRecord
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return fmt.Errorf("archive scan unreadable: %w", err)
		}
		fn(r)
	}
	return sc.Err()
}

func (a *memoryArchive) orders(symbol, ownerUID string) ([]*Order, error) {
	sa, ok := a.bySymbol[symbol]
	if !ok {
		return nil, nil
	}
	var out []*Order
	err := sa.scan(func(r archiveRecord) {
		if r.Kind == "order" && (ownerUID == "" || r.Order.OwnerUID == ownerUID) {
			cp := *r.Order
			out = append(out, &cp)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, err
}

func (a *memoryArchive) order(symbol, orderID string) (*Order, bool, error) {
	sa, ok := a.bySymbol[symbol]
	if !ok {
		return nil, false, nil
	}
	at, ok := sa.orders[orderID]
	if !ok {
		return nil, false, nil
	}
	r, ok, err := sa.recordAt(at)
	if err != nil || !ok {
		return nil, ok, err
	}
	cp := *r.Order
	return &cp, true, nil
}

func (a *memoryArchive) clientOrder(symbol, ownerUID, clientOrderID string) (*Order, string, bool, error) {
	sa, ok := a.bySymbol[symbol]
	if !ok {
		return nil, "", false, nil
	}
	at, ok := sa.client[ownerUID+"|"+clientOrderID]
	if !ok {
		return nil, "", false, nil
	}
	r, ok, err := sa.recordAt(at)
	if err != nil || !ok {
		return nil, "", ok, err
	}
	cp := *r.Order
	return &cp, r.ClientHash, true, nil
}

func (a *memoryArchive) trades(symbol string, keep func(Trade) bool) ([]Trade, error) {
	sa, ok := a.bySymbol[symbol]
	if !ok {
		return nil, nil
	}
	var out []Trade
	err := sa.scan(func(r archiveRecord) {
		if r.Kind == "trade" && (keep == nil || keep(*r.Trade)) {
			out = append(out, *r.Trade)
		}
	})
	sortTradesChronological(out)
	return out, err
}

func (a *memoryArchive) eventsAfter(symbol string, afterSeq int64) ([]Event, error) {
	sa, ok := a.bySymbol[symbol]
	if !ok || afterSeq >= sa.maxEventSeq {
		return nil, nil
	}
	type ordEvent struct {
		ord int64
		e   Event
	}
	var found []ordEvent
	err := sa.scan(func(r archiveRecord) {
		if r.Kind == "event" && r.Event.Seq > afterSeq {
			found = append(found, ordEvent{r.Ordinal, *r.Event})
		}
	})
	sort.Slice(found, func(i, j int) bool { return found[i].ord < found[j].ord })
	out := make([]Event, len(found))
	for i, f := range found {
		out[i] = f.e
	}
	return out, err
}

// counts reports archived record totals for one symbol (soak/tests).
func (a *memoryArchive) counts(symbol string) (orders int, trades, events int64) {
	sa, ok := a.bySymbol[symbol]
	if !ok {
		return 0, 0, 0
	}
	return len(sa.orders), sa.tradeTotal, sa.eventTotal
}
