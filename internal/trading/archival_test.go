package trading

// V29 hot-state history archival: terminal history beyond the hot
// window evicts at compaction; every history query (orders, detail,
// fills, own/recent trades, ticker, candles, events), client-id
// idempotency and cancel semantics must answer exactly as before
// eviction, across restart, and on a V28-format base.

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// archivalFixture drives crossing pairs past several compactions
// with small hot windows. Returns the service, store, ledger, the
// ancient resting order (active, must never evict), the first
// crossing pair, and counts.
func archivalFixture(t *testing.T) (*Service, *MemoryStore, *Order, *Order, int) {
	t.Helper()
	ctx := context.Background()
	store := NewMemoryStore()
	store.hotOrderWindow = 64
	store.hotTradeWindow = 16
	store.hotEventWindow = 16
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)

	ancient, _, err := svc.PlaceOrder(ctx, customer(uidA),
		limitSell("v29-ancient", 400000, 10))
	if err != nil {
		t.Fatal(err)
	}
	var firstSell *Order
	const pairs = 320
	for i := 0; i < pairs; i++ {
		sell, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v29-sell-%d", i), 300000, 10))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstSell = sell
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(uidB),
			limitBuy(fmt.Sprintf("v29-buy-%d", i), 300000, 10)); err != nil {
			t.Fatal(err)
		}
	}
	return svc, store, ancient, firstSell, pairs
}

