package ledger

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPostgresConcurrentConservation is the Phase 2 gate against real
// PostgreSQL. It runs only when VELIX_TEST_DATABASE_URL is set (CI
// postgres service / local compose); migrations must already be applied.
// Locally on the cell there is no PostgreSQL, so this is honestly skipped
// there and verified in CI once the workflow runs.
func TestPostgresConcurrentConservation(t *testing.T) {
	dsn := os.Getenv("VELIX_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; PG conservation gate runs in CI/compose")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := NewService(NewPostgresStore(pool), true)
	uid := "vx_pggggggggggggggggggggggggggggggg"
	// Unique-ish keys per run via journal count would collide on rerun;
	// use fixed keys and accept replay semantics.
	if _, _, err := s.SandboxCreditJournal(ctx, svcActor, uid, "USDT", FromInt(1000), "pg-credit-1"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, _, err := s.PlaceHold(ctx, svcActor, uid, "USDT", FromInt(100), "pg-race",
				fmt.Sprintf("pg-hold-%d", i)); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	// First run: exactly 10 succeed. Reruns replay the same keys, so
	// success may be 10 (replays) with balances unchanged.
	if success != 10 {
		t.Fatalf("expected 10 successful/replayed holds, got %d", success)
	}
	b := balanceOf(t, s, uid, "USDT")
	if b.Available.String() != "0" || b.Hold.String() != "1000" {
		t.Fatalf("PG final balance %+v", b)
	}
	assertConservation(t, s)
	// Append-only: direct journal update must fail.
	if _, err := pool.Exec(ctx, `UPDATE journals SET reason='tamper' WHERE operation='sandbox_credit'`); err == nil {
		t.Fatal("journals must be append-only")
	}
}
