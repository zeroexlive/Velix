package trading

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/platform/compactindex"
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
// per-kind JSON-lines files per symbol in a lazily created temp
// directory (V31: per-kind files so a query scans/seeks only its
// own kind; V29 used one interleaved file and every history query
// unmarshalled the whole archive, ~1.1 s at 200k commands).
// Compact hash indexes (16 bytes/entry, internal/platform/
// compactindex) serve order/client/owner and trade
// buyer/seller/maker/taker lookups; trade/event offset arrays
// (8 bytes/record) serve recent-trades and events-after seeks;
// candle bucket aggregates are maintained at append time (bounded
// by distinct buckets, i.e. wall time, not record count). Archive
// lifetime is the store instance, exactly like every other
// memory-store record. If the temp directory cannot be created
// the archive falls back to in-memory slices (heap then grows
// linearly again; documented in docs/engine-persistence.md V29,
// never silent: archiveFallback is set and tests assert the file
// path is used).

type archiveRecord struct {
	Kind       string `json:"kind"` // order | trade | event
	Ordinal    int64  `json:"ordinal,omitempty"`
	ClientHash string `json:"client_hash,omitempty"`
	Order      *Order `json:"order,omitempty"`
	Trade      *Trade `json:"trade,omitempty"`
	Event      *Event `json:"event,omitempty"`
}

// CandleBucket is one archived-trades candle aggregate (V31).
// Open/close are by trade ordinal (chronological), matching the
// pre-V31 merge-then-bucket computation exactly.
type CandleBucket struct {
	OpenUnix   int64
	Open       int64
	High       int64
	Low        int64
	Close      int64
	VolumeBase ledger.Amount
	Trades     int
}

// TickerStats is an archived-trades 24h aggregate (V31):
// first/last by trade ordinal among trades at/after the cutoff.
type TickerStats struct {
	Trades      int
	First       int64
	High        int64
	Low         int64
	Last        int64
	VolumeBase  ledger.Amount
	VolumeQuote ledger.Amount
	// LastOverall is the newest archived trade price regardless
	// of the cutoff (0 when the archive is empty), for the
	// ticker's last-trade field when hot state holds no trades.
	LastOverall int64
}

var candleIntervalSeconds = []int64{60, 300, 900, 3600, 86400}

type symbolArchive struct {
	// mu guards this symbol's archive files/indexes (V33):
	// appends take the write lock, queries the read lock, so
	// one symbol's archival no longer serializes another's.
	mu                                 sync.RWMutex
	ordersFile, tradesFile, eventsFile *os.File // nil in fallback mode
	// Compact indexes: key -> offset in the kind file (or slice
	// index in fallback mode). Verified against the record.
	orderIx  compactindex.Index // order id
	clientIx compactindex.Index // owner|client
	ownerIx  compactindex.Index // owner (multi)
	buyerIx  compactindex.Index // buyer uid (multi)
	sellerIx compactindex.Index // seller uid (multi)
	makerIx  compactindex.Index // maker order id (multi)
	takerIx  compactindex.Index // taker order id (multi)
	// Chronological offset arrays; index = ordinal - baseOrdinal
	// (archived trades/events are a contiguous prefix from 0).
	tradeOffsets []int64
	eventOffsets []int64
	eventSeqs    []int64
	// Absolute totals archived; appends at/below these are skipped
	// so a retried compaction after an unknown-outcome failure
	// never duplicates records.
	tradeTotal  int64
	eventTotal  int64
	maxEventSeq int64
	// Maintained candle aggregates per interval seconds.
	candles map[int64]map[int64]*CandleBucket
	// Fallback mode only.
	orderRecs []archiveRecord
	tradeRecs []archiveRecord
	eventRecs []archiveRecord
}

type memoryArchive struct {
	// mu guards dir/fallback/bySymbol only; per-symbol data is
	// guarded by symbolArchive.mu (V33).
	mu       sync.Mutex
	dir      string
	fallback bool
	bySymbol map[string]*symbolArchive
}

