package monitoring

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/platform/migrate"
)

// TestPostgresAckStore runs only with VELIX_TEST_DATABASE_URL set. It
// applies migrations (incl. 0026) and exercises the acknowledgement
// store against real PostgreSQL.
func TestPostgresAckStore(t *testing.T) {
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; live PostgreSQL not verified in this run")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	migs, err := migrate.Load("../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Apply(ctx, migrate.PGDB{Pool: pool}, migs); err != nil {
		t.Fatal(err)
	}
	s := NewPostgresStore(pool)
	if err := s.Acknowledge(ctx, "nope", "vx_1", ""); err == nil {
		t.Fatal("unknown rule must refuse acknowledgement")
	}
	if err := s.Acknowledge(ctx, "failed_webhooks", "vx_pg_ack", "looking into it"); err != nil {
		t.Fatal(err)
	}
	acks, err := s.ListAcks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := acks["failed_webhooks"]
	if !ok || a.By != "vx_pg_ack" || a.Note != "looking into it" {
		t.Fatalf("acks: %v", acks)
	}
	// Re-acknowledge overwrites (upsert).
	if err := s.Acknowledge(ctx, "failed_webhooks", "vx_pg_ack2", "still looking"); err != nil {
		t.Fatal(err)
	}
	acks, _ = s.ListAcks(ctx)
	if acks["failed_webhooks"].By != "vx_pg_ack2" {
		t.Fatalf("re-ack must overwrite: %v", acks)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM monitoring_alert_acks WHERE rule_id='failed_webhooks'`); err != nil {
		t.Fatal(err)
	}
}
