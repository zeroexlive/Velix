package deposits

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore is the PostgreSQL Store (migration 0004). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

const addrCols = `id, owner_uid, network, asset_id, wallet_id, address, memo,
	status, attempts, next_retry_at, last_error, created_at, updated_at`

func scanAddress(row pgx.Row) (AddressRecord, error) {
	var a AddressRecord
	err := row.Scan(&a.ID, &a.OwnerUID, &a.Network, &a.AssetID, &a.WalletID,
		&a.Address, &a.Memo, &a.Status, &a.Attempts, &a.NextRetryAt,
		&a.LastError, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

func (s *PostgresStore) UpsertAddress(ctx context.Context, a AddressRecord) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO deposit_addresses (`+addrCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (owner_uid, network, asset_id) DO UPDATE SET
			wallet_id=EXCLUDED.wallet_id, address=EXCLUDED.address,
			memo=EXCLUDED.memo, status=EXCLUDED.status,
			attempts=EXCLUDED.attempts, next_retry_at=EXCLUDED.next_retry_at,
			last_error=EXCLUDED.last_error, updated_at=EXCLUDED.updated_at`,
		a.ID, a.OwnerUID, a.Network, a.AssetID, a.WalletID, a.Address, a.Memo,
		a.Status, a.Attempts, a.NextRetryAt, a.LastError, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return err
	}
	// Mirror provisioning state into the job table.
	jobStatus := "pending"
	if a.Status == AddressActive {
		jobStatus = "done"
	} else if a.Status == AddressFailed {
		jobStatus = "failed"
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO provisioning_jobs
		(id, address_id, owner_uid, network, asset_id, status, attempts,
		 next_retry_at, last_error, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (address_id) DO UPDATE SET status=EXCLUDED.status,
			attempts=EXCLUDED.attempts, next_retry_at=EXCLUDED.next_retry_at,
			last_error=EXCLUDED.last_error, updated_at=EXCLUDED.updated_at`,
		"job_"+a.ID, a.ID, a.OwnerUID, a.Network, a.AssetID, jobStatus,
		a.Attempts, a.NextRetryAt, a.LastError, a.CreatedAt, a.UpdatedAt)
	return err
}

func (s *PostgresStore) AddressByUIDNetwork(ctx context.Context, uid, network, assetID string) (AddressRecord, error) {
	return scanAddress(s.Pool.QueryRow(ctx, `SELECT `+addrCols+` FROM deposit_addresses
		WHERE owner_uid=$1 AND network=$2 AND asset_id=$3`, uid, network, assetID))
}

func (s *PostgresStore) AddressByWallet(ctx context.Context, walletID, network string) (AddressRecord, error) {
	return scanAddress(s.Pool.QueryRow(ctx, `SELECT `+addrCols+` FROM deposit_addresses
		WHERE wallet_id=$1 AND ($2='' OR network=$2) ORDER BY created_at LIMIT 1`, walletID, network))
}

func (s *PostgresStore) listAddresses(ctx context.Context, query string, args ...any) ([]AddressRecord, error) {
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AddressRecord
	for rows.Next() {
		a, err := scanAddress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListAddresses(ctx context.Context, uid string) ([]AddressRecord, error) {
	return s.listAddresses(ctx, `SELECT `+addrCols+` FROM deposit_addresses
		WHERE owner_uid=$1 ORDER BY id`, uid)
}

func (s *PostgresStore) DueProvisioning(ctx context.Context, now time.Time, limit int) ([]AddressRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	return s.listAddresses(ctx, `SELECT `+addrCols+` FROM deposit_addresses
		WHERE status='provisioning' AND (next_retry_at IS NULL OR next_retry_at <= $1)
		ORDER BY created_at LIMIT $2`, now, limit)
}

const depCols = `id, custody_deposit_id, owner_uid, wallet_id, network, asset_id,
	contract, tx_hash, from_address, to_address, amount_atomic::text,
	canonical_amount_atomic::text, block_number, confirmations, confirmations_required,
	status, held, COALESCE(journal_id,''), COALESCE(reversal_journal_id,''),
	freeze_required, reason, created_at, updated_at`

func scanDeposit(row pgx.Row) (Deposit, error) {
	var d Deposit
	err := row.Scan(&d.ID, &d.CustodyDepositID, &d.OwnerUID, &d.WalletID,
		&d.Network, &d.AssetID, &d.Contract, &d.TxHash, &d.FromAddress,
		&d.ToAddress, &d.AmountAtomic, &d.CanonicalAmountAtomic,
		&d.BlockNumber, &d.Confirmations, &d.ConfirmationsRequired, &d.Status, &d.Held,
		&d.JournalID, &d.ReversalJournalID, &d.FreezeRequired, &d.Reason,
		&d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}
func orNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *PostgresStore) UpsertDeposit(ctx context.Context, d Deposit) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO deposits
		(id, custody_deposit_id, owner_uid, wallet_id, network, asset_id,
		 contract, tx_hash, from_address, to_address, amount_atomic,
		 canonical_amount_atomic, block_number, confirmations, confirmations_required,
		 status, held, journal_id, reversal_journal_id, freeze_required,
		 reason, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::numeric,$12::numeric,
		 $13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
		ON CONFLICT (custody_deposit_id) DO UPDATE SET
			owner_uid=EXCLUDED.owner_uid, wallet_id=EXCLUDED.wallet_id,
			network=EXCLUDED.network, asset_id=EXCLUDED.asset_id,
			contract=EXCLUDED.contract, tx_hash=EXCLUDED.tx_hash,
			from_address=EXCLUDED.from_address, to_address=EXCLUDED.to_address,
			amount_atomic=EXCLUDED.amount_atomic,
			canonical_amount_atomic=EXCLUDED.canonical_amount_atomic,
			block_number=EXCLUDED.block_number,
			confirmations=EXCLUDED.confirmations,
			confirmations_required=EXCLUDED.confirmations_required,
			status=EXCLUDED.status, held=EXCLUDED.held,
			journal_id=EXCLUDED.journal_id,
			reversal_journal_id=EXCLUDED.reversal_journal_id,
			freeze_required=EXCLUDED.freeze_required, reason=EXCLUDED.reason,
			updated_at=EXCLUDED.updated_at`,
		d.ID, d.CustodyDepositID, d.OwnerUID, d.WalletID, d.Network, d.AssetID,
		d.Contract, d.TxHash, d.FromAddress, d.ToAddress, orZero(d.AmountAtomic),
		orZero(d.CanonicalAmountAtomic), d.BlockNumber, d.Confirmations, d.ConfirmationsRequired,
		d.Status, d.Held, orNil(d.JournalID), orNil(d.ReversalJournalID),
		d.FreezeRequired, d.Reason, d.CreatedAt, d.UpdatedAt)
	return err
}

func (s *PostgresStore) DepositByCustodyID(ctx context.Context, custodyID string) (Deposit, error) {
	return scanDeposit(s.Pool.QueryRow(ctx, `SELECT `+depCols+` FROM deposits
		WHERE custody_deposit_id=$1`, custodyID))
}

func (s *PostgresStore) DepositByID(ctx context.Context, id string) (Deposit, error) {
	return scanDeposit(s.Pool.QueryRow(ctx, `SELECT `+depCols+` FROM deposits
		WHERE id=$1 OR custody_deposit_id=$1`, id))
}

func (s *PostgresStore) ListDepositsByUID(ctx context.Context, uid string) ([]Deposit, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+depCols+` FROM deposits
		WHERE owner_uid=$1 ORDER BY created_at DESC`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deposit
	for rows.Next() {
		d, err := scanDeposit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresStore) ListWalletIDs(ctx context.Context) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT wallet_id FROM deposit_addresses
		WHERE wallet_id <> '' ORDER BY wallet_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *PostgresStore) InsertCustodyEvent(ctx context.Context, e CustodyEvent) error {
	if e.Attempts == 0 {
		e.Attempts = 1 // the delivery itself
	}
	_, err := s.Pool.Exec(ctx, `INSERT INTO custody_events
		(event_id, event_type, status, detail, body, created_at, updated_at, attempts)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (event_id) DO NOTHING`,
		e.EventID, e.EventType, e.Status, e.Detail, e.Body, e.CreatedAt, e.UpdatedAt, e.Attempts)
	return err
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

func (s *PostgresStore) PendingCustodyEvents(ctx context.Context, limit int) ([]CustodyEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT event_id, event_type, status, detail,
		body, created_at, updated_at, attempts, last_attempt_at FROM custody_events
		WHERE status IN ('pending','failed')
		  AND event_type NOT LIKE 'withdrawal.%' AND event_type NOT LIKE 'sweep.%'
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

func (s *PostgresStore) ListCustodyEvents(ctx context.Context, limit int) ([]CustodyEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT event_id, event_type, status, detail,
		created_at, updated_at, attempts, last_attempt_at FROM custody_events ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CustodyEvent{}
	for rows.Next() {
		var e CustodyEvent
		if err := rows.Scan(&e.EventID, &e.EventType, &e.Status, &e.Detail, &e.CreatedAt, &e.UpdatedAt, &e.Attempts, &e.LastAttemptAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) UpdateCustodyEvent(ctx context.Context, eventID, status, detail string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE custody_events SET status=$2, detail=$3,
		updated_at=now() WHERE event_id=$1`, eventID, status, detail)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) ListAllDeposits(ctx context.Context, limit int) ([]Deposit, error) {
	if limit <= 0 || limit > 10000 {
		limit = 1000
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+depCols+` FROM deposits
		ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deposit
	for rows.Next() {
		d, err := scanDeposit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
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
