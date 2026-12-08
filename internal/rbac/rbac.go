// Package rbac is the default-deny authorization core.
//
// Invariants from ARCHITECTURE-DATA-RBAC.md / MASTER-PROMPT.md §9:
//   - ADMIN is an umbrella, not omnipotent; granular staff roles decide.
//   - CS is denied by default for financial and security mutations.
//   - Nobody may directly update balances or reveal secrets/MPC shares:
//     those permissions exist in the catalogue so deny tests can prove no
//     role grants them.
//   - Separation of duties: a maker can never approve their own intent,
//     even the platform owner.
package rbac

import "github.com/zeroexlive/Velix/internal/identity"

type Permission string

const (
	// Customer, own-object scoped (ownership checked by handlers as well).
	PermCustomerTradeOwn   Permission = "customer.trade.own"
	PermCustomerWalletOwn  Permission = "customer.wallet.own"
	PermCustomerTicketOwn  Permission = "customer.ticket.own"
	PermCustomerProfileOwn Permission = "customer.profile.own"
	PermCustomerDemoOwn    Permission = "customer.demo.own" // isolated demo only, never real funds
	// Support (CS realm roles).
	PermSupportCaseRead        Permission = "support.case.read"
	PermSupportTicketReply     Permission = "support.ticket.reply"
	PermSupportEscalate        Permission = "support.escalate"
	PermSupportFreezeRequest   Permission = "support.freeze.request"
	PermSupportMacroManage     Permission = "support.macro.manage"
	PermSupportKnowledgeRead   Permission = "support.knowledge.read"
	PermSupportKnowledgeManage Permission = "support.knowledge.manage"
	PermSupportSLAManage       Permission = "support.sla.manage"
	PermSupportReferralRead    Permission = "support.referral.read" // redacted counts only
	// Admin granular.
	PermAdminUserRead          Permission = "admin.user.read"
	PermFinanceRead            Permission = "finance.read"
	PermJournalPropose         Permission = "finance.journal.propose"
	PermJournalApprove         Permission = "finance.journal.approve"
	PermPayoutApprove          Permission = "finance.payout.approve"
	PermPayoutReview           Permission = "finance.payout.review"
	PermTreasuryRead           Permission = "treasury.read"
	PermPolicyPropose          Permission = "policy.propose"
	PermPolicyApprove          Permission = "policy.approve"
	PermMarketList             Permission = "market.list"
	PermMarketCreate           Permission = "market.create" // V21: create a DISABLED market (listing_admin only; enabling stays operator config)
	PermMarketPauseEmergency   Permission = "market.pause.emergency"
	PermStaffProvision         Permission = "staff.provision"
	PermUserRestrictPropose    Permission = "admin.user.restrict.propose"
	PermUserRestrictApprove    Permission = "admin.user.restrict.approve"
	PermEmergencyHalt          Permission = "emergency.halt"
	PermEmergencyResumeApprove Permission = "emergency.resume.approve"
	PermContentManage          Permission = "content.manage"
	PermStrategyManage         Permission = "strategy.manage"
	PermStrategyHalt           Permission = "strategy.halt"
	PermMarketMakerManage      Permission = "marketmaker.manage"
	PermLaunchGateRead         Permission = "launchgate.read"
	PermLaunchGatePropose      Permission = "launchgate.evidence.propose"
	PermLaunchGateApprove      Permission = "launchgate.evidence.approve"
	PermIncidentManage         Permission = "admin.incident.manage"
	PermBlacklistPropose       Permission = "admin.blacklist.propose"
	PermBlacklistApprove       Permission = "admin.blacklist.approve"
	PermVerificationRead       Permission = "admin.verification.read"
	PermVerificationReview     Permission = "admin.verification.review"
	PermMonitoringRead         Permission = "admin.monitoring.read"
	PermWebhooksRead           Permission = "admin.webhooks.read"
	PermWebhooksManage         Permission = "admin.webhooks.manage" // retry failed custody events / release quarantine (discard only); CS never
	PermCustodyRead            Permission = "admin.custody.read"
	PermGrowthRead             Permission = "admin.growth.read"
	PermGrowthPolicyPropose    Permission = "admin.growth.policy.propose"
	PermGrowthPolicyApprove    Permission = "admin.growth.policy.approve"
	PermGrowthAffiliateReview  Permission = "admin.growth.affiliate.review"
	PermEmailRead              Permission = "admin.email.read" // delivery health, masked only
	PermAuditRead              Permission = "audit.read"
	PermAuditExport            Permission = "audit.export"
	// Never granted to any human role.
	PermBalanceDirectUpdate Permission = "balance.direct_update"
	PermSecretsReveal       Permission = "secrets.reveal"
	PermCustodySign         Permission = "custody.sign"
)

