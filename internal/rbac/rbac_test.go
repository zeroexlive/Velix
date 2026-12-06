package rbac

import (
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
)

func staff(id string, roles ...string) identity.Principal {
	return identity.Principal{ID: id, Realm: identity.RealmStaff, Roles: roles}
}
func customer(id string) identity.Principal {
	return identity.Principal{ID: id, Realm: identity.RealmCustomer, Roles: []string{RoleCustomer}}
}

// TestDenyMatrix is the Phase 1 gate: default deny across realms and roles.
func TestDenyMatrix(t *testing.T) {
	cases := []struct {
		name string
		p    identity.Principal
		perm Permission
		want bool
	}{
		{"customer trades own", customer("vx_a"), PermCustomerTradeOwn, true},
		{"customer cannot approve journal", customer("vx_a"), PermJournalApprove, false},
		{"customer cannot read audit", customer("vx_a"), PermAuditRead, false},
		{"customer with staff role name denied by realm",
			identity.Principal{ID: "vx_a", Realm: identity.RealmCustomer, Roles: []string{RoleFinanceApprover}},
			PermJournalApprove, false},
		{"staff with customer role denied by realm",
			identity.Principal{ID: "vx_s", Realm: identity.RealmStaff, Roles: []string{RoleCustomer}},
			PermCustomerTradeOwn, false},
		{"cs agent replies", staff("vx_cs", RoleCSAgent), PermSupportTicketReply, true},
		{"cs agent cannot propose journal", staff("vx_cs", RoleCSAgent), PermJournalPropose, false},
		{"cs lead cannot approve payout", staff("vx_cs", RoleCSLead), PermPayoutApprove, false},
		{"cs cannot halt", staff("vx_cs", RoleCSLead), PermEmergencyHalt, false},
		{"cs supervisor read only", staff("vx_cs", RoleCSSupervisor), PermSupportTicketReply, false},
		{"cs supervisor reads case", staff("vx_cs", RoleCSSupervisor), PermSupportCaseRead, true},
		{"finance maker proposes", staff("vx_f", RoleFinanceOperator), PermJournalPropose, true},
		{"finance maker cannot approve", staff("vx_f", RoleFinanceOperator), PermJournalApprove, false},
		{"finance checker approves", staff("vx_f2", RoleFinanceApprover), PermJournalApprove, true},
		{"finance checker cannot propose", staff("vx_f2", RoleFinanceApprover), PermJournalPropose, false},
		{"owner provisions staff", staff("vx_o", RolePlatformOwner), PermStaffProvision, true},
		{"owner is not omnipotent: no payout approve", staff("vx_o", RolePlatformOwner), PermPayoutApprove, false},
		{"owner cannot list markets", staff("vx_o", RolePlatformOwner), PermMarketList, false},
		{"listing admin lists", staff("vx_l", RoleListingAdmin), PermMarketList, true},
		{"security halts", staff("vx_sec", RoleSecurityAdmin), PermEmergencyHalt, true},
		{"auditor reads audit", staff("vx_au", RoleAuditor), PermAuditRead, true},
		{"auditor cannot mutate policy", staff("vx_au", RoleAuditor), PermPolicyPropose, false},
		{"unknown role denied", staff("vx_x", "superadmin"), PermAuditRead, false},
		{"no roles denied", staff("vx_x"), PermSupportCaseRead, false},
		{"empty principal denied", identity.Principal{}, PermSupportCaseRead, false},
		{"email ID denied", staff("a@example.com", RoleAuditor), PermAuditRead, false},
	}
	for _, c := range cases {
		if got := Authorize(c.p, c.perm); got != c.want {
			t.Errorf("%s: Authorize=%v want %v", c.name, got, c.want)
		}
	}
}

// Nobody, in any role combination, may directly update balances, reveal
// secrets, or sign custody transactions.
func TestNeverGranted(t *testing.T) {
	var all []string
	for name := range AllRoles() {
		all = append(all, name)
	}
	for _, realm := range []identity.Realm{identity.RealmCustomer, identity.RealmStaff, identity.RealmService} {
		p := identity.Principal{ID: "vx_all", Realm: realm, Roles: all}
		for _, perm := range []Permission{PermBalanceDirectUpdate, PermSecretsReveal, PermCustodySign} {
			if Authorize(p, perm) {
				t.Errorf("realm %s: %s must never be granted", realm, perm)
			}
		}
	}
}

func TestSeparationOfDuties(t *testing.T) {
	maker := staff("vx_maker", RoleFinanceOperator, RoleFinanceApprover)
	if CanApprove("vx_maker", maker, PermJournalApprove) {
		t.Error("maker must not approve own intent even holding approver role")
	}
	other := staff("vx_checker", RoleFinanceApprover)
	if !CanApprove("vx_maker", other, PermJournalApprove) {
		t.Error("different checker should approve")
	}
	owner := staff("vx_owner", RolePlatformOwner)
	if CanApprove("vx_someone", owner, PermPayoutApprove) {
		t.Error("owner without finance role must not approve payout")
	}
	if CanApprove("", other, PermJournalApprove) {
		t.Error("empty maker must deny")
	}
}
