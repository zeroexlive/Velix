package trading

import (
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
}

func newEngineState(symbol string) *engineState {
	return &engineState{
		Symbol: symbol, Orders: map[string]*Order{},
		ClientIndex: map[string]string{}, ClientHash: map[string]string{},
	}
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
	return st, nil
}

// resting returns open orders on a side in price-time priority order.
func (st *engineState) resting(side Side) []*Order {
	var out []*Order
	for _, id := range st.OrderIDs {
		o := st.Orders[id]
		if o != nil && o.Side == side && o.Status.Resting() {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PriceTicks != out[j].PriceTicks {
			if side == Buy {
				return out[i].PriceTicks > out[j].PriceTicks
			}
			return out[i].PriceTicks < out[j].PriceTicks
		}
		pi, pj := out[i].PrioritySeq, out[j].PrioritySeq
		if pi == 0 {
			pi = out[i].Seq
		}
		if pj == 0 {
			pj = out[j].Seq
		}
		if pi != pj {
			return pi < pj
		}
		return out[i].Seq < out[j].Seq
	})
	return out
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
	for _, maker := range st.resting(opposite) {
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
	st.Orders[taker.ID] = taker
	st.OrderIDs = append(st.OrderIDs, taker.ID)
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
		book := st.resting(opposite)
		if len(book) == 0 {
			break
		}
		maker := book[0]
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
				maker.DisplayRemaining = maker.DisplayLots
				if maker.DisplayRemaining > maker.RemainingLots() {
					maker.DisplayRemaining = maker.RemainingLots()
				}
				maker.PrioritySeq = taker.Seq
			}
		}
		if maker.RemainingLots() <= 0 {
			maker.Status = OrderFilled
		} else {
			maker.Status = OrderPartiallyFilled
		}
		st.Trades = append(st.Trades, trade)
		payload, _ := json.Marshal(trade)
		st.Events = append(st.Events, Event{Symbol: m.Symbol, Seq: taker.Seq,
			Type: "trade", Payload: string(payload), CreatedAt: now})
		fills = append(fills, fill{trade: trade, buyerOrder: buyer, sellerOrder: seller,
			buyerHoldDebit: buyerHoldDebit})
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
	st.Events = append(st.Events, Event{Symbol: st.Symbol, Seq: seq,
		Type: "depth", Payload: "{}", CreatedAt: now})
	return o, true
}
