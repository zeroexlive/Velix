package trading

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// Live PostgreSQL gate: runs in CI with VELIX_TEST_DATABASE_URL set
// (postgres service + migrations applied twice); skips locally.
func TestPostgresTradingStore(t *testing.T) {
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
	store := NewPostgresStore(pool)
	epoch, err := store.ClaimWriter(ctx, "ETHUSDT", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	st := newEngineState("ETHUSDT")
	if err := store.SaveState(ctx, "ETHUSDT", epoch, st, svcNow()); err != nil {
		t.Fatal(err)
	}
	snap, ok, err := store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok || snap.Seq != 0 {
		t.Fatalf("snapshot %+v ok=%v %v", snap, ok, err)
	}
	if err := store.SaveState(ctx, "ETHUSDT", epoch+99, st, svcNow()); err == nil {
		t.Fatal("stale epoch save accepted")
	}
}

// V27: compaction writes a delta segment row (not a full snapshot),
// LoadSnapshot reconstructs base+chain, and a tampered segment is
// rejected. Uses SOLUSDT so it cannot disturb the ETHUSDT test.
func TestPostgresSnapshotDelta(t *testing.T) {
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
	for _, q := range []string{
		`DELETE FROM engine_snapshot_deltas WHERE symbol='SOLUSDT'`,
		`DELETE FROM engine_snapshots WHERE symbol='SOLUSDT'`,
		`DELETE FROM orders WHERE symbol='SOLUSDT'`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(pool)
	epoch, err := store.ClaimWriter(ctx, "SOLUSDT", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	st := newEngineState("SOLUSDT")
	if err := store.SaveState(ctx, "SOLUSDT", epoch, st, svcNow()); err != nil {
		t.Fatal(err)
	}
	now := svcNow()
	for i := 0; i < 300; i++ {
		st.addOrder(&Order{
			ID: orderIDFor(uidA, clientID(i)), ClientOrderID: clientID(i),
			OwnerUID: uidA, Symbol: "SOLUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 100000 + int64(i), QtyLots: 10, Status: OrderOpen,
			Seq: int64(i + 1), CreatedAt: now, UpdatedAt: now,
		})
		st.ClientIndex[uidA+"|"+clientID(i)] = orderIDFor(uidA, clientID(i))
	}
	st.Seq = 300
	if err := store.SaveState(ctx, "SOLUSDT", epoch, st, now); err != nil {
		t.Fatal(err)
	}
	var deltas int
	var baseSeq int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM engine_snapshot_deltas WHERE symbol='SOLUSDT'`).Scan(&deltas); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT seq FROM engine_snapshots WHERE symbol='SOLUSDT'`).Scan(&baseSeq); err != nil {
		t.Fatal(err)
	}
	if deltas != 1 || baseSeq != 0 {
		t.Fatalf("deltas %d base seq %d, want 1 delta on base 0", deltas, baseSeq)
	}
	// Read-model rows were upserted for the dirty orders.
	var orderRows int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE symbol='SOLUSDT'`).Scan(&orderRows); err != nil {
		t.Fatal(err)
	}
	if orderRows != 300 {
		t.Fatalf("order read-model rows %d, want 300", orderRows)
	}
	live, err := st.marshal()
	if err != nil {
		t.Fatal(err)
	}
	// Fresh store (restart): reconstruction from base + delta.
	store2 := NewPostgresStore(pool)
	if _, err := store2.ClaimWriter(ctx, "SOLUSDT", "test-token-2"); err != nil {
		t.Fatal(err)
	}
	snap, ok, err := store2.LoadSnapshot(ctx, "SOLUSDT")
	if err != nil || !ok || snap.Seq != 300 || snap.State != live {
		t.Fatalf("delta reconstruction ok=%v seq=%d equal=%v err=%v", ok, snap.Seq, snap.State == live, err)
	}
	// Tampered segment rejected.
	if _, err := pool.Exec(ctx, `UPDATE engine_snapshot_deltas
		SET payload='{"v":1,"symbol":"SOLUSDT","seq":300,"prev_seq":0}'::jsonb
		WHERE symbol='SOLUSDT'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store2.LoadSnapshot(ctx, "SOLUSDT"); err == nil {
		t.Fatal("tampered delta accepted")
	}
}

func clientID(i int) string { return fmt.Sprintf("v27-pg-%d", i) }

// V29 live PostgreSQL archival: eviction writes client_hash, trade
// ordinals and archived events in the compaction transaction;
// history queries merge read models + hot; restart recovers
// byte-identical hot state. Uses SOLUSDT, cleaned first.
func TestPostgresArchival(t *testing.T) {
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
	for _, q := range []string{
		`DELETE FROM engine_snapshot_deltas WHERE symbol='SOLUSDT'`,
		`DELETE FROM engine_snapshots WHERE symbol='SOLUSDT'`,
		`DELETE FROM engine_archived_events WHERE symbol='SOLUSDT'`,
		`DELETE FROM engine_commands WHERE symbol='SOLUSDT'`,
		`DELETE FROM trades WHERE symbol='SOLUSDT'`,
		`DELETE FROM orders WHERE symbol='SOLUSDT'`,
		`UPDATE engine_writers SET journal_floor=0 WHERE symbol='SOLUSDT'`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// Leave SOLUSDT clean for the other PG tests (suite order).
	defer func() {
		for _, q := range []string{
			`DELETE FROM engine_snapshot_deltas WHERE symbol='SOLUSDT'`,
			`DELETE FROM engine_snapshots WHERE symbol='SOLUSDT'`,
			`DELETE FROM engine_archived_events WHERE symbol='SOLUSDT'`,
			`DELETE FROM engine_commands WHERE symbol='SOLUSDT'`,
			`DELETE FROM trades WHERE symbol='SOLUSDT'`,
			`DELETE FROM orders WHERE symbol='SOLUSDT'`,
			`UPDATE engine_writers SET journal_floor=0 WHERE symbol='SOLUSDT'`,
		} {
			_, _ = pool.Exec(ctx, q)
		}
	}()
	store := NewPostgresStore(pool)
	store.hotOrderWindow = 64
	store.hotTradeWindow = 16
	store.hotEventWindow = 16
	// PG ledger too: trade read-model rows FK to journals(id).
	led := ledger.NewService(ledger.NewPostgresStore(pool), true)
	for _, credit := range []struct{ uid, asset, amt, key string }{
		{uidA, "SOL", "1000000000000000000000", "v29-pg-a-sol"},
		{uidB, "USDT", "1000000000000000000000000", "v29-pg-b-usdt"},
	} {
		amount, err := ledger.ParseAtomic(credit.amt)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, credit.uid, credit.asset, amount, credit.key); err != nil {
			t.Fatal(err)
		}
	}
	svc := fundedOn(t, store, led)
	sellReq := func(client string) PlaceRequest {
		return PlaceRequest{Symbol: "SOLUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 10000, QtyLots: 10, ClientOrderID: client}
	}
	buyReq := func(client string) PlaceRequest {
		return PlaceRequest{Symbol: "SOLUSDT", Side: Buy, Type: Limit, TIF: GTC,
			PriceTicks: 10000, QtyLots: 10, ClientOrderID: client}
	}
	var firstSell *Order
	const pairs = 320
	for i := 0; i < pairs; i++ {
		sell, _, err := svc.PlaceOrder(ctx, customer(uidA), sellReq(fmt.Sprintf("v29-pg-sell-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstSell = sell
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(uidB), buyReq(fmt.Sprintf("v29-pg-buy-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	st := svc.liveState("SOLUSDT")
	if st.TradeBase == 0 || st.EventBase == 0 {
		t.Fatalf("no PG archival: tradeBase=%d eventBase=%d", st.TradeBase, st.EventBase)
	}
	if _, ok := st.Orders[firstSell.ID]; ok {
		t.Fatal("first sell still hot on PG; expected eviction")
	}
	// Archive rows: client_hash + ordinal + archived events.
	var clientHash string
	if err := pool.QueryRow(ctx, `SELECT client_hash FROM orders WHERE id=$1`,
		firstSell.ID).Scan(&clientHash); err != nil || clientHash == "" {
		t.Fatalf("archived client_hash %q err=%v", clientHash, err)
	}
	var archivedEvents, ordinalTrades int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM engine_archived_events WHERE symbol='SOLUSDT'`).
		Scan(&archivedEvents); err != nil || archivedEvents != st.EventBase {
		t.Fatalf("archived events %d err=%v, want %d", archivedEvents, err, st.EventBase)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM trades WHERE symbol='SOLUSDT' AND ordinal IS NOT NULL AND ordinal<$1`,
		st.TradeBase).Scan(&ordinalTrades); err != nil || ordinalTrades != st.TradeBase {
		t.Fatalf("archived ordinal trades %d err=%v, want %d", ordinalTrades, err, st.TradeBase)
	}
	// Merged history queries.
	orders, err := svc.Orders(ctx, "SOLUSDT", "")
	if err != nil || len(orders) != 2*pairs {
		t.Fatalf("PG Orders = %d err=%v, want %d", len(orders), err, 2*pairs)
	}
	detail, err := svc.OrderByID(ctx, "SOLUSDT", uidA, firstSell.ID)
	if err != nil || detail.Status != OrderFilled {
		t.Fatalf("PG archived detail %+v err=%v", detail, err)
	}
	ownTrades, err := svc.OwnTrades(ctx, "SOLUSDT", uidA, 100000)
	if err != nil || len(ownTrades) != pairs {
		t.Fatalf("PG OwnTrades = %d err=%v, want %d", len(ownTrades), err, pairs)
	}
	events, _, err := svc.EventsAfter(ctx, "SOLUSDT", 0)
	if err != nil || int64(len(events)) != st.eventTotal() {
		t.Fatalf("PG EventsAfter = %d err=%v, want %d", len(events), err, st.eventTotal())
	}
	// Idempotency via archived hash.
	replay, replayed, err := svc.PlaceOrder(ctx, customer(uidA), sellReq("v29-pg-sell-0"))
	if err != nil || !replayed || replay.ID != firstSell.ID {
		t.Fatalf("PG archived replay %+v replayed=%v err=%v", replay, replayed, err)
	}
	// Restart recovery byte-identical + archived detail still served.
	before := stateJSON(t, svc, "SOLUSDT")
	restarted := fundedOn(t, store, led)
	if got := stateJSON(t, restarted, "SOLUSDT"); got != before {
		t.Fatal("PG recovered hot state differs after archival")
	}
	if _, err := restarted.OrderByID(ctx, "SOLUSDT", uidA, firstSell.ID); err != nil {
		t.Fatalf("PG restarted archived detail: %v", err)
	}
}
