package account

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0007). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

const keyCols = `id, owner_uid, name, prefix, secret_hash, scopes, ip_allowlist,
	created_at, last_used_at, revoked_at, expires_at`

func scanKey(row pgx.Row) (APIKey, error) {
	var k APIKey
	err := row.Scan(&k.ID, &k.OwnerUID, &k.Name, &k.Prefix, &k.SecretHash,
		&k.Scopes, &k.IPAllowlist, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt, &k.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, ErrNotFound
	}
	return k, err
}

func (s *PostgresStore) CreateAPIKey(ctx context.Context, k APIKey) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO api_keys
		(id, owner_uid, name, prefix, secret_hash, scopes, ip_allowlist, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		k.ID, k.OwnerUID, k.Name, k.Prefix, k.SecretHash, k.Scopes,
		k.IPAllowlist, k.CreatedAt, k.ExpiresAt)
	return err
}

func (s *PostgresStore) ListAPIKeys(ctx context.Context, uid string) ([]APIKey, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+keyCols+` FROM api_keys
		WHERE owner_uid=$1 ORDER BY created_at DESC`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *PostgresStore) APIKeyByHash(ctx context.Context, hash []byte) (APIKey, error) {
	return scanKey(s.Pool.QueryRow(ctx,
		`SELECT `+keyCols+` FROM api_keys WHERE secret_hash=$1`, hash))
}

func (s *PostgresStore) RevokeAPIKey(ctx context.Context, uid, id string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE api_keys SET revoked_at=$3
		WHERE id=$1 AND owner_uid=$2 AND revoked_at IS NULL`, id, uid, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		// Already revoked is a no-op success; unknown/other-owner is not.
		var exists bool
		err = s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM api_keys
			WHERE id=$1 AND owner_uid=$2)`, id, uid).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

func (s *PostgresStore) TouchAPIKey(ctx context.Context, id string, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE api_keys SET last_used_at=$2 WHERE id=$1`, id, now)
	return err
}

func (s *PostgresStore) InsertNotification(ctx context.Context, n Notification) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO notifications
		(id, owner_uid, kind, resource_id, detail, dedup_key, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (dedup_key) DO NOTHING`,
		n.ID, n.OwnerUID, n.Kind, n.ResourceID, n.Detail, n.DedupKey, n.CreatedAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

const notifCols = `id, owner_uid, kind, resource_id, detail, dedup_key, created_at, read_at`

func scanNotification(row pgx.Row) (Notification, error) {
	var n Notification
	err := row.Scan(&n.ID, &n.OwnerUID, &n.Kind, &n.ResourceID, &n.Detail,
		&n.DedupKey, &n.CreatedAt, &n.ReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return n, ErrNotFound
	}
	return n, err
}

func (s *PostgresStore) ListNotifications(ctx context.Context, uid string, unreadOnly bool, limit int) ([]Notification, error) {
	q := `SELECT ` + notifCols + ` FROM notifications WHERE owner_uid=$1`
	if unreadOnly {
		q += ` AND read_at IS NULL`
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT $2`
	rows, err := s.Pool.Query(ctx, q, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		n, err := scanNotification(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *PostgresStore) CountUnread(ctx context.Context, uid string) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM notifications
		WHERE owner_uid=$1 AND read_at IS NULL`, uid).Scan(&n)
	return n, err
}

func (s *PostgresStore) MarkNotificationRead(ctx context.Context, uid, id string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE notifications SET read_at=$3
		WHERE id=$1 AND owner_uid=$2 AND read_at IS NULL`, id, uid, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		err = s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notifications
			WHERE id=$1 AND owner_uid=$2)`, id, uid).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

func (s *PostgresStore) MarkAllNotificationsRead(ctx context.Context, uid string, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE notifications SET read_at=$2
		WHERE owner_uid=$1 AND read_at IS NULL`, uid, now)
	return err
}

func (s *PostgresStore) GetPreferences(ctx context.Context, uid string) (Preferences, bool, error) {
	var p Preferences
	err := s.Pool.QueryRow(ctx, `SELECT owner_uid, trades, deposits, withdrawals,
		security, email FROM notification_preferences WHERE owner_uid=$1`, uid).
		Scan(&p.OwnerUID, &p.Trades, &p.Deposits, &p.Withdrawals, &p.Security, &p.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preferences{}, false, nil
	}
	if err != nil {
		return Preferences{}, false, err
	}
	return p, true, nil
}

func (s *PostgresStore) PutPreferences(ctx context.Context, p Preferences) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO notification_preferences
		(owner_uid, trades, deposits, withdrawals, security, email, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,now())
		ON CONFLICT (owner_uid) DO UPDATE SET trades=$2, deposits=$3,
			withdrawals=$4, security=$5, email=$6, updated_at=now()`,
		p.OwnerUID, p.Trades, p.Deposits, p.Withdrawals, p.Security, p.Email)
	return err
}

func (s *PostgresStore) InsertLoginEvent(ctx context.Context, e LoginEvent) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO login_events
		(id, owner_uid, realm, success, reason, ip, user_agent, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		e.ID, e.OwnerUID, e.Realm, e.Success, e.Reason, e.IP, e.UserAgent, e.CreatedAt)
	return err
}

func (s *PostgresStore) ListLoginEvents(ctx context.Context, uid string, limit int) ([]LoginEvent, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, owner_uid, realm, success, reason,
		ip, user_agent, created_at FROM login_events
		WHERE owner_uid=$1 ORDER BY created_at DESC, id DESC LIMIT $2`, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoginEvent
	for rows.Next() {
		var e LoginEvent
		if err := rows.Scan(&e.ID, &e.OwnerUID, &e.Realm, &e.Success, &e.Reason,
			&e.IP, &e.UserAgent, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
