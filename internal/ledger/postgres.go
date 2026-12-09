package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0003). Amounts move as
// decimal strings cast to NUMERIC(78,0); never float. Exercised in CI
// against a real PostgreSQL service (see AGENTS.md for local run status).
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

func (s *PostgresStore) WithTx(ctx context.Context, fn func(Tx) error) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(&pgTx{tx: tx}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const accountCols = `a.id, a.owner_type, a.owner_id, a.asset_id, a.kind, a.normal_side, a.allow_negative`

func scanAccountBalance(rows pgx.Rows) (AccountBalance, error) {
	var ab AccountBalance
	var bal string
	err := rows.Scan(&ab.Account.ID, &ab.Account.OwnerType, &ab.Account.OwnerID,
		&ab.Account.AssetID, &ab.Account.Kind, &ab.Account.NormalSide,
		&ab.Account.AllowNegative, &bal)
	if err != nil {
		return ab, err
	}
	ab.Balance, err = ParseAtomic(bal)
	return ab, err
}

func (s *PostgresStore) ListAccountBalances(ctx context.Context) ([]AccountBalance, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+accountCols+`, b.balance::text
		FROM ledger_accounts a JOIN ledger_balances b ON b.account_id = a.id
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountBalance
	for rows.Next() {
		ab, err := scanAccountBalance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ab)
	}
	return out, rows.Err()
}

func journalByID(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id string) (Journal, error) {
	var j Journal
	err := q.QueryRow(ctx, `SELECT id, operation, idempotency_key, actor_id, reason,
		COALESCE(reversal_of,''), created_at FROM journals WHERE id=$1`, id).
		Scan(&j.ID, &j.Operation, &j.IdempotencyKey, &j.ActorID, &j.Reason, &j.ReversalOf, &j.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Journal{}, ErrNotFound
	}
	if err != nil {
		return Journal{}, err
	}
	rows, err := q.Query(ctx, `SELECT `+accountCols+`, l.side, l.amount::text
		FROM journal_lines l JOIN ledger_accounts a ON a.id = l.account_id
		WHERE l.journal_id=$1 ORDER BY l.id`, id)
	if err != nil {
		return Journal{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Line
		var amt string
		if err := rows.Scan(&l.Account.ID, &l.Account.OwnerType, &l.Account.OwnerID,
			&l.Account.AssetID, &l.Account.Kind, &l.Account.NormalSide,
			&l.Account.AllowNegative, &l.Side, &amt); err != nil {
			return Journal{}, err
		}
		if l.Amount, err = ParseAtomic(amt); err != nil {
			return Journal{}, err
		}
		j.Lines = append(j.Lines, l)
	}
	return j, rows.Err()
}

func (s *PostgresStore) JournalByID(ctx context.Context, id string) (Journal, error) {
	return journalByID(ctx, s.Pool, id)
}

func (s *PostgresStore) ListJournals(ctx context.Context, ownerUID string, limit int) ([]Journal, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT j.id, j.created_at FROM journals j
		JOIN journal_lines l ON l.journal_id = j.id
		JOIN ledger_accounts a ON a.id = l.account_id
		WHERE a.owner_type='user' AND a.owner_id=$1
		ORDER BY j.created_at DESC, j.id DESC LIMIT $2`, ownerUID, limit)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		var created any
		if err := rows.Scan(&id, &created); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Journal, 0, len(ids))
	for _, id := range ids {
		j, err := journalByID(ctx, s.Pool, id)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func (s *PostgresStore) ListAllJournals(ctx context.Context, operation string, limit int) ([]Journal, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `SELECT id FROM journals
		WHERE ($1='' OR operation=$1) ORDER BY created_at DESC, id DESC LIMIT $2`, operation, limit)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Journal, 0, len(ids))
	for _, id := range ids {
		j, err := journalByID(ctx, s.Pool, id)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, nil
}

