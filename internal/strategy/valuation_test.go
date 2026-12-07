package strategy

import (
	"context"
	"testing"

	"github.com/zeroexlive/Velix/internal/trading"
)

func TestCopyLossLimitValuationAutoPause(t *testing.T) {
	ctx := context.Background()
	svc, trd, led := setup(t, true)
	leader := approvedLeader(t, svc)
	sub := subscribe(t, svc, leader.ID) // allocation 10000, loss limit 1000
	// Simulate a 2000 USDT loss: move funds out of the subaccount.
	amt := amountOf(usdt(2000))
	if _, _, err := led.Transfer(ctx, svcActor, sub.AccountUID, uidFollower, "USDT", amt, amountOf("0"), "loss-sim"); err != nil {
		t.Fatal(err)
	}
	val, err := svc.Valuation(ctx, sub)
	if err != nil || !val.Breached || val.ValueQuote != usdt(8000) || val.LossQuote != usdt(2000) ||
		val.Method != "local_last_trade_floor" {
		t.Fatalf("valuation %+v %v", val, err)
	}
	// Leader fill creates a signal; copy must auto-pause, not execute.
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 2000, ClientOrderID: "m-ask-loss"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := trd.PlaceOrder(ctx, customer(uidLeader), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Buy, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "l-buy-loss"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessCopySignals(ctx); err != nil {
		t.Fatal(err)
	}
	execs, err := svc.Executions(ctx, uidFollower)
	if err != nil || len(execs) != 1 || execs[0].State != "skipped" ||
		execs[0].Reason != "loss_limit_auto_paused" {
		t.Fatalf("execs %+v %v", execs, err)
	}
	after, err := svc.SubscriptionByID(ctx, uidFollower, sub.ID)
	if err != nil || after.State != "paused" || after.PauseReason != "loss_limit" {
		t.Fatalf("sub after %+v %v", after, err)
	}
}
