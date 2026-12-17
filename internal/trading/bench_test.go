package trading

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// V24 matching-engine load benchmark (sandbox only).
//
// These benchmarks measure the in-memory sandbox order path end to
// end: validation, matching, holds and two-leg ledger settlement
// against the memory stores. They are NOT production performance
// numbers: no PostgreSQL, no network, no HTTP, a single process on
// whatever machine runs them, and sandbox balances that never
// exhaust. Results recorded in docs/verification.md (V24) must be
// quoted with the machine spec and these caveats.
//
// Run: go test ./internal/trading/ -run '^$' -bench BenchmarkPlaceOrder -benchtime 2000x

func benchFunded(b *testing.B) *Service {
	b.Helper()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	ctx := context.Background()
	credit := func(uid, asset, amt, key string) {
		amount, err := ledger.ParseAtomic(amt)
		if err != nil {
			b.Fatal(err)
		}
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, uid, asset, amount, key); err != nil {
			b.Fatal(err)
		}
	}
	// 1,000,000 ETH / 1,000,000,000 USDT (18 decimals): far beyond
	// what any benchmark run below can consume at 10 lots per order.
	credit(uidA, "ETH", "1000000000000000000000000", "bench-a-eth")
	credit(uidB, "USDT", "1000000000000000000000000000", "bench-b-usdt")
	return NewService(NewMemoryStore(), led, []string{"ETHUSDT", "SOLUSDT"})
}

func reportPercentiles(b *testing.B, samples []time.Duration) {
	if len(samples) == 0 {
		return
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	pick := func(q float64) float64 {
		idx := int(q * float64(len(sorted)-1))
		return float64(sorted[idx].Nanoseconds()) / 1000.0
	}
	b.ReportMetric(pick(0.50), "p50-us/op")
	b.ReportMetric(pick(0.95), "p95-us/op")
	b.ReportMetric(pick(0.99), "p99-us/op")
	b.ReportMetric(float64(len(samples))/b.Elapsed().Seconds(), "orders/sec")
}

// Resting path: non-crossing limit sells at rising prices; the book
// grows by one order per iteration, so this also prices book growth.
func BenchmarkPlaceOrderResting(b *testing.B) {
	svc := benchFunded(b)
	ctx := context.Background()
	samples := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		start := time.Now()
		_, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 300000 + int64(i), QtyLots: 10,
			ClientOrderID: fmt.Sprintf("bench-rest-%d", i),
		})
		samples = append(samples, time.Since(start))
		if err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	reportPercentiles(b, samples)
}

// Crossing path: each iteration rests one ask, then a crossing bid
// fills it (match + settlement). Two placements per iteration; the
// reported per-op figures cover the crossing bid only, which is the
// matching path under load.
func BenchmarkPlaceOrderCrossing(b *testing.B) {
	svc := benchFunded(b)
	ctx := context.Background()
	samples := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 10,
			ClientOrderID: fmt.Sprintf("bench-ask-%d", i),
		}); err != nil {
			b.Fatal(err)
		}
		start := time.Now()
		buy, _, err := svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
			Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 10,
			ClientOrderID: fmt.Sprintf("bench-bid-%d", i),
		})
		samples = append(samples, time.Since(start))
		if err != nil {
			b.Fatal(err)
		}
		if buy.Status != OrderFilled {
			b.Fatalf("crossing bid not filled: %s", buy.Status)
		}
	}
	b.StopTimer()
	reportPercentiles(b, samples)
}
