package trading

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// Phase 8 advanced orders: triggers use the local last trade only.

func TestStopLimitTriggersOnLocalTradeOnly(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	stop, _, err := svc.PlaceOrder(ctx, customer(uidC), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 285000,
		QtyLots: 500, ClientOrderID: "c-stop", TriggerTicks: 290000})
	if err != nil {
		t.Fatal(err)
	}
	if stop.Status != OrderPendingTrigger {
		t.Fatalf("stop status %s", stop.Status)
	}
	if got := balance(t, led, uidC, "ETH"); got.Hold.String() != "500000000000000000" {
		t.Fatalf("hold at placement %+v", got)
	}
	// Trade at 3000: above trigger, still pending.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	after, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, stop.ID)
	if after.Status != OrderPendingTrigger {
		t.Fatalf("after 3000 trade: %s", after.Status)
	}
	// Trade at 2900 hits the trigger: stop becomes a resting limit sell.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a2", 290000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b2", 290000, 100)); err != nil {
		t.Fatal(err)
	}
	after, _ = svc.OrderByID(ctx, "ETHUSDT", uidC, stop.ID)
	if after.Status != OrderOpen || after.TriggeredAt == nil {
		t.Fatalf("triggered stop %+v", after)
	}
	assertBooks(t, led)
}

func TestTrailingStopSellFollowsPeak(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	// Trailing without a local trade is refused.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidC), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Market_, TIF: IOC, PriceTicks: 200000,
		QtyLots: 100, ClientOrderID: "c-trail-early", TrailingBps: 100}); !errors.Is(err, ErrValidation) {
		t.Fatalf("early trailing err %v", err)
	}
	// Seed last trade 3000.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	// Bid at 3069 for the eventual stop-market fill.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-bid", 306900, 500)); err != nil {
		t.Fatal(err)
	}
	trail, _, err := svc.PlaceOrder(ctx, customer(uidC), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Market_, TIF: IOC, PriceTicks: 200000,
		QtyLots: 100, ClientOrderID: "c-trail", TrailingBps: 100})
	if err != nil {
		t.Fatal(err)
	}
	if trail.Status != OrderPendingTrigger || trail.PeakTicks != 300000 {
		t.Fatalf("trail %+v", trail)
	}
	// Trade up to 3100 lifts the peak (trigger 3069); still pending.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a2", 310000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidC), limitBuy("c1", 310000, 100)); err != nil {
		t.Fatal(err)
	}
	after, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, trail.ID)
	if after.Status != OrderPendingTrigger || after.PeakTicks != 310000 {
		t.Fatalf("after peak %+v", after)
	}
	// Trade down to 3069 triggers; fills against the resting bid.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a3", 306900, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidC), limitBuy("c2", 306900, 100)); err != nil {
		t.Fatal(err)
	}
	after, _ = svc.OrderByID(ctx, "ETHUSDT", uidC, trail.ID)
	if after.Status != OrderFilled || after.FilledLots != 100 {
		t.Fatalf("trailing fill %+v", after)
	}
	assertBooks(t, led)
}

