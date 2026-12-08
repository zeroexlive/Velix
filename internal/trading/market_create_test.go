package trading

import (
	"context"
	"testing"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// V21: admin market creation — runtime registry addition, DISABLED
// status, persisted in the store, restorable via LoadMarkets.
func TestCreateMarketV21(t *testing.T) {
	ctx := context.Background()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	store := NewMemoryStore()
	svc := NewService(store, led, []string{"ETHUSDT"})

	valid := Market{
		Symbol: "BNBUSDT", BaseAsset: "BNB", QuoteAsset: "USDT",
		TickAtomic: "10000000000000000", LotAtomic: "1000000000000000",
		MinNotional: "10000000000000000000",
		FeeSchedule: "v1", MakerFeeBps: 10, TakerFeeBps: 20,
	}
	m, err := svc.CreateMarket(ctx, valid)
	if err != nil {
		t.Fatalf("create BNBUSDT: %v", err)
	}
	if m.Status != MarketDisabled {
		t.Fatalf("created market status = %q, want disabled", m.Status)
	}
	if m.Display != "BNB/USDT" {
		t.Fatalf("display = %q, want BNB/USDT", m.Display)
	}
	if svc.EnabledSandbox["BNBUSDT"] {
		t.Fatal("created market must never be sandbox-enabled")
	}
	found := false
	for _, mk := range svc.Markets() {
		if mk.Symbol == "BNBUSDT" {
			found = true
			if mk.Status != MarketDisabled {
				t.Fatalf("Markets() BNBUSDT status = %q", mk.Status)
			}
		}
	}
	if !found {
		t.Fatal("Markets() does not reflect the created market")
	}
	if _, err := svc.Market("bnbusdt"); err != nil {
		t.Fatalf("Market(bnbusdt) lowercase lookup: %v", err)
	}

	// Duplicate (runtime or modelled registry) is refused.
	if _, err := svc.CreateMarket(ctx, valid); err == nil {
		t.Fatal("duplicate BNBUSDT accepted")
	}
	if _, err := svc.CreateMarket(ctx, Market{
		Symbol: "ETHUSDT", BaseAsset: "ETH", QuoteAsset: "USDT",
		TickAtomic: "10000000000000000", LotAtomic: "1000000000000000",
		MinNotional: "10000000000000000000",
		FeeSchedule: "v1", MakerFeeBps: 10, TakerFeeBps: 20,
	}); err == nil {
		t.Fatal("duplicate of modelled ETHUSDT accepted")
	}

	// Unknown asset (no BTC in the canonical registry).
	bad := valid
	bad.Symbol, bad.BaseAsset = "BTCUSDT", "BTC"
	if _, err := svc.CreateMarket(ctx, bad); err == nil {
		t.Fatal("unknown base asset BTC accepted")
	}
	// Base == quote.
	bad = valid
	bad.Symbol, bad.BaseAsset, bad.QuoteAsset = "USDTUSDT", "USDT", "USDT"
	if _, err := svc.CreateMarket(ctx, bad); err == nil {
		t.Fatal("base == quote accepted")
	}
	// Symbol must be base+quote.
	bad = valid
	bad.Symbol = "BNBUSD"
	if _, err := svc.CreateMarket(ctx, bad); err == nil {
		t.Fatal("symbol != base+quote accepted")
	}
	// Tick/lot notional not exact (TRX lot 1000001 atomic x 1 tick is
	// not divisible by 10^6, the TRX decimal scale).
	bad = valid
	bad.Symbol, bad.BaseAsset, bad.LotAtomic, bad.TickAtomic = "TRXUSDT", "TRX", "1000001", "1"
	if _, err := svc.CreateMarket(ctx, bad); err == nil {
		t.Fatal("inexact tick/lot notional accepted")
	}
	// Non-numeric atomics must error, never panic.
	bad = valid
	bad.Symbol, bad.TickAtomic = "TONUSDT", "abc"
	bad.BaseAsset = "TON"
	if _, err := svc.CreateMarket(ctx, bad); err == nil {
		t.Fatal("non-numeric tick accepted")
	}
	// Fee bps out of range.
	bad = valid
	bad.Symbol, bad.BaseAsset, bad.TakerFeeBps = "TONUSDT", "TON", 10000
	if _, err := svc.CreateMarket(ctx, bad); err == nil {
		t.Fatal("taker bps 10000 accepted")
	}

	// Persisted rows restore into a fresh service over the same store.
	svc2 := NewService(store, led, nil)
	if err := svc2.LoadMarkets(ctx); err != nil {
		t.Fatalf("LoadMarkets: %v", err)
	}
	if _, err := svc2.Market("BNBUSDT"); err != nil {
		t.Fatalf("restored BNBUSDT missing: %v", err)
	}
	if len(svc2.Markets()) != 3 {
		t.Fatalf("restored Markets() = %d, want 3 (2 modelled + 1 created)", len(svc2.Markets()))
	}
}
