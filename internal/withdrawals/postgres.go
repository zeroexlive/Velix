package withdrawals

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0006). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

const wdCols = `id, owner_uid, network, asset_id, destination_address, memo,
	gross_atomic::text, fee_atomic::text, net_atomic::text, status,
	COALESCE(hold_id,''), COALESCE(journal_id,''), custody_id, custody_status,
	chain_tx_hash, idempotency_key, payload_hash, reviewed_by, approved_by,
	reason, dispatch_attempts, fee_policy_id, fee_policy_version,
	COALESCE(estimated_fee_atomic::text,''), COALESCE(actual_fee_atomic::text,''), COALESCE(fee_variance_atomic::text,''),
	fee_recon_status, created_at, updated_at`

func scanWithdrawal(row pgx.Row) (Withdrawal, error) {
	var w Withdrawal
	// V13: wdCols selects 29 columns; the scan previously read only 23,
	// dropping the 6 fee columns added by migration 0015, so every PG
	// read failed with "got 29 and 23". Read all 29, in wdCols order.
	err := row.Scan(&w.ID, &w.OwnerUID, &w.Network, &w.AssetID,
		&w.DestinationAddress, &w.Memo, &w.GrossAtomic, &w.FeeAtomic,
		&w.NetAtomic, &w.Status, &w.HoldID, &w.JournalID, &w.CustodyID,
		&w.CustodyStatus, &w.ChainTxHash, &w.IdempotencyKey, &w.PayloadHash,
		&w.ReviewedBy, &w.ApprovedBy, &w.Reason, &w.DispatchAttempts,
		&w.FeePolicyID, &w.FeePolicyVersion, &w.EstimatedFeeAtomic,
		&w.ActualFeeAtomic, &w.FeeVarianceAtomic, &w.FeeReconStatus,
		&w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *PostgresStore) CreateWithdrawal(ctx context.Context, w Withdrawal) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO withdrawals
		(id, owner_uid, network, asset_id, destination_address, memo,
		 gross_atomic, fee_atomic, net_atomic, status, hold_id, journal_id,
		 custody_id, custody_status, chain_tx_hash, idempotency_key,
		 payload_hash, reviewed_by, approved_by, reason, dispatch_attempts,
		 fee_policy_id, fee_policy_version, estimated_fee_atomic,
		 actual_fee_atomic, fee_variance_atomic, fee_recon_status,
		 created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29)`,
		w.ID, w.OwnerUID, w.Network, w.AssetID, w.DestinationAddress, w.Memo,
		w.GrossAtomic, w.FeeAtomic, w.NetAtomic, w.Status, orNil(w.HoldID),
		orNil(w.JournalID), w.CustodyID, w.CustodyStatus, w.ChainTxHash,
		w.IdempotencyKey, w.PayloadHash, w.ReviewedBy, w.ApprovedBy, w.Reason,
		w.DispatchAttempts, w.FeePolicyID, w.FeePolicyVersion,
		orNil(w.EstimatedFeeAtomic), orNil(w.ActualFeeAtomic),
		orNil(w.FeeVarianceAtomic), w.FeeReconStatus, w.CreatedAt, w.UpdatedAt)
	return err
}

func (s *PostgresStore) UpdateWithdrawal(ctx context.Context, w Withdrawal) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE withdrawals SET
		status=$2, hold_id=$3, journal_id=$4, custody_id=$5, custody_status=$6,
		chain_tx_hash=$7, reviewed_by=$8, approved_by=$9, reason=$10,
		dispatch_attempts=$11, actual_fee_atomic=$12, fee_variance_atomic=$13,
		fee_recon_status=$14, updated_at=$15 WHERE id=$1`,
		w.ID, w.Status, orNil(w.HoldID), orNil(w.JournalID), w.CustodyID,
		w.CustodyStatus, w.ChainTxHash, w.ReviewedBy, w.ApprovedBy, w.Reason,
		w.DispatchAttempts, orNil(w.ActualFeeAtomic), orNil(w.FeeVarianceAtomic),
		w.FeeReconStatus, w.UpdatedAt)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) WithdrawalByID(ctx context.Context, id string) (Withdrawal, error) {
	return scanWithdrawal(s.Pool.QueryRow(ctx,
		`SELECT `+wdCols+` FROM withdrawals WHERE id=$1`, id))
}

func (s *PostgresStore) WithdrawalByIdempotencyKey(ctx context.Context, uid, key string) (Withdrawal, error) {
	return scanWithdrawal(s.Pool.QueryRow(ctx,
		`SELECT `+wdCols+` FROM withdrawals WHERE owner_uid=$1 AND idempotency_key=$2`, uid, key))
}

