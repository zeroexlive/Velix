package migrate

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PGDB is the PostgreSQL adapter (schema_migrations bookkeeping table).
type PGDB struct{ Pool *pgxpool.Pool }

func (d PGDB) EnsureTable(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name text PRIMARY KEY, checksum text NOT NULL,
		applied_at timestamptz NOT NULL DEFAULT now())`)
	return err
}

func (d PGDB) Applied(ctx context.Context) (map[string]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT name, checksum FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, sum string
		if err := rows.Scan(&name, &sum); err != nil {
			return nil, err
		}
		out[name] = sum
	}
	return out, rows.Err()
}

func (d PGDB) ApplyOne(ctx context.Context, m Migration) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name, checksum) VALUES ($1,$2)`, m.Name, m.Checksum); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
