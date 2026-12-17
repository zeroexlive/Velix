package trading

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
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
