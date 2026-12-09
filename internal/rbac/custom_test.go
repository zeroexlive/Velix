package rbac

import (
	"context"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
)

// V22: custom-role validation, authorizer allow/deny, and proof that
// built-in behaviour is identical to the static Authorize().
func TestCustomRoleValidation(t *testing.T) {
	for _, name := range []string{"", "AB", "a b", "Admin", "1abc", "a", "platform_owner", "auditor", "customer"} {
		if err := ValidateCustomRoleName(name); err == nil {
			t.Errorf("name %q must be rejected", name)
		}
	}
	if err := ValidateCustomRoleName("risk_analyst"); err != nil {
		t.Fatalf("risk_analyst must be valid: %v", err)
	}
	cases := []struct {
		perms []Permission
		want  bool // valid?
	}{
		{nil, false},
		{[]Permission{}, false},
		{[]Permission{"nope"}, false},
		{[]Permission{PermBalanceDirectUpdate}, false},
		{[]Permission{PermSecretsReveal}, false},
		{[]Permission{PermCustodySign}, false},
		{[]Permission{PermStaffProvision}, false},
		{[]Permission{PermAdminUserRead, PermAdminUserRead}, false},
		{[]Permission{PermAdminUserRead}, true},
		{[]Permission{PermAdminUserRead, PermMonitoringRead, PermAuditRead}, true},
	}
	for i, c := range cases {
		err := ValidateCustomPermissions(c.perms)
		if c.want && err != nil {
			t.Errorf("case %d: want valid, got %v", i, err)
		}
		if !c.want && err == nil {
			t.Errorf("case %d: want invalid, got valid", i)
		}
	}
	if len(AllPermissions()) != 57 {
		t.Fatalf("vocabulary must be 57 permissions, got %d", len(AllPermissions()))
	}
}

func TestMemoryRoleStoreCRUD(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryRoleStore()
	roles, err := s.ListRoles(ctx)
	if err != nil || len(roles) != 11 {
		t.Fatalf("seeded mirror must list 11 built-ins: %d %v", len(roles), err)
	}
	// Built-ins cannot be updated or deleted.
	if _, err := s.UpdateRolePermissions(ctx, "auditor", []Permission{PermAdminUserRead}); err != ErrRoleBuiltin {
		t.Fatalf("builtin update must refuse: %v", err)
	}
	if err := s.DeleteRole(ctx, "auditor"); err != ErrRoleBuiltin {
		t.Fatalf("builtin delete must refuse: %v", err)
	}
	// Create / duplicate / get / update / delete.
	role := CustomRole{Name: "risk_analyst", Realm: identity.RealmStaff,
		Permissions: []Permission{PermAdminUserRead, PermMonitoringRead}, CreatedBy: "vx_owner"}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := s.CreateRole(ctx, role); err != ErrRoleExists {
		t.Fatalf("duplicate create must refuse: %v", err)
	}
	if _, err := s.GetRole(ctx, "nope"); err != ErrRoleNotFound {
		t.Fatalf("unknown role must 404: %v", err)
	}
	got, err := s.GetRole(ctx, "risk_analyst")
	if err != nil || len(got.Permissions) != 2 || got.Builtin {
		t.Fatalf("get: %+v %v", got, err)
	}
	upd, err := s.UpdateRolePermissions(ctx, "risk_analyst", []Permission{PermAuditRead})
	if err != nil || len(upd.Permissions) != 1 || upd.Permissions[0] != PermAuditRead {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if err := s.DeleteRole(ctx, "risk_analyst"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.GetRole(ctx, "risk_analyst"); err != ErrRoleNotFound {
		t.Fatalf("deleted role must be gone: %v", err)
	}
}

// TestAuthorizerBuiltinIdentical proves every built-in role grants exactly
// what the static Authorize() grants, for every permission.
func TestAuthorizerBuiltinIdentical(t *testing.T) {
	a := NewAuthorizer(NewMemoryRoleStore())
	for role := range AllRoles() {
		realm, _ := RoleRealm(role)
		p := identity.Principal{ID: "vx_test", Realm: realm, Roles: []string{role}}
		for _, perm := range AllPermissions() {
			if got, want := a.Authorize(p, perm), Authorize(p, perm); got != want {
				t.Fatalf("builtin %s perm %s: authorizer %v != static %v", role, perm, got, want)
			}
		}
		if got, want := a.RolePermissions(role), RolePermissions(role); len(got) != len(want) {
			t.Fatalf("builtin %s permissions differ: %v vs %v", role, got, want)
		}
	}
	// Unknown roles and realm mismatches still deny.
	p := identity.Principal{ID: "vx_test", Realm: identity.RealmStaff, Roles: []string{"nope"}}
	if a.Authorize(p, PermAdminUserRead) {
		t.Fatal("unknown role must deny")
	}
	cust := identity.Principal{ID: "vx_test", Realm: identity.RealmCustomer, Roles: []string{RoleAuditor}}
	if a.Authorize(cust, PermAuditRead) {
		t.Fatal("realm-mismatched role must deny")
	}
}

func TestAuthorizerCustomRole(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryRoleStore()
	a := NewAuthorizer(store)
	holder := identity.Principal{ID: "vx_holder", Realm: identity.RealmStaff, Roles: []string{"risk_analyst"}}
	if a.Authorize(holder, PermMonitoringRead) {
		t.Fatal("uncreated custom role must deny")
	}
	if err := store.CreateRole(ctx, CustomRole{Name: "risk_analyst", Realm: identity.RealmStaff,
		Permissions: []Permission{PermMonitoringRead, PermAuditRead}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if !a.Authorize(holder, PermMonitoringRead) || !a.Authorize(holder, PermAuditRead) {
		t.Fatal("custom role must grant its permissions")
	}
	if a.Authorize(holder, PermFinanceRead) {
		t.Fatal("custom role must not grant unlisted permissions")
	}
	// A second principal without the role still denies.
	other := identity.Principal{ID: "vx_other", Realm: identity.RealmStaff, Roles: []string{RoleCSAgent}}
	if a.Authorize(other, PermMonitoringRead) {
		t.Fatal("non-holder must deny")
	}
	// Update narrows the grant.
	if _, err := store.UpdateRolePermissions(ctx, "risk_analyst", []Permission{PermAuditRead}); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if a.Authorize(holder, PermMonitoringRead) || !a.Authorize(holder, PermAuditRead) {
		t.Fatal("updated permission set must take effect")
	}
	// Delete revokes the grant.
	if err := store.DeleteRole(ctx, "risk_analyst"); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if a.Authorize(holder, PermAuditRead) {
		t.Fatal("deleted role must deny")
	}
	// Realm checks work for custom roles.
	if realm, ok := a.RoleRealm("risk_analyst"); ok {
		t.Fatalf("deleted role must be unknown: %v", realm)
	}
}