// Role names. Customer role lives in the customer realm; the rest staff.
const (
	RoleCustomer        = "customer"
	RoleCSAgent         = "cs_agent"
	RoleCSLead          = "cs_lead"
	RoleCSSupervisor    = "cs_supervisor"
	RolePlatformOwner   = "platform_owner"
	RoleAdminOperations = "admin_operations"
	RoleFinanceOperator = "finance_operator"
	RoleFinanceApprover = "finance_approver"
	RoleSecurityAdmin   = "security_admin"
	RoleListingAdmin    = "listing_admin"
	RoleAuditor         = "auditor"
)

type roleDef struct {
	realm identity.Realm
	perms map[Permission]bool
}

func def(realm identity.Realm, perms ...Permission) roleDef {
	m := make(map[Permission]bool, len(perms))
	for _, p := range perms {
		m[p] = true
	}
	return roleDef{realm, m}
}

var roles = map[string]roleDef{
	RoleCustomer: def(identity.RealmCustomer,
		PermCustomerTradeOwn, PermCustomerWalletOwn, PermCustomerTicketOwn, PermCustomerProfileOwn, PermCustomerDemoOwn),
	RoleCSAgent: def(identity.RealmStaff,
		PermSupportCaseRead, PermSupportTicketReply, PermSupportEscalate, PermSupportFreezeRequest, PermSupportKnowledgeRead, PermSupportReferralRead),
	RoleCSLead: def(identity.RealmStaff,
		PermSupportCaseRead, PermSupportTicketReply, PermSupportEscalate, PermSupportFreezeRequest,
		PermSupportMacroManage, PermSupportKnowledgeRead, PermSupportKnowledgeManage, PermSupportSLAManage, PermSupportReferralRead),
	RoleCSSupervisor: def(identity.RealmStaff,
		PermSupportCaseRead, PermSupportKnowledgeRead, PermSupportReferralRead), // read-only supervisor
	RolePlatformOwner: def(identity.RealmStaff,
		PermAdminUserRead, PermStaffProvision, PermPolicyPropose, PermAuditRead, PermContentManage,
		PermLaunchGateRead, PermLaunchGateApprove, PermIncidentManage, PermMonitoringRead, PermEmailRead, PermCustodyRead, PermVerificationRead, PermGrowthRead, PermGrowthPolicyPropose, PermGrowthPolicyApprove, PermGrowthAffiliateReview),
	RoleAdminOperations: def(identity.RealmStaff,
		PermAdminUserRead, PermSupportCaseRead, PermPolicyPropose, PermUserRestrictPropose, PermContentManage,
		PermStrategyManage, PermLaunchGateRead, PermLaunchGatePropose, PermIncidentManage, PermEmailRead, PermBlacklistPropose, PermVerificationRead, PermVerificationReview, PermMonitoringRead, PermWebhooksRead, PermCustodyRead, PermGrowthRead, PermGrowthPolicyPropose, PermGrowthAffiliateReview),
	RoleFinanceOperator: def(identity.RealmStaff,
		PermAdminUserRead, PermFinanceRead, PermJournalPropose, PermPolicyPropose, PermPayoutReview, PermTreasuryRead, PermWebhooksRead, PermWebhooksManage, PermCustodyRead, PermGrowthRead, PermGrowthPolicyPropose),
	RoleFinanceApprover: def(identity.RealmStaff,
		PermAdminUserRead, PermFinanceRead, PermJournalApprove, PermPayoutApprove, PermTreasuryRead, PermAuditRead, PermWebhooksRead, PermWebhooksManage, PermCustodyRead, PermGrowthRead, PermGrowthPolicyApprove),
	RoleSecurityAdmin: def(identity.RealmStaff,
		PermAdminUserRead, PermPolicyApprove, PermUserRestrictApprove,
		PermMarketPauseEmergency, PermEmergencyHalt, PermEmergencyResumeApprove, PermAuditRead,
		PermStrategyHalt, PermLaunchGateRead, PermLaunchGatePropose, PermLaunchGateApprove, PermIncidentManage, PermEmailRead, PermBlacklistPropose, PermBlacklistApprove, PermVerificationRead, PermVerificationReview, PermMonitoringRead, PermWebhooksRead, PermCustodyRead, PermGrowthRead, PermGrowthPolicyApprove),
	RoleListingAdmin: def(identity.RealmStaff,
		PermAdminUserRead, PermMarketList, PermMarketCreate, PermMarketMakerManage),
	RoleAuditor: def(identity.RealmStaff,
		PermAdminUserRead, PermFinanceRead, PermTreasuryRead, PermAuditRead, PermAuditExport, PermLaunchGateRead, PermMonitoringRead, PermEmailRead, PermWebhooksRead, PermCustodyRead, PermVerificationRead, PermGrowthRead),
}