func newMemoryArchive() *memoryArchive {
	return &memoryArchive{bySymbol: map[string]*symbolArchive{}}
}

func (a *memoryArchive) symbol(symbol string) (*symbolArchive, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if sa, ok := a.bySymbol[symbol]; ok {
		return sa, nil
	}
	sa := &symbolArchive{candles: map[int64]map[int64]*CandleBucket{}}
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
			open := func(kind string) *os.File {
				f, err := os.OpenFile(filepath.Join(a.dir, symbol+"-"+kind+".jsonl"),
					os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
				if err != nil {
					a.fallback = true
					return nil
				}
				return f
			}
			sa.ordersFile = open("orders")
			sa.tradesFile = open("trades")
			sa.eventsFile = open("events")
			if a.fallback {
				sa.ordersFile, sa.tradesFile, sa.eventsFile = nil, nil, nil
			}
		}
	}
	a.bySymbol[symbol] = sa
	return sa, nil
}

// lookup returns the symbol archive if it exists (queries never
// create one). Caller locks sa.mu for data access.
func (a *memoryArchive) lookup(symbol string) (*symbolArchive, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	sa, ok := a.bySymbol[symbol]
	return sa, ok
}

func (sa *symbolArchive) fileFor(kind string) *os.File {
	switch kind {
	case "order":
		return sa.ordersFile
	case "trade":
		return sa.tradesFile
	default:
		return sa.eventsFile
	}
}

func (sa *symbolArchive) recsFor(kind string) *[]archiveRecord {
	switch kind {
	case "order":
		return &sa.orderRecs
	case "trade":
		return &sa.tradeRecs
	default:
		return &sa.eventRecs
	}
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
	sa.mu.Lock()
	defer sa.mu.Unlock()
	var orderRecs, tradeRecs, eventRecs []archiveRecord
	for _, o := range ev.orders {
		if _, ok := sa.orderIx.Lookup(o.ID, func(off int64) bool {
			r, ok, err := sa.recordAt("order", off)
			return err == nil && ok && r.Order.ID == o.ID
		}); ok {
			continue
		}
		cp := *o
		key := o.OwnerUID + "|" + o.ClientOrderID
		orderRecs = append(orderRecs, archiveRecord{Kind: "order", ClientHash: ev.clientHashes[key], Order: &cp})
	}
	for i, tr := range ev.trades {
		ord := ev.tradeBase + int64(i)
		if ord < sa.tradeTotal {
			continue
		}
		cp := tr
		tradeRecs = append(tradeRecs, archiveRecord{Kind: "trade", Ordinal: ord, Trade: &cp})
	}
	for i, e := range ev.events {
		ord := ev.eventBase + int64(i)
		if ord < sa.eventTotal {
			continue
		}
		cp := e
		eventRecs = append(eventRecs, archiveRecord{Kind: "event", Ordinal: ord, Event: &cp})
	}
	for _, group := range []struct {
		kind string
		recs []archiveRecord
	}{{"order", orderRecs}, {"trade", tradeRecs}, {"event", eventRecs}} {
		if err := sa.appendKind(group.kind, group.recs); err != nil {
			return err
		}
	}
	return nil
}

