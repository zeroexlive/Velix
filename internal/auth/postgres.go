package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// PostgresStore is the PostgreSQL Store (migrations 0001+0002). It is
// exercised in CI against a real PostgreSQL service; see AGENTS.md for
// what was/was not run locally.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	return &PostgresStore{Pool: pool}, nil
}

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

func tableFor(realm identity.Realm) (string, error) {
	switch realm {
	case identity.RealmCustomer:
		return "customer_users", nil
	case identity.RealmStaff:
		return "staff_users", nil
	}
	return "", fmt.Errorf("auth: invalid realm %q", realm)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s *PostgresStore) CreateAccount(ctx context.Context, a Account) error {
	table, err := tableFor(a.Realm)
	if err != nil {
		return err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if a.Realm == identity.RealmStaff {
		_, err = tx.Exec(ctx, `INSERT INTO staff_users
			(id, uid, email, password_hash, locale, status, mfa_required, created_at, updated_at)
			VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,$7,$8,$8)`,
			a.ID, a.UID, a.Email, a.PasswordHash, a.Locale, a.Status, a.MFARequired, a.CreatedAt)
		if err == nil {
			for _, role := range a.Roles {
				if _, err = tx.Exec(ctx, `INSERT INTO staff_roles (staff_id, role) VALUES ($1,$2)`, a.ID, role); err != nil {
					break
				}
			}
		}
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO customer_users
			(id, uid, public_uid, nickname, avatar_id, email, password_hash, locale, status, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9,$10,$10)`,
			a.ID, a.UID, a.PublicUID, a.Nickname, a.AvatarID, a.Email, a.PasswordHash, a.Locale, a.Status, a.CreatedAt)
	}
	_ = table
	if err != nil {
		if isUniqueViolation(err) {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.ConstraintName == "customer_users_public_uid_key" {
				return ErrUIDTaken
			}
			return ErrEmailTaken
		}
		return err
	}
	return tx.Commit(ctx)
}

// accountColsFor: public_uid exists only on customer_users (0017);
// staff rows select ” so scanAccount is shared.
func accountColsFor(realm identity.Realm) string {
	publicUID, nickname, avatarID := `''`, `''`, `'avatar-01'`
	if realm == identity.RealmCustomer {
		publicUID = `COALESCE(public_uid,'')`
		nickname = `COALESCE(nickname,'')`
		avatarID = `COALESCE(avatar_id,'avatar-01')`
	}
	return `id::text, uid, ` + publicUID + `, ` + nickname + `, ` + avatarID + `, email, COALESCE(password_hash,''), locale, COALESCE(timezone,''), status,
	totp_secret_enc, totp_pending_enc, totp_enabled, email_verified_at, created_at, updated_at`
}

func scanAccount(row pgx.Row, realm identity.Realm) (Account, error) {
	var a Account
	a.Realm = realm
	err := row.Scan(&a.ID, &a.UID, &a.PublicUID, &a.Nickname, &a.AvatarID, &a.Email, &a.PasswordHash, &a.Locale, &a.Timezone, &a.Status,
		&a.TOTPSecretEnc, &a.TOTPPendingEnc, &a.TOTPEnabled, &a.EmailVerifiedAt, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return a, err
}

func (s *PostgresStore) loadRoles(ctx context.Context, a *Account) error {
	if a.Realm == identity.RealmCustomer {
		a.Roles = []string{rbac.RoleCustomer}
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT role FROM staff_roles WHERE staff_id=$1 ORDER BY role`, a.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return err
		}
		a.Roles = append(a.Roles, r)
	}
	a.MFARequired = true
	return rows.Err()
}

func (s *PostgresStore) accountWhere(ctx context.Context, realm identity.Realm, where string, arg string) (Account, error) {
	table, err := tableFor(realm)
	if err != nil {
		return Account{}, err
	}
	a, err := scanAccount(s.Pool.QueryRow(ctx, `SELECT `+accountColsFor(realm)+` FROM `+table+` WHERE `+where, arg), realm)
	if err != nil {
		return Account{}, err
	}
	if err := s.loadRoles(ctx, &a); err != nil {
		return Account{}, err
	}
	return a, nil
}

func (s *PostgresStore) AccountByEmail(ctx context.Context, realm identity.Realm, email string) (Account, error) {
	return s.accountWhere(ctx, realm, "email=$1", email)
}
func (s *PostgresStore) AccountByUID(ctx context.Context, realm identity.Realm, uid string) (Account, error) {
	if realm == identity.RealmCustomer && identity.ValidPublicUID(uid) {
		return s.AccountByPublicUID(ctx, uid)
	}
	return s.accountWhere(ctx, realm, "uid=$1", uid)
}

