package demo

import (
	"context"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

func mustAmount(t *testing.T, asset, dec string) ledger.Amount {
	t.Helper()
	a, err := ParseAmount(asset, dec)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestDemoIsolationFromRealBookAndLedger(t *testing.T) {
	ctx := context.Background()
	// Real namespace: enabled sandbox market + funded real user.
	realLedger := ledger.NewService(ledger.NewMemoryStore(), true)
	realTrading := trading.NewService(trading.NewMemoryStore(), realLedger, []string{"ETHUSDT"})
	svc := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	if _, _, err := realLedger.SandboxCreditJournal(ctx, svc, "vx_realuser1", "USDT",
		mustAmount(t, "USDT", "5000"), "real-credit-1"); err != nil {
		t.Fatal(err)
	}
	realPrincipal := identity.Principal{ID: "vx_realuser1", Realm: identity.RealmCustomer,
		Roles: []string{rbac.RoleCustomer}}
	m, _ := realTrading.Market("ETHUSDT")
	price, _ := m.ParsePrice("2000")
	qty, _ := m.ParseQty("1")
	// Real resting sell that a demo buy at the same price must NOT fill.
	if _, _, err := realTrading.PlaceOrder(ctx, realPrincipal, trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: price, QtyLots: qty, ClientOrderID: "real-sell-1"}); err == nil {
		t.Fatal("real sell should fail: real user has no ETH")
	}
	if _, _, err := realLedger.SandboxCreditJournal(ctx, svc, "vx_realuser1", "ETH",
		mustAmount(t, "ETH", "5"), "real-credit-2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := realTrading.PlaceOrder(ctx, realPrincipal, trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: price, QtyLots: qty, ClientOrderID: "real-sell-1"}); err != nil {
		t.Fatal(err)
	}

	// Demo namespace.
	demoSvc := NewMemoryService()
	guestA, tokenA, err := demoSvc.CreateGuestAccount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tokenA == "" {
		t.Fatal("guest token empty")
	}
	if got, err := demoSvc.GuestAccount(ctx, tokenA); err != nil || got.ID != guestA.ID {
		t.Fatalf("guest auth %v %+v", err, got)
	}
	if _, err := demoSvc.GuestAccount(ctx, "wrong-token"); err == nil {
		t.Fatal("wrong guest token accepted")
	}
	bals, err := demoSvc.Balances(ctx, guestA)
	if err != nil || len(bals) != 3 {
		t.Fatalf("demo balances %v %+v", err, bals)
	}
	for _, b := range bals {
		if !b.Demo {
			t.Fatalf("balance not labelled demo: %+v", b)
		}
	}

	// Demo buy crossing the real sell price: must rest on demo book
	// only (no demo seller yet), never fill against real.
	order, _, err := demoSvc.PlaceOrder(ctx, guestA, trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Buy, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: price, QtyLots: qty, ClientOrderID: "demo-buy-1"})
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != trading.OrderOpen || order.FilledLots != 0 {
		t.Fatalf("demo order filled against real book: %+v", order)
	}
	realTrades, _, err := realTrading.RecentTrades(ctx, "ETHUSDT", 10)
	if err != nil || len(realTrades) != 0 {
		t.Fatalf("real trades polluted by demo: %v %+v", err, realTrades)
	}
	realBals, err := realLedger.UserBalances(ctx, "vx_realuser1")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range realBals {
		if b.AssetID == "USDT" && b.Available.String() != mustAmount(t, "USDT", "5000").String() {
			t.Fatalf("real USDT changed by demo: %+v", b)
		}
	}

	// Second demo guest sells: demo-vs-demo fills, real still untouched.
	guestB, _, err := demoSvc.CreateGuestAccount(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sell, _, err := demoSvc.PlaceOrder(ctx, guestB, trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: price, QtyLots: qty, ClientOrderID: "demo-sell-1"})
	if err != nil {
		t.Fatal(err)
	}
	if sell.Status != trading.OrderFilled {
		t.Fatalf("demo sell not filled vs demo buy: %+v", sell)
	}
	demoTrades, err := demoSvc.OwnTrades(ctx, guestA, "ETHUSDT", 10)
	if err != nil || len(demoTrades) != 1 {
		t.Fatalf("demo trades %v %+v", err, demoTrades)
	}
	realTrades, _, _ = realTrading.RecentTrades(ctx, "ETHUSDT", 10)
	if len(realTrades) != 0 {
		t.Fatalf("real volume polluted by demo fill: %+v", realTrades)
	}
	// Demo trial balance is separate from real trial balance.
	demoTB, err := demoSvc.Ledger().TrialBalance(ctx)
	if err != nil || len(demoTB) == 0 {
		t.Fatalf("demo trial balance %v %+v", err, demoTB)
	}
	realTB, err := realLedger.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range realTB {
		if row.AssetID == "USDT" && row.CreditTotal.Cmp(mustAmount(t, "USDT", "5000")) > 0 {
			t.Fatalf("real trial balance includes demo: %+v", row)
		}
	}

	// Advanced orders refused in demo.
	if _, _, err := demoSvc.PlaceOrder(ctx, guestA, trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Buy, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: price, QtyLots: qty, ClientOrderID: "demo-adv-1",
		TriggerTicks: price}); err == nil {
		t.Fatal("advanced demo order accepted")
	}

	// Reset: fresh virtual balance, prior orders gone from account view.
	reset, err := demoSvc.Reset(ctx, guestA)
	if err != nil {
		t.Fatal(err)
	}
	if reset.Generation != guestA.Generation+1 {
		t.Fatalf("generation %+v", reset)
	}
	bals, err = demoSvc.Balances(ctx, reset)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bals {
		if b.AssetID == "USDT" && b.Available != "100000" {
			t.Fatalf("reset USDT = %s", b.Available)
		}
		if b.Hold != "0" {
			t.Fatalf("reset hold %s %s", b.AssetID, b.Hold)
		}
	}
	orders, err := demoSvc.Orders(ctx, reset, "ETHUSDT")
	if err != nil || len(orders) != 0 {
		t.Fatalf("reset orders %v %+v", err, orders)
	}
}