func TestV29ArchivalEvictionAndQueries(t *testing.T) {
	ctx := context.Background()
	svc, store, ancient, firstSell, pairs := archivalFixture(t)

	st := svc.liveState("ETHUSDT")
	if st.TradeBase == 0 || st.EventBase == 0 {
		t.Fatalf("no archival happened: tradeBase=%d eventBase=%d", st.TradeBase, st.EventBase)
	}
	if len(st.Trades) > 16+snapshotEvery || len(st.Events) > 16+2*snapshotEvery {
		t.Fatalf("hot trades/events unbounded: %d/%d", len(st.Trades), len(st.Events))
	}
	archOrders, archTrades, archEvents := store.archive.counts("ETHUSDT")
	if archOrders == 0 || archTrades == 0 || archEvents == 0 {
		t.Fatalf("archive empty: orders=%d trades=%d events=%d", archOrders, archTrades, archEvents)
	}
	if store.archive.fallback {
		t.Fatal("memory archive fell back to in-memory slices; file archive expected")
	}
	// Ancient active order never evicts.
	if _, ok := st.Orders[ancient.ID]; !ok {
		t.Fatal("ancient resting order evicted from hot state")
	}
	// First crossing order is archived, not hot.
	if _, ok := st.Orders[firstSell.ID]; ok {
		t.Fatal("first sell still hot; expected eviction")
	}

	// Full history queries identical to pre-archival answers.
	orders, err := svc.Orders(ctx, "ETHUSDT", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := 1 + 2*pairs; len(orders) != want {
		t.Fatalf("Orders = %d, want %d", len(orders), want)
	}
	for i := 1; i < len(orders); i++ {
		if orders[i].Seq <= orders[i-1].Seq {
			t.Fatalf("Orders not placement order at %d", i)
		}
	}
	own, err := svc.Orders(ctx, "ETHUSDT", uidA)
	if err != nil || len(own) != 1+pairs {
		t.Fatalf("own Orders = %d err=%v, want %d", len(own), err, 1+pairs)
	}
	detail, err := svc.OrderByID(ctx, "ETHUSDT", uidA, firstSell.ID)
	if err != nil || detail.Status != OrderFilled || detail.FilledLots != 10 {
		t.Fatalf("archived detail %+v err=%v", detail, err)
	}
	if _, err := svc.OrderByID(ctx, "ETHUSDT", uidB, firstSell.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived detail wrong owner: %v, want ErrNotFound", err)
	}
	fills, err := svc.FillsForOrder(ctx, firstSell.ID)
	if err != nil || len(fills) != 1 || fills[0].MakerOrderID != firstSell.ID {
		t.Fatalf("archived fills %+v err=%v", fills, err)
	}
	ownTrades, err := svc.OwnTrades(ctx, "ETHUSDT", uidA, 100000)
	if err != nil || len(ownTrades) != pairs {
		t.Fatalf("OwnTrades = %d err=%v, want %d", len(ownTrades), err, pairs)
	}
	recent, _, err := svc.RecentTrades(ctx, "ETHUSDT", 100000)
	if err != nil || len(recent) != pairs {
		t.Fatalf("RecentTrades = %d err=%v, want %d", len(recent), err, pairs)
	}
	if recent[0].Seq <= recent[len(recent)-1].Seq {
		t.Fatal("RecentTrades not newest-first")
	}
	events, seq, err := svc.EventsAfter(ctx, "ETHUSDT", 0)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(events)) != st.eventTotal() || seq != st.Seq {
		t.Fatalf("EventsAfter = %d events seq=%d, want %d/%d",
			len(events), seq, st.eventTotal(), st.Seq)
	}
	ticker, err := svc.Ticker(ctx, "ETHUSDT")
	if err != nil || ticker.Trades24h != pairs {
		t.Fatalf("Ticker trades24h=%d err=%v, want %d", ticker.Trades24h, err, pairs)
	}
	candles, _, err := svc.Candles(ctx, "ETHUSDT", "1d", 10)
	if err != nil {
		t.Fatal(err)
	}
	candleTrades := 0
	for _, c := range candles {
		candleTrades += c.Trades
	}
	if candleTrades != pairs {
		t.Fatalf("Candles trades = %d, want %d", candleTrades, pairs)
	}

	// Idempotency survives eviction exactly: same payload replays
	// the archived order, different payload clashes.
	replay, replayed, err := svc.PlaceOrder(ctx, customer(uidA),
		limitSell("v29-sell-0", 300000, 10))
	if err != nil || !replayed || replay.ID != firstSell.ID {
		t.Fatalf("archived replay %+v replayed=%v err=%v", replay, replayed, err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
		limitSell("v29-sell-0", 300001, 10)); !errors.Is(err, ErrIdempotencyClash) {
		t.Fatalf("archived clash: %v, want ErrIdempotencyClash", err)
	}
	// Cancel semantics: archived own order = order-state error,
	// archived other-owner = not found, ancient active cancels.
	if _, err := svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", firstSell.ID); !errors.Is(err, ErrOrderState) {
		t.Fatalf("cancel archived: %v, want ErrOrderState", err)
	}
	if _, err := svc.CancelOrder(ctx, customer(uidB), "ETHUSDT", firstSell.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancel archived other owner: %v, want ErrNotFound", err)
	}
	if _, err := svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", ancient.ID); err != nil {
		t.Fatalf("cancel ancient resting: %v", err)
	}
}

func TestV29RestartAfterArchival(t *testing.T) {
	ctx := context.Background()
	svc, store, _, firstSell, pairs := archivalFixture(t)
	led := svc.ledger
	before := stateJSON(t, svc, "ETHUSDT")

	restarted := fundedOn(t, store, led)
	if got := stateJSON(t, restarted, "ETHUSDT"); got != before {
		t.Fatal("recovered hot state differs after archival")
	}
	orders, err := restarted.Orders(ctx, "ETHUSDT", "")
	if err != nil || len(orders) != 1+2*pairs {
		t.Fatalf("restarted Orders = %d err=%v", len(orders), err)
	}
	detail, err := restarted.OrderByID(ctx, "ETHUSDT", uidA, firstSell.ID)
	if err != nil || detail.Status != OrderFilled {
		t.Fatalf("restarted archived detail %+v err=%v", detail, err)
	}
	// Trading continues and archives further after restart.
	for i := 0; i < 300; i++ {
		if _, _, err := restarted.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v29-post-%d", i), 400000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	again := fundedOn(t, store, led)
	if got, want := stateJSON(t, again, "ETHUSDT"), stateJSON(t, restarted, "ETHUSDT"); got != want {
		t.Fatal("second recovery differs after post-archival trading")
	}
}

// Eviction undo: a failed durable write must restore hot state
// byte-identically (crash-mid-archival safety on the memory path;
// PostgreSQL archival is in the compaction transaction).
func TestV29EvictionUndo(t *testing.T) {
	svc, _, _, _, _ := archivalFixture(t)
	st := svc.liveState("ETHUSDT")
	before, err := st.marshal()
	if err != nil {
		t.Fatal(err)
	}
	ev := evictHistory(st, 0, 0, 0, st.tradeTotal(), st.eventTotal())
	if ev.empty() {
		t.Fatal("expected eviction with zero windows")
	}
	ev.undo(st)
	after, err := st.marshal()
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatal("eviction undo does not restore state byte-identically")
	}
}

