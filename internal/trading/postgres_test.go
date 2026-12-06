package trading

import (
	"context"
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
