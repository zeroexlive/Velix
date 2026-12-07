package referral

import (
	"context"
	"encoding/json"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MemoryStore starts empty: no codes, attributions or policies seeded.
// The implicit commission policy is disabled with rate 0.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]Record // kind|id
}

func NewMemoryStore() *MemoryStore                { return &MemoryStore{records: map[string]Record{}} }
func (s *MemoryStore) Ping(context.Context) error { return nil }

func cloneRecord(r Record) Record {
	out := r
	out.Data = append(json.RawMessage(nil), r.Data...)
	return out
}

func (s *MemoryStore) Put(_ context.Context, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[r.Kind+"|"+r.ID] = cloneRecord(r)
	return nil
}

func (s *MemoryStore) Get(_ context.Context, kind, id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[kind+"|"+id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return cloneRecord(r), nil
}

func (s *MemoryStore) List(_ context.Context, kind, ownerUID, status string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Record{}
	for _, r := range s.records {
		if r.Kind != kind || (ownerUID != "" && r.OwnerUID != ownerUID) ||
			(status != "" && r.Status != status) {
			continue
		}
		out = append(out, cloneRecord(r))
	}
	sortRecords(out)
	return out, nil
}

func sortRecords(out []Record) {
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
}

// PostgresStore is migration 0012; compile-reviewed locally (no live
// PostgreSQL on the cell, CI-wired like the other stores).
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }
func (s *PostgresStore) Ping(ctx context.Context) error  { return s.Pool.Ping(ctx) }

func (s *PostgresStore) Put(ctx context.Context, r Record) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO referral_records
		(kind, id, owner_uid, status, payload, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,$7)
		ON CONFLICT (kind, id) DO UPDATE SET owner_uid=EXCLUDED.owner_uid,
			status=EXCLUDED.status, payload=EXCLUDED.payload,
			updated_at=EXCLUDED.updated_at`,
		r.Kind, r.ID, r.OwnerUID, r.Status, string(r.Data), r.CreatedAt, r.UpdatedAt)
	return err
}

func (s *PostgresStore) Get(ctx context.Context, kind, id string) (Record, error) {
	var r Record
	var payload []byte
	err := s.Pool.QueryRow(ctx, `SELECT kind, id, owner_uid, status, payload, created_at, updated_at
		FROM referral_records WHERE kind=$1 AND id=$2`, kind, id).
		Scan(&r.Kind, &r.ID, &r.OwnerUID, &r.Status, &payload, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return Record{}, ErrNotFound
	}
	r.Data = payload
	return r, nil
}

func (s *PostgresStore) List(ctx context.Context, kind, ownerUID, status string) ([]Record, error) {
	rows, err := s.Pool.Query(ctx, `SELECT kind, id, owner_uid, status, payload, created_at, updated_at
		FROM referral_records
		WHERE kind=$1 AND ($2='' OR owner_uid=$2) AND ($3='' OR status=$3)
		ORDER BY created_at, id`, kind, ownerUID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var r Record
		var payload []byte
		if err := rows.Scan(&r.Kind, &r.ID, &r.OwnerUID, &r.Status, &payload, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Data = payload
		out = append(out, r)
	}
	return out, rows.Err()
}
