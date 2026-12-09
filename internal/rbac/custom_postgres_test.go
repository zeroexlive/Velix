package rbac

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/platform/migrate"
)

func newTestPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, url)
}

// TestPostgresRoleStore runs only with VELIX_TEST_DATABASE_URL set. It
// applies migrations (incl. 0026) and exercises the custom-role store
// end to end against real PostgreSQL.
func TestPostgresRoleStore(t *testing.T) {
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; live PostgreSQL not verified in this run")
	}
	ctx := context.Background()
	pool, err := newTestPool(ctx, url)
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
	s := NewPostgresRoleStore(pool)
	roles, err := s.ListRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 11 {
		t.Fatalf("want 11 seeded builtin roles, got %d", len(roles))
	}
	builtin := 0
	for _, r := range roles {
		if r.Builtin {
			builtin++
		}
	}
	if builtin != 11 {
		t.Fatalf("all seeded roles must be builtin: %d", builtin)
	}
	aud, err := s.GetRole(ctx, "auditor")
	if err != nil || len(aud.Permissions) != 12 {
		t.Fatalf("auditor mirror must carry 12 permissions: %+v %v", aud, err)
	}
	// Full mirror row count (118) via a direct count.
	var mirror int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM role_permissions`).Scan(&mirror); err != nil {
		t.Fatal(err)
	}
	if mirror != 118 {
		t.Fatalf("role_permissions mirror must be 118 rows, got %d", mirror)
	}
	var permCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM permissions`).Scan(&permCount); err != nil {
		t.Fatal(err)
	}
	if permCount != 57 {
		t.Fatalf("permissions vocabulary must be 57 rows, got %d", permCount)
	}
	// Custom role round-trip.
	name := "pg_risk_analyst"
	_ = s.DeleteRole(ctx, name)
	if err := s.CreateRole(ctx, CustomRole{Name: name, Realm: identity.RealmStaff,
		Permissions: []Permission{PermMonitoringRead, PermAuditRead}, CreatedBy: "vx_test"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.GetRole(ctx, name)
	if err != nil || got.Builtin || len(got.Permissions) != 2 {
		t.Fatalf("get: %+v %v", got, err)
	}
	// Duplicate create must be ErrRoleExists (409 at the API), not a
	// raw 23505 — live-smoke regression (V22): the PG store returned
	// the driver error and the handler answered 500.
	if err := s.CreateRole(ctx, CustomRole{Name: name, Realm: identity.RealmStaff,
		Permissions: []Permission{PermMonitoringRead}}); !errors.Is(err, ErrRoleExists) {
		t.Fatalf("duplicate create must be ErrRoleExists, got %v", err)
	}
	upd, err := s.UpdateRolePermissions(ctx, name, []Permission{PermAuditRead})
	if err != nil || len(upd.Permissions) != 1 {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if err := s.DeleteRole(ctx, name); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetRole(ctx, name); err != ErrRoleNotFound {
		t.Fatalf("deleted role must be gone: %v", err)
	}
	// Authorizer over the PG store enforces a custom role.
	if err := s.CreateRole(ctx, CustomRole{Name: name, Realm: identity.RealmStaff,
		Permissions: []Permission{PermMonitoringRead}}); err != nil {
		t.Fatal(err)
	}
	defer s.DeleteRole(ctx, name)
	a := NewAuthorizer(s)
	holder := identity.Principal{ID: "vx_pg", Realm: identity.RealmStaff, Roles: []string{name}}
	if !a.Authorize(holder, PermMonitoringRead) || a.Authorize(holder, PermAuditRead) {
		t.Fatal("PG-backed authorizer must enforce the custom role")
	}
}
