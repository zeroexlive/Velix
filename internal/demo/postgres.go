package demo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore persists demo accounts (migration 0014). Demo ledger
// and demo engine state live in the separate `demo` PostgreSQL schema
// (same table shapes as public ledger/trading, reached via a pool whose
// search_path is demo,public) so demo journals/orders/trades can never
// appear in real trial balances, volume or stats. Compile-reviewed
// locally; exercised in CI against real PostgreSQL.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }
func (s *PostgresStore) Ping(ctx context.Context) error  { return s.Pool.Ping(ctx) }

func (s *PostgresStore) Put(ctx context.Context, a Account) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO demo_accounts
		(id, owner_uid, guest_token_hash, generation, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET owner_uid=EXCLUDED.owner_uid,
			guest_token_hash=EXCLUDED.guest_token_hash,
			generation=EXCLUDED.generation, updated_at=EXCLUDED.updated_at`,
		a.ID, a.OwnerUID, a.GuestTokenHash, a.Generation, a.CreatedAt, a.UpdatedAt)
	return err
}

func scanAccount(row pgx.Row) (Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.OwnerUID, &a.GuestTokenHash, &a.Generation, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return a, err
}

const accountCols = `id, owner_uid, guest_token_hash, generation, created_at, updated_at`

func (s *PostgresStore) Get(ctx context.Context, id string) (Account, error) {
	return scanAccount(s.Pool.QueryRow(ctx,
		`SELECT `+accountCols+` FROM demo_accounts WHERE id=$1`, id))
}
func (s *PostgresStore) ByOwner(ctx context.Context, ownerUID string) (Account, error) {
	if ownerUID == "" {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.Pool.QueryRow(ctx,
		`SELECT `+accountCols+` FROM demo_accounts WHERE owner_uid=$1`, ownerUID))
}
func (s *PostgresStore) ByGuestTokenHash(ctx context.Context, hash string) (Account, error) {
	if hash == "" {
		return Account{}, ErrNotFound
	}
	return scanAccount(s.Pool.QueryRow(ctx,
		`SELECT `+accountCols+` FROM demo_accounts WHERE guest_token_hash=$1`, hash))
}