func (s *PostgresStore) AccountByPublicUID(ctx context.Context, publicUID string) (Account, error) {
	if !identity.ValidPublicUID(publicUID) {
		return Account{}, ErrNotFound
	}
	return s.accountWhere(ctx, identity.RealmCustomer, "public_uid=$1", publicUID)
}

func (s *PostgresStore) ListAccounts(ctx context.Context, realm identity.Realm, limit int) ([]Account, error) {
	table, err := tableFor(realm)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+accountColsFor(realm)+` FROM `+table+` ORDER BY created_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows, realm)
		if err != nil {
			return nil, err
		}
		a.PasswordHash = ""
		a.TOTPSecretEnc, a.TOTPPendingEnc = nil, nil
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if err := s.loadRoles(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *PostgresStore) execAccount(ctx context.Context, realm identity.Realm, set string, args ...any) error {
	table, err := tableFor(realm)
	if err != nil {
		return err
	}
	// args[0] is uid; set uses $2.. placeholders.
	tag, err := s.Pool.Exec(ctx, `UPDATE `+table+` SET `+set+`, updated_at=now() WHERE uid=$1`, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) UpdateLocale(ctx context.Context, realm identity.Realm, uid, locale string) error {
	return s.execAccount(ctx, realm, "locale=$2", uid, locale)
}
func (s *PostgresStore) UpdateTimezone(ctx context.Context, realm identity.Realm, uid, timezone string) error {
	return s.execAccount(ctx, realm, "timezone=$2", uid, timezone)
}
func (s *PostgresStore) UpdateProfile(ctx context.Context, uid, nickname, avatarID string) error {
	return s.execAccount(ctx, identity.RealmCustomer, "nickname=$2, avatar_id=$3", uid, nickname, avatarID)
}

func (s *PostgresStore) UpdatePassword(ctx context.Context, realm identity.Realm, uid, hash string) error {
	return s.execAccount(ctx, realm, "password_hash=$2", uid, hash)
}
func (s *PostgresStore) UpdateStatus(ctx context.Context, realm identity.Realm, uid, status string, verifiedAt *time.Time) error {
	if verifiedAt != nil {
		return s.execAccount(ctx, realm, "status=$2, email_verified_at=$3", uid, status, *verifiedAt)
	}
	return s.execAccount(ctx, realm, "status=$2", uid, status)
}
func (s *PostgresStore) SetTOTPPending(ctx context.Context, realm identity.Realm, uid string, enc []byte) error {
	return s.execAccount(ctx, realm, "totp_pending_enc=$2", uid, enc)
}
func (s *PostgresStore) SetTOTPEnabled(ctx context.Context, realm identity.Realm, uid string, enc []byte, enabled bool) error {
	return s.execAccount(ctx, realm, "totp_secret_enc=$2, totp_pending_enc=NULL, totp_enabled=$3", uid, enc, enabled)
}

func (s *PostgresStore) SetStaffRoles(ctx context.Context, uid string, roles []string, grantedBy string) error {
	acc, err := s.AccountByUID(ctx, identity.RealmStaff, uid)
	if err != nil {
		return err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM staff_roles WHERE staff_id=$1`, acc.ID); err != nil {
		return err
	}
	for _, role := range roles {
		var by any
		if grantedBy != "" {
			if granter, err := s.AccountByUID(ctx, identity.RealmStaff, grantedBy); err == nil {
				by = granter.ID
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_roles (staff_id, role, granted_by) VALUES ($1,$2,$3)`, acc.ID, role, by); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) CreateSession(ctx context.Context, sess Session) error {
	acc, err := s.AccountByUID(ctx, sess.Realm, sess.SubjectUID)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO sessions
		(id, realm, subject_id, subject_uid, token_hash, csrf_hash, created_at, expires_at, last_seen_at,
		 browser, os, device_class, ip_prefix)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$7,$9,$10,$11,$12)`,
		sess.ID, sess.Realm, acc.ID, sess.SubjectUID, sess.TokenHash, sess.CSRFHash, sess.CreatedAt, sess.ExpiresAt,
		sess.Browser, sess.OS, sess.DeviceClass, sess.IPPrefix)
	return err
}

const sessionCols = `id::text, realm, subject_uid, token_hash, COALESCE(csrf_hash,''::bytea),
	created_at, expires_at, revoked_at, COALESCE(last_seen_at, created_at), step_up_until,
	COALESCE(browser,''), COALESCE(os,''), COALESCE(device_class,''), COALESCE(ip_prefix,'')`

func scanSession(row pgx.Row) (Session, error) {
	var sess Session
	var realm string
	err := row.Scan(&sess.ID, &realm, &sess.SubjectUID, &sess.TokenHash, &sess.CSRFHash,
		&sess.CreatedAt, &sess.ExpiresAt, &sess.RevokedAt, &sess.LastSeenAt, &sess.StepUpUntil,
		&sess.Browser, &sess.OS, &sess.DeviceClass, &sess.IPPrefix)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	sess.Realm = identity.Realm(realm)
	return sess, err
}

func (s *PostgresStore) SessionByTokenHash(ctx context.Context, hash []byte) (Session, error) {
	return scanSession(s.Pool.QueryRow(ctx, `SELECT `+sessionCols+` FROM sessions WHERE token_hash=$1`, hash))
}

func (s *PostgresStore) ListSessions(ctx context.Context, realm identity.Realm, uid string) ([]Session, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+sessionCols+` FROM sessions
		WHERE realm=$1 AND subject_uid=$2 ORDER BY created_at DESC LIMIT 100`, realm, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *PostgresStore) RevokeSession(ctx context.Context, id string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE sessions SET revoked_at=$2 WHERE id=$1 AND revoked_at IS NULL`, id, now)
	if err == nil && tag.RowsAffected() == 0 {
		// Already revoked is success; unknown id also treated as revoked
		// to keep logout idempotent.
		return nil
	}
	return err
}
func (s *PostgresStore) RevokeSessionsForSubject(ctx context.Context, realm identity.Realm, uid, exceptID string, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE sessions SET revoked_at=$3
		WHERE realm=$1 AND subject_uid=$2 AND revoked_at IS NULL AND ($4='' OR id::text<>$4)`,
		realm, uid, now, exceptID)
	return err
}
func (s *PostgresStore) UpdateSessionStepUp(ctx context.Context, id string, until time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE sessions SET step_up_until=$2 WHERE id=$1`, id, until)
	return err
}
func (s *PostgresStore) TouchSession(ctx context.Context, id string, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE sessions SET last_seen_at=$2 WHERE id=$1`, id, now)
	return err
}

