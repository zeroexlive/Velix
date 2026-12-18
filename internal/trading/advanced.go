package trading

import (
	"container/heap"
	"context"
	"sort"
	"time"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// Phase 8 advanced orders: stop-limit/stop-market, trailing stop, OCO,
// iceberg (post-only, displayed depth only) and expiry. Conditional
// orders trigger ONLY on the local last trade (Velix fills); the Ourbit
// reference price never triggers or executes anything. Trigger/expiry/OCO
// transitions are derived deterministically from the command log during
// replay (command timestamps + local trades), so replay reproduces them.

func isConditional(o *Order) bool { return o.TriggerTicks > 0 || o.TrailingBps > 0 }

func lastTradeTicks(st *engineState) (int64, bool) {
	if len(st.Trades) == 0 {
		return 0, false
	}
	return st.Trades[len(st.Trades)-1].PriceTicks, true
}

// effectiveTrigger returns the current trigger price for a conditional
// order, updating the trailing extreme from the local last trade.
func effectiveTrigger(o *Order, last int64) int64 {
	if o.TrailingBps == 0 {
		return o.TriggerTicks
	}
	if o.PeakTicks == 0 {
		o.PeakTicks = last
	}
	if o.Side == Sell {
		if last > o.PeakTicks {
			o.PeakTicks = last
		}
		return o.PeakTicks * (10000 - o.TrailingBps) / 10000
	}
	if last < o.PeakTicks {
		o.PeakTicks = last
	}
	return (o.PeakTicks*(10000+o.TrailingBps) + 9999) / 10000
}

func triggerMet(o *Order, last int64) bool {
	trig := effectiveTrigger(o, last)
	if o.Side == Sell {
		return last <= trig
	}
	return last >= trig
}

// processExpiries expires resting/pending orders whose ExpiresAt has
// passed at command time now, releasing residual holds exactly once
// (idempotency key binds order + expiry instant, replay-safe).
// V26: due orders come from the expiry heap (only due entries are
// touched; stale entries for filled/canceled orders are skipped) and
// are processed in placement sequence order, exactly as the previous
// full-history scan did.
func (s *Service) processExpiries(ctx context.Context, st *engineState, now time.Time) error {
	st.ensureIndex()
	var due []*Order
	for len(st.expiry) > 0 && !now.Before(st.expiry[0].at) {
		item := heap.Pop(&st.expiry).(expiryItem)
		o := st.Orders[item.id]
		if o == nil || o.ExpiresAt == nil || now.Before(*o.ExpiresAt) {
			continue
		}
		if !o.Status.Resting() && o.Status != OrderPendingTrigger {
			continue
		}
		due = append(due, o)
	}
	sort.Slice(due, func(i, j int) bool { return due[i].Seq < due[j].Seq })
	for i, o := range due {
		// An earlier expiry in this batch cannot change another due
		// order's status, but re-check for safety.
		if !o.Status.Resting() && o.Status != OrderPendingTrigger {
			continue
		}
		o.Status = OrderExpired
		o.UpdatedAt = now
		st.deindex(o)
		st.Events = append(st.Events, Event{Symbol: st.Symbol, Seq: st.Seq,
			Type: "depth", Payload: "{}", CreatedAt: now})
		if o.HoldRemaining.Sign() > 0 && o.HoldID != "" {
			if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, o.HoldID,
				o.HoldRemaining, releaseKey(o.ID, o.ExpiresAt.Unix())); err != nil {
				// Re-queue the unprocessed remainder: their heap
				// entries were already popped, and a later command
				// must still expire them (the old scan would have).
				for _, rest := range due[i+1:] {
					heap.Push(&st.expiry, expiryItem{at: *rest.ExpiresAt, seq: rest.Seq, id: rest.ID})
				}
				return err
			}
			o.HoldRemaining = ledger.Zero()
		}
	}
	return nil
}

