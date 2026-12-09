// Custom roles (V22 RBAC redesign).
//
// The built-in roles in rbac.go stay fully static and authoritative:
// Authorize() is unchanged and consults only the static map, so every
// built-in role behaves exactly as before. Custom roles are an additive
// layer: definitions live in a RoleStore (the PG roles/role_permissions
// tables from migration 0001, extended by 0026 with builtin/created_by
// timestamps — the tables were a seeded static mirror and now hold real
// custom rows too), and the Authorizer consults a snapshot of them after
// the static map.
//
// Two guardrails are load-bearing and tested:
//   - The never-granted permissions (balance.direct_update,
//     secrets.reveal, custody.sign) can never appear in a custom role.
//   - staff.provision can never appear in a custom role: it grants role
//     assignment, so a custom role holding it could grant platform_owner
//     to its holder and escalate. Role assignment stays a built-in-only
//     capability (platform_owner / staff with staff.provision).
package rbac

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
)

var (
	// ErrRoleValidation is a bad name/permission set for a custom role.
	ErrRoleValidation = errors.New("rbac: invalid custom role")
	// ErrRoleNotFound is an unknown role name.
	ErrRoleNotFound = errors.New("rbac: role not found")
	// ErrRoleExists is a create colliding with an existing role.
	ErrRoleExists = errors.New("rbac: role already exists")
	// ErrRoleBuiltin is a mutation attempted on a built-in role.
	ErrRoleBuiltin = errors.New("rbac: built-in roles cannot be changed")
)

// NeverGranted are permissions no human role may hold (see rbac.go).
var NeverGranted = []Permission{PermBalanceDirectUpdate, PermSecretsReveal, PermCustodySign}

// allPermissions is the full permission vocabulary custom roles may draw
// from (minus NeverGranted and staff.provision, enforced by validation).
var allPermissions = []Permission{
	PermCustomerTradeOwn, PermCustomerWalletOwn, PermCustomerTicketOwn,
	PermCustomerProfileOwn, PermCustomerDemoOwn,
	PermSupportCaseRead, PermSupportTicketReply, PermSupportEscalate,
	PermSupportFreezeRequest, PermSupportMacroManage, PermSupportKnowledgeRead,
	PermSupportKnowledgeManage, PermSupportSLAManage, PermSupportReferralRead,
	PermAdminUserRead, PermFinanceRead, PermJournalPropose, PermJournalApprove,
	PermPayoutApprove, PermPayoutReview, PermTreasuryRead, PermPolicyPropose,
	PermPolicyApprove, PermMarketList, PermMarketCreate, PermMarketPauseEmergency,
	PermStaffProvision, PermUserRestrictPropose, PermUserRestrictApprove,
	PermEmergencyHalt, PermEmergencyResumeApprove, PermContentManage,
	PermStrategyManage, PermStrategyHalt, PermMarketMakerManage,
	PermLaunchGateRead, PermLaunchGatePropose, PermLaunchGateApprove,
	PermIncidentManage, PermBlacklistPropose, PermBlacklistApprove,
	PermVerificationRead, PermVerificationReview, PermMonitoringRead,
	PermWebhooksRead, PermWebhooksManage, PermCustodyRead, PermGrowthRead,
	PermGrowthPolicyPropose, PermGrowthPolicyApprove, PermGrowthAffiliateReview,
	PermEmailRead, PermAuditRead, PermAuditExport,
	PermBalanceDirectUpdate, PermSecretsReveal, PermCustodySign,
}