func TestOCOFillCancelsSiblingAndTriggerCancelsLimit(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	limit, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 310000,
		QtyLots: 500, ClientOrderID: "a-oco-limit", OCOGroup: "oco1"})
	if err != nil {
		t.Fatal(err)
	}
	stop, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 285000,
		QtyLots: 500, ClientOrderID: "a-oco-stop", OCOGroup: "oco1", TriggerTicks: 290000})
	if err != nil {
		t.Fatal(err)
	}
	// Third leg refused.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 320000,
		QtyLots: 100, ClientOrderID: "a-oco-third", OCOGroup: "oco1"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("third leg err %v", err)
	}
	// Limit leg fills -> stop sibling canceled, its hold released.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 310000, 500)); err != nil {
		t.Fatal(err)
	}
	limitAfter, _ := svc.OrderByID(ctx, "ETHUSDT", uidA, limit.ID)
	stopAfter, _ := svc.OrderByID(ctx, "ETHUSDT", uidA, stop.ID)
	if limitAfter.Status != OrderFilled || stopAfter.Status != OrderCanceled ||
		stopAfter.RejectReason != "oco_sibling_filled" {
		t.Fatalf("oco fill: limit %s stop %s %s", limitAfter.Status, stopAfter.Status, stopAfter.RejectReason)
	}
	if got := balance(t, led, uidA, "ETH"); !got.Hold.IsZero() {
		t.Fatalf("A ETH hold %+v", got)
	}

	// Trigger path: new pair, stop triggers -> limit sibling canceled first.
	limit2, _, err := svc.PlaceOrder(ctx, customer(uidC), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 330000,
		QtyLots: 200, ClientOrderID: "c-oco-limit", OCOGroup: "oco2"})
	if err != nil {
		t.Fatal(err)
	}
	stop2, _, err := svc.PlaceOrder(ctx, customer(uidC), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 285000,
		QtyLots: 200, ClientOrderID: "c-oco-stop", OCOGroup: "oco2", TriggerTicks: 295000})
	if err != nil {
		t.Fatal(err)
	}
	if stop2.Status != OrderPendingTrigger {
		t.Fatalf("stop2 %s", stop2.Status)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a9", 295000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b9", 295000, 100)); err != nil {
		t.Fatal(err)
	}
	limit2After, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, limit2.ID)
	stop2After, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, stop2.ID)
	if limit2After.Status != OrderCanceled || stop2After.Status != OrderOpen {
		t.Fatalf("oco trigger: limit %s stop %s", limit2After.Status, stop2After.Status)
	}
	assertBooks(t, led)
}

func TestIcebergDisplayedDepthAndPriorityReset(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	ice, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: PostOnly, PriceTicks: 300000,
		QtyLots: 1000, ClientOrderID: "a-ice", DisplayLots: 100})
	if err != nil {
		t.Fatal(err)
	}
	depth, _ := svc.Depth(ctx, "ETHUSDT", 10)
	if len(depth.Asks) != 1 || depth.Asks[0].QtyLots != 100 {
		t.Fatalf("iceberg depth %+v", depth.Asks)
	}
	// Normal order queued behind at same price.
	normal, _, err := svc.PlaceOrder(ctx, customer(uidC), limitSell("c1", 300000, 100))
	if err != nil {
		t.Fatal(err)
	}
	// Buy 150: iceberg displayed 100 fills, refresh loses priority,
	// so the queued normal order fills the next 50.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 150)); err != nil {
		t.Fatal(err)
	}
	iceAfter, _ := svc.OrderByID(ctx, "ETHUSDT", uidA, ice.ID)
	normalAfter, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, normal.ID)
	if iceAfter.FilledLots != 100 || iceAfter.DisplayRemaining != 100 {
		t.Fatalf("iceberg after %+v", iceAfter)
	}
	if normalAfter.FilledLots != 50 {
		t.Fatalf("normal after %+v", normalAfter)
	}
	depth, _ = svc.Depth(ctx, "ETHUSDT", 10)
	if len(depth.Asks) != 1 || depth.Asks[0].QtyLots != 150 {
		t.Fatalf("depth after %+v", depth.Asks)
	}
	// Non-post-only iceberg refused.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 310000,
		QtyLots: 1000, ClientOrderID: "a-ice-bad", DisplayLots: 100}); !errors.Is(err, ErrValidation) {
		t.Fatalf("iceberg gtc err %v", err)
	}
	assertBooks(t, led)
}

