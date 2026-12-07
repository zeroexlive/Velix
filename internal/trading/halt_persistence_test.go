package trading

import (
	"context"
	"errors"
	"testing"
)

func TestHaltPersistsAcrossReplay(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	if _, err := svc.SetHalted(ctx, "ETHUSDT", true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("h1", 300000, 1000)); !errors.Is(err, ErrMarketHalted) {
		t.Fatalf("halted place %v", err)
	}
	// New service over the same store+ledger: halt must replay.
	svc2 := NewService(svc.store, led, []string{"ETHUSDT"})
	if err := svc2.LoadHalts(ctx); err != nil {
		t.Fatal(err)
	}
	m, err := svc2.Market("ETHUSDT")
	if err != nil || m.Status != MarketHalted {
		t.Fatalf("replayed market %+v %v", m, err)
	}
	if _, _, err := svc2.PlaceOrder(ctx, customer(uidA), limitSell("h2", 300000, 1000)); !errors.Is(err, ErrMarketHalted) {
		t.Fatalf("replayed halted place %v", err)
	}
	cmds, err := svc2.Commands(ctx, "ETHUSDT")
	if err != nil || len(cmds) != 1 || cmds[0].Kind != "halt" || cmds[0].Halted == nil || !*cmds[0].Halted {
		t.Fatalf("commands %+v %v", cmds, err)
	}
	if _, err := svc2.SetHalted(ctx, "ETHUSDT", false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc2.PlaceOrder(ctx, customer(uidA), limitSell("h3", 300000, 1000)); err != nil {
		t.Fatalf("resumed place %v", err)
	}
	assertBooks(t, led)
}