// V28-format base (full history, no bases, no deltas) loads, then
// the first V29 compaction archives from it and reconstruction
// still equals live state.
func TestV29OldFormatBaseArchival(t *testing.T) {
	ctx := context.Background()
	// Build full-history state with archival effectively off.
	old := NewMemoryStore()
	old.hotOrderWindow = 1 << 40
	old.hotTradeWindow = 1 << 40
	old.hotEventWindow = 1 << 40
	led := fundedLedger(t)
	svc := fundedOn(t, old, led)
	var firstSell *Order
	for i := 0; i < 200; i++ {
		sell, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v29-old-sell-%d", i), 300000, 10))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstSell = sell
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(uidB),
			limitBuy(fmt.Sprintf("v29-old-buy-%d", i), 300000, 10)); err != nil {
			t.Fatal(err)
		}
	}
	live := stateJSON(t, svc, "ETHUSDT")
	seq := liveSeq(svc, "ETHUSDT")

	// V28 store: base snapshot only, journal retained.
	store := NewMemoryStore()
	store.hotOrderWindow = 64
	store.hotTradeWindow = 16
	store.hotEventWindow = 16
	oldMs := old.shard("ETHUSDT")
	oldMs.mu.Lock()
	cmds := append([]Command(nil), oldMs.commands...)
	oldMs.mu.Unlock()
	ms := store.shard("ETHUSDT")
	ms.mu.Lock()
	ms.commands = cmds
	ms.snapshot = Snapshot{Symbol: "ETHUSDT", Seq: seq, State: live,
		Checksum: checksum(live), UpdatedAt: svc.Now()}
	ms.hasBase = true
	ms.mu.Unlock()

	svc2 := fundedOn(t, store, led)
	if got := stateJSON(t, svc2, "ETHUSDT"); got != live {
		t.Fatal("recovery from V28 base differs")
	}
	// Drive past a compaction: archival evicts from the old base.
	for i := 0; liveSeq(svc2, "ETHUSDT") < seq+snapshotEvery; i++ {
		if _, _, err := svc2.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v29-old-post-%d", i), 400000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	st := svc2.liveState("ETHUSDT")
	if st.TradeBase == 0 {
		t.Fatal("no archival after V28 base load")
	}
	detail, err := svc2.OrderByID(ctx, "ETHUSDT", uidA, firstSell.ID)
	if err != nil || detail.Status != OrderFilled {
		t.Fatalf("archived-from-old-base detail %+v err=%v", detail, err)
	}
	snap, ok, err := store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok {
		t.Fatalf("load snapshot ok=%v err=%v", ok, err)
	}
	if snap.State != stateJSON(t, svc2, "ETHUSDT") {
		t.Fatal("old base + archival delta reconstruction differs")
	}
	restarted := fundedOn(t, store, led)
	if got, want := stateJSON(t, restarted, "ETHUSDT"), stateJSON(t, svc2, "ETHUSDT"); got != want {
		t.Fatal("recovery after old-base archival differs")
	}
}
