package coverage

import (
	"context"
	"encoding/json"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MemoryStore starts empty: no KB/incident/blacklist fixtures are seeded.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]Record // kind|id
}

func NewMemoryStore() *MemoryStore                { return &MemoryStore{records: map[string]Record{}} }
func (s *MemoryStore) Ping(context.Context) error { return nil }

func clone(r Record) Record {
	out := r
	if r.Data != nil {
		out.Data = map[string]string{}
		for k, v := range r.Data {
			out.Data[k] = v
		}
	}
	out.Content = append([]byte(nil), r.Content...)
	return out
}

func (s *MemoryStore) Put(_ context.Context, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[r.Kind+"|"+r.ID] = clone(r)
	return nil
}

func (s *MemoryStore) Get(_ context.Context, kind, id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[kind+"|"+id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return clone(r), nil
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
		out = append(out, clone(r))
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

// PostgresStore is migration 0011. Attachment bytes live in a BYTEA
// column separate from the JSON payload; compile-reviewed locally.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }
func (s *PostgresStore) Ping(ctx context.Context) error  { return s.Pool.Ping(ctx) }

func (s *PostgresStore) Put(ctx context.Context, r Record) error {
	payload, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO coverage_records
		(kind, id, owner_uid, status, payload, content, updated_at)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6,now())
		ON CONFLICT (kind, id) DO UPDATE SET owner_uid=EXCLUDED.owner_uid,
			status=EXCLUDED.status, payload=EXCLUDED.payload,
			content=EXCLUDED.content, updated_at=now()`,
		r.Kind, r.ID, r.OwnerUID, r.Status, string(payload), r.Content)
	return err
}

func scanRecord(payload, content []byte) (Record, error) {
	var r Record
	if err := json.Unmarshal(payload, &r); err != nil {
		return Record{}, err
	}
	r.Content = content
	return r, nil
}

func (s *PostgresStore) Get(ctx context.Context, kind, id string) (Record, error) {
	var payload, content []byte
	err := s.Pool.QueryRow(ctx, `SELECT payload, content FROM coverage_records
		WHERE kind=$1 AND id=$2`, kind, id).Scan(&payload, &content)
	if err != nil {
		return Record{}, ErrNotFound
	}
	return scanRecord(payload, content)
}

func (s *PostgresStore) List(ctx context.Context, kind, ownerUID, status string) ([]Record, error) {
	rows, err := s.Pool.Query(ctx, `SELECT payload, content FROM coverage_records
		WHERE kind=$1 AND ($2='' OR owner_uid=$2) AND ($3='' OR status=$3)
		ORDER BY created_at, id`, kind, ownerUID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var payload, content []byte
		if err := rows.Scan(&payload, &content); err != nil {
			return nil, err
		}
		r, err := scanRecord(payload, content)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