// AllPermissions returns the full permission vocabulary, sorted.
func AllPermissions() []Permission {
	out := append([]Permission(nil), allPermissions...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func validPermission(p Permission) bool {
	for _, q := range allPermissions {
		if p == q {
			return true
		}
	}
	return false
}

// CustomRole is one role definition. Builtin rows mirror the static map
// in rbac.go (authoritative there); only non-builtin rows are mutable
// through the API.
type CustomRole struct {
	Name        string         `json:"name"`
	Realm       identity.Realm `json:"realm"`
	Builtin     bool           `json:"builtin"`
	Permissions []Permission   `json:"permissions"`
	CreatedBy   string         `json:"created_by,omitempty"`
	CreatedAt   time.Time      `json:"created_at,omitempty"`
	UpdatedAt   time.Time      `json:"updated_at,omitempty"`
}

var customRoleNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{2,63}$`)

// IsBuiltinRole reports whether name is one of the static roles.
func IsBuiltinRole(name string) bool {
	_, ok := roles[name]
	return ok
}

// ValidateCustomRoleName checks the name rules for a new custom role.
func ValidateCustomRoleName(name string) error {
	if !customRoleNameRe.MatchString(name) {
		return fmt.Errorf("%w: name must be 3-64 chars, lowercase letters/digits/underscore, starting with a letter", ErrRoleValidation)
	}
	if IsBuiltinRole(name) {
		return fmt.Errorf("%w: %q is a built-in role", ErrRoleValidation, name)
	}
	return nil
}

// ValidateCustomPermissions checks a custom role's permission set:
// non-empty, every entry in the vocabulary, never-granted excluded, and
// staff.provision excluded (see package comment — escalation guard).
func ValidateCustomPermissions(perms []Permission) error {
	if len(perms) == 0 {
		return fmt.Errorf("%w: permission set must not be empty", ErrRoleValidation)
	}
	seen := map[Permission]bool{}
	for _, p := range perms {
		if seen[p] {
			return fmt.Errorf("%w: duplicate permission %q", ErrRoleValidation, p)
		}
		seen[p] = true
		if !validPermission(p) {
			return fmt.Errorf("%w: unknown permission %q", ErrRoleValidation, p)
		}
		for _, n := range NeverGranted {
			if p == n {
				return fmt.Errorf("%w: permission %q is never granted", ErrRoleValidation, p)
			}
		}
		if p == PermStaffProvision {
			return fmt.Errorf("%w: permission %q cannot be granted to a custom role", ErrRoleValidation, p)
		}
	}
	return nil
}

// sortedUniquePermissions returns a sorted copy of perms.
func sortedUniquePermissions(perms []Permission) []Permission {
	seen := map[Permission]bool{}
	out := []Permission{}
	for _, p := range perms {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// RoleStore persists custom role definitions. ListRoles returns every row
// (built-in mirror rows included, Builtin=true) sorted by name.
type RoleStore interface {
	ListRoles(ctx context.Context) ([]CustomRole, error)
	GetRole(ctx context.Context, name string) (CustomRole, error)
	CreateRole(ctx context.Context, role CustomRole) error
	UpdateRolePermissions(ctx context.Context, name string, perms []Permission) (CustomRole, error)
	DeleteRole(ctx context.Context, name string) error
}

// Authorizer enforces permissions against the static built-in map first
// and custom-role definitions second. Built-in behaviour is identical to
// Authorize(); custom roles are consulted from a snapshot that is loaded
// lazily on first use and refreshed after every mutation (Refresh).
// A store failure loads as "no custom roles" and retries on the next
// call, so a role-store outage can never fail open or wedge the server:
// at worst custom roles stop granting until the store recovers.
type Authorizer struct {
	mu     sync.RWMutex
	store  RoleStore
	loaded bool
	custom map[string]roleDef
	roles  map[string]CustomRole // custom definitions by name, for reads
}

// NewAuthorizer builds an Authorizer over store (nil store = static only).
func NewAuthorizer(store RoleStore) *Authorizer {
	return &Authorizer{store: store, custom: map[string]roleDef{}, roles: map[string]CustomRole{}}
}

func (a *Authorizer) load(ctx context.Context) {
	if a.store == nil {
		a.loaded = true
		return
	}
	rows, err := a.store.ListRoles(ctx)
	if err != nil {
		return // not loaded; retry on the next call
	}
	custom := map[string]roleDef{}
	roles := map[string]CustomRole{}
	for _, r := range rows {
		if r.Builtin || r.Realm != identity.RealmStaff {
			continue
		}
		def := def(r.Realm)
		for _, p := range r.Permissions {
			def.perms[p] = true
		}
		custom[r.Name] = def
		cp := r
		cp.Permissions = sortedUniquePermissions(r.Permissions)
		roles[r.Name] = cp
	}
	a.custom = custom
	a.roles = roles
	a.loaded = true
}

// Refresh reloads the custom-role snapshot from the store. Handlers call
// it after every role mutation; it is also safe to call periodically.
func (a *Authorizer) Refresh(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return nil
	}
	a.loaded = false
	rows, err := a.store.ListRoles(ctx)
	if err != nil {
		return err
	}
	custom := map[string]roleDef{}
	roles := map[string]CustomRole{}
	for _, r := range rows {
		if r.Builtin || r.Realm != identity.RealmStaff {
			continue
		}
		d := def(r.Realm)
		for _, p := range r.Permissions {
			d.perms[p] = true
		}
		custom[r.Name] = d
		cp := r
		cp.Permissions = sortedUniquePermissions(r.Permissions)
		roles[r.Name] = cp
	}
	a.custom = custom
	a.roles = roles
	a.loaded = true
	return nil
}

// Authorize is default-deny over built-in roles, then custom roles.
func (a *Authorizer) Authorize(p identity.Principal, perm Permission) bool {
	if Authorize(p, perm) {
		return true
	}
	if a == nil || a.store == nil {
		return false
	}
	a.mu.RLock()
	if !a.loaded {
		a.mu.RUnlock()
		a.mu.Lock()
		if !a.loaded {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			a.load(ctx)
			cancel()
		}
		a.mu.Unlock()
		a.mu.RLock()
	}
	defer a.mu.RUnlock()
	if p.Validate() != nil {
		return false
	}
	for _, role := range p.Roles {
		d, ok := a.custom[role]
		if !ok || d.realm != p.Realm {
			continue
		}
		if d.perms[perm] {
			return true
		}
	}
	return false
}

// RoleRealm reports the realm of a built-in or custom role.
func (a *Authorizer) RoleRealm(role string) (identity.Realm, bool) {
	if realm, ok := RoleRealm(role); ok {
		return realm, true
	}
	if a == nil || a.store == nil {
		return "", false
	}
	a.mu.RLock()
	if !a.loaded {
		a.mu.RUnlock()
		a.mu.Lock()
		if !a.loaded {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			a.load(ctx)
			cancel()
		}
		a.mu.Unlock()
		a.mu.RLock()
	}
	defer a.mu.RUnlock()
	if d, ok := a.custom[role]; ok {
		return d.realm, true
	}
	return "", false
}

// AllRoles returns the role catalogue: built-ins plus custom roles.
func (a *Authorizer) AllRoles() map[string]identity.Realm {
	out := AllRoles()
	if a == nil || a.store == nil {
		return out
	}
	a.mu.RLock()
	if !a.loaded {
		a.mu.RUnlock()
		a.mu.Lock()
		if !a.loaded {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			a.load(ctx)
			cancel()
		}
		a.mu.Unlock()
		a.mu.RLock()
	}
	defer a.mu.RUnlock()
	for name, d := range a.custom {
		out[name] = d.realm
	}
	return out
}

// RolePermissions lists one role's permissions (built-in or custom).
func (a *Authorizer) RolePermissions(role string) []Permission {
	if perms := RolePermissions(role); perms != nil {
		return perms
	}
	if a == nil || a.store == nil {
		return nil
	}
	a.mu.RLock()
	if !a.loaded {
		a.mu.RUnlock()
		a.mu.Lock()
		if !a.loaded {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			a.load(ctx)
			cancel()
		}
		a.mu.Unlock()
		a.mu.RLock()
	}
	defer a.mu.RUnlock()
	if d, ok := a.custom[role]; ok {
		out := make([]Permission, 0, len(d.perms))
		for p := range d.perms {
			out = append(out, p)
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		return out
	}
	return nil
}

// CustomRoles returns the loaded custom-role definitions, sorted by name.
func (a *Authorizer) CustomRoles() []CustomRole {
	if a == nil || a.store == nil {
		return nil
	}
	a.mu.RLock()
	if !a.loaded {
		a.mu.RUnlock()
		a.mu.Lock()
		if !a.loaded {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			a.load(ctx)
			cancel()
		}
		a.mu.Unlock()
		a.mu.RLock()
	}
	defer a.mu.RUnlock()
	out := make([]CustomRole, 0, len(a.roles))
	for _, r := range a.roles {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
