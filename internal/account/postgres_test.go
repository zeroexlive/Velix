package account

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgreSQL integration test: runs in CI with VELIX_TEST_DATABASE_URL
// (migrations applied), skips locally without PostgreSQL.
func TestPostgresAccountStore(t *testing.T) {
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
	svc := NewService(NewPostgresStore(pool))
	uid := "vx_pgtest_" + newID("")[:8]
	key, secret, err := svc.CreateAPIKey(ctx, uid, "pg", []string{ScopeRead}, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, secret, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeAPIKey(ctx, uid, key.ID); err != nil {
		t.Fatal(err)
	}
	// V21: a create with no scopes and no ip_allowlist must not fail on
	// the NOT NULL api_keys columns (nil slices previously reached the
	// INSERT as NULL and the API returned 500). Expiry round-trips too.
	expiry := time.Now().Add(24 * time.Hour)
	key2, secret2, err := svc.CreateAPIKeyWithExpiry(ctx, uid, "pg-nil", nil, nil, &expiry)
	if err != nil {
		t.Fatalf("create with nil scopes/allowlist: %v", err)
	}
	if key2.ExpiresAt == nil || !key2.ExpiresAt.Equal(expiry) {
		t.Fatalf("expiry not stored: %+v", key2)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, secret2, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	key3, _, err := svc.RotateAPIKey(ctx, uid, key2.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if key3.ExpiresAt != nil {
		t.Fatalf("rotate without expiry should clear it, got %v", key3.ExpiresAt)
	}
	created, err := svc.Notify(ctx, uid, KindSecurity, "", "pg test", "security:"+uid+":pg")
	if err != nil || !created {
		t.Fatalf("notify %v %v", created, err)
	}
	created, _ = svc.Notify(ctx, uid, KindSecurity, "", "pg test", "security:"+uid+":pg")
	if created {
		t.Fatal("pg dedup failed")
	}
	prefs := DefaultPreferences(uid)
	prefs.Email = true
	if _, err := svc.PutPreferences(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Preferences(ctx, uid)
	if err != nil || !got.Email {
		t.Fatalf("prefs %+v %v", got, err)
	}
	svc.RecordLoginEvent(ctx, uid, "customer", true, "ok", "127.0.0.1", "ua")
	events, err := svc.LoginEvents(ctx, uid, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events %+v %v", events, err)
	}
}