func (s *PostgresStore) CreateToken(ctx context.Context, realm identity.Realm, uid string, purpose TokenPurpose, hash []byte, expires time.Time) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO auth_tokens (realm, subject_uid, purpose, token_hash, expires_at)
		VALUES ($1,$2,$3,$4,$5)`, realm, uid, purpose, hash, expires)
	return err
}

func (s *PostgresStore) ConsumeToken(ctx context.Context, purpose TokenPurpose, hash []byte, now time.Time) (identity.Realm, string, error) {
	var realm, uid string
	err := s.Pool.QueryRow(ctx, `UPDATE auth_tokens SET used_at=$3
		WHERE purpose=$1 AND token_hash=$2 AND used_at IS NULL AND expires_at>$3
		RETURNING realm, subject_uid`, purpose, hash, now).Scan(&realm, &uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", ErrTokenInvalid
	}
	return identity.Realm(realm), uid, err
}

func (s *PostgresStore) ReplaceRecoveryCodes(ctx context.Context, realm identity.Realm, uid string, hashes [][]byte) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM recovery_codes WHERE realm=$1 AND subject_uid=$2`, realm, uid); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.Exec(ctx, `INSERT INTO recovery_codes (realm, subject_uid, code_hash) VALUES ($1,$2,$3)`, realm, uid, h); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ConsumeRecoveryCode(ctx context.Context, realm identity.Realm, uid string, hash []byte, now time.Time) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE recovery_codes SET used_at=$4
		WHERE realm=$1 AND subject_uid=$2 AND code_hash=$3 AND used_at IS NULL`, realm, uid, hash, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s *PostgresStore) CreateOutbox(ctx context.Context, o OutboxIntent) error {
	// V13: the Phase 1 intent table was renamed to auth_email_intent by
	// migration 0016; email_outbox is the durable tranche outbox owned
	// by internal/email. Writing here would fail (wrong columns).
	_, err := s.Pool.Exec(ctx, `INSERT INTO auth_email_intent (realm, subject_uid, purpose, status, created_at)
		VALUES ($1,$2,$3,'unavailable',$4)`, o.Realm, o.UID, o.Purpose, o.CreatedAt)
	return err
}

func (s *PostgresStore) Audit(ctx context.Context, realm identity.Realm, actorUID, action, resource, requestID string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO audit_events (actor_realm, actor_id, action, resource, request_id)
		VALUES ($1,$2,$3,$4,NULLIF($5,''))`, realm, actorUID, action, resource, requestID)
	return err
}

func (s *PostgresStore) ListAudit(ctx context.Context, actorUID, action, query string, limit int) ([]AuditEvent, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text, actor_realm, actor_id, action,
		resource, COALESCE(request_id,''), created_at FROM audit_events
		WHERE ($1='' OR actor_id=$1) AND ($2='' OR action=$2)
		  AND ($3='' OR action ILIKE '%'||$3||'%' OR resource ILIKE '%'||$3||'%'
		       OR actor_id ILIKE '%'||$3||'%')
		ORDER BY created_at DESC LIMIT $4`, actorUID, action, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.ID, &e.ActorRealm, &e.ActorUID, &e.Action,
			&e.Resource, &e.RequestID, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