func (s *PostgresStore) ListInbox(ctx context.Context, limit int) ([]InboxRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT provider, event_id, body_hash, status, created_at,
		released_by, release_reason, released_at, attempts FROM (
		SELECT provider, event_id, body_hash, status, created_at,
			'' AS released_by, '' AS release_reason, NULL::timestamptz AS released_at,
			attempts
			FROM inbox_events
		UNION ALL
		SELECT provider, event_id, body_hash,
			CASE WHEN released_at IS NULL THEN 'quarantined' ELSE 'quarantine_released' END,
			created_at, COALESCE(released_by,''), COALESCE(release_reason,''), released_at,
			(SELECT COUNT(*) FROM inbox_quarantine q2
				WHERE q2.provider = inbox_quarantine.provider
				AND q2.event_id = inbox_quarantine.event_id)
			FROM inbox_quarantine
	) inbox ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxRecord{}
	for rows.Next() {
		var rec InboxRecord
		if err := rows.Scan(&rec.Provider, &rec.EventID, &rec.BodyHash, &rec.Status, &rec.CreatedAt,
			&rec.ReleasedBy, &rec.ReleaseReason, &rec.ReleasedAt, &rec.Attempts); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListAdjustments(ctx context.Context, status string, limit int) ([]Adjustment, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+adjCols+` FROM adjustments
		WHERE ($1='' OR status=$1) ORDER BY created_at DESC, id DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Adjustment{}
	for rows.Next() {
		a, err := scanAdjustment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ReleaseQuarantine(ctx context.Context, provider, eventID, bodyHash, actor, reason string, now time.Time) (InboxRecord, error) {
	var rec InboxRecord
	err := s.Pool.QueryRow(ctx, `UPDATE inbox_quarantine
		SET released_by=$4, release_reason=$5, released_at=$6
		WHERE id = (SELECT id FROM inbox_quarantine
			WHERE provider=$1 AND event_id=$2 AND body_hash=$3 AND released_at IS NULL
			ORDER BY id LIMIT 1)
		RETURNING provider, event_id, body_hash, 'quarantine_released', created_at,
			released_by, release_reason, released_at`,
		provider, eventID, bodyHash, actor, reason, now).
		Scan(&rec.Provider, &rec.EventID, &rec.BodyHash, &rec.Status, &rec.CreatedAt,
			&rec.ReleasedBy, &rec.ReleaseReason, &rec.ReleasedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// Distinguish already-released from never-quarantined.
		var released bool
		qerr := s.Pool.QueryRow(ctx, `SELECT released_at IS NOT NULL FROM inbox_quarantine
			WHERE provider=$1 AND event_id=$2 AND body_hash=$3 ORDER BY id LIMIT 1`,
			provider, eventID, bodyHash).Scan(&released)
		if qerr == nil && released {
			return InboxRecord{}, ErrAdjustmentState
		}
		return InboxRecord{}, ErrNotFound
	}
	return rec, err
}

func (s *PostgresStore) OutboxPending(ctx context.Context, limit int) ([]OutboxEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, sequence, topic, aggregate_id, payload, created_at, published_at
		FROM outbox_events WHERE published_at IS NULL ORDER BY sequence LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxEvent
	for rows.Next() {
		var e OutboxEvent
		if err := rows.Scan(&e.ID, &e.Sequence, &e.Topic, &e.AggregateID, &e.Payload, &e.CreatedAt, &e.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) MarkOutboxPublished(ctx context.Context, id string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE outbox_events SET published_at=$2 WHERE id=$1 AND published_at IS NULL`, id, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type pgTx struct{ tx pgx.Tx }

func (t *pgTx) Idempotency(ctx context.Context, key string) (string, string, bool, error) {
	var hash, journalID string
	err := t.tx.QueryRow(ctx, `SELECT payload_hash, journal_id FROM idempotency_records WHERE key=$1`, key).
		Scan(&hash, &journalID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	return hash, journalID, err == nil, err
}
func (t *pgTx) PutIdempotency(ctx context.Context, key, hash, journalID string) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO idempotency_records (key, payload_hash, journal_id) VALUES ($1,$2,$3)`,
		key, hash, journalID)
	return err
}
func (t *pgTx) EnsureAccounts(ctx context.Context, accounts []Account) error {
	for _, a := range accounts {
		if _, err := t.tx.Exec(ctx, `INSERT INTO ledger_accounts
			(id, owner_type, owner_id, asset_id, kind, normal_side, allow_negative)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (id) DO NOTHING`,
			a.ID, a.OwnerType, a.OwnerID, a.AssetID, a.Kind, a.NormalSide, a.AllowNegative); err != nil {
			return err
		}
		if _, err := t.tx.Exec(ctx, `INSERT INTO ledger_balances (account_id) VALUES ($1)
			ON CONFLICT (account_id) DO NOTHING`, a.ID); err != nil {
			return err
		}
	}
	return nil
}
func (t *pgTx) BalanceForUpdate(ctx context.Context, accountID string) (Amount, error) {
	var bal string
	err := t.tx.QueryRow(ctx, `SELECT balance::text FROM ledger_balances WHERE account_id=$1 FOR UPDATE`, accountID).Scan(&bal)
	if errors.Is(err, pgx.ErrNoRows) {
		return Amount{}, ErrNotFound
	}
	if err != nil {
		return Amount{}, err
	}
	return ParseAtomic(bal)
}
func (t *pgTx) SetBalance(ctx context.Context, accountID string, balance Amount) error {
	tag, err := t.tx.Exec(ctx, `UPDATE ledger_balances
		SET balance=$2::numeric, version=version+1, updated_at=now() WHERE account_id=$1`,
		accountID, balance.String())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
func (t *pgTx) InsertJournal(ctx context.Context, j Journal) error {
	var reversalOf any
	if j.ReversalOf != "" {
		reversalOf = j.ReversalOf
	}
	if _, err := t.tx.Exec(ctx, `INSERT INTO journals
		(id, operation, idempotency_key, actor_id, reason, reversal_of, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		j.ID, j.Operation, j.IdempotencyKey, j.ActorID, j.Reason, reversalOf, j.CreatedAt); err != nil {
		return err
	}
	for _, l := range j.Lines {
		if _, err := t.tx.Exec(ctx, `INSERT INTO journal_lines
			(journal_id, account_id, asset_id, side, amount)
			VALUES ($1,$2,$3,$4,$5::numeric)`,
			j.ID, l.Account.ID, l.Account.AssetID, l.Side, l.Amount.String()); err != nil {
			return err
		}
	}
	return nil
}
func (t *pgTx) JournalByID(ctx context.Context, id string) (Journal, error) {
	return journalByID(ctx, t.tx, id)
}
func (t *pgTx) InsertOutbox(ctx context.Context, e OutboxEvent) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO outbox_events (id, topic, aggregate_id, payload, created_at)
		VALUES ($1,$2,$3,$4,$5)`, e.ID, e.Topic, e.AggregateID, e.Payload, e.CreatedAt)
	return err
}

const holdCols = `id, owner_uid, asset_id, amount::text, remaining::text, purpose, status, journal_id, created_at, updated_at`

func scanHold(row pgx.Row) (Hold, error) {
	var h Hold
	var amt, rem string
	err := row.Scan(&h.ID, &h.OwnerUID, &h.AssetID, &amt, &rem, &h.Purpose, &h.Status, &h.JournalID, &h.CreatedAt, &h.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrNotFound
	}
	if err != nil {
		return Hold{}, err
	}
	if h.Amount, err = ParseAtomic(amt); err != nil {
		return Hold{}, err
	}
	h.Remaining, err = ParseAtomic(rem)
	return h, err
}
func (t *pgTx) CreateHold(ctx context.Context, h Hold) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO holds
		(id, owner_uid, asset_id, amount, remaining, purpose, status, journal_id, created_at, updated_at)
		VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6,$7,$8,$9,$10)`,
		h.ID, h.OwnerUID, h.AssetID, h.Amount.String(), h.Remaining.String(),
		h.Purpose, h.Status, h.JournalID, h.CreatedAt, h.UpdatedAt)
	return err
}
func (t *pgTx) HoldByID(ctx context.Context, id string) (Hold, error) {
	return scanHold(t.tx.QueryRow(ctx, `SELECT `+holdCols+` FROM holds WHERE id=$1 FOR UPDATE`, id))
}
func (t *pgTx) HoldByJournal(ctx context.Context, journalID string) (Hold, error) {
	return scanHold(t.tx.QueryRow(ctx, `SELECT `+holdCols+` FROM holds WHERE journal_id=$1`, journalID))
}
func (t *pgTx) UpdateHold(ctx context.Context, h Hold) error {
	tag, err := t.tx.Exec(ctx, `UPDATE holds SET remaining=$2::numeric, status=$3, updated_at=$4 WHERE id=$1`,
		h.ID, h.Remaining.String(), h.Status, h.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const adjCols = `id, idempotency_key, payload_hash, maker_id, approver_id, owner_uid,
	asset_id, direction, amount::text, reason, status, COALESCE(journal_id,''), created_at, updated_at`

func scanAdjustment(row pgx.Row) (Adjustment, error) {
	var a Adjustment
	var amt string
	err := row.Scan(&a.ID, &a.IdempotencyKey, &a.PayloadHash, &a.MakerID, &a.ApproverID,
		&a.OwnerUID, &a.AssetID, &a.Direction, &amt, &a.Reason, &a.Status, &a.JournalID,
		&a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Adjustment{}, ErrNotFound
	}
	if err != nil {
		return Adjustment{}, err
	}
	a.Amount, err = ParseAtomic(amt)
	return a, err
}
func (t *pgTx) CreateAdjustment(ctx context.Context, a Adjustment) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO adjustments
		(id, idempotency_key, payload_hash, maker_id, approver_id, owner_uid, asset_id,
		 direction, amount, reason, status, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::numeric,$10,$11,$12,$13)`,
		a.ID, a.IdempotencyKey, a.PayloadHash, a.MakerID, a.ApproverID, a.OwnerUID,
		a.AssetID, a.Direction, a.Amount.String(), a.Reason, a.Status, a.CreatedAt, a.UpdatedAt)
	return err
}
func (t *pgTx) AdjustmentByID(ctx context.Context, id string) (Adjustment, error) {
	return scanAdjustment(t.tx.QueryRow(ctx, `SELECT `+adjCols+` FROM adjustments WHERE id=$1 FOR UPDATE`, id))
}
func (t *pgTx) AdjustmentByKey(ctx context.Context, key string) (Adjustment, error) {
	return scanAdjustment(t.tx.QueryRow(ctx, `SELECT `+adjCols+` FROM adjustments WHERE idempotency_key=$1`, key))
}
func (t *pgTx) UpdateAdjustment(ctx context.Context, a Adjustment) error {
	var journalID any
	if a.JournalID != "" {
		journalID = a.JournalID
	}
	tag, err := t.tx.Exec(ctx, `UPDATE adjustments
		SET approver_id=$2, status=$3, journal_id=$4, updated_at=$5 WHERE id=$1`,
		a.ID, a.ApproverID, a.Status, journalID, a.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
func (t *pgTx) InboxByID(ctx context.Context, provider, eventID string) (string, string, bool, error) {
	var hash, status string
	err := t.tx.QueryRow(ctx, `SELECT body_hash, status FROM inbox_events WHERE provider=$1 AND event_id=$2`,
		provider, eventID).Scan(&hash, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	return hash, status, err == nil, err
}
func (t *pgTx) InsertInbox(ctx context.Context, provider, eventID, hash, status string, body []byte) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inbox_events (provider, event_id, body_hash, status, body)
		VALUES ($1,$2,$3,$4,$5)`, provider, eventID, hash, status, body)
	return err
}
func (t *pgTx) RecordInboxDelivery(ctx context.Context, provider, eventID string) error {
	tag, err := t.tx.Exec(ctx, `UPDATE inbox_events SET attempts=attempts+1
		WHERE provider=$1 AND event_id=$2`, provider, eventID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (t *pgTx) InsertQuarantine(ctx context.Context, provider, eventID, hash string, body []byte) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO inbox_quarantine (provider, event_id, body_hash, body)
		VALUES ($1,$2,$3,$4)`, provider, eventID, hash, body)
	return err
}
