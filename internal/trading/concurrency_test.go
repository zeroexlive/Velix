package trading

// V32 concurrency verification (sandbox only).
//
// Default-suite tests are bounded and barrier-synchronized (no
// sleep-based timing): same-account double-spend pressure, raced
// client-order-id idempotency (same payload and clash payload),
// cancel-vs-fill, cancel-all vs place, halt vs place, concurrent
// market/status reads, concurrent history queries, and reads of
// returned order snapshots while fills mutate the live order. They
// are designed to run under `go test -race`.
//
// The parallel load harness is env-gated like the soak harness:
//
//	VELIX_PARALLEL=1 go test ./internal/trading/ \
//	  -run TestParallelLoad -v -timeout 30m
//	VELIX_PARALLEL=1 VELIX_PARALLEL_PG_URL=postgres://.../velix_parallel \
//	  go test ./internal/trading/ -run TestParallelLoad -v -timeout 30m
//
// It drives 8/32/64 concurrent clients (VELIX_PARALLEL_CLIENTS,
// comma-separated) through the service layer against the memory
// store, or PostgreSQL trading+ledger stores when the PG URL is set,
// and reports throughput/latency per client count. End invariants
// are asserted: trial balance balanced, no negative balances, book
// uncrossed, journal seqs contiguous in the retained window, and
// restart recovery reconstructs identical state (soak hash).
// Numbers are sandbox measurements, never production claims.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// concRun starts n goroutines behind one barrier and waits for all.
func concRun(n int, fn func(i int)) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			fn(i)
		}(i)
	}
	close(start)
	wg.Wait()
}

func concCredit(t *testing.T, led *ledger.Service, uid, asset, amt, key string) {
	t.Helper()
	amount, err := ledger.ParseAtomic(amt)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := led.SandboxCreditJournal(context.Background(), svcActor, uid, asset, amount, key); err != nil {
		t.Fatal(err)
	}
}

// Same account, balance for exactly 10 resting buys, 32 racers:
// exactly 10 holds may be placed, the rest must be refused for
// insufficient funds, and available+hold must conserve the credit.
func TestConcurrentDoubleSpendSameAccount(t *testing.T) {
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	uid := "vx_concdoublespend00000000000001"
	// One buy: 10 lots @ 300000 ticks = 30 USDT hold. Fund 300.
	concCredit(t, led, uid, "USDT", "300000000000000000000", "conc-ds-fund")
	svc := NewService(NewMemoryStore(), led, []string{"ETHUSDT"})
	ctx := context.Background()
	var mu sync.Mutex
	succeeded, refused := 0, 0
	concRun(32, func(i int) {
		_, _, err := svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
			Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 10,
			ClientOrderID: fmt.Sprintf("conc-ds-%d", i),
		})
		mu.Lock()
		defer mu.Unlock()
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ledger.ErrInsufficientFunds):
			refused++
		default:
			t.Errorf("place %d: unexpected error %v", i, err)
		}
	})
	if succeeded != 10 || refused != 22 {
		t.Fatalf("succeeded %d refused %d, want 10/22", succeeded, refused)
	}
	b := balance(t, led, uid, "USDT")
	if !b.Available.IsZero() || b.Hold.String() != "300000000000000000000" {
		t.Fatalf("available %s hold %s, want 0 / 300 USDT", b.Available, b.Hold)
	}
	assertBooks(t, led)
}

