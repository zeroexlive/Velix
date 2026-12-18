package trading

// V34 per-symbol fee accounts at the trading layer (sandbox only):
// real fills on ETHUSDT and SOLUSDT credit separate quote-fee
// accounts; the legacy shared account is untouched by settlement;
// reconciliation totals aggregate legacy + per-symbol.

import (
	"context"
	"testing"

	"github.com/zeroexlive/Velix/internal/ledger"
)

func TestV34SettlementFeesPerSymbol(t *testing.T) {
	ctx := context.Background()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	makerUID := "vx_feemake0000000000000000000001"
	takerUID := "vx_feetake0000000000000000000001"
	for _, c := range []struct{ uid, asset, amt, key string }{
		{makerUID, "ETH", "100000000000000000000", "v34t-m-eth"},
		{makerUID, "SOL", "100000000000000000000", "v34t-m-sol"},
		{takerUID, "USDT", "100000000000000000000000", "v34t-t-usdt"},
	} {
		concCredit(t, led, c.uid, c.asset, c.amt, c.key)
	}
	svc := NewService(NewMemoryStore(), led, []string{"ETHUSDT", "SOLUSDT"})
	for _, sym := range []string{"ETHUSDT", "SOLUSDT"} {
		if _, _, err := svc.PlaceOrder(ctx, customer(makerUID), PlaceRequest{
			Symbol: sym, Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 100, ClientOrderID: "v34t-sell-" + sym,
		}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(takerUID), PlaceRequest{
			Symbol: sym, Side: Buy, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 100, ClientOrderID: "v34t-buy-" + sym,
		}); err != nil {
			t.Fatal(err)
		}
	}

	balances := map[string]ledger.Amount{}
	all, err := led.Store.ListAccountBalances(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, ab := range all {
		if ab.Account.Kind == ledger.KindFeeIncome {
			balances[ab.Account.ID] = ab.Balance
		}
	}
	ethFee, okETH := balances["fee_income:velix:ETHUSDT:USDT"]
	solFee, okSOL := balances["fee_income:velix:SOLUSDT:USDT"]
	if !okETH || ethFee.Sign() <= 0 {
		t.Fatalf("ETHUSDT USDT fee account = %v (present %v), all %v", ethFee, okETH, balances)
	}
	if !okSOL || solFee.Sign() <= 0 {
		t.Fatalf("SOLUSDT USDT fee account = %v (present %v), all %v", solFee, okSOL, balances)
	}
	if legacy, ok := balances["fee_income:velix:USDT"]; ok && !legacy.IsZero() {
		t.Fatalf("legacy shared fee account credited by settlement: %s", legacy)
	}
	// Reconciliation total = sum of per-symbol (legacy zero here).
	rows, err := led.Reconciliation(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.AssetID == "USDT" {
			if want := ethFee.Add(solFee); r.FeeIncome.Cmp(want) != 0 {
				t.Fatalf("USDT fee total = %s, want %s", r.FeeIncome, want)
			}
			if !r.InternalUnexplained.IsZero() {
				t.Fatalf("reconciliation unexplained %s", r.InternalUnexplained)
			}
		}
	}
	tb, err := led.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range tb {
		if !r.Balanced {
			t.Fatalf("trial balance unbalanced: %+v", r)
		}
	}
}
