package trading

// V28 sustained-load soak harness (sandbox only).
//
// This is NOT part of the default test suite: it runs only when
// VELIX_SOAK=1 is set, because it drives hundreds of thousands of
// commands and reports operational growth (throughput/latency drift,
// process memory, goroutines, journal/snapshot/read-model storage,
// restart recovery time) rather than asserting a unit behaviour.
// End-of-soak invariants ARE asserted: trial balance balanced, no
// negative user balances, book not crossed, and restart recovery
// reconstructs identical state content (streaming hash over seq,
// halt flag, every order/trade/event and the client index).
//
// Mix (deterministic 10-command cycle, alternating ETHUSDT/SOLUSDT
// blocks, 16 funded sandbox accounts): resting sells, crossing buys,
// resting buy + crossing sell, cancels of tracked resting orders.
// The book stays bounded; history (orders/trades/events/journal)
// grows — that growth is what is being measured.
//
// Run (in-memory):
//
//	VELIX_SOAK=1 VELIX_SOAK_COMMANDS=500000 \
//	  go test ./internal/trading/ -run TestSoakSustainedLoad -v -timeout 30m
//
// Run (PostgreSQL trading + ledger stores, dedicated migrated DB):
//
//	VELIX_SOAK=1 VELIX_SOAK_COMMANDS=100000 \
//	VELIX_SOAK_PG_URL=postgres://.../velix_soak \
//	  go test ./internal/trading/ -run TestSoakSustainedLoad -v -timeout 30m
//
// Numbers are sandbox measurements on whatever machine runs them:
// no network/HTTP, single process, balances that never exhaust.
// Never quote them as production performance.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/ledger"
)

func soakEnvInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func soakRSSBytes() int64 {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, _ := strconv.ParseInt(fields[1], 10, 64)
				return kb * 1024
			}
		}
	}
	return -1
}

func soakPercentile(sorted []time.Duration, q float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[int(q*float64(len(sorted)-1))]
}

