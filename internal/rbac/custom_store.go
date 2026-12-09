package rbac

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
)

// MemoryRoleStore is the in-memory RoleStore (sandbox dev/tests). It
// starts seeded with the built-in mirror rows, exactly like the PG
// tables after migration 0001, so authorisation behaviour matches
// PostgreSQL before any custom role exists.
type MemoryRoleStore struct {
	mu    sync.Mutex
	roles map[string]CustomRole
}

func NewMemoryRoleStore() *MemoryRoleStore {
	s := &MemoryRoleStore{roles: map[string]CustomRole{}}
	for name, d := range roles {
		s.roles[name] = CustomRole{
			Name:        name,
			Realm:       d.realm,
			Builtin:     true,
			Permissions: RolePermissions(name),
		}
	}
	return s
}

func (s *MemoryRoleStore) ListRoles(_ context.Context) ([]CustomRole, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CustomRole, 0, len(s.roles))
	for _, r := range s.roles {
		cp := r
		cp.Permissions = sortedUniquePermissions(r.Permissions)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *MemoryRoleStore) GetRole(_ context.Context, name string) (CustomRole, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.roles[name]
	if !ok {
		return CustomRole{}, ErrRoleNotFound
	}
	r.Permissions = sortedUniquePermissions(r.Permissions)
	return r, nil
}

func (s *MemoryRoleStore) CreateRole(_ context.Context, role CustomRole) error {
	if err := ValidateCustomRoleName(role.Name); err != nil {
		return err
	}
	if role.Realm != identity.RealmStaff {
		return ErrRoleValidation
	}
	if err := ValidateCustomPermissions(role.Permissions); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.roles[role.Name]; ok {
		return ErrRoleExists
	}
	now := time.Now().UTC()
	if role.CreatedAt.IsZero() {
		role.CreatedAt = now
	}
	if role.UpdatedAt.IsZero() {
		role.UpdatedAt = now
	}
	role.Builtin = false
	role.Permissions = sortedUniquePermissions(role.Permissions)
	s.roles[role.Name] = role
	return nil
}

func (s *MemoryRoleStore) UpdateRolePermissions(_ context.Context, name string, perms []Permission) (CustomRole, error) {
	if err := ValidateCustomPermissions(perms); err != nil {
		return CustomRole{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.roles[name]
	if !ok {
		return CustomRole{}, ErrRoleNotFound
	}
	if r.Builtin {
		return CustomRole{}, ErrRoleBuiltin
	}
	r.Permissions = sortedUniquePermissions(perms)
	r.UpdatedAt = time.Now().UTC()
	s.roles[name] = r
	return r, nil
}

func (s *MemoryRoleStore) DeleteRole(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.roles[name]
	if !ok {
		return ErrRoleNotFound
	}
	if r.Builtin {
		return ErrRoleBuiltin
	}
	delete(s.roles, name)
	return nil
}
