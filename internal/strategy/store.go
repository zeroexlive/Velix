package strategy

import (
	"context"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MemoryStore is the in-memory Store (sandbox dev/tests).
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]map[string]memRecord // kind -> id -> record
}

type memRecord struct {
	owner, status string
	payload       []byte
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: map[string]map[string]memRecord{}}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) PutRecord(_ context.Context, kind, id, ownerUID, status string, payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records[kind] == nil {
		s.records[kind] = map[string]memRecord{}
	}
	s.records[kind][id] = memRecord{ownerUID, status, append([]byte(nil), payload...)}
	return nil
}

func (s *MemoryStore) GetRecord(_ context.Context, kind, id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[kind][id]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), rec.payload...), nil
}

func (s *MemoryStore) ListRecords(_ context.Context, kind, ownerUID, status string) ([][]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	for id, rec := range s.records[kind] {
		if ownerUID != "" && rec.owner != ownerUID {
			continue
		}
		if status != "" && rec.status != status {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := [][]byte{}
	for _, id := range ids {
		out = append(out, append([]byte(nil), s.records[kind][id].payload...))
	}
	return out, nil
}

// PostgresStore is the PostgreSQL Store (migration 0009). Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

func (s *PostgresStore) PutRecord(ctx context.Context, kind, id, ownerUID, status string, payload []byte) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO strategy_records
		(kind, id, owner_uid, status, payload, updated_at)
		VALUES ($1,$2,$3,$4,$5::jsonb, now())
		ON CONFLICT (kind, id) DO UPDATE SET owner_uid=EXCLUDED.owner_uid,
			status=EXCLUDED.status, payload=EXCLUDED.payload, updated_at=now()`,
		kind, id, ownerUID, status, string(payload))
	return err
}

func (s *PostgresStore) GetRecord(ctx context.Context, kind, id string) ([]byte, error) {
	var payload []byte
	err := s.Pool.QueryRow(ctx, `SELECT payload FROM strategy_records
		WHERE kind=$1 AND id=$2`, kind, id).Scan(&payload)
	if err != nil {
		return nil, ErrNotFound
	}
	return payload, nil
}

func (s *PostgresStore) ListRecords(ctx context.Context, kind, ownerUID, status string) ([][]byte, error) {
	rows, err := s.Pool.Query(ctx, `SELECT payload FROM strategy_records
		WHERE kind=$1 AND ($2='' OR owner_uid=$2) AND ($3='' OR status=$3)
		ORDER BY id`, kind, ownerUID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := [][]byte{}
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		out = append(out, payload)
	}
	return out, rows.Err()
}
