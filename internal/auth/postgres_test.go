package auth

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/platform/migrate"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// TestPostgresStoreIntegration runs only when VELIX_TEST_DATABASE_URL is
// set (CI provides a real PostgreSQL service). It applies migrations
// twice (idempotency) and exercises the store end to end.
func TestPostgresStoreIntegration(t *testing.T) {
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; live PostgreSQL not verified in this run")
	}
	ctx := context.Background()
	store, err := NewPostgresStore(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Pool.Close()
	migs, err := migrate.Load("../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	db := migrate.PGDB{Pool: store.Pool}
	if _, err := migrate.Apply(ctx, db, migs); err != nil {
		t.Fatal(err)
	}
	done, err := migrate.Apply(ctx, db, migs)
	if err != nil || len(done) != 0 {
		t.Fatalf("second apply must be idempotent: %v %v", done, err)
	}
	mailer := &captureMailer{}
	key := make([]byte, 32)
	svc := NewService(store, mailer, key)
	svc.Params = PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	email := "pg-" + time.Now().Format("20060102150405") + "@example.com"
	acc := registerVerified(t, svc, mailer, email)
	login, err := svc.Login(ctx, identity.RealmCustomer, email, testPassword, "", "ip|"+email)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, identity.RealmCustomer, login.SessionToken); err != nil {
		t.Fatal(err)
	}
	staffEmail := "pg-staff-" + time.Now().Format("20060102150405") + "@example.com"
	if _, err := svc.ProvisionStaff(ctx, staffEmail, []string{rbac.RoleCSAgent}, "en"); err != nil {
		t.Fatal(err)
	}
	staff, err := store.AccountByEmail(ctx, identity.RealmStaff, staffEmail)
	if err != nil || len(staff.Roles) != 1 || staff.Roles[0] != rbac.RoleCSAgent {
		t.Fatalf("staff roles: %v %+v", err, staff)
	}
	_ = acc
}
