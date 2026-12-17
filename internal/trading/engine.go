package trading

import (
	"container/heap"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// engineState is the full deterministic state for one symbol. It is the
// snapshot payload; the book is derived from resting orders.
type engineState struct {
	Symbol      string            `json:"symbol"`
	Halted      bool              `json:"halted,omitempty"`
	Seq         int64             `json:"seq"`
	Orders      map[string]*Order `json:"orders"`
	OrderIDs    []string          `json:"order_ids"`
	Trades      []Trade           `json:"trades"`
	Events      []Event           `json:"events"`
	ClientIndex map[string]string `json:"client_index"` // owner|client -> order id
	ClientHash  map[string]string `json:"client_hash"`

	// Absolute archive bases (V29, serialised, omitempty so V28
	// bases marshal identically): counts of trades/events/order-ids
	// evicted to the archive. Hot slices are the suffix starting at
	// these absolute indices; totals are base+len. See
	// docs/engine-persistence.md V29.
	TradeBase   int64 `json:"trade_base,omitempty"`
	EventBase   int64 `json:"event_base,omitempty"`
	OrderIDBase int64 `json:"order_id_base,omitempty"`

	// Derived indexes (V26, never serialised; rebuilt lazily after a
	// snapshot load by ensureIndex, then maintained at every order
	// insertion/status transition). They exist so matching, expiry
	// and trigger processing touch only active orders, never total
	// order history (docs/engine-hotpath.md).
	indexed   bool
	book      map[Side][]*Order // resting, price-time priority order
	inBook    map[string]bool
	pending   []*Order // pending-trigger, placement order
	inPending map[string]bool
	expiry    expiryHeap      // resting/pending orders with ExpiresAt
	expirySet map[string]bool // ids already queued in expiry

	// Dirty tracking (V27, never serialised): order ids mutated since
	// the last snapshot compaction (dirtyDelta) and since the last
	// successful SaveState checkpoint (dirtySave). Stores use these to
	// write delta snapshot segments and incremental read-model rows
	// instead of re-marshalling total history. Every mutation path
	// must touch() the order; delta reconstruction tests cover
	// place/cross/cancel/expiry/trigger/OCO/iceberg/trailing paths.
	dirtyDelta map[string]bool
	dirtySave  map[string]bool

	// orderIDSet mirrors OrderIDs for O(1) membership (V28, never
	// serialised). Built lazily once (snapshot reconstruction applies
	// up to maxDeltaChain deltas; rebuilding a membership map per
	// delta made recovery O(chain x history)), then maintained by
	// addOrder/applyDelta.
	orderIDSet map[string]bool
}

// touch records o as mutated for delta snapshot / read-model writes.
func (st *engineState) touch(o *Order) {
	if o == nil {
		return
	}
	if st.dirtyDelta == nil {
		st.dirtyDelta = map[string]bool{}
	}
	if st.dirtySave == nil {
		st.dirtySave = map[string]bool{}
	}
	st.dirtyDelta[o.ID] = true
	st.dirtySave[o.ID] = true
}

func newEngineState(symbol string) *engineState {
	return &engineState{
		Symbol: symbol, Orders: map[string]*Order{},
		ClientIndex: map[string]string{}, ClientHash: map[string]string{},
		indexed: true, book: map[Side][]*Order{},
		inBook: map[string]bool{}, inPending: map[string]bool{},
		expirySet: map[string]bool{},
	}
}

// priorityLess reports whether a rests ahead of b on side: better
// price first, then earlier priority seq, then earlier placement seq
// (same-price FIFO; iceberg refresh resets priority seq).
func priorityLess(side Side, a, b *Order) bool {
	if a.PriceTicks != b.PriceTicks {
		if side == Buy {
			return a.PriceTicks > b.PriceTicks
		}
		return a.PriceTicks < b.PriceTicks
	}
	pa, pb := a.PrioritySeq, b.PrioritySeq
	if pa == 0 {
		pa = a.Seq
	}
	if pb == 0 {
		pb = b.Seq
	}
	if pa != pb {
		return pa < pb
	}
	return a.Seq < b.Seq
}

func (st *engineState) tradeTotal() int64   { return st.TradeBase + int64(len(st.Trades)) }
func (st *engineState) eventTotal() int64   { return st.EventBase + int64(len(st.Events)) }
func (st *engineState) orderIDTotal() int64 { return st.OrderIDBase + int64(len(st.OrderIDs)) }

// ensureIndex rebuilds the derived indexes from Orders after a
// snapshot load. No-op once built. Iterates the Orders map, not
// OrderIDs: V29 archival may drop an active order's id from the
// retained OrderIDs suffix, but active orders are never evicted
// from the map.
func (st *engineState) ensureIndex() {
	if st.indexed {
		return
	}
	st.book = map[Side][]*Order{}
	st.inBook = map[string]bool{}
	st.pending = nil
	st.inPending = map[string]bool{}
	st.expiry = nil
	st.expirySet = map[string]bool{}
	for _, o := range st.Orders {
		switch {
		case o.Status.Resting():
			st.book[o.Side] = append(st.book[o.Side], o)
			st.inBook[o.ID] = true
			st.pushExpiry(o)
		case o.Status == OrderPendingTrigger:
			st.pending = append(st.pending, o)
			st.inPending[o.ID] = true
			st.pushExpiry(o)
		}
	}
	sort.Slice(st.pending, func(i, j int) bool { return st.pending[i].Seq < st.pending[j].Seq })
	for side, orders := range st.book {
		sort.Slice(orders, func(i, j int) bool {
			return priorityLess(side, orders[i], orders[j])
		})
	}
	heap.Init(&st.expiry)
	st.indexed = true
}

func (st *engineState) pushExpiry(o *Order) {
	if o.ExpiresAt != nil && !st.expirySet[o.ID] {
		st.expirySet[o.ID] = true
		heap.Push(&st.expiry, expiryItem{at: *o.ExpiresAt, seq: o.Seq, id: o.ID})
	}
}

// addOrder records a newly inserted order and indexes it by status.
func (st *engineState) addOrder(o *Order) {
	st.touch(o)
	st.ensureIndex()
	st.Orders[o.ID] = o
	st.OrderIDs = append(st.OrderIDs, o.ID)
	if st.orderIDSet != nil {
		st.orderIDSet[o.ID] = true
	}
	switch {
	case o.Status.Resting():
		st.bookInsert(o)
		st.pushExpiry(o)
	case o.Status == OrderPendingTrigger:
		st.pending = append(st.pending, o)
		st.inPending[o.ID] = true
		st.pushExpiry(o)
	}
}

func (st *engineState) bookInsert(o *Order) {
	st.ensureIndex()
	if st.inBook[o.ID] {
		return
	}
	orders := st.book[o.Side]
	pos := sort.Search(len(orders), func(i int) bool {
		return priorityLess(o.Side, o, orders[i])
	})
	orders = append(orders, nil)
	copy(orders[pos+1:], orders[pos:])
	orders[pos] = o
	st.book[o.Side] = orders
	st.inBook[o.ID] = true
}

func (st *engineState) bookRemove(o *Order) {
	st.ensureIndex()
	if !st.inBook[o.ID] {
		return
	}
	orders := st.book[o.Side]
	// Binary-search to o's priority position, then scan the equal
	// range for its ID; fall back to a full scan if not found there
	// (defensive: priority mutated before removal).
	pos := sort.Search(len(orders), func(i int) bool {
		return !priorityLess(o.Side, orders[i], o)
	})
	idx := -1
	for i := pos; i < len(orders) && !priorityLess(o.Side, o, orders[i]); i++ {
		if orders[i].ID == o.ID {
			idx = i
			break
		}
	}
	if idx < 0 {
		for i, other := range orders {
			if other.ID == o.ID {
				idx = i
				break
			}
		}
	}
	if idx >= 0 {
		st.book[o.Side] = append(orders[:idx], orders[idx+1:]...)
	}
	delete(st.inBook, o.ID)
}

func (st *engineState) pendingRemove(o *Order) {
	st.ensureIndex()
	if !st.inPending[o.ID] {
		return
	}
	for i, other := range st.pending {
		if other.ID == o.ID {
			st.pending = append(st.pending[:i], st.pending[i+1:]...)
			break
		}
	}
	delete(st.inPending, o.ID)
}

// deindex removes o from book/pending (terminal transition).
func (st *engineState) deindex(o *Order) {
	st.touch(o)
	st.bookRemove(o)
	st.pendingRemove(o)
}

// activeOrders returns resting + pending orders (the only orders any
// transition can still touch), in placement sequence order.
func (st *engineState) activeOrders() []*Order {
	st.ensureIndex()
	out := make([]*Order, 0, len(st.book[Buy])+len(st.book[Sell])+len(st.pending))
	out = append(out, st.book[Buy]...)
	out = append(out, st.book[Sell]...)
	out = append(out, st.pending...)
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// expiryItem is one due-queue entry. Stale entries (order filled or
// canceled before expiry) are skipped when popped.
type expiryItem struct {
	at  time.Time
	seq int64
	id  string
}

type expiryHeap []expiryItem

func (h expiryHeap) Len() int { return len(h) }
func (h expiryHeap) Less(i, j int) bool {
	if !h[i].at.Equal(h[j].at) {
		return h[i].at.Before(h[j].at)
	}
	if h[i].seq != h[j].seq {
		return h[i].seq < h[j].seq
	}
	return h[i].id < h[j].id
}
func (h expiryHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *expiryHeap) Push(x any)   { *h = append(*h, x.(expiryItem)) }
func (h *expiryHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func (st *engineState) marshal() (string, error) {
	b, err := json.Marshal(st)
	return string(b), err
}

func unmarshalState(symbol, raw string) (*engineState, error) {
	st := newEngineState(symbol)
	if err := json.Unmarshal([]byte(raw), st); err != nil {
		return nil, err
	}
	if st.Orders == nil {
		st.Orders = map[string]*Order{}
	}
	if st.ClientIndex == nil {
		st.ClientIndex = map[string]string{}
	}
	if st.ClientHash == nil {
		st.ClientHash = map[string]string{}
	}
	// Indexes are derived, never serialised: force a rebuild from the
	// loaded orders on first use (newEngineState marks a fresh state
	// indexed, which must not carry over to a loaded snapshot).
	st.indexed = false
	st.dirtyDelta, st.dirtySave = nil, nil
	st.book, st.inBook, st.pending, st.inPending = nil, nil, nil, nil
	st.expiry, st.expirySet = nil, nil
	st.orderIDSet = nil
	return st, nil
}

// resting returns open orders on a side in price-time priority order
// (a copy of the maintained book index; V26).
func (st *engineState) resting(side Side) []*Order {
	st.ensureIndex()
	return append([]*Order(nil), st.book[side]...)
}

// bookView is the maintained book slice itself, read-only for callers
// that do not mutate during iteration (simulate/depth/ticker).
func (st *engineState) bookView(side Side) []*Order {
	st.ensureIndex()
	return st.book[side]
}

// bestResting is the highest-priority resting order on a side, or nil.
func (st *engineState) bestResting(side Side) *Order {
	st.ensureIndex()
	if orders := st.book[side]; len(orders) > 0 {
		return orders[0]
	}
	return nil
}

func crosses(taker *Order, makerPrice int64) bool {
	if taker.Side == Buy {
		return makerPrice <= taker.PriceTicks
	}
	return makerPrice >= taker.PriceTicks
}

// displayLots is the quantity a resting order exposes/matches before an
// iceberg refresh (full remaining for ordinary orders).
func displayLots(o *Order) int64 {
	if o.DisplayLots > 0 && o.DisplayRemaining < o.RemainingLots() {
		return o.DisplayRemaining
	}
	return o.RemainingLots()
}

// fill is one planned execution plus its ledger settlement legs.
type fill struct {
	trade          Trade
	tradeIndex     int // index into st.Trades (settlement journal id)
	buyerOrder     *Order
	sellerOrder    *Order
	buyerHoldDebit ledger.Amount
}

// simulateEligible walks the opposing book in priority order and reports
// lots executable for taker before price/STP stops it, plus (market buy)
// quote spend. It mutates nothing.
func simulateEligible(m Market, st *engineState, taker *Order) (lots int64, spend ledger.Amount) {
	spend = ledger.Zero()
	opposite := Sell
	if taker.Side == Sell {
		opposite = Buy
	}
	remainingBudget := taker.QuoteBudget
	for _, maker := range st.bookView(opposite) {
		if !crosses(taker, maker.PriceTicks) {
			break
		}
		if maker.OwnerUID == taker.OwnerUID {
			break // STP: cancel incoming at own order
		}
		avail := displayLots(maker)
		if taker.Type == Market_ && taker.Side == Buy {
			perLot := m.Notional(1, maker.PriceTicks)
			affordable := remainingBudget.Big()
			affordable.Quo(affordable, perLot.Big())
			if !affordable.IsInt64() || affordable.Int64() < avail {
				if affordable.Sign() <= 0 {
					break
				}
				avail = affordable.Int64()
			}
			if avail <= 0 {
				break
			}
			cost := m.Notional(avail, maker.PriceTicks)
			spend = spend.Add(cost)
			remainingBudget = remainingBudget.Sub(cost)
			lots += avail
			if remainingBudget.Sign() <= 0 {
				break
			}
			continue
		}
		lots += avail
	}
	return lots, spend
}

// applyPlace matches a new order against the book deterministically.
// The order must already carry ID/Seq/Hold fields. It appends the order,
// trades and events to state and returns fills to settle. Rejected
// (post-only/FOK) orders are recorded with no fills and no hold use;
// the caller must not have reserved a hold for those (precheckPlace).
func applyPlace(m Market, st *engineState, taker *Order, now time.Time) []fill {
	st.addOrder(taker)
	st.ClientIndex[taker.OwnerUID+"|"+taker.ClientOrderID] = taker.ID
	return matchOrder(m, st, taker, now)
}

// matchOrder matches an order already present in state (also used when a
// conditional order triggers). Deterministic in state + taker + now.
func matchOrder(m Market, st *engineState, taker *Order, now time.Time) []fill {

	opposite := Sell
	if taker.Side == Sell {
		opposite = Buy
	}
	var fills []fill
	stp := false
	for {
		if taker.QtyLots > 0 && taker.RemainingLots() <= 0 {
			break
		}
		maker := st.bestResting(opposite)
		if maker == nil {
			break
		}
		if !crosses(taker, maker.PriceTicks) {
			break
		}
		if maker.OwnerUID == taker.OwnerUID {
			stp = true // self-trade prevention: cancel incoming remainder
			break
		}
		qty := displayLots(maker)
		if taker.QtyLots > 0 && taker.RemainingLots() < qty {
			qty = taker.RemainingLots()
		}
		if taker.Type == Market_ && taker.Side == Buy {
			remainingBudget := taker.QuoteBudget.Sub(taker.FilledQuote)
			perLot := m.Notional(1, maker.PriceTicks)
			affordable := remainingBudget.Big()
			affordable.Quo(affordable, perLot.Big())
			if affordable.Sign() <= 0 {
				break
			}
			if affordable.IsInt64() && affordable.Int64() < qty {
				qty = affordable.Int64()
			}
		}
		if qty <= 0 {
			break
		}
		price := maker.PriceTicks // resting price, never worse than limit
		baseAmt := m.BaseAmount(qty)
		quoteAmt := m.Notional(qty, price)
		buyer, seller := taker, maker
		buyerBps, sellerBps := taker.TakerFeeBps, maker.MakerFeeBps
		if !taker.FeeSnapshot {
			buyerBps = m.TakerFeeBps
		}
		if !maker.FeeSnapshot {
			sellerBps = m.MakerFeeBps
		}
		if taker.Side == Sell {
			buyer, seller = maker, taker
			buyerBps, sellerBps = maker.MakerFeeBps, taker.TakerFeeBps
			if !maker.FeeSnapshot {
				buyerBps = m.MakerFeeBps
			}
			if !taker.FeeSnapshot {
				sellerBps = m.TakerFeeBps
			}
		}
		buyerFee := feeFloor(baseAmt, buyerBps)
		sellerFee := feeFloor(quoteAmt, sellerBps)
		// Buyer hold debit: limit buyers reserved at their limit price
		// (difference is price improvement); market buyers at execution.
		buyerHoldDebit := quoteAmt
		if buyer.Type == Limit {
			buyerHoldDebit = m.Notional(qty, buyer.PriceTicks)
		}
		trade := Trade{
			ID:     fmt.Sprintf("trd_%s_%d_%d", m.Symbol, taker.Seq, len(fills)),
			Symbol: m.Symbol, Seq: taker.Seq, PriceTicks: price, QtyLots: qty,
			BaseAmount: baseAmt, QuoteAmount: quoteAmt,
			MakerOrderID: maker.ID, TakerOrderID: taker.ID,
			BuyerUID: buyer.OwnerUID, SellerUID: seller.OwnerUID,
			BuyerFeeBase: buyerFee, SellerFeeQuote: sellerFee,
			CreatedAt: now,
		}
		for _, o := range []*Order{maker, taker} {
			st.touch(o)
			o.FilledLots += qty
			o.FilledQuote = o.FilledQuote.Add(quoteAmt)
			o.UpdatedAt = now
		}
		buyer.HoldRemaining = buyer.HoldRemaining.Sub(buyerHoldDebit)
		seller.HoldRemaining = seller.HoldRemaining.Sub(baseAmt)
		if maker.DisplayLots > 0 {
			maker.DisplayRemaining -= qty
			if maker.DisplayRemaining <= 0 && maker.RemainingLots() > 0 {
				// Iceberg refresh: new displayed slice, priority resets
				// behind orders already queued at this price.
				st.bookRemove(maker)
				maker.DisplayRemaining = maker.DisplayLots
				if maker.DisplayRemaining > maker.RemainingLots() {
					maker.DisplayRemaining = maker.RemainingLots()
				}
				maker.PrioritySeq = taker.Seq
				st.bookInsert(maker)
			}
		}
		if maker.RemainingLots() <= 0 {
			maker.Status = OrderFilled
			st.bookRemove(maker)
		} else {
			maker.Status = OrderPartiallyFilled
		}
		st.Trades = append(st.Trades, trade)
		payload, _ := json.Marshal(trade)
		st.Events = append(st.Events, Event{Symbol: m.Symbol, Seq: taker.Seq,
			Type: "trade", Payload: string(payload), CreatedAt: now})
		fills = append(fills, fill{trade: trade, tradeIndex: len(st.Trades) - 1,
			buyerOrder: buyer, sellerOrder: seller, buyerHoldDebit: buyerHoldDebit})
	}

	complete := false
	if taker.QtyLots > 0 {
		complete = taker.RemainingLots() <= 0
	} else {
		// Market buy completes when budget is spent to within one lot at
		// the collar price or the book is exhausted at the collar.
		remaining := taker.QuoteBudget.Sub(taker.FilledQuote)
		complete = remaining.Cmp(m.Notional(1, taker.PriceTicks)) < 0
	}
	switch {
	case complete:
		taker.Status = OrderFilled
	case taker.Type == Market_ || taker.TIF == IOC || taker.TIF == FOK || stp:
		taker.Status = OrderCanceled
		if stp && taker.RejectReason == "" {
			taker.RejectReason = "self_trade_prevention"
		}
	case taker.FilledLots > 0:
		taker.Status = OrderPartiallyFilled
	default:
		taker.Status = OrderOpen
	}
	taker.UpdatedAt = now
	// Index sync: a resting taker joins the book (triggered orders
	// were pending, not booked); a terminal taker leaves it
	// (applyPlace booked it before matching).
	if taker.Status.Resting() {
		st.bookInsert(taker)
		st.pushExpiry(taker)
	} else {
		st.deindex(taker)
	}
	st.Events = append(st.Events, Event{Symbol: m.Symbol, Seq: taker.Seq,
		Type: "depth", Payload: "{}", CreatedAt: now})
	return fills
}

// applyCancelAny cancels a resting or pending-trigger order.
func applyCancelAny(st *engineState, orderID string, seq int64, now time.Time) (*Order, bool) {
	o, ok := st.Orders[orderID]
	if !ok || (!o.Status.Resting() && o.Status != OrderPendingTrigger) {
		return o, false
	}
	o.Status = OrderCanceled
	o.UpdatedAt = now
	st.deindex(o)
	st.Events = append(st.Events, Event{Symbol: st.Symbol, Seq: seq,
		Type: "depth", Payload: "{}", CreatedAt: now})
	return o, true
}

// applyCancel cancels a resting order; returns false if not resting.
func applyCancel(st *engineState, orderID string, seq int64, now time.Time) (*Order, bool) {
	o, ok := st.Orders[orderID]
	if !ok || !o.Status.Resting() {
		return o, false
	}
	o.Status = OrderCanceled
	o.UpdatedAt = now
	st.deindex(o)
	st.Events = append(st.Events, Event{Symbol: st.Symbol, Seq: seq,
		Type: "depth", Payload: "{}", CreatedAt: now})
	return o, true
}