func TestExpiryCancelPendingAndCancelAll(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	expires := now.Add(time.Hour)
	order, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 300000,
		QtyLots: 500, ClientOrderID: "a-exp", ExpiresAt: &expires})
	if err != nil {
		t.Fatal(err)
	}
	pending, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 285000,
		QtyLots: 200, ClientOrderID: "a-pend", TriggerTicks: 290000})
	if err != nil {
		t.Fatal(err)
	}
	// Cancel pending-trigger order releases hold.
	if _, err := svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", pending.ID); err != nil {
		t.Fatal(err)
	}
	// Advance past expiry; next command processes expiry deterministically.
	now = now.Add(2 * time.Hour)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-next", 310000, 100)); err != nil {
		t.Fatal(err)
	}
	expired, _ := svc.OrderByID(ctx, "ETHUSDT", uidA, order.ID)
	if expired.Status != OrderExpired {
		t.Fatalf("expired status %s", expired.Status)
	}
	// Kill-switch cancel-all.
	canceled, err := svc.CancelAllForOwner(ctx, "ETHUSDT", uidA)
	if err != nil || len(canceled) != 1 {
		t.Fatalf("cancel all %v %v", canceled, err)
	}
	if got := balance(t, led, uidA, "ETH"); !got.Hold.IsZero() {
		t.Fatalf("hold after cancel-all %+v", got)
	}
	assertBooks(t, led)
}

func TestMMFeeOverrideSnapshot(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	svc.SetFeeOverride(uidA, 0, 0, true)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-mm", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	svc.SetFeeOverride(uidA, 0, 0, false) // clearing must not change resting order
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	// Zero maker fee: A receives full 3000 USDT.
	if got := balance(t, led, uidA, "USDT"); got.Available.String() != "3000000000000000000000" {
		t.Fatalf("A USDT %+v", got)
	}
	assertBooks(t, led)
}

func TestAdvancedReplayDeterminism(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	place := func(uid string, req PlaceRequest) {
		t.Helper()
		if _, _, err := svc.PlaceOrder(ctx, customer(uid), req); err != nil {
			t.Fatal(err)
		}
	}
	place(uidA, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: PostOnly,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "a-ice", DisplayLots: 100})
	place(uidC, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 285000, QtyLots: 200, ClientOrderID: "c-stop", TriggerTicks: 290000,
		OCOGroup: "oco-r"})
	place(uidC, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 330000, QtyLots: 200, ClientOrderID: "c-limit", OCOGroup: "oco-r"})
	place(uidB, limitBuy("b1", 300000, 150)) // iceberg slice + refresh
	place(uidA, limitSell("a2", 290000, 100))
	place(uidB, limitBuy("b2", 290000, 100)) // triggers stop, cancels OCO limit
	if _, err := svc.CancelAllForOwner(ctx, "ETHUSDT", uidA); err != nil {
		t.Fatal(err)
	}
	cmds, err := svc.Commands(ctx, "ETHUSDT")
	if err != nil {
		t.Fatal(err)
	}
	depthA, _ := svc.Depth(ctx, "ETHUSDT", 10)
	tradesA, _, _ := svc.RecentTrades(ctx, "ETHUSDT", 20)

	svc2, led2 := funded(t)
	store2 := svc2.store.(*MemoryStore)
	epoch, err := store2.ClaimWriter(ctx, "ETHUSDT", svc2.token)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range cmds {
		if err := store2.AppendCommand(ctx, cmd, epoch); err != nil {
			t.Fatal(err)
		}
	}
	depthB, err := svc2.Depth(ctx, "ETHUSDT", 10)
	if err != nil {
		t.Fatal(err)
	}
	tradesB, _, _ := svc2.RecentTrades(ctx, "ETHUSDT", 20)
	if fmt.Sprint(depthA.Bids, depthA.Asks) != fmt.Sprint(depthB.Bids, depthB.Asks) {
		t.Fatalf("replay depth differs:\nA %+v\nB %+v", depthA, depthB)
	}
	if len(tradesA) != len(tradesB) {
		t.Fatalf("replay trades %d vs %d", len(tradesA), len(tradesB))
	}
	for _, uid := range []string{uidA, uidB, uidC} {
		for _, asset := range []string{"ETH", "USDT"} {
			a, b := balance(t, led, uid, asset), balance(t, led2, uid, asset)
			if a.Available.Cmp(b.Available) != 0 || a.Hold.Cmp(b.Hold) != 0 {
				t.Fatalf("replay balance %s %s: %+v vs %+v", uid, asset, a, b)
			}
		}
	}
	assertBooks(t, led)
	assertBooks(t, led2)
}