// appendKind appends one kind's records, fsyncs, then indexes:
// ordering keeps index and file consistent within the process.
func (sa *symbolArchive) appendKind(kind string, recs []archiveRecord) error {
	if len(recs) == 0 {
		return nil
	}
	f := sa.fileFor(kind)
	if f == nil {
		slice := sa.recsFor(kind)
		for _, r := range recs {
			idx := int64(len(*slice))
			*slice = append(*slice, r)
			sa.index(r, idx)
		}
		return nil
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	pos := info.Size()
	offsets := make([]int64, len(recs))
	var buf []byte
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
	if _, err := f.Write(buf); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	for i, r := range recs {
		sa.index(r, offsets[i])
	}
	return nil
}

func (sa *symbolArchive) index(r archiveRecord, at int64) {
	switch r.Kind {
	case "order":
		sa.orderIx.Add(r.Order.ID, at)
		sa.clientIx.Add(r.Order.OwnerUID+"|"+r.Order.ClientOrderID, at)
		sa.ownerIx.Add(r.Order.OwnerUID, at)
	case "trade":
		sa.buyerIx.Add(r.Trade.BuyerUID, at)
		sa.sellerIx.Add(r.Trade.SellerUID, at)
		sa.makerIx.Add(r.Trade.MakerOrderID, at)
		sa.takerIx.Add(r.Trade.TakerOrderID, at)
		for int64(len(sa.tradeOffsets)) < r.Ordinal {
			sa.tradeOffsets = append(sa.tradeOffsets, -1)
		}
		if int64(len(sa.tradeOffsets)) == r.Ordinal {
			sa.tradeOffsets = append(sa.tradeOffsets, at)
		}
		if r.Ordinal+1 > sa.tradeTotal {
			sa.tradeTotal = r.Ordinal + 1
		}
		sa.addCandle(*r.Trade)
	case "event":
		for int64(len(sa.eventOffsets)) < r.Ordinal {
			sa.eventOffsets = append(sa.eventOffsets, -1)
			sa.eventSeqs = append(sa.eventSeqs, -1)
		}
		if int64(len(sa.eventOffsets)) == r.Ordinal {
			sa.eventOffsets = append(sa.eventOffsets, at)
			sa.eventSeqs = append(sa.eventSeqs, r.Event.Seq)
		}
		if r.Ordinal+1 > sa.eventTotal {
			sa.eventTotal = r.Ordinal + 1
		}
		if r.Event.Seq > sa.maxEventSeq {
			sa.maxEventSeq = r.Event.Seq
		}
	}
}

// addCandle folds one archived trade into the maintained bucket
// aggregates. Archived trades arrive in ordinal order, so the
// first trade in a bucket is its open and every later one updates
// the close — identical to bucketing the merged history.
func (sa *symbolArchive) addCandle(tr Trade) {
	for _, secs := range candleIntervalSeconds {
		key := tr.CreatedAt.UTC().Truncate(time.Duration(secs) * time.Second).Unix()
		buckets := sa.candles[secs]
		if buckets == nil {
			buckets = map[int64]*CandleBucket{}
			sa.candles[secs] = buckets
		}
		b := buckets[key]
		if b == nil {
			b = &CandleBucket{OpenUnix: key, Open: tr.PriceTicks,
				High: tr.PriceTicks, Low: tr.PriceTicks, VolumeBase: ledger.Zero()}
			buckets[key] = b
		}
		if tr.PriceTicks > b.High {
			b.High = tr.PriceTicks
		}
		if tr.PriceTicks < b.Low {
			b.Low = tr.PriceTicks
		}
		b.Close = tr.PriceTicks
		b.VolumeBase = b.VolumeBase.Add(tr.BaseAmount)
		b.Trades++
	}
}

func (sa *symbolArchive) recordAt(kind string, at int64) (archiveRecord, bool, error) {
	f := sa.fileFor(kind)
	if f == nil {
		recs := *sa.recsFor(kind)
		if at < 0 || at >= int64(len(recs)) {
			return archiveRecord{}, false, nil
		}
		return recs[at], true, nil
	}
	// ReadAt with a stack chunk: seek+bufio per record cost
	// ~20 us and kilobytes of allocation on indexed queries
	// returning thousands of records (V31 measure).
	var buf [8192]byte
	var line []byte
	off := at
	for {
		n, err := f.ReadAt(buf[:], off)
		if n > 0 {
			chunk := buf[:n]
			if i := bytes.IndexByte(chunk, '\n'); i >= 0 {
				line = append(line, chunk[:i]...)
				break
			}
			line = append(line, chunk...)
			off += int64(n)
		}
		if err != nil {
			if len(line) == 0 {
				return archiveRecord{}, false, err
			}
			break
		}
	}
	var r archiveRecord
	if err := json.Unmarshal(line, &r); err != nil {
		return archiveRecord{}, false, fmt.Errorf("archive record at %d unreadable: %w", at, err)
	}
	return r, true, nil
}

// scanKind visits every archived record of one kind in append
// order.
func (sa *symbolArchive) scanKind(kind string, fn func(archiveRecord)) error {
	f := sa.fileFor(kind)
	if f == nil {
		for _, r := range *sa.recsFor(kind) {
			fn(r)
		}
		return nil
	}
	if _, err := f.Seek(0, 0); err != nil {
		return err
	}
	sc := bufio.NewScanner(f)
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
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	var out []*Order
	if ownerUID != "" {
		for _, off := range sa.ownerIx.Candidates(ownerUID) {
			r, found, err := sa.recordAt("order", off)
			if err != nil {
				return nil, err
			}
			if found && r.Order.OwnerUID == ownerUID {
				cp := *r.Order
				out = append(out, &cp)
			}
		}
	} else {
		err := sa.scanKind("order", func(r archiveRecord) {
			cp := *r.Order
			out = append(out, &cp)
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

func (a *memoryArchive) order(symbol, orderID string) (*Order, bool, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, false, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	var found *Order
	_, hit := sa.orderIx.Lookup(orderID, func(off int64) bool {
		r, ok, err := sa.recordAt("order", off)
		if err == nil && ok && r.Order.ID == orderID {
			cp := *r.Order
			found = &cp
			return true
		}
		return false
	})
	return found, hit, nil
}

func (a *memoryArchive) clientOrder(symbol, ownerUID, clientOrderID string) (*Order, string, bool, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, "", false, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	var found *Order
	var hash string
	_, hit := sa.clientIx.Lookup(ownerUID+"|"+clientOrderID, func(off int64) bool {
		r, ok, err := sa.recordAt("order", off)
		if err == nil && ok && r.Order.OwnerUID == ownerUID &&
			r.Order.ClientOrderID == clientOrderID {
			cp := *r.Order
			found = &cp
			hash = r.ClientHash
			return true
		}
		return false
	})
	return found, hash, hit, nil
}

func (a *memoryArchive) trades(symbol string, keep func(Trade) bool) ([]Trade, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	var out []Trade
	err := sa.scanKind("trade", func(r archiveRecord) {
		if keep == nil || keep(*r.Trade) {
			out = append(out, *r.Trade)
		}
	})
	sortTradesChronological(out)
	return out, err
}

// ownTrades returns the newest limit archived trades for an owner,
// newest first, via the buyer/seller indexes (no archive scan).
// limit <= 0 means all.
func (a *memoryArchive) ownTrades(symbol, ownerUID string, limit int) ([]Trade, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	seen := map[int64]bool{}
	var offsets []int64
	for _, off := range append(sa.buyerIx.Candidates(ownerUID), sa.sellerIx.Candidates(ownerUID)...) {
		if !seen[off] {
			seen[off] = true
			offsets = append(offsets, off)
		}
	}
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] > offsets[j] })
	var out []Trade
	for _, off := range offsets {
		r, found, err := sa.recordAt("trade", off)
		if err != nil {
			return nil, err
		}
		if !found || (r.Trade.BuyerUID != ownerUID && r.Trade.SellerUID != ownerUID) {
			continue
		}
		out = append(out, *r.Trade)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	// Offset order is append (ordinal) order; newest first above.
	// Same-seq fill order follows ordinal, matching
	// sortTradesChronological reversed.
	return out, nil
}

// recentTrades returns the newest limit archived trades, newest
// first, by seeking the offset array tail.
func (a *memoryArchive) recentTrades(symbol string, limit int) ([]Trade, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	n := int64(len(sa.tradeOffsets))
	start := int64(0)
	if limit > 0 && n > int64(limit) {
		start = n - int64(limit)
	}
	var out []Trade
	for ord := n - 1; ord >= start; ord-- {
		r, found, err := sa.recordAt("trade", sa.tradeOffsets[ord])
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, *r.Trade)
		}
	}
	return out, nil
}

// fills returns archived trades involving orderID with ordinal at
// or after minOrdinal, chronological, via maker/taker indexes.
func (a *memoryArchive) fills(symbol, orderID string, minOrdinal int64) ([]Trade, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	seen := map[int64]bool{}
	var offsets []int64
	for _, off := range append(sa.makerIx.Candidates(orderID), sa.takerIx.Candidates(orderID)...) {
		if !seen[off] {
			seen[off] = true
			offsets = append(offsets, off)
		}
	}
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
	var out []Trade
	for _, off := range offsets {
		r, found, err := sa.recordAt("trade", off)
		if err != nil {
			return nil, err
		}
		if !found || r.Ordinal < minOrdinal ||
			(r.Trade.MakerOrderID != orderID && r.Trade.TakerOrderID != orderID) {
			continue
		}
		out = append(out, *r.Trade)
	}
	sortTradesChronological(out)
	return out, nil
}

// candleBuckets returns the newest limit archived buckets for an
// interval (limit <= 0 = all), chronological.
func (a *memoryArchive) candleBuckets(symbol string, intervalSeconds int64, limit int) ([]CandleBucket, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	buckets := sa.candles[intervalSeconds]
	keys := make([]int64, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	if limit > 0 && len(keys) > limit {
		keys = keys[len(keys)-limit:]
	}
	out := make([]CandleBucket, 0, len(keys))
	for _, k := range keys {
		out = append(out, *buckets[k])
	}
	return out, nil
}

// tickerStats aggregates archived trades at/after since by
// scanning only the trades file (no materialise/merge/sort).
func (a *memoryArchive) tickerStats(symbol string, since time.Time) (TickerStats, error) {
	stats := TickerStats{VolumeBase: ledger.Zero(), VolumeQuote: ledger.Zero()}
	sa, ok := a.lookup(symbol)
	if !ok {
		return stats, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	err := sa.scanKind("trade", func(r archiveRecord) {
		tr := r.Trade
		stats.LastOverall = tr.PriceTicks
		if tr.CreatedAt.Before(since) {
			return
		}
		if stats.Trades == 0 {
			stats.First, stats.High, stats.Low = tr.PriceTicks, tr.PriceTicks, tr.PriceTicks
		}
		if tr.PriceTicks > stats.High {
			stats.High = tr.PriceTicks
		}
		if tr.PriceTicks < stats.Low {
			stats.Low = tr.PriceTicks
		}
		stats.Last = tr.PriceTicks
		stats.VolumeBase = stats.VolumeBase.Add(tr.BaseAmount)
		stats.VolumeQuote = stats.VolumeQuote.Add(tr.QuoteAmount)
		stats.Trades++
	})
	return stats, err
}

func (a *memoryArchive) eventsAfter(symbol string, afterSeq int64) ([]Event, error) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return nil, nil
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	if afterSeq >= sa.maxEventSeq {
		return nil, nil
	}
	start := sort.Search(len(sa.eventSeqs), func(i int) bool { return sa.eventSeqs[i] > afterSeq })
	out := make([]Event, 0, len(sa.eventOffsets)-start)
	for ord := start; ord < len(sa.eventOffsets); ord++ {
		r, found, err := sa.recordAt("event", sa.eventOffsets[ord])
		if err != nil {
			return nil, err
		}
		if found && r.Event.Seq > afterSeq {
			out = append(out, *r.Event)
		}
	}
	return out, nil
}

// counts reports archived record totals for one symbol (soak/tests).
func (a *memoryArchive) counts(symbol string) (orders int, trades, events int64) {
	sa, ok := a.lookup(symbol)
	if !ok {
		return 0, 0, 0
	}
	sa.mu.RLock()
	defer sa.mu.RUnlock()
	return sa.orderIx.Len(), sa.tradeTotal, sa.eventTotal
}