// soakStateHash hashes state content record-by-record (bounded
// memory, unlike a full-state marshal at soak history sizes).
func soakStateHash(st *engineState) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%d|%v\n", st.Symbol, st.Seq, st.Halted)
	for _, id := range st.OrderIDs {
		raw, _ := json.Marshal(st.Orders[id])
		h.Write(raw)
		h.Write([]byte("\n"))
	}
	for i := range st.Trades {
		raw, _ := json.Marshal(st.Trades[i])
		h.Write(raw)
		h.Write([]byte("\n"))
	}
	for i := range st.Events {
		raw, _ := json.Marshal(st.Events[i])
		h.Write(raw)
		h.Write([]byte("\n"))
	}
	keys := make([]string, 0, len(st.ClientIndex))
	for k := range st.ClientIndex {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(h, "%s=%s|%s\n", k, st.ClientIndex[k], st.ClientHash[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func TestSoakSustainedLoad(t *testing.T) {
	if os.Getenv("VELIX_SOAK") != "1" {
		t.Skip("soak harness: set VELIX_SOAK=1 (see soak_test.go header)")
	}
	commands := soakEnvInt("VELIX_SOAK_COMMANDS", 100000)
	sampleEvery := soakEnvInt("VELIX_SOAK_SAMPLE_EVERY", 0)
	if sampleEvery <= 0 {
		sampleEvery = commands / 20
		if sampleEvery < 1000 {
			sampleEvery = 1000
		}
	}
	ctx := context.Background()

	var store Store
	var led *ledger.Service
	var pool *pgxpool.Pool
	pgURL := os.Getenv("VELIX_SOAK_PG_URL")
	if pgURL != "" {
		var err error
		pool, err = pgxpool.New(ctx, pgURL)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		store = NewPostgresStore(pool)
		led = ledger.NewService(ledger.NewPostgresStore(pool), true)
	} else {
		store = NewMemoryStore()
		led = ledger.NewService(ledger.NewMemoryStore(), true)
	}
	accounts := make([]string, 16)
	for i := range accounts {
		accounts[i] = fmt.Sprintf("vx_soak%028d", i)
		for _, asset := range []string{"ETH", "SOL", "USDT"} {
			amount, err := ledger.ParseAtomic("1000000000000000000000000000")
			if err != nil {
				t.Fatal(err)
			}
			key := fmt.Sprintf("soak-fund-%d-%s", i, asset)
			if _, _, err := led.SandboxCreditJournal(ctx, svcActor, accounts[i], asset, amount, key); err != nil {
				t.Fatal(err)
			}
		}
	}
	svc := NewService(store, led, []string{"ETHUSDT", "SOLUSDT"})
	symbols := []string{"ETHUSDT", "SOLUSDT"}

	storage := func() string {
		if pool != nil {
			var parts []string
			for _, table := range []string{
				"engine_commands", "engine_snapshots", "engine_snapshot_deltas",
				"orders", "trades", "engine_archived_events",
				"journals", "holds",
			} {
				var rows int64
				var bytes int64
				err := pool.QueryRow(ctx,
					"SELECT COUNT(*), pg_total_relation_size($1) FROM "+table, table).
					Scan(&rows, &bytes)
				if err != nil {
					parts = append(parts, table+"=err")
					continue
				}
				parts = append(parts, fmt.Sprintf("%s=%drows/%.1fMB", table, rows, float64(bytes)/1e6))
			}
			return strings.Join(parts, " ")
		}
		ms := store.(*MemoryStore)
		var parts []string
		for _, sym := range symbols {
			shard := ms.shard(sym)
			shard.mu.Lock()
			baseBytes := 0
			if shard.hasBase {
				baseBytes = len(shard.snapshot.State)
			}
			deltaBytes := 0
			for _, d := range shard.deltas {
				deltaBytes += len(d.Payload)
			}
			journal, nDeltas := len(shard.commands), len(shard.deltas)
			shard.mu.Unlock()
			archOrders, archTrades, archEvents := ms.archive.counts(sym)
			parts = append(parts, fmt.Sprintf("%s journal=%d base=%.1fMB deltas=%d/%.1fMB archived_orders=%d archived_trades=%d archived_events=%d",
				sym, journal, float64(baseBytes)/1e6,
				nDeltas, float64(deltaBytes)/1e6,
				archOrders, archTrades, archEvents))
		}
		return strings.Join(parts, " | ")
	}

	// Tracked resting sells available to cancel, per symbol (FIFO).
	resting := map[string][]string{}
	restingOwner := map[string]string{}
	placed := map[string]int{}
	firstOrder := map[string]*Order{}
	place := func(uid, symbol string, side Side, price int64, clientID string) *Order {
		o, _, err := svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
			Symbol: symbol, Side: side, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 10, ClientOrderID: clientID,
		})
		if err != nil {
			t.Fatalf("place %s %s: %v", symbol, clientID, err)
		}
		placed[symbol]++
		if firstOrder[symbol] == nil {
			firstOrder[symbol] = o
		}
		return o
	}

	var window []time.Duration
	windowStart := time.Now()
	soakStart := time.Now()
	var maxLat time.Duration
	sample := func(done int) {
		sorted := append([]time.Duration(nil), window...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		orders, trades, events := 0, 0, 0
		for _, sym := range symbols {
			if st := svc.liveState(sym); st != nil {
				orders += len(st.Orders)
				trades += len(st.Trades)
				events += len(st.Events)
			}
		}
		fmt.Printf("SOAK done=%d elapsed=%s window_cmds=%d window_rate=%.0f/s "+
			"p50=%s p95=%s p99=%s max=%s heap_alloc=%.0fMB heap_sys=%.0fMB rss=%.0fMB "+
			"goroutines=%d state_orders=%d state_trades=%d state_events=%d %s\n",
			done, time.Since(soakStart).Round(time.Millisecond), len(window),
			float64(len(window))/time.Since(windowStart).Seconds(),
			soakPercentile(sorted, 0.50).Round(time.Microsecond),
			soakPercentile(sorted, 0.95).Round(time.Microsecond),
			soakPercentile(sorted, 0.99).Round(time.Microsecond),
			maxLat.Round(time.Microsecond),
			float64(ms.HeapAlloc)/1e6, float64(ms.HeapSys)/1e6,
			float64(soakRSSBytes())/1e6, runtime.NumGoroutine(),
			orders, trades, events, storage())
		window = window[:0]
		windowStart = time.Now()
		maxLat = 0
	}

	for i := 0; i < commands; i++ {
		cycle := i / 10
		symbol := symbols[cycle%2]
		seller := accounts[cycle%8]
		buyer := accounts[8+cycle%8]
		start := time.Now()
		switch i % 10 {
		case 0, 6:
			price := int64(300100)
			if i%10 == 6 {
				price = 300200
			}
			o := place(seller, symbol, Sell, price, fmt.Sprintf("soak-%d", i))
			resting[symbol] = append(resting[symbol], o.ID)
			restingOwner[o.ID] = seller
		case 1, 8:
			place(seller, symbol, Sell, 300000, fmt.Sprintf("soak-%d", i))
		case 2, 9:
			place(buyer, symbol, Buy, 300000, fmt.Sprintf("soak-%d", i))
		case 3:
			place(buyer, symbol, Buy, 299900, fmt.Sprintf("soak-%d", i))
		case 4:
			place(accounts[(cycle+1)%8], symbol, Sell, 299900, fmt.Sprintf("soak-%d", i))
		case 5, 7:
			if len(resting[symbol]) > 0 {
				id := resting[symbol][0]
				resting[symbol] = resting[symbol][1:]
				if _, err := svc.CancelOrder(ctx, customer(restingOwner[id]), symbol, id); err != nil {
					t.Fatalf("cancel %s: %v", id, err)
				}
				delete(restingOwner, id)
			} else {
				o := place(seller, symbol, Sell, 300100, fmt.Sprintf("soak-%d", i))
				resting[symbol] = append(resting[symbol], o.ID)
				restingOwner[o.ID] = seller
			}
		}
		lat := time.Since(start)
		window = append(window, lat)
		if lat > maxLat {
			maxLat = lat
		}
		if (i+1)%sampleEvery == 0 || i+1 == commands {
			sample(i + 1)
		}
	}
	total := time.Since(soakStart)
	fmt.Printf("SOAK total commands=%d elapsed=%s rate=%.0f/s storage: %s\n",
		commands, total.Round(time.Millisecond),
		float64(commands)/total.Seconds(), storage())

	// Invariants: trial balance, non-negative balances, uncrossed book.
	rows, err := led.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if !r.Balanced {
			t.Fatalf("unbalanced trial balance: %+v", r)
		}
	}
	for _, uid := range accounts {
		bs, err := led.UserBalances(ctx, uid)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range bs {
			if b.Available.Sign() < 0 || b.Hold.Sign() < 0 {
				t.Fatalf("negative balance %s %+v", uid, b)
			}
		}
	}
	before := map[string]string{}
	for _, sym := range symbols {
		st := svc.liveState(sym)
		if st == nil {
			continue
		}
		before[sym] = soakStateHash(st)
		bids, asks := st.resting(Buy), st.resting(Sell)
		if len(bids) > 0 && len(asks) > 0 && bids[0].PriceTicks >= asks[0].PriceTicks {
			t.Fatalf("crossed book %s bid %d ask %d", sym, bids[0].PriceTicks, asks[0].PriceTicks)
		}
		fmt.Printf("SOAK invariant %s seq=%d hot_orders=%d hot_trades=%d hot_events=%d trade_base=%d event_base=%d resting_bid=%d resting_ask=%d hash=%s\n",
			sym, st.Seq, len(st.Orders), len(st.Trades), len(st.Events),
			st.TradeBase, st.EventBase,
			len(bids), len(asks), before[sym][:16])
		// V29 archive completeness: merged history must still
		// contain every placed order, and the first (archived)
		// order must answer detail queries.
		all, err := svc.Orders(ctx, sym, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(all) != placed[sym] {
			t.Fatalf("merged orders %s = %d, want placed %d", sym, len(all), placed[sym])
		}
		if first := firstOrder[sym]; first != nil {
			if _, err := svc.OrderByID(ctx, sym, first.OwnerUID, first.ID); err != nil {
				t.Fatalf("first order detail %s: %v", sym, err)
			}
		}
		fmt.Printf("SOAK archive %s merged_orders=%d placed=%d\n", sym, len(all), placed[sym])
	}

	// Restart recovery: fresh service on the same store + ledger.
	recoverStart := time.Now()
	svc2 := NewService(store, led, []string{"ETHUSDT", "SOLUSDT"})
	for _, sym := range symbols {
		if _, err := svc2.Depth(ctx, sym, 5); err != nil {
			t.Fatal(err)
		}
	}
	recoverElapsed := time.Since(recoverStart)
	for _, sym := range symbols {
		st := svc2.liveState(sym)
		if st == nil {
			continue
		}
		after := soakStateHash(st)
		if after != before[sym] {
			t.Fatalf("recovery hash mismatch %s: before %s after %s", sym, before[sym], after)
		}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Printf("SOAK recovery elapsed=%s heap_alloc=%.0fMB rss=%.0fMB goroutines=%d invariants=PASS\n",
		recoverElapsed.Round(time.Millisecond), float64(ms.HeapAlloc)/1e6,
		float64(soakRSSBytes())/1e6, runtime.NumGoroutine())
}
