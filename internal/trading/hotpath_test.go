package trading

import (
	"context"
	"testing"
	"time"
)

// V26 hot-path index tests: the maintained book/pending/expiry indexes
// must preserve exact price-time priority and expiry/trigger semantics
// (docs/engine-hotpath.md). Behaviour is asserted through the public
// service surface (fills, statuses, depth), not index internals.

func TestPriceTimePriorityAcrossLevels(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	// Same price, A first then C; then a better price from A later.
	a1, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 100))
	if err != nil {
		t.Fatal(err)
	}
	c1, _, err := svc.PlaceOrder(ctx, customer(uidC), limitSell("c1", 300000, 100))
	if err != nil {
		t.Fatal(err)
	}
	a2, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a2", 299000, 100))
	if err != nil {
		t.Fatal(err)
	}
	buy, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 250))
	if err != nil {
		t.Fatal(err)
	}
	if buy.Status != OrderFilled || buy.FilledLots != 250 {
		t.Fatalf("buy %+v", buy)
	}
	trades, _, err := svc.RecentTrades(ctx, "ETHUSDT", 10)
	if err != nil || len(trades) != 3 {
		t.Fatalf("trades %v %v", trades, err)
	}
	// RecentTrades is newest first; fills must be a2 (best price),
	// then a1 (same-price FIFO), then c1 partial.
	wantMaker := []string{c1.ID, a1.ID, a2.ID}
	wantQty := []int64{50, 100, 100}
	for i := range trades {
		if trades[i].MakerOrderID != wantMaker[i] || trades[i].QtyLots != wantQty[i] {
			t.Fatalf("fill %d maker %s qty %d, want %s/%d",
				i, trades[i].MakerOrderID, trades[i].QtyLots, wantMaker[i], wantQty[i])
		}
	}
	resting, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, c1.ID)
	if resting.Status != OrderPartiallyFilled || resting.FilledLots != 50 {
		t.Fatalf("c1 %+v", resting)
	}
	depth, _ := svc.Depth(ctx, "ETHUSDT", 10)
	if len(depth.Asks) != 1 || depth.Asks[0].QtyLots != 50 || depth.Asks[0].Orders != 1 {
		t.Fatalf("depth %+v", depth.Asks)
	}
	assertBooks(t, led)
}

func TestIcebergRefreshRequeuesBehindSamePrice(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	ice, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: PostOnly,
		PriceTicks: 300000, QtyLots: 200, ClientOrderID: "a-ice", DisplayLots: 50})
	if err != nil {
		t.Fatal(err)
	}
	normal, _, err := svc.PlaceOrder(ctx, customer(uidC), limitSell("c1", 300000, 100))
	if err != nil {
		t.Fatal(err)
	}
	// First buy takes the displayed 50 (refresh requeues the iceberg
	// behind C), then 10 from C.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 60)); err != nil {
		t.Fatal(err)
	}
	// Second buy must fill C before the refreshed iceberg slice.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b2", 300000, 60)); err != nil {
		t.Fatal(err)
	}
	trades, _, _ := svc.RecentTrades(ctx, "ETHUSDT", 10)
	if len(trades) != 3 {
		t.Fatalf("trades %+v", trades)
	}
	// Newest first: C 60, C 10, iceberg 50.
	wantMaker := []string{normal.ID, normal.ID, ice.ID}
	wantQty := []int64{60, 10, 50}
	for i := range trades {
		if trades[i].MakerOrderID != wantMaker[i] || trades[i].QtyLots != wantQty[i] {
			t.Fatalf("fill %d maker %s qty %d, want %s/%d",
				i, trades[i].MakerOrderID, trades[i].QtyLots, wantMaker[i], wantQty[i])
		}
	}
	assertBooks(t, led)
}

func TestExpiryDueQueueOnlyDueOrders(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	place := func(client string, price int64, expires *time.Time, trigger int64) *Order {
		t.Helper()
		o, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 100, ClientOrderID: client,
			ExpiresAt: expires, TriggerTicks: trigger})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	soon := now.Add(time.Hour)
	later := now.Add(2 * time.Hour)
	dueResting := place("a-due", 300000, &soon, 0)
	duePending := place("a-due-pend", 285000, &soon, 290000)
	notYet := place("a-later", 301000, &later, 0)
	never := place("a-never", 302000, nil, 0)
	// A filled order with an expiry must stay filled (stale heap entry).
	filled := place("a-filled", 299000, &soon, 0)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 299000, 100)); err != nil {
		t.Fatal(err)
	}

	now = now.Add(90 * time.Minute)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-next", 310000, 100)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id   string
		want OrderStatus
	}{
		{dueResting.ID, OrderExpired},
		{duePending.ID, OrderExpired},
		{notYet.ID, OrderOpen},
		{never.ID, OrderOpen},
		{filled.ID, OrderFilled},
	} {
		got, err := svc.OrderByID(ctx, "ETHUSDT", uidA, tc.id)
		if err != nil || got.Status != tc.want {
			t.Fatalf("order %s status %s err %v, want %s", tc.id, got.Status, err, tc.want)
		}
	}

	now = now.Add(2 * time.Hour)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-next2", 311000, 100)); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.OrderByID(ctx, "ETHUSDT", uidA, notYet.ID)
	if got.Status != OrderExpired {
		t.Fatalf("later order status %s, want expired", got.Status)
	}
	got, _ = svc.OrderByID(ctx, "ETHUSDT", uidA, never.ID)
	if got.Status != OrderOpen {
		t.Fatalf("never-expiry order status %s, want open", got.Status)
	}
	assertBooks(t, led)
}

func TestTriggerPendingIndexOrder(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	// Seed a local last trade at 300000.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-seed", 300000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-seed", 300000, 100)); err != nil {
		t.Fatal(err)
	}
	stop1, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 294000,
		QtyLots: 100, ClientOrderID: "a-stop1", TriggerTicks: 295000})
	if err != nil {
		t.Fatal(err)
	}
	stop2, _, err := svc.PlaceOrder(ctx, customer(uidC), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC, PriceTicks: 289000,
		QtyLots: 100, ClientOrderID: "c-stop2", TriggerTicks: 290000})
	if err != nil {
		t.Fatal(err)
	}
	if stop1.Status != OrderPendingTrigger || stop2.Status != OrderPendingTrigger {
		t.Fatalf("stops %s %s", stop1.Status, stop2.Status)
	}
	// Trade at 294000: triggers stop1 only; it rests at 294000.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-dip", 294000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-dip", 294000, 100)); err != nil {
		t.Fatal(err)
	}
	got1, _ := svc.OrderByID(ctx, "ETHUSDT", uidA, stop1.ID)
	got2, _ := svc.OrderByID(ctx, "ETHUSDT", uidC, stop2.ID)
	if got1.Status != OrderOpen || got1.TriggeredAt == nil {
		t.Fatalf("stop1 %+v", got1)
	}
	if got2.Status != OrderPendingTrigger {
		t.Fatalf("stop2 %+v", got2)
	}
	// Fill the triggered stop, then trade at 289000 to trigger stop2.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-fill", 294000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-dip2", 289000, 100)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-dip2", 289000, 100)); err != nil {
		t.Fatal(err)
	}
	got2, _ = svc.OrderByID(ctx, "ETHUSDT", uidC, stop2.ID)
	if got2.Status != OrderOpen || got2.TriggeredAt == nil {
		t.Fatalf("stop2 after dip %+v", got2)
	}
	assertBooks(t, led)
}
