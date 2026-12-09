package rbac

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/identity"
)

// PostgresRoleStore is the PostgreSQL RoleStore over the roles /
// role_permissions tables (migrations 0001 + 0026, which adds the
// builtin/created_by/created_at/updated_at columns and mirrors the full
// current permission vocabulary). The static map in rbac.go stays
// authoritative for built-in roles; this store is the persistence for
// custom definitions and the mirror read for the roles list.
type PostgresRoleStore struct{ Pool *pgxpool.Pool }

func NewPostgresRoleStore(pool *pgxpool.Pool) *PostgresRoleStore {
	return &PostgresRoleStore{Pool: pool}
}

func scanRoleRows(rows pgx.Rows) ([]CustomRole, error) {
	defer rows.Close()
	byName := map[string]*CustomRole{}
	order := []string{}
	for rows.Next() {
		var name, realm string
		var builtin bool
		var createdBy string
		var createdAt, updatedAt time.Time
		var perm *string
		if err := rows.Scan(&name, &realm, &builtin, &createdBy, &createdAt, &updatedAt, &perm); err != nil {
			return nil, err
		}
		r, ok := byName[name]
		if !ok {
			r = &CustomRole{Name: name, Realm: identity.Realm(realm), Builtin: builtin,
				CreatedBy: createdBy, CreatedAt: createdAt, UpdatedAt: updatedAt, Permissions: []Permission{}}
			byName[name] = r
			order = append(order, name)
		}
		if perm != nil {
			r.Permissions = append(r.Permissions, Permission(*perm))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]CustomRole, 0, len(order))
	for _, name := range order {
		r := byName[name]
		r.Permissions = sortedUniquePermissions(r.Permissions)
		out = append(out, *r)
	}
	return out, nil
}

const roleListQuery = `SELECT r.name, r.realm, r.builtin, r.created_by, r.created_at,
	r.updated_at, rp.permission
	FROM roles r LEFT JOIN role_permissions rp ON rp.role = r.name
	ORDER BY r.name, rp.permission`

func (s *PostgresRoleStore) ListRoles(ctx context.Context) ([]CustomRole, error) {
	rows, err := s.Pool.Query(ctx, roleListQuery)
	if err != nil {
		return nil, err
	}
	return scanRoleRows(rows)
}

func (s *PostgresRoleStore) GetRole(ctx context.Context, name string) (CustomRole, error) {
	rows, err := s.Pool.Query(ctx, `SELECT r.name, r.realm, r.builtin, r.created_by, r.created_at,
		r.updated_at, rp.permission
		FROM roles r LEFT JOIN role_permissions rp ON rp.role = r.name
		WHERE r.name = $1 ORDER BY rp.permission`, name)
	if err != nil {
		return CustomRole{}, err
	}
	out, err := scanRoleRows(rows)
	if err != nil {
		return CustomRole{}, err
	}
	if len(out) == 0 {
		return CustomRole{}, ErrRoleNotFound
	}
	return out[0], nil
}

func (s *PostgresRoleStore) CreateRole(ctx context.Context, role CustomRole) error {
	if err := ValidateCustomRoleName(role.Name); err != nil {
		return err
	}
	if role.Realm != identity.RealmStaff {
		return ErrRoleValidation
	}
	if err := ValidateCustomPermissions(role.Permissions); err != nil {
		return err
	}
	now := time.Now().UTC()
	if role.CreatedAt.IsZero() {
		role.CreatedAt = now
	}
	if role.UpdatedAt.IsZero() {
		role.UpdatedAt = now
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `INSERT INTO roles (name, realm, builtin, created_by, created_at, updated_at)
		VALUES ($1,$2,false,$3,$4,$5)`, role.Name, string(role.Realm), role.CreatedBy, role.CreatedAt, role.UpdatedAt)
	if err != nil {
		// A duplicate name is a 409, not a 500: the roles PK raises
		// 23505, and RowsAffected is never 0 on a plain INSERT.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrRoleExists
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrRoleExists
	}
	for _, p := range sortedUniquePermissions(role.Permissions) {
		if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role, permission) VALUES ($1,$2)`,
			role.Name, string(p)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresRoleStore) UpdateRolePermissions(ctx context.Context, name string, perms []Permission) (CustomRole, error) {
	if err := ValidateCustomPermissions(perms); err != nil {
		return CustomRole{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return CustomRole{}, err
	}
	defer tx.Rollback(ctx)
	var builtin bool
	err = tx.QueryRow(ctx, `SELECT builtin FROM roles WHERE name=$1 FOR UPDATE`, name).Scan(&builtin)
	if errors.Is(err, pgx.ErrNoRows) {
		return CustomRole{}, ErrRoleNotFound
	}
	if err != nil {
		return CustomRole{}, err
	}
	if builtin {
		return CustomRole{}, ErrRoleBuiltin
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role=$1`, name); err != nil {
		return CustomRole{}, err
	}
	for _, p := range sortedUniquePermissions(perms) {
		if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role, permission) VALUES ($1,$2)`,
			name, string(p)); err != nil {
			return CustomRole{}, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE roles SET updated_at=now() WHERE name=$1`, name); err != nil {
		return CustomRole{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CustomRole{}, err
	}
	return s.GetRole(ctx, name)
}

func (s *PostgresRoleStore) DeleteRole(ctx context.Context, name string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var builtin bool
	err = tx.QueryRow(ctx, `SELECT builtin FROM roles WHERE name=$1 FOR UPDATE`, name).Scan(&builtin)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRoleNotFound
	}
	if err != nil {
		return err
	}
	if builtin {
		return ErrRoleBuiltin
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role=$1`, name); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM roles WHERE name=$1`, name); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