// Authorize is default-deny: unknown role, realm mismatch, invalid
// principal or ungranted permission all deny.
func Authorize(p identity.Principal, perm Permission) bool {
	if p.Validate() != nil {
		return false
	}
	for _, role := range p.Roles {
		d, ok := roles[role]
		if !ok || d.realm != p.Realm {
			continue
		}
		if d.perms[perm] {
			return true
		}
	}
	return false
}

// CanApprove enforces separation of duties on top of Authorize: the maker
// of an intent can never approve it, whatever roles they hold.
func CanApprove(makerID string, approver identity.Principal, perm Permission) bool {
	if makerID == "" || makerID == approver.ID {
		return false
	}
	return Authorize(approver, perm)
}

// RoleRealm reports the realm a role belongs to (for provisioning checks).
func RoleRealm(role string) (identity.Realm, bool) {
	d, ok := roles[role]
	return d.realm, ok
}

// AllRoles returns the role catalogue (name -> realm).
func AllRoles() map[string]identity.Realm {
	out := make(map[string]identity.Realm, len(roles))
	for name, d := range roles {
		out[name] = d.realm
	}
	return out
}

// RolePermissions lists one role's granted permissions, sorted.
// Unknown roles return nil (default-deny catalogue read).
func RolePermissions(role string) []Permission {
	d, ok := roles[role]
	if !ok {
		return nil
	}
	out := make([]Permission, 0, len(d.perms))
	for p := range d.perms {
		out = append(out, p)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// PermissionsFor lists the principal's granted permissions (sorted by
// catalogue order of first grant). Default-deny: invalid principals and
// realm-mismatched roles contribute nothing.
func PermissionsFor(p identity.Principal) []Permission {
	if p.Validate() != nil {
		return nil
	}
	seen := map[Permission]bool{}
	var out []Permission
	for _, role := range p.Roles {
		d, ok := roles[role]
		if !ok || d.realm != p.Realm {
			continue
		}
		for perm := range d.perms {
			if !seen[perm] {
				seen[perm] = true
				out = append(out, perm)
			}
		}
	}
	// Deterministic order for API responses/tests.
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