// The same client order id raced from many goroutines applies at
// most once: one placement, the rest idempotent replays of the
// same order id. A raced payload clash is refused, never applied.
func TestConcurrentSameClientOrderID(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	req := PlaceRequest{
		Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
		PriceTicks: 299900, QtyLots: 10, ClientOrderID: "conc-same-1",
	}
	ids := make([]string, 16)
	replayed := make([]bool, 16)
	errs := make([]error, 16)
	concRun(16, func(i int) {
		var o *Order
		o, replayed[i], errs[i] = svc.PlaceOrder(ctx, customer(uidB), req)
		if o != nil {
			ids[i] = o.ID
		}
	})
	fresh := 0
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("racer %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("racer %d order %s, want %s (applied more than once)", i, ids[i], ids[0])
		}
		if !replayed[i] {
			fresh++
		}
	}
	if fresh != 1 {
		t.Fatalf("fresh placements %d, want exactly 1", fresh)
	}
	orders, err := svc.Orders(ctx, "ETHUSDT", uidB)
	if err != nil || len(orders) != 1 {
		t.Fatalf("orders %d err %v, want 1", len(orders), err)
	}

	// Clash: two payloads, one client id. Exactly one payload wins;
	// every racer of the losing payload gets ErrIdempotencyClash.
	clashErrs := make([]error, 16)
	clashIDs := make([]string, 16)
	concRun(16, func(i int) {
		r := req
		r.ClientOrderID = "conc-clash-1"
		if i%2 == 1 {
			r.PriceTicks = 299800
		}
		o, _, err := svc.PlaceOrder(ctx, customer(uidB), r)
		clashErrs[i] = err
		if o != nil {
			clashIDs[i] = o.ID
		}
	})
	winner := ""
	for i := range clashErrs {
		if clashErrs[i] == nil {
			if winner == "" {
				winner = clashIDs[i]
			} else if clashIDs[i] != winner {
				t.Fatalf("clash applied twice: %s and %s", winner, clashIDs[i])
			}
		} else if !errors.Is(clashErrs[i], ErrIdempotencyClash) {
			t.Fatalf("clash racer %d: %v", i, clashErrs[i])
		}
	}
	if winner == "" {
		t.Fatal("clash: no payload applied")
	}
	assertBooks(t, led)
}

// Cancel raced against a crossing fill: exactly one outcome per
// round — canceled with no fill, or filled with cancel refused —
// and the ledger stays balanced either way.
func TestConcurrentCancelVsFill(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	for round := 0; round < 50; round++ {
		sell, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 10,
			ClientOrderID: fmt.Sprintf("conc-cvf-sell-%d", round),
		})
		if err != nil {
			t.Fatal(err)
		}
		var cancelErr, buyErr error
		var buy *Order
		concRun(2, func(i int) {
			if i == 0 {
				_, cancelErr = svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", sell.ID)
			} else {
				buy, _, buyErr = svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
					Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
					PriceTicks: 300000, QtyLots: 10,
					ClientOrderID: fmt.Sprintf("conc-cvf-buy-%d", round),
				})
			}
		})
		if buyErr != nil {
			t.Fatalf("round %d buy: %v", round, buyErr)
		}
		final, err := svc.OrderByID(ctx, "ETHUSDT", uidA, sell.ID)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case cancelErr == nil:
			if final.Status != OrderCanceled || final.FilledLots != 0 {
				t.Fatalf("round %d: cancel won but sell %s filled %d", round, final.Status, final.FilledLots)
			}
			if buy.FilledLots != 0 {
				t.Fatalf("round %d: cancel won but buy filled %d", round, buy.FilledLots)
			}
			// Clean the resting buy for the next round.
			if _, err := svc.CancelOrder(ctx, customer(uidB), "ETHUSDT", buy.ID); err != nil {
				t.Fatal(err)
			}
		case errors.Is(cancelErr, ErrOrderState):
			if final.Status != OrderFilled || final.FilledLots != 10 || buy.FilledLots != 10 {
				t.Fatalf("round %d: fill won but sell %s/%d buy %d", round, final.Status, final.FilledLots, buy.FilledLots)
			}
		default:
			t.Fatalf("round %d cancel: %v", round, cancelErr)
		}
	}
	assertBooks(t, led)
}