// cancelSibling cancels the other leg of an OCO pair (resting or pending)
// and releases its hold. Called when one leg fills or triggers.
// V26: scans active orders only (book + pending), not total history.
func (s *Service) cancelSibling(ctx context.Context, st *engineState, o *Order, seq int64, now time.Time) error {
	if o.OCOGroup == "" {
		return nil
	}
	var siblings []*Order
	for _, sib := range st.activeOrders() {
		if sib.ID == o.ID || sib.OCOGroup != o.OCOGroup || sib.OwnerUID != o.OwnerUID {
			continue
		}
		siblings = append(siblings, sib)
	}
	for _, sib := range siblings {
		if !sib.Status.Resting() && sib.Status != OrderPendingTrigger {
			continue
		}
		applyCancelAny(st, sib.ID, seq, now)
		sib.RejectReason = "oco_sibling_filled"
		if sib.HoldRemaining.Sign() > 0 && sib.HoldID != "" {
			if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, sib.HoldID,
				sib.HoldRemaining, releaseKey(sib.ID, seq)); err != nil {
				return err
			}
			sib.HoldRemaining = ledger.Zero()
		}
	}
	return nil
}

// processTriggers activates pending conditional orders whose trigger is
// met by the local last trade, in placement sequence order, settling
// fills through the normal path. New trades may trigger further orders;
// the loop is bounded by the pending count. Halted markets do not
// trigger (orders stay pending). Post-only/FOK conditions are re-checked
// at trigger time; failure cancels the order and releases its hold.
func (s *Service) processTriggers(ctx context.Context, sh *symbolShard, m Market, st *engineState, now time.Time) error {
	if st.Halted || sh.halted.Load() {
		return nil
	}
	for {
		last, ok := lastTradeTicks(st)
		if !ok {
			return nil
		}
		st.ensureIndex()
		var next *Order
		for _, o := range st.pending {
			// Update trailing extremes for every pending order.
			peak := o.PeakTicks
			_ = effectiveTrigger(o, last)
			if o.PeakTicks != peak {
				st.touch(o)
			}
			if next == nil && triggerMet(o, last) {
				next = o
			}
		}
		if next == nil {
			return nil
		}
		st.pendingRemove(next)
		st.touch(next)
		next.Status = OrderOpen
		triggered := now
		next.TriggeredAt = &triggered
		next.UpdatedAt = now
		// OCO: triggering one leg cancels the sibling before matching so
		// the pair can never both execute.
		if err := s.cancelSibling(ctx, st, next, st.Seq, now); err != nil {
			return err
		}
		reject := ""
		if next.TIF == PostOnly {
			opposite := Sell
			if next.Side == Sell {
				opposite = Buy
			}
			if best := st.bestResting(opposite); best != nil && crosses(next, best.PriceTicks) {
				reject = "post_only_would_cross"
			}
		}
		if reject == "" && next.TIF == FOK {
			lots, spend := simulateEligible(m, st, next)
			if next.Type == Market_ && next.Side == Buy {
				remaining := next.QuoteBudget.Sub(spend)
				if lots == 0 || remaining.Cmp(m.Notional(1, next.PriceTicks)) >= 0 {
					reject = "fok_not_fillable"
				}
			} else if lots < next.QtyLots {
				reject = "fok_not_fillable"
			}
		}
		if reject != "" {
			next.Status = OrderCanceled
			next.RejectReason = reject
			if next.HoldRemaining.Sign() > 0 && next.HoldID != "" {
				if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, next.HoldID,
					next.HoldRemaining, releaseKey(next.ID, st.Seq)); err != nil {
					return err
				}
				next.HoldRemaining = ledger.Zero()
			}
			continue
		}
		fills := matchOrder(m, st, next, now)
		if err := s.settleFills(ctx, m, st, fills, next); err != nil {
			return err
		}
	}
}

// CancelAllForOwner cancels every resting/pending order of one owner on
// one symbol as a single durable command (MM kill switch / admin action).
// Returns the canceled order IDs. Idempotent: no open orders = no command.
func (s *Service) CancelAllForOwner(ctx context.Context, symbol, ownerUID string) ([]string, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return nil, err
	}
	sh := s.shardFor(m.Symbol)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	st, err := s.ensureLoaded(ctx, sh, m)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = s.runCommand(ctx, sh, func(ctx context.Context) error {
		var err error
		ids, err = s.cancelAllForOwner(ctx, sh, m, st, ownerUID)
		return err
	})
	return ids, err
}

