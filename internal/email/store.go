package email

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store interface {
	Enqueue(ctx context.Context, rec Record) (Record, bool, error)
	ClaimDue(ctx context.Context, now time.Time, limit int) ([]Record, error)
	MarkSent(ctx context.Context, id string, now time.Time) error
	MarkRetry(ctx context.Context, id, class string, next, now time.Time) error
	MarkDead(ctx context.Context, id, class string, now time.Time) error
	Counts(ctx context.Context) (map[Status]int, error)
	ListRecent(ctx context.Context, limit int) ([]Record, error)
}

// MemoryStore is sandbox-dev/tests only (not durable).
type MemoryStore struct {
	mu    sync.Mutex
	rows  map[string]*Record
	byKey map[string]string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{rows: map[string]*Record{}, byKey: map[string]string{}}
}

func (s *MemoryStore) Enqueue(_ context.Context, rec Record) (Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.byKey[rec.IdempotencyKey]; ok {
		return *s.rows[id], false, nil
	}
	cp := rec
	s.rows[rec.ID] = &cp
	s.byKey[rec.IdempotencyKey] = rec.ID
	return rec, true, nil
}

func (s *MemoryStore) ClaimDue(_ context.Context, now time.Time, limit int) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var due []*Record
	for _, r := range s.rows {
		staleSending := r.Status == StatusSending && now.Sub(r.UpdatedAt) > 10*time.Minute
		if (r.Status == StatusPending || r.Status == StatusRetry) && !r.NextAttemptAt.After(now) || staleSending {
			due = append(due, r)
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].CreatedAt.Before(due[j].CreatedAt) })
	if len(due) > limit {
		due = due[:limit]
	}
	out := make([]Record, 0, len(due))
	for _, r := range due {
		r.Status = StatusSending
		r.Attempts++
		r.UpdatedAt = now
		out = append(out, *r)
	}
	return out, nil
}

func (s *MemoryStore) MarkSent(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.rows[id]; ok {
		r.Status = StatusSent
		r.SentAt = &now
		r.UpdatedAt = now
		r.PayloadEnc = nil // token payload no longer needed
	}
	return nil
}

func (s *MemoryStore) MarkRetry(_ context.Context, id, class string, next, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.rows[id]; ok {
		r.Status = StatusRetry
		r.LastErrorClass = class
		r.NextAttemptAt = next
		r.UpdatedAt = now
	}
	return nil
}

func (s *MemoryStore) MarkDead(_ context.Context, id, class string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.rows[id]; ok {
		r.Status = StatusDead
		r.LastErrorClass = class
		r.UpdatedAt = now
		r.PayloadEnc = nil
	}
	return nil
}

func (s *MemoryStore) Counts(_ context.Context) (map[Status]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[Status]int{}
	for _, r := range s.rows {
		out[r.Status]++
	}
	return out, nil
}

func (s *MemoryStore) ListRecent(_ context.Context, limit int) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []Record
	for _, r := range s.rows {
		cp := *r
		cp.PayloadEnc = nil
		all = append(all, cp)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].CreatedAt.After(all[j].CreatedAt) })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// PostgresStore is the durable outbox (migration 0016).
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

const cols = `id, idempotency_key, kind, locale, masked_recipient, payload_enc,
	status, attempts, next_attempt_at, last_error_class, created_at, updated_at, sent_at`

func scanRec(row pgx.Row) (Record, error) {
	var r Record
	err := row.Scan(&r.ID, &r.IdempotencyKey, &r.Kind, &r.Locale, &r.MaskedRecipient,
		&r.PayloadEnc, &r.Status, &r.Attempts, &r.NextAttemptAt, &r.LastErrorClass,
		&r.CreatedAt, &r.UpdatedAt, &r.SentAt)
	return r, err
}

func (s *PostgresStore) Enqueue(ctx context.Context, rec Record) (Record, bool, error) {
	row := s.Pool.QueryRow(ctx, `INSERT INTO email_outbox (`+cols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (idempotency_key) DO NOTHING RETURNING `+cols,
		rec.ID, rec.IdempotencyKey, rec.Kind, rec.Locale, rec.MaskedRecipient,
		rec.PayloadEnc, rec.Status, rec.Attempts, rec.NextAttemptAt, rec.LastErrorClass,
		rec.CreatedAt, rec.UpdatedAt, rec.SentAt)
	got, err := scanRec(row)
	if err == pgx.ErrNoRows {
		existing, err := scanRec(s.Pool.QueryRow(ctx,
			`SELECT `+cols+` FROM email_outbox WHERE idempotency_key=$1`, rec.IdempotencyKey))
		return existing, false, err
	}
	return got, err == nil, err
}

func (s *PostgresStore) ClaimDue(ctx context.Context, now time.Time, limit int) ([]Record, error) {
	rows, err := s.Pool.Query(ctx, `UPDATE email_outbox SET status='sending',
		attempts=attempts+1, updated_at=$1
		WHERE id IN (SELECT id FROM email_outbox
			WHERE ((status IN ('pending','retry') AND next_attempt_at <= $1)
			    OR (status='sending' AND updated_at < $1 - interval '10 minutes'))
			ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT $2)
		RETURNING `+cols, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		r, err := scanRec(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *PostgresStore) MarkSent(ctx context.Context, id string, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE email_outbox SET status='sent', sent_at=$2,
		updated_at=$2, payload_enc=NULL WHERE id=$1`, id, now)
	return err
}

func (s *PostgresStore) MarkRetry(ctx context.Context, id, class string, next, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE email_outbox SET status='retry',
		last_error_class=$2, next_attempt_at=$3, updated_at=$4 WHERE id=$1`, id, class, next, now)
	return err
}

func (s *PostgresStore) MarkDead(ctx context.Context, id, class string, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `UPDATE email_outbox SET status='dead',
		last_error_class=$2, updated_at=$3, payload_enc=NULL WHERE id=$1`, id, class, now)
	return err
}

func (s *PostgresStore) Counts(ctx context.Context) (map[Status]int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT status, count(*) FROM email_outbox GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[Status]int{}
	for rows.Next() {
		var st Status
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListRecent(ctx context.Context, limit int) ([]Record, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+cols+` FROM email_outbox
		ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		r, err := scanRec(rows)
		if err != nil {
			return nil, err
		}
		r.PayloadEnc = nil
		out = append(out, r)
	}
	return out, rows.Err()
}
