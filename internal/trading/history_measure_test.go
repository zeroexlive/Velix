package trading

// V31 history-query measurement harness (sandbox only).
//
// NOT part of the default test suite: runs only when
// VELIX_MEASURE=1 is set. Seeds the soak mix (see soak_test.go) to
// soak scale, then times the history/market-data query paths
// (order history, detail, fills, own/recent trades, ticker,
// candles, events) with allocation counts, so query scaling can be
// measured before/after a change on identical data volumes.
//
// Run (in-memory):
//
//	VELIX_MEASURE=1 VELIX_MEASURE_COMMANDS=200000 \
//	  go test ./internal/trading/ -run TestHistoryMeasure -v -timeout 30m
//
// Run (PostgreSQL, dedicated migrated DB):
//
//	VELIX_MEASURE=1 VELIX_MEASURE_COMMANDS=100000 \
//	VELIX_MEASURE_PG_URL=postgres://.../velix_soak \
//	  go test ./internal/trading/ -run TestHistoryMeasure -v -timeout 30m
//
// Sandbox measurements only; never production claims.

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/platform/compactindex"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/ledger"
)

func TestHistoryMeasure(t *testing.T) {
	if os.Getenv("VELIX_MEASURE") != "1" {
		t.Skip("measure harness: set VELIX_MEASURE=1 (see history_measure_test.go header)")
	}
	commands := soakEnvInt("VELIX_MEASURE_COMMANDS", 100000)
	ctx := context.Background()

	var store Store
	var led *ledger.Service
	var pool *pgxpool.Pool
	if pgURL := os.Getenv("VELIX_MEASURE_PG_URL"); pgURL != "" {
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
	resting := map[string][]string{}
	restingOwner := map[string]string{}
	var firstOrder, firstFilled *Order
	place := func(uid, symbol string, side Side, price int64, clientID string) *Order {
		o, _, err := svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
			Symbol: symbol, Side: side, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 10, ClientOrderID: clientID,
		})
		if err != nil {
			t.Fatalf("place %s %s: %v", symbol, clientID, err)
		}
		if symbol == "ETHUSDT" && firstOrder == nil {
			firstOrder = o
		}
		if symbol == "ETHUSDT" && firstFilled == nil && o.FilledLots > 0 {
			cp := *o
			firstFilled = &cp
		}
		return o
	}
	seedStart := time.Now()
	for i := 0; i < commands; i++ {
		cycle := i / 10
		symbol := symbols[cycle%2]
		seller := accounts[cycle%8]
		buyer := accounts[8+cycle%8]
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
	}
	seedElapsed := time.Since(seedStart)
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	st := svc.states["ETHUSDT"]
	fmt.Printf("MEASURE seeded commands=%d elapsed=%s rate=%.0f/s heap_alloc=%.0fMB rss=%.0fMB "+
		"eth_seq=%d hot_orders=%d hot_trades=%d hot_events=%d trade_base=%d event_base=%d\n",
		commands, seedElapsed.Round(time.Millisecond),
		float64(commands)/seedElapsed.Seconds(),
		float64(ms.HeapAlloc)/1e6, float64(soakRSSBytes())/1e6,
		st.Seq, len(st.Orders), len(st.Trades), len(st.Events), st.TradeBase, st.EventBase)
	if pool != nil {
		for _, table := range []string{
			"orders", "trades", "market_data_events", "engine_archived_events",
			"engine_commands", "engine_snapshots", "engine_snapshot_deltas",
		} {
			var rows, bytes int64
			err := pool.QueryRow(ctx,
				"SELECT COUNT(*), pg_total_relation_size($1) FROM "+table, table).
				Scan(&rows, &bytes)
			if err != nil {
				fmt.Printf("MEASURE table %s err=%v\n", table, err)
				continue
			}
			fmt.Printf("MEASURE table %s rows=%d size=%.1fMB\n", table, rows, float64(bytes)/1e6)
		}
	} else {
		memStore := store.(*MemoryStore)
		memStore.mu.Lock()
		for _, sym := range symbols {
			ao, at, ae := memStore.archive.counts(sym)
			fmt.Printf("MEASURE archive %s orders=%d trades=%d events=%d\n", sym, ao, at, ae)
		}
		memStore.mu.Unlock()
	}

	owner := accounts[0]
	tip := st.Seq
	measure := func(name string, runs int, fn func() (int, error)) {
		// Warm once, then time.
		n, err := fn()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		for i := 0; i < runs; i++ {
			if _, err := fn(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		fmt.Printf("MEASURE query %-28s results=%-7d runs=%-3d avg=%-12s alloc/op=%.0fKB\n",
			name, n, runs, (elapsed / time.Duration(runs)).Round(time.Microsecond),
			float64(after.TotalAlloc-before.TotalAlloc)/float64(runs)/1024)
	}
	measure("orders_owner", 20, func() (int, error) {
		out, err := svc.Orders(ctx, "ETHUSDT", owner)
		return len(out), err
	})
	measure("orders_all", 10, func() (int, error) {
		out, err := svc.Orders(ctx, "ETHUSDT", "")
		return len(out), err
	})
	measure("history_page50_handler", 20, func() (int, error) {
		// Handler-equivalent: full owner history, sort newest
		// first, slice first page of 50.
		out, err := svc.Orders(ctx, "ETHUSDT", owner)
		if err != nil {
			return 0, err
		}
		sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
		if len(out) > 50 {
			out = out[:50]
		}
		return len(out), nil
	})
	measure("orders_page50", 20, func() (int, error) {
		out, _, err := svc.OrdersPage(ctx, "ETHUSDT", owner, "", time.Time{}, time.Time{}, 50, 0)
		return len(out), err
	})
	measure("orders_page50_filled", 20, func() (int, error) {
		out, _, err := svc.OrdersPage(ctx, "ETHUSDT", owner, "filled", time.Time{}, time.Time{}, 50, 0)
		return len(out), err
	})
	measure("order_detail_archived", 50, func() (int, error) {
		_, err := svc.OrderByID(ctx, "ETHUSDT", firstOrder.OwnerUID, firstOrder.ID)
		return 1, err
	})
	measure("own_trades_50", 20, func() (int, error) {
		out, err := svc.OwnTrades(ctx, "ETHUSDT", owner, 50)
		return len(out), err
	})
	measure("own_trades_100000", 5, func() (int, error) {
		out, err := svc.OwnTrades(ctx, "ETHUSDT", owner, 100000)
		return len(out), err
	})
	measure("recent_trades_50", 20, func() (int, error) {
		out, _, err := svc.RecentTrades(ctx, "ETHUSDT", 50)
		return len(out), err
	})
	if firstFilled != nil {
		measure("fills_archived_order", 20, func() (int, error) {
			out, err := svc.FillsForOrder(ctx, firstFilled.ID)
			return len(out), err
		})
	}
	measure("ticker", 20, func() (int, error) {
		tk, err := svc.Ticker(ctx, "ETHUSDT")
		return tk.Trades24h, err
	})
	measure("candles_1m_100", 10, func() (int, error) {
		out, _, err := svc.Candles(ctx, "ETHUSDT", "1m", 100)
		return len(out), err
	})
	measure("candles_1d_100", 10, func() (int, error) {
		out, _, err := svc.Candles(ctx, "ETHUSDT", "1d", 100)
		return len(out), err
	})
	measure("events_after_tip-1000", 20, func() (int, error) {
		out, _, err := svc.EventsAfter(ctx, "ETHUSDT", tip-1000)
		return len(out), err
	})
	measure("events_after_0", 3, func() (int, error) {
		out, _, err := svc.EventsAfter(ctx, "ETHUSDT", 0)
		return len(out), err
	})
}

// TestArchiveIndexMeasure reports heap bytes per archive index
// entry for the memory-store index shapes (V31).
func TestArchiveIndexMeasure(t *testing.T) {
	if os.Getenv("VELIX_MEASURE") != "1" {
		t.Skip("measure harness: set VELIX_MEASURE=1")
	}
	const n = 200000
	heap := func() uint64 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return ms.HeapAlloc
	}
	base := heap()
	orders := make(map[string]int64, n)
	client := make(map[string]int64, n)
	for i := 0; i < n; i++ {
		id := orderIDFor(fmt.Sprintf("vx_soak%028d", i%16), fmt.Sprintf("soak-%d", i))
		orders[id] = int64(i) * 512
		client[fmt.Sprintf("vx_soak%028d|soak-%d", i%16, i)] = int64(i) * 512
	}
	used := heap() - base
	fmt.Printf("MEASURE index trading orders+client maps entries=%d heap=%.1fMB bytes/order=%.0f\n",
		n, float64(used)/1e6, float64(used)/n)
	runtime.KeepAlive(orders)
	runtime.KeepAlive(client)

	base = heap()
	journals := make(map[string]int64, n)
	holds := make(map[string]int64, n)
	holdJrn := make(map[string]int64, n)
	idem := make(map[string]int64, n)
	published := make(map[string]bool, n)
	for i := 0; i < n; i++ {
		journals[fmt.Sprintf("jrn_%032d", i)] = int64(i) * 512
		holds[fmt.Sprintf("hld_%032d", i)] = int64(i) * 512
		holdJrn[fmt.Sprintf("jrn_%032d", i)] = int64(i) * 512
		idem[fmt.Sprintf("order-hold:ord_%032d", i)] = int64(i) * 512
		published[fmt.Sprintf("jrn_%032d", i)] = true
	}
	used = heap() - base
	fmt.Printf("MEASURE index ledger 5 maps entries=%d heap=%.1fMB bytes/record-set=%.0f\n",
		n, float64(used)/1e6, float64(used)/n)
	// V31 compact indexes, same entry counts.
	base = heap()
	var orderIx, clientIx, ownerIx compactindex.Index
	for i := 0; i < n; i++ {
		id := orderIDFor(fmt.Sprintf("vx_soak%028d", i%16), fmt.Sprintf("soak-%d", i))
		orderIx.Add(id, int64(i)*512)
		clientIx.Add(fmt.Sprintf("vx_soak%028d|soak-%d", i%16, i), int64(i)*512)
		ownerIx.Add(fmt.Sprintf("vx_soak%028d", i%16), int64(i)*512)
	}
	used = heap() - base
	fmt.Printf("MEASURE index compact trading 3 indexes entries=%d heap=%.1fMB bytes/order=%.0f\n",
		n, float64(used)/1e6, float64(used)/n)
	runtime.KeepAlive(orderIx)
	runtime.KeepAlive(clientIx)
	runtime.KeepAlive(ownerIx)

	base = heap()
	var jIx, hIx, hjIx, idemIx compactindex.Index
	for i := 0; i < n; i++ {
		jIx.Add(fmt.Sprintf("jrn_%032d", i), int64(i)*512)
		hIx.Add(fmt.Sprintf("hld_%032d", i), int64(i)*512)
		hjIx.Add(fmt.Sprintf("jrn_%032d", i), int64(i)*512)
		idemIx.Add(fmt.Sprintf("order-hold:ord_%032d", i), int64(i)*512)
	}
	used = heap() - base
	fmt.Printf("MEASURE index compact ledger 4 indexes entries=%d heap=%.1fMB bytes/record-set=%.0f\n",
		n, float64(used)/1e6, float64(used)/n)
	runtime.KeepAlive(jIx)
	runtime.KeepAlive(hIx)
	runtime.KeepAlive(hjIx)
	runtime.KeepAlive(idemIx)

	runtime.KeepAlive(journals)
	runtime.KeepAlive(holds)
	runtime.KeepAlive(holdJrn)
	runtime.KeepAlive(idem)
	runtime.KeepAlive(published)
}
