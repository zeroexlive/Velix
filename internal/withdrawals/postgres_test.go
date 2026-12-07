package withdrawals_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/withdrawals"
)

// Runs only in CI/compose with a real PostgreSQL (migrations applied).
func TestPostgresWithdrawalRoundTrip(t *testing.T) {
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := withdrawals.NewPostgresStore(pool)
	now := time.Now().UTC()
	w := withdrawals.Withdrawal{
		ID: "wd_pg_test_1", OwnerUID: "vx_pgtest", Network: "ethereum",
		AssetID: "ETH", DestinationAddress: "0x1111111111111111111111111111111111111111",
		GrossAtomic: "1000", FeeAtomic: "10", NetAtomic: "990",
		Status: withdrawals.StatusHeld, IdempotencyKey: "pg-test-key-1",
		PayloadHash: "hash", CreatedAt: now, UpdatedAt: now,
		// V13: fee columns added by migration 0015 must round-trip too;
		// the scan previously read only 23 of 29 columns and every PG
		// read failed with "got 29 and 23".
		FeePolicyID: "fee-pol-1", FeePolicyVersion: 2,
		EstimatedFeeAtomic: "10", ActualFeeAtomic: "9",
		FeeVarianceAtomic: "-1", FeeReconStatus: "variance",
	}
	_, _ = pool.Exec(ctx, `DELETE FROM withdrawals WHERE id=$1`, w.ID)
	if err := store.CreateWithdrawal(ctx, w); err != nil {
		t.Fatal(err)
	}
	got, err := store.WithdrawalByIdempotencyKey(ctx, w.OwnerUID, w.IdempotencyKey)
	if err != nil || got.GrossAtomic != "1000" {
		t.Fatalf("round trip %+v %v", got, err)
	}
	if got.FeePolicyID != "fee-pol-1" || got.FeePolicyVersion != 2 ||
		got.EstimatedFeeAtomic != "10" || got.ActualFeeAtomic != "9" ||
		got.FeeVarianceAtomic != "-1" || got.FeeReconStatus != "variance" {
		t.Fatalf("fee columns did not round-trip: %+v", got)
	}
	got.Status = withdrawals.StatusCancelled
	got.UpdatedAt = now.Add(time.Minute)
	if err := store.UpdateWithdrawal(ctx, got); err != nil {
		t.Fatal(err)
	}
	snap := withdrawals.ReconSnapshot{
		ID: "recon_pg_test", Day: now.Format("2006-01-02"),
		Rows:      []withdrawals.ReconRow{{AssetID: "ETH", Status: "unknown", Severity: "unknown"}},
		CreatedAt: now,
	}
	if err := store.SaveReconSnapshot(ctx, snap); err != nil {
		t.Fatal(err)
	}
	latest, err := store.LatestReconSnapshot(ctx)
	if err != nil || len(latest.Rows) != 1 {
		t.Fatalf("snapshot %+v %v", latest, err)
	}
}