func (s *PostgresStore) WithdrawalByCustodyID(ctx context.Context, custodyID string) (Withdrawal, error) {
	if custodyID == "" {
		return Withdrawal{}, ErrNotFound
	}
	return scanWithdrawal(s.Pool.QueryRow(ctx,
		`SELECT `+wdCols+` FROM withdrawals WHERE custody_id=$1`, custodyID))
}

func (s *PostgresStore) WithdrawalByExternalRef(ctx context.Context, ref string) (Withdrawal, error) {
	return s.WithdrawalByID(ctx, ref)
}

func (s *PostgresStore) listWithdrawals(ctx context.Context, query string, args ...any) ([]Withdrawal, error) {
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Withdrawal
	for rows.Next() {
		w, err := scanWithdrawal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListWithdrawalsByUID(ctx context.Context, uid string) ([]Withdrawal, error) {
	return s.listWithdrawals(ctx, `SELECT `+wdCols+` FROM withdrawals
		WHERE owner_uid=$1 ORDER BY created_at DESC`, uid)
}

func (s *PostgresStore) ListWithdrawalsByStatus(ctx context.Context, statuses []Status, limit int) ([]Withdrawal, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	strs := make([]string, len(statuses))
	for i, st := range statuses {
		strs[i] = string(st)
	}
	return s.listWithdrawals(ctx, `SELECT `+wdCols+` FROM withdrawals
		WHERE status = ANY($1) ORDER BY created_at DESC LIMIT $2`, strs, limit)
}

func (s *PostgresStore) ListAllWithdrawals(ctx context.Context, limit int) ([]Withdrawal, error) {
	if limit <= 0 || limit > 10000 {
		limit = 1000
	}
	return s.listWithdrawals(ctx, `SELECT `+wdCols+` FROM withdrawals
		ORDER BY created_at DESC LIMIT $1`, limit)
}

const abCols = `id, owner_uid, network, asset_id, address, memo, label, usable_at, created_at`

func scanAddressBook(row pgx.Row) (AddressBookEntry, error) {
	var e AddressBookEntry
	err := row.Scan(&e.ID, &e.OwnerUID, &e.Network, &e.AssetID, &e.Address,
		&e.Memo, &e.Label, &e.UsableAt, &e.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

func (s *PostgresStore) CreateAddressBookEntry(ctx context.Context, e AddressBookEntry) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO address_book (`+abCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (owner_uid, network, asset_id, address, memo) DO NOTHING`,
		e.ID, e.OwnerUID, e.Network, e.AssetID, e.Address, e.Memo, e.Label, e.UsableAt, e.CreatedAt)
	return err
}

func (s *PostgresStore) ListAddressBook(ctx context.Context, uid string) ([]AddressBookEntry, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+abCols+` FROM address_book
		WHERE owner_uid=$1 ORDER BY created_at`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AddressBookEntry
	for rows.Next() {
		e, err := scanAddressBook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) DeleteAddressBookEntry(ctx context.Context, uid, id string) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM address_book WHERE id=$1 AND owner_uid=$2`, id, uid)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) UpdateAddressBookLabel(ctx context.Context, uid, id, label string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE address_book SET label=$3 WHERE id=$1 AND owner_uid=$2`, id, uid, label)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) AddressBookLookup(ctx context.Context, uid, network, assetID, address, memo string) (AddressBookEntry, error) {
	return scanAddressBook(s.Pool.QueryRow(ctx, `SELECT `+abCols+` FROM address_book
		WHERE owner_uid=$1 AND network=$2 AND asset_id=$3 AND address=$4 AND memo=$5`,
		uid, network, assetID, address, memo))
}

const feeCols = `id, network, asset_id, version, flat_atomic::text, bps,
	min_atomic::text, max_atomic::text, status, proposed_by, approved_by,
	reason, created_at, COALESCE(decided_at, 'epoch'::timestamptz)`

func scanFeePolicy(row pgx.Row) (NetworkFeePolicy, error) {
	var p NetworkFeePolicy
	err := row.Scan(&p.ID, &p.Network, &p.AssetID, &p.Version, &p.FlatAtomic,
		&p.Bps, &p.MinAtomic, &p.MaxAtomic, &p.Status, &p.ProposedBy,
		&p.ApprovedBy, &p.Reason, &p.CreatedAt, &p.DecidedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

func (s *PostgresStore) CreateFeePolicy(ctx context.Context, p NetworkFeePolicy) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO network_fee_policies
		(id, network, asset_id, version, flat_atomic, bps, min_atomic,
		 max_atomic, status, proposed_by, approved_by, reason, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		p.ID, p.Network, p.AssetID, p.Version, p.FlatAtomic, p.Bps,
		p.MinAtomic, p.MaxAtomic, p.Status, p.ProposedBy, p.ApprovedBy,
		p.Reason, p.CreatedAt)
	return err
}

func (s *PostgresStore) UpdateFeePolicy(ctx context.Context, p NetworkFeePolicy) error {
	var decided any
	if !p.DecidedAt.IsZero() {
		decided = p.DecidedAt
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE network_fee_policies SET
		status=$2, approved_by=$3, reason=$4, decided_at=$5 WHERE id=$1`,
		p.ID, p.Status, p.ApprovedBy, p.Reason, decided)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) FeePolicyByID(ctx context.Context, id string) (NetworkFeePolicy, error) {
	return scanFeePolicy(s.Pool.QueryRow(ctx,
		`SELECT `+feeCols+` FROM network_fee_policies WHERE id=$1`, id))
}

func (s *PostgresStore) ListFeePolicies(ctx context.Context, network, assetID string) ([]NetworkFeePolicy, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+feeCols+` FROM network_fee_policies
		WHERE ($1='' OR network=$1) AND ($2='' OR asset_id=$2)
		ORDER BY network, asset_id, version DESC LIMIT 500`, network, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NetworkFeePolicy
	for rows.Next() {
		p, err := scanFeePolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ActiveFeePolicy(ctx context.Context, network, assetID string) (NetworkFeePolicy, error) {
	return scanFeePolicy(s.Pool.QueryRow(ctx, `SELECT `+feeCols+`
		FROM network_fee_policies
		WHERE network=$1 AND asset_id=$2 AND status='approved'
		ORDER BY version DESC LIMIT 1`, network, assetID))
}

func (s *PostgresStore) SetFreeze(ctx context.Context, f Freeze) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO withdrawal_freezes
		(owner_uid, reason, set_by, created_at) VALUES ($1,$2,$3,$4)
		ON CONFLICT (owner_uid) DO UPDATE SET reason=EXCLUDED.reason,
			set_by=EXCLUDED.set_by, created_at=EXCLUDED.created_at`,
		f.OwnerUID, f.Reason, f.SetBy, f.CreatedAt)
	return err
}

func (s *PostgresStore) ClearFreeze(ctx context.Context, uid string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM withdrawal_freezes WHERE owner_uid=$1`, uid)
	return err
}

func (s *PostgresStore) FreezeFor(ctx context.Context, uid string) (Freeze, error) {
	var f Freeze
	err := s.Pool.QueryRow(ctx, `SELECT owner_uid, reason, set_by, created_at
		FROM withdrawal_freezes WHERE owner_uid=$1`, uid).
		Scan(&f.OwnerUID, &f.Reason, &f.SetBy, &f.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

func (s *PostgresStore) AppendAudit(ctx context.Context, e AuditEvent) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO withdrawal_audit
		(id, actor_id, action, target_id, reason, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		e.ID, e.ActorID, e.Action, e.TargetID, e.Reason, e.CreatedAt)
	return err
}

func (s *PostgresStore) ListAudit(ctx context.Context, targetID string, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, actor_id, action, target_id, reason, created_at
		FROM withdrawal_audit WHERE ($1='' OR target_id=$1)
		ORDER BY created_at DESC LIMIT $2`, targetID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.ID, &e.ActorID, &e.Action, &e.TargetID, &e.Reason, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const sweepCols = `id, wallet_id, network, asset_id, status, custody_id,
	custody_status, COALESCE(amount_atomic::text,''), reason, created_at, updated_at`

func scanSweep(row pgx.Row) (SweepJob, error) {
	var j SweepJob
	err := row.Scan(&j.ID, &j.WalletID, &j.Network, &j.AssetID, &j.Status,
		&j.CustodyID, &j.CustodyStatus, &j.AmountAtomic, &j.Reason,
		&j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrNotFound
	}
	return j, err
}

func (s *PostgresStore) CreateSweepJob(ctx context.Context, j SweepJob) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO sweep_jobs
		(id, wallet_id, network, asset_id, status, custody_id, custody_status,
		 amount_atomic, reason, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		j.ID, j.WalletID, j.Network, j.AssetID, j.Status, j.CustodyID,
		j.CustodyStatus, orNil(j.AmountAtomic), j.Reason, j.CreatedAt, j.UpdatedAt)
	return err
}

func (s *PostgresStore) UpdateSweepJob(ctx context.Context, j SweepJob) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE sweep_jobs SET status=$2, custody_id=$3,
		custody_status=$4, amount_atomic=$5, reason=$6, updated_at=$7 WHERE id=$1`,
		j.ID, j.Status, j.CustodyID, j.CustodyStatus, orNil(j.AmountAtomic),
		j.Reason, j.UpdatedAt)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) SweepJobByID(ctx context.Context, id string) (SweepJob, error) {
	return scanSweep(s.Pool.QueryRow(ctx, `SELECT `+sweepCols+` FROM sweep_jobs WHERE id=$1`, id))
}

func (s *PostgresStore) ListSweepJobs(ctx context.Context, limit int) ([]SweepJob, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+sweepCols+` FROM sweep_jobs
		ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SweepJob
	for rows.Next() {
		j, err := scanSweep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *PostgresStore) SaveReconSnapshot(ctx context.Context, snap ReconSnapshot) error {
	rows, err := json.Marshal(snap.Rows)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO reconciliation_snapshots
		(id, day, rows, created_at) VALUES ($1,$2::date,$3,$4)
		ON CONFLICT (day) DO UPDATE SET rows=EXCLUDED.rows,
			created_at=EXCLUDED.created_at`,
		snap.ID, snap.Day, rows, snap.CreatedAt)
	return err
}

func scanSnapshot(row pgx.Row) (ReconSnapshot, error) {
	var snap ReconSnapshot
	var raw []byte
	var day time.Time
	err := row.Scan(&snap.ID, &day, &raw, &snap.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return snap, ErrNotFound
	}
	if err != nil {
		return snap, err
	}
	snap.Day = day.Format("2006-01-02")
	if err := json.Unmarshal(raw, &snap.Rows); err != nil {
		return snap, err
	}
	return snap, nil
}

func (s *PostgresStore) LatestReconSnapshot(ctx context.Context) (ReconSnapshot, error) {
	return scanSnapshot(s.Pool.QueryRow(ctx, `SELECT id, day, rows, created_at
		FROM reconciliation_snapshots ORDER BY day DESC LIMIT 1`))
}

func (s *PostgresStore) ListReconSnapshots(ctx context.Context, limit int) ([]ReconSnapshot, error) {
	if limit <= 0 || limit > 366 {
		limit = 30
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, day, rows, created_at
		FROM reconciliation_snapshots ORDER BY day DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReconSnapshot
	for rows.Next() {
		snap, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}

// Custody events share the custody_events table from migration 0004.
func (s *PostgresStore) InsertCustodyEvent(ctx context.Context, eventID, eventType string, body []byte, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO custody_events
		(event_id, event_type, status, detail, body, created_at, updated_at, attempts)
		VALUES ($1,$2,'pending','',$3,$4,$4,1) ON CONFLICT (event_id) DO NOTHING`,
		eventID, eventType, body, now)
	return err
}

func (s *PostgresStore) PendingCustodyEvents(ctx context.Context, limit int) ([]CustodyEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT event_id, event_type, status, detail,
		body, created_at, updated_at, attempts, last_attempt_at FROM custody_events
		WHERE status IN ('pending','failed')
		  AND (event_type LIKE 'withdrawal.%' OR event_type LIKE 'sweep.%')
		ORDER BY created_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CustodyEvent
	for rows.Next() {
		var e CustodyEvent
		if err := rows.Scan(&e.EventID, &e.EventType, &e.Status, &e.Detail,
			&e.Body, &e.CreatedAt, &e.UpdatedAt, &e.Attempts, &e.LastAttemptAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RecordCustodyEventAttempt counts one processing pass over the event.
func (s *PostgresStore) RecordCustodyEventAttempt(ctx context.Context, eventID string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE custody_events
		SET attempts=attempts+1, last_attempt_at=now(), updated_at=now()
		WHERE event_id=$1`, eventID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) UpdateCustodyEvent(ctx context.Context, eventID, status, detail string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE custody_events SET status=$2, detail=$3,
		updated_at=now() WHERE event_id=$1`, eventID, status, detail)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) CustodyEventByID(ctx context.Context, eventID string) (CustodyEvent, error) {
	var e CustodyEvent
	err := s.Pool.QueryRow(ctx, `SELECT event_id, event_type, status, detail,
		body, created_at, updated_at, attempts, last_attempt_at FROM custody_events WHERE event_id=$1`, eventID).
		Scan(&e.EventID, &e.EventType, &e.Status, &e.Detail, &e.Body, &e.CreatedAt, &e.UpdatedAt, &e.Attempts, &e.LastAttemptAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CustodyEvent{}, ErrNotFound
	}
	return e, err
}