// Cancel-all raced against new placements, halt toggles raced
// against placements, and market/status/history reads throughout:
// no races, no invariant break, journal seqs contiguous.
func TestConcurrentCancelAllHaltAndReads(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 300100 + int64(i), QtyLots: 10,
			ClientOrderID: fmt.Sprintf("conc-ca-seed-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	concRun(24, func(i int) {
		switch i % 6 {
		case 0:
			_, _ = svc.CancelAllForOwner(ctx, "ETHUSDT", uidA)
		case 1:
			_, _, _ = svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
				Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
				PriceTicks: 300200 + int64(i), QtyLots: 10,
				ClientOrderID: fmt.Sprintf("conc-ca-place-%d", i),
			})
		case 2:
			_, _ = svc.SetHalted(ctx, "ETHUSDT", i%12 == 2)
		case 3:
			_ = svc.Markets()
			_, _ = svc.Market("ETHUSDT")
			_, _ = svc.Depth(ctx, "ETHUSDT", 10)
			_, _ = svc.Ticker(ctx, "ETHUSDT")
		case 4:
			_, _, _ = svc.OrdersPage(ctx, "ETHUSDT", uidA, "", time.Time{}, time.Time{}, 10, 0)
			_, _ = svc.OwnTrades(ctx, "ETHUSDT", uidA, 10)
			_, _, _ = svc.Candles(ctx, "ETHUSDT", "1m", 10)
			_, _, _ = svc.EventsAfter(ctx, "ETHUSDT", 0)
		case 5:
			_, _, _ = svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
				Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
				PriceTicks: 299900, QtyLots: 10,
				ClientOrderID: fmt.Sprintf("conc-ca-buy-%d", i),
			})
		}
	})
	if _, err := svc.SetHalted(ctx, "ETHUSDT", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelAllForOwner(ctx, "ETHUSDT", uidA); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelAllForOwner(ctx, "ETHUSDT", uidB); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{uidA, uidB} {
		open, err := svc.OpenOrderCount(ctx, "ETHUSDT", uid)
		if err != nil || open != 0 {
			t.Fatalf("open orders %s = %d err %v, want 0", uid, open, err)
		}
	}
	cmds, err := svc.Commands(ctx, "ETHUSDT")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(cmds); i++ {
		if cmds[i].Seq != cmds[i-1].Seq+1 {
			t.Fatalf("journal seq gap: %d after %d", cmds[i].Seq, cmds[i-1].Seq)
		}
	}
	assertBooks(t, led)
}

// Returned orders are snapshots: marshaling/reading them (as HTTP
// handlers do after the engine mutex is released) while concurrent
// fills mutate the live order must be race-free, and the snapshot
// must not change under the reader.
func TestConcurrentOrderSnapshotReads(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	sell, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "conc-snap-sell",
	})
	if err != nil {
		t.Fatal(err)
	}
	concRun(16, func(i int) {
		if i%2 == 0 {
			for j := 0; j < 25; j++ {
				if _, err := json.Marshal(sell); err != nil {
					t.Error(err)
					return
				}
				orders, err := svc.Orders(ctx, "ETHUSDT", uidA)
				if err != nil {
					t.Error(err)
					return
				}
				if _, err := json.Marshal(orders); err != nil {
					t.Error(err)
					return
				}
			}
			return
		}
		for j := 0; j < 6; j++ {
			if _, _, err := svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
				Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
				PriceTicks: 300000, QtyLots: 10,
				ClientOrderID: fmt.Sprintf("conc-snap-buy-%d-%d", i, j),
			}); err != nil {
				t.Error(err)
				return
			}
		}
	})
	if sell.FilledLots != 0 || sell.Status != OrderOpen {
		t.Fatalf("snapshot mutated under reader: filled %d status %s", sell.FilledLots, sell.Status)
	}
	final, err := svc.OrderByID(ctx, "ETHUSDT", uidA, sell.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.FilledLots != 480 {
		t.Fatalf("live order filled %d, want 480 (8 buyers x 6 x 10)", final.FilledLots)
	}
	assertBooks(t, led)
}

// stateHashForTest hashes live hot state under the shard lock
// (V33; soak hash over every order/trade/event + client index).
func (s *Service) stateHashForTest(symbol string) string {
	sh := s.shardFor(symbol)
	sh.mu.RLock()
	defer sh.mu.RUnlock()
	return soakStateHash(sh.state)
}

// --- Env-gated parallel load harness (VELIX_PARALLEL=1) ---

func parallelPercentile(sorted []time.Duration, q float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[int(q*float64(len(sorted)-1))]
}

