package trading

// V31 history query scaling: indexed/aggregate archive queries
// must return exactly what the pre-V31 merge paths returned,
// across archived+hot mixes, page edges, filters and limits.

import (
	"context"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// assertHistoryEquivalence checks every V31 query path against
// brute-force expectations derived from the full merged history.
func assertHistoryEquivalence(t *testing.T, svc *Service, symbol string, firstSell *Order) {
	t.Helper()
	ctx := context.Background()

	allTrades, _, err := svc.RecentTrades(ctx, symbol, 100000)
	if err != nil {
		t.Fatal(err)
	}
	chronological := append([]Trade(nil), allTrades...)
	for i, j := 0, len(chronological)-1; i < j; i, j = i+1, j-1 {
		chronological[i], chronological[j] = chronological[j], chronological[i]
	}

	// Candles: every interval, limits incl. page edges.
	for interval, dur := range candleIntervals {
		type agg struct {
			open, high, low, close int64
			vol                    ledger.Amount
			trades                 int
		}
		buckets := map[int64]*agg{}
		var keys []int64
		for _, tr := range chronological {
			key := tr.CreatedAt.UTC().Truncate(dur).Unix()
			b := buckets[key]
			if b == nil {
				b = &agg{open: tr.PriceTicks, high: tr.PriceTicks, low: tr.PriceTicks, vol: ledger.Zero()}
				buckets[key] = b
				keys = append(keys, key)
			}
			if tr.PriceTicks > b.high {
				b.high = tr.PriceTicks
			}
			if tr.PriceTicks < b.low {
				b.low = tr.PriceTicks
			}
			b.close = tr.PriceTicks
			b.vol = b.vol.Add(tr.BaseAmount)
			b.trades++
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		m, _ := svc.Market(symbol)
		for _, limit := range []int{0, 1, 2, 100} {
			got, _, err := svc.Candles(ctx, symbol, interval, limit)
			if err != nil {
				t.Fatalf("candles %s limit %d: %v", interval, limit, err)
			}
			wantKeys := keys
			if limit > 0 && len(wantKeys) > limit {
				wantKeys = wantKeys[len(wantKeys)-limit:]
			}
			if len(got) != len(wantKeys) {
				t.Fatalf("candles %s limit %d: %d buckets want %d", interval, limit, len(got), len(wantKeys))
			}
			for i, key := range wantKeys {
				b := buckets[key]
				g := got[i]
				if g.OpenTime.Unix() != key || g.Open != m.PriceDecimal(b.open) ||
					g.High != m.PriceDecimal(b.high) || g.Low != m.PriceDecimal(b.low) ||
					g.Close != m.PriceDecimal(b.close) || g.Trades != b.trades ||
					g.VolumeBase != formatAtomic(b.vol, m.baseDecimals()) {
					t.Fatalf("candles %s limit %d bucket %d: got %+v want key=%d agg=%+v",
						interval, limit, i, g, key, b)
				}
			}
		}
	}

	// Ticker vs brute force (all fixture trades are within 24h).
	tk, err := svc.Ticker(ctx, symbol)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := svc.Market(symbol)
	if tk.Trades24h != len(chronological) {
		t.Fatalf("ticker trades24h %d want %d", tk.Trades24h, len(chronological))
	}
	if len(chronological) > 0 {
		first := chronological[0].PriceTicks
		last := chronological[len(chronological)-1].PriceTicks
		high, low := first, first
		volBase, volQuote := ledger.Zero(), ledger.Zero()
		for _, tr := range chronological {
			if tr.PriceTicks > high {
				high = tr.PriceTicks
			}
			if tr.PriceTicks < low {
				low = tr.PriceTicks
			}
			volBase = volBase.Add(tr.BaseAmount)
			volQuote = volQuote.Add(tr.QuoteAmount)
		}
		if tk.High24h != m.PriceDecimal(high) || tk.Low24h != m.PriceDecimal(low) ||
			tk.LastTrade != m.PriceDecimal(last) ||
			tk.VolumeBase24h != formatAtomic(volBase, m.baseDecimals()) ||
			tk.VolumeQuote24h != formatAtomic(volQuote, m.quoteDecimals()) {
			t.Fatalf("ticker mismatch: %+v", tk)
		}
		wantChange := (last - first) * 10000 / first
		if tk.Change24hBps == nil || *tk.Change24hBps != wantChange {
			t.Fatalf("ticker change %v want %d", tk.Change24hBps, wantChange)
		}
	}

	// Fills for the archived first sell.
	fills, err := svc.FillsForOrder(ctx, firstSell.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wantFills []Trade
	for _, tr := range allTrades { // newest first
		if tr.MakerOrderID == firstSell.ID || tr.TakerOrderID == firstSell.ID {
			wantFills = append(wantFills, tr)
		}
	}
	if len(fills) != len(wantFills) || len(fills) == 0 {
		t.Fatalf("fills %d want %d", len(fills), len(wantFills))
	}
	for i := range fills {
		if fills[i].ID != wantFills[i].ID {
			t.Fatalf("fill %d %s want %s", i, fills[i].ID, wantFills[i].ID)
		}
	}

	// Own/recent trades at several limits vs brute force.
	for _, limit := range []int{1, 5, 50, 100000} {
		own, err := svc.OwnTrades(ctx, symbol, uidA, limit)
		if err != nil {
			t.Fatal(err)
		}
		var want []Trade
		for _, tr := range allTrades {
			if tr.BuyerUID == uidA || tr.SellerUID == uidA {
				want = append(want, tr)
			}
		}
		if len(want) > limit {
			want = want[:limit]
		}
		if len(own) != len(want) {
			t.Fatalf("own trades limit %d: %d want %d", limit, len(own), len(want))
		}
		for i := range own {
			if own[i].ID != want[i].ID {
				t.Fatalf("own trades limit %d [%d] %s want %s", limit, i, own[i].ID, want[i].ID)
			}
		}
		recent, _, err := svc.RecentTrades(ctx, symbol, limit)
		if err != nil {
			t.Fatal(err)
		}
		wantRecent := allTrades
		if len(wantRecent) > limit {
			wantRecent = wantRecent[:limit]
		}
		if len(recent) != len(wantRecent) {
			t.Fatalf("recent limit %d: %d want %d", limit, len(recent), len(wantRecent))
		}
		for i := range recent {
			if recent[i].ID != wantRecent[i].ID {
				t.Fatalf("recent limit %d [%d] %s want %s", limit, i, recent[i].ID, wantRecent[i].ID)
			}
		}
	}

	// OrdersPage vs full-history filter/sort/slice, incl. filters
	// and offsets past the end.
	allOrders, err := svc.Orders(ctx, symbol, uidA)
	if err != nil {
		t.Fatal(err)
	}
	pageWant := func(status string, from, to time.Time) []*Order {
		var out []*Order
		for _, o := range allOrders {
			if status != "" && string(o.Status) != status {
				continue
			}
			if !from.IsZero() && o.CreatedAt.Before(from) {
				continue
			}
			if !to.IsZero() && o.CreatedAt.After(to) {
				continue
			}
			out = append(out, o)
		}
		sort.Slice(out, func(i, j int) bool {
			if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
				return out[i].CreatedAt.After(out[j].CreatedAt)
			}
			return out[i].ID > out[j].ID
		})
		return out
	}
	mid := allOrders[len(allOrders)/2].CreatedAt
	for _, tc := range []struct {
		status   string
		from, to time.Time
	}{
		{"", time.Time{}, time.Time{}},
		{"filled", time.Time{}, time.Time{}},
		{"open", time.Time{}, time.Time{}},
		{"", mid, time.Time{}},
		{"", time.Time{}, mid},
		{"filled", mid, time.Time{}},
	} {
		want := pageWant(tc.status, tc.from, tc.to)
		for _, offset := range []int{0, 1, 49, 50, len(want), len(want) + 10} {
			page, hasMore, err := svc.OrdersPage(ctx, symbol, uidA, tc.status, tc.from, tc.to, 50, offset)
			if err != nil {
				t.Fatalf("orders page %+v offset %d: %v", tc, offset, err)
			}
			wantPage := want
			if offset > len(wantPage) {
				wantPage = nil
			} else {
				wantPage = wantPage[offset:]
				if len(wantPage) > 50 {
					wantPage = wantPage[:50]
				}
			}
			if len(page) != len(wantPage) {
				t.Fatalf("orders page %+v offset %d: %d want %d", tc, offset, len(page), len(wantPage))
			}
			for i := range page {
				if page[i].ID != wantPage[i].ID {
					t.Fatalf("orders page %+v offset %d [%d] %s want %s",
						tc, offset, i, page[i].ID, wantPage[i].ID)
				}
			}
			if wantMore := offset+50 < len(want); hasMore != wantMore {
				t.Fatalf("orders page %+v offset %d hasMore %v want %v", tc, offset, hasMore, wantMore)
			}
		}
	}

	// EventsAfter slices of the full event list.
	allEvents, tip, err := svc.EventsAfter(ctx, symbol, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, after := range []int64{0, 1, tip / 2, tip - 1, tip, tip + 100} {
		got, _, err := svc.EventsAfter(ctx, symbol, after)
		if err != nil {
			t.Fatal(err)
		}
		var want []Event
		for _, e := range allEvents {
			if e.Seq > after {
				want = append(want, e)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("events after %d: %d want %d", after, len(got), len(want))
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("events after %d [%d] %+v want %+v", after, i, got[i], want[i])
			}
		}
	}
}

func TestV31HistoryScalingMemory(t *testing.T) {
	svc, _, _, firstSell, _ := archivalFixture(t)
	assertHistoryEquivalence(t, svc, "ETHUSDT", firstSell)
}

func TestV31HistoryScalingPostgres(t *testing.T) {
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; live PostgreSQL gate runs in CI")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// Dedicated runtime-created market: resetting a modelled
	// symbol's seq would reuse trade ids and collide with the
	// append-only ledger's trade-settle idempotency keys from
	// other PG tests sharing the symbol.
	const symbol = "BNBUSDT"
	clean := func() {
		for _, q := range []string{
			`DELETE FROM engine_snapshot_deltas WHERE symbol='BNBUSDT'`,
			`DELETE FROM engine_snapshots WHERE symbol='BNBUSDT'`,
			`DELETE FROM engine_archived_events WHERE symbol='BNBUSDT'`,
			`DELETE FROM engine_commands WHERE symbol='BNBUSDT'`,
			`DELETE FROM trades WHERE symbol='BNBUSDT'`,
			`DELETE FROM orders WHERE symbol='BNBUSDT'`,
			`UPDATE engine_writers SET journal_floor=0 WHERE symbol='BNBUSDT'`,
		} {
			_, _ = pool.Exec(ctx, q)
		}
	}
	clean()
	defer clean()
	store := NewPostgresStore(pool)
	store.hotOrderWindow = 64
	store.hotTradeWindow = 16
	store.hotEventWindow = 16
	led := ledger.NewService(ledger.NewPostgresStore(pool), true)
	for _, credit := range []struct{ uid, asset, amt, key string }{
		{uidA, "BNB", "1000000000000000000000", "v31-pg-a-bnb"},
		{uidB, "USDT", "1000000000000000000000000", "v31-pg-b-usdt"},
	} {
		amount, err := ledger.ParseAtomic(credit.amt)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, credit.uid, credit.asset, amount, credit.key); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(store, led, []string{symbol})
	if err := svc.LoadMarkets(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Market(symbol); err != nil {
		if _, err := svc.CreateMarket(ctx, Market{
			Symbol: symbol, BaseAsset: "BNB", QuoteAsset: "USDT",
			TickAtomic: "10000000000000000", LotAtomic: "1000000000000000",
			MinNotional: "10000000000000000000", FeeSchedule: "v1",
			MakerFeeBps: 10, TakerFeeBps: 20,
		}); err != nil {
			t.Fatal(err)
		}
	}
	var firstSell *Order
	// Vary prices so candle/ticker aggregates are non-trivial.
	for i := 0; i < 320; i++ {
		price := int64(10000 + (i%7)*10)
		sell, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: symbol, Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 100, ClientOrderID: fmt.Sprintf("v31-pg-sell-%d", i),
		})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstSell = sell
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
			Symbol: symbol, Side: Buy, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 100, ClientOrderID: fmt.Sprintf("v31-pg-buy-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	st := svc.liveState(symbol)
	if st.TradeBase == 0 {
		t.Fatal("no PG archival happened")
	}
	assertHistoryEquivalence(t, svc, symbol, firstSell)
	// market_data_events retired (migration 0030).
	var exists bool
	if err := pool.QueryRow(ctx,
		`SELECT to_regclass('market_data_events') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("market_data_events still exists after migration 0030")
	}
}
