package launchgate

import (
	"context"
	"encoding/json"
	"sort"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MemoryStore is the in-memory Store (sandbox dev/tests). It starts
// empty: no evidence is seeded, so every gate evaluates BLOCKED.
type MemoryStore struct {
	mu       sync.Mutex
	evidence map[string]Evidence
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{evidence: map[string]Evidence{}}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) CreateEvidence(_ context.Context, e Evidence) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.evidence[e.ID] = e
	return nil
}

func (s *MemoryStore) UpdateEvidence(_ context.Context, e Evidence) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.evidence[e.ID]; !ok {
		return ErrNotFound
	}
	s.evidence[e.ID] = e
	return nil
}

func (s *MemoryStore) EvidenceByID(_ context.Context, id string) (Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.evidence[id]
	if !ok {
		return Evidence{}, ErrNotFound
	}
	return e, nil
}

func (s *MemoryStore) ListEvidence(_ context.Context, gateID string) ([]Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Evidence{}
	for _, e := range s.evidence {
		if gateID == "" || e.GateID == gateID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// PostgresStore is the PostgreSQL Store (migration 0010). Evidence rows
// are append-mostly: review updates status fields only. Compile-reviewed
// locally; exercised in CI against a real PostgreSQL service.
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Ping(ctx context.Context) error { return s.Pool.Ping(ctx) }

func (s *PostgresStore) CreateEvidence(ctx context.Context, e Evidence) error {
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO launch_gate_evidence
		(id, gate_id, registry_version, kind, status, submitted_by, payload)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)`,
		e.ID, e.GateID, e.RegistryVer, e.Kind, e.Status, e.SubmittedBy, string(payload))
	return err
}

func (s *PostgresStore) UpdateEvidence(ctx context.Context, e Evidence) error {
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE launch_gate_evidence
		SET status=$2, payload=$3::jsonb, updated_at=now() WHERE id=$1`,
		e.ID, e.Status, string(payload))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) EvidenceByID(ctx context.Context, id string) (Evidence, error) {
	var payload []byte
	err := s.Pool.QueryRow(ctx,
		`SELECT payload FROM launch_gate_evidence WHERE id=$1`, id).Scan(&payload)
	if err != nil {
		return Evidence{}, ErrNotFound
	}
	var e Evidence
	if err := json.Unmarshal(payload, &e); err != nil {
		return Evidence{}, err
	}
	return e, nil
}

func (s *PostgresStore) ListEvidence(ctx context.Context, gateID string) ([]Evidence, error) {
	rows, err := s.Pool.Query(ctx, `SELECT payload FROM launch_gate_evidence
		WHERE ($1='' OR gate_id=$1) ORDER BY created_at, id`, gateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Evidence{}
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var e Evidence
		if err := json.Unmarshal(payload, &e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