func TestParallelLoad(t *testing.T) {
	if os.Getenv("VELIX_PARALLEL") != "1" {
		t.Skip("parallel harness: set VELIX_PARALLEL=1 (see concurrency_test.go header)")
	}
	ctx := context.Background()
	clientsList := []int{8, 32, 64}
	if v := os.Getenv("VELIX_PARALLEL_CLIENTS"); v != "" {
		clientsList = nil
		for _, part := range strings.Split(v, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || n <= 0 {
				t.Fatalf("VELIX_PARALLEL_CLIENTS %q", v)
			}
			clientsList = append(clientsList, n)
		}
	}
	pgURL := os.Getenv("VELIX_PARALLEL_PG_URL")
	// 500 ops/client: at 64 clients that is 32k commands, past the
	// 8,192-seq archival window, so compaction/archival run under
	// parallel load. The memory-store history page is O(owner
	// history) per query (V31 recorded), so larger memory volumes
	// measure that scan, not concurrency; raise via env to probe it.
	opsPerClient := soakEnvInt("VELIX_PARALLEL_OPS", 500)
	// V33: VELIX_PARALLEL_SYMBOLS=2 splits clients across
	// ETHUSDT/SOLUSDT (client c trades symbols[c%2]) to measure
	// cross-symbol writer parallelism; default 1 is the V32
	// single-symbol harness unchanged.
	symbols := []string{"ETHUSDT"}
	if os.Getenv("VELIX_PARALLEL_SYMBOLS") == "2" {
		symbols = []string{"ETHUSDT", "SOLUSDT"}
	}
	baseAsset := map[string]string{"ETHUSDT": "ETH", "SOLUSDT": "SOL"}
	runID := fmt.Sprintf("%d", time.Now().UnixNano()%100000000)

	for _, clients := range clientsList {
		var store Store
		var led *ledger.Service
		var pool *pgxpool.Pool
		if pgURL != "" {
			var err error
			// V33: explicit pool size so the harness measures
			// engine/ledger contention, not pgxpool's default
			// max(4, NumCPU) connection cap (recorded bound for
			// cmd/api, which uses defaults).
			cfg, err := pgxpool.ParseConfig(pgURL)
			if err != nil {
				t.Fatal(err)
			}
			cfg.MaxConns = 32
			pool, err = pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			store = NewPostgresStore(pool)
			led = ledger.NewService(ledger.NewPostgresStore(pool), true)
		} else {
			store = NewMemoryStore()
			led = ledger.NewService(ledger.NewMemoryStore(), true)
		}
		// Market maker rests a deep ask; clients cross against it,
		// rest their own sells, cancel them, and query history.
		mms := make([]string, len(symbols))
		for si, sym := range symbols {
			mms[si] = fmt.Sprintf("vx_par%smm%d%018d", runID, si, clients)
			concCredit(t, led, mms[si], baseAsset[sym], "100000000000000000000000", fmt.Sprintf("par-mm-%s-%s-%d", runID, sym, clients))
		}
		uids := make([]string, clients)
		for i := range uids {
			uids[i] = fmt.Sprintf("vx_par%s%02d%021d", runID, clients, i)
			for _, sym := range symbols {
				concCredit(t, led, uids[i], baseAsset[sym], "100000000000000000000", fmt.Sprintf("par-%s-%s-%d-%d", baseAsset[sym], runID, clients, i))
			}
			concCredit(t, led, uids[i], "USDT", "100000000000000000000000", fmt.Sprintf("par-usdt-%s-%d-%d", runID, clients, i))
		}
		svc := NewService(store, led, symbols)
		for si, sym := range symbols {
			for i := 0; i < 200; i++ {
				if _, _, err := svc.PlaceOrder(ctx, customer(mms[si]), PlaceRequest{
					Symbol: sym, Side: Sell, Type: Limit, TIF: GTC,
					PriceTicks: 300000, QtyLots: 1000,
					ClientOrderID: fmt.Sprintf("par-mm-%s-%s-%d-%d", runID, sym, clients, i),
				}); err != nil {
					t.Fatal(err)
				}
			}
		}

		lat := make([][]time.Duration, clients)
		errs := make([]error, clients)
		start := time.Now()
		concRun(clients, func(c int) {
			uid := uids[c]
			sym := symbols[c%len(symbols)]
			var resting []string
			lat[c] = make([]time.Duration, 0, opsPerClient)
			for j := 0; j < opsPerClient; j++ {
				opStart := time.Now()
				var err error
				switch j % 10 {
				case 0, 1, 2, 3, 4, 5: // crossing buy vs MM ask
					_, _, err = svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
						Symbol: sym, Side: Buy, Type: Limit, TIF: GTC,
						PriceTicks: 300000, QtyLots: 10,
						ClientOrderID: fmt.Sprintf("par-%s-%d-%d-%d", runID, clients, c, j),
					})
				case 6, 7: // resting sell above market
					var o *Order
					o, _, err = svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
						Symbol: sym, Side: Sell, Type: Limit, TIF: GTC,
						PriceTicks: 300100 + int64(c), QtyLots: 10,
						ClientOrderID: fmt.Sprintf("par-%s-%d-%d-%d", runID, clients, c, j),
					})
					if err == nil {
						resting = append(resting, o.ID)
					}
				case 8: // cancel own oldest resting, else query
					if len(resting) > 0 {
						_, err = svc.CancelOrder(ctx, customer(uid), sym, resting[0])
						resting = resting[1:]
					} else {
						_, _, err = svc.OrdersPage(ctx, sym, uid, "", time.Time{}, time.Time{}, 10, 0)
					}
				case 9: // history/market queries during compaction
					_, _, err = svc.OrdersPage(ctx, sym, uid, "", time.Time{}, time.Time{}, 10, 0)
					if err == nil {
						_, err = svc.Depth(ctx, sym, 10)
					}
					if err == nil {
						_ = svc.Markets()
					}
				}
				lat[c] = append(lat[c], time.Since(opStart))
				if err != nil && errs[c] == nil {
					errs[c] = fmt.Errorf("op %d: %w", j, err)
				}
			}
		})
		elapsed := time.Since(start)
		for c, err := range errs {
			if err != nil {
				t.Fatalf("clients=%d client %d: %v", clients, c, err)
			}
		}
		var all []time.Duration
		for _, l := range lat {
			all = append(all, l...)
		}
		sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
		total := clients * opsPerClient
		fmt.Printf("PARALLEL store=%s symbols=%d clients=%d ops=%d elapsed=%s rate=%.0f/s p50=%s p95=%s p99=%s max=%s\n",
			map[bool]string{true: "pg", false: "memory"}[pgURL != ""], len(symbols),
			clients, total, elapsed.Round(time.Millisecond),
			float64(total)/elapsed.Seconds(),
			parallelPercentile(all, 0.50).Round(time.Microsecond),
			parallelPercentile(all, 0.95).Round(time.Microsecond),
			parallelPercentile(all, 0.99).Round(time.Microsecond),
			all[len(all)-1].Round(time.Microsecond))

		// Invariants: balanced, non-negative, uncrossed, contiguous
		// journal, byte-identical recovery.
		rows, err := led.TrialBalance(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if !r.Balanced {
				t.Fatalf("clients=%d unbalanced trial balance %+v", clients, r)
			}
		}
		for _, uid := range append(append([]string{}, mms...), uids...) {
			bs, err := led.UserBalances(ctx, uid)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range bs {
				if b.Available.Sign() < 0 || b.Hold.Sign() < 0 {
					t.Fatalf("clients=%d negative balance %s %s avail %s hold %s",
						clients, uid, b.AssetID, b.Available, b.Hold)
				}
			}
		}
		recovered := NewService(store, led, symbols)
		for _, sym := range symbols {
			depth, err := svc.Depth(ctx, sym, 5)
			if err != nil {
				t.Fatal(err)
			}
			if len(depth.Bids) > 0 && len(depth.Asks) > 0 &&
				depth.Bids[0].PriceTicks >= depth.Asks[0].PriceTicks {
				t.Fatalf("clients=%d %s crossed book bid %d ask %d",
					clients, sym, depth.Bids[0].PriceTicks, depth.Asks[0].PriceTicks)
			}
			cmds, err := svc.Commands(ctx, sym)
			if err != nil {
				t.Fatal(err)
			}
			for i := 1; i < len(cmds); i++ {
				if cmds[i].Seq != cmds[i-1].Seq+1 {
					t.Fatalf("clients=%d %s journal seq gap %d after %d", clients, sym, cmds[i].Seq, cmds[i-1].Seq)
				}
			}
			liveHash := svc.stateHashForTest(sym)
			if _, err := recovered.Depth(ctx, sym, 1); err != nil {
				t.Fatal(err)
			}
			if recHash := recovered.stateHashForTest(sym); liveHash != recHash {
				t.Fatalf("clients=%d %s recovery hash mismatch live %s recovered %s", clients, sym, liveHash, recHash)
			}
		}
		if pool != nil {
			pool.Close()
		}
	}
}