// cancelAllForOwner is CancelAllForOwner's body inside the command
// unit of work (shard write lock held, state loaded). One durable
// command for this symbol; the all-symbols API form loops symbols
// sequentially and was never atomic across symbols (V33,
// documented + test-pinned).
func (s *Service) cancelAllForOwner(ctx context.Context, sh *symbolShard, m Market, st *engineState, ownerUID string) ([]string, error) {
	now := s.Now()
	if err := s.processExpiries(ctx, st, now); err != nil {
		return nil, err
	}
	var ids []string
	for _, o := range st.activeOrders() {
		if o.OwnerUID == ownerUID {
			ids = append(ids, o.ID)
		}
	}
	if len(ids) == 0 {
		return ids, nil
	}
	cmd := Command{Symbol: m.Symbol, Seq: st.Seq + 1, Kind: "cancel_all",
		OwnerUID: ownerUID, CreatedAt: now}
	cmd.Hash = commandHash(cmd)
	if err := s.store.AppendCommand(ctx, cmd, sh.epoch); err != nil {
		return nil, err
	}
	st.Seq = cmd.Seq
	if err := s.applyCancelAll(ctx, st, ownerUID, cmd.Seq, now); err != nil {
		return nil, err
	}
	if err := s.store.SaveState(ctx, m.Symbol, sh.epoch, st, now); err != nil {
		return nil, err
	}
	return ids, nil
}

func (s *Service) applyCancelAll(ctx context.Context, st *engineState, ownerUID string, seq int64, now time.Time) error {
	for _, o := range st.activeOrders() {
		if o.OwnerUID != ownerUID ||
			(!o.Status.Resting() && o.Status != OrderPendingTrigger) {
			continue
		}
		applyCancelAny(st, o.ID, seq, now)
		if o.HoldRemaining.Sign() > 0 && o.HoldID != "" {
			if _, _, err := s.ledger.ReleaseHold(ctx, s.actor, o.HoldID,
				o.HoldRemaining, releaseKey(o.ID, seq)); err != nil {
				return err
			}
			o.HoldRemaining = ledger.Zero()
		}
	}
	return nil
}

// SetFeeOverride installs/clears an MM programme fee tier for an owner.
// Existing orders keep their placement-time snapshot.
func (s *Service) SetFeeOverride(ownerUID string, makerBps, takerBps int64, active bool) {
	s.feeMu.Lock()
	defer s.feeMu.Unlock()
	next := make(map[string][2]int64, len(s.FeeOverrides)+1)
	for k, v := range s.FeeOverrides {
		next[k] = v
	}
	if active {
		next[ownerUID] = [2]int64{makerBps, takerBps}
	} else {
		delete(next, ownerUID)
	}
	s.FeeOverrides = next
	s.feeOverrides.Store(&next)
}

// LastTradeTicks exposes the local last trade (0,false when empty market).
func (s *Service) LastTradeTicks(ctx context.Context, symbol string) (int64, bool, error) {
	m, err := s.Market(symbol)
	if err != nil {
		return 0, false, err
	}
	st, unlock, err := s.lockStateRead(ctx, m)
	if err != nil {
		return 0, false, err
	}
	defer unlock()
	ticks, ok := lastTradeTicks(st)
	return ticks, ok, nil
}

// OpenOrderCount counts resting+pending orders of an owner (MM limits).
func (s *Service) OpenOrderCount(ctx context.Context, symbol, ownerUID string) (int, error) {
	orders, err := s.Orders(ctx, symbol, ownerUID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range orders {
		if o.Status.Resting() || o.Status == OrderPendingTrigger {
			n++
		}
	}
	return n, nil
}

// afterFills cancels OCO siblings of any filled order (maker or taker).
func (s *Service) afterFills(ctx context.Context, st *engineState, fills []fill, seq int64, now time.Time) error {
	for _, f := range fills {
		if err := s.cancelSibling(ctx, st, f.buyerOrder, seq, now); err != nil {
			return err
		}
		if err := s.cancelSibling(ctx, st, f.sellerOrder, seq, now); err != nil {
			return err
		}
	}
	return nil
}