func TestCustomerDemoAccountSeparateAndIdempotent(t *testing.T) {
	ctx := context.Background()
	svc := NewMemoryService()
	a1, err := svc.EnsureCustomerAccount(ctx, "vx_customer1")
	if err != nil {
		t.Fatal(err)
	}
	a2, err := svc.EnsureCustomerAccount(ctx, "vx_customer1")
	if err != nil || a1.ID != a2.ID {
		t.Fatalf("ensure not idempotent %v %+v %+v", err, a1, a2)
	}
	bals, err := svc.Balances(ctx, a2)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bals {
		if b.AssetID == "USDT" && b.Available != "100000" {
			t.Fatalf("double virtual credit: %s", b.Available)
		}
	}
	if a1.LedgerOwner() == "vx_customer1" {
		t.Fatal("demo ledger owner must differ from real UID")
	}
	// RBAC: customer has demo perm; CS/staff roles do not.
	customer := identity.Principal{ID: "vx_customer1", Realm: identity.RealmCustomer, Roles: []string{rbac.RoleCustomer}}
	if !rbac.Authorize(customer, rbac.PermCustomerDemoOwn) {
		t.Fatal("customer denied demo perm")
	}
	for _, role := range []string{rbac.RoleCSAgent, rbac.RoleCSLead, rbac.RoleAdminOperations, rbac.RoleFinanceOperator} {
		staff := identity.Principal{ID: "vx_staff1", Realm: identity.RealmStaff, Roles: []string{role}}
		if rbac.Authorize(staff, rbac.PermCustomerDemoOwn) {
			t.Fatalf("staff role %s granted demo perm", role)
		}
	}
}
