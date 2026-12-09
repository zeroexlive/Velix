package monitoring

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Ack is one alert acknowledgement: who acknowledged which rule, when,
// and with what note. Acknowledgements persist even after the alert
// clears; the alert list shows them only while the rule fires.
type Ack struct {
	RuleID string    `json:"rule_id"`
	By     string    `json:"acknowledged_by"`
	At     time.Time `json:"acknowledged_at"`
	Note   string    `json:"note"`
}

// Store persists alert acknowledgements.
type Store interface {
	Acknowledge(ctx context.Context, ruleID, by, note string) error
	ListAcks(ctx context.Context) (map[string]Ack, error)
}

// MemoryStore is the in-memory Store (sandbox dev/tests).
type MemoryStore struct {
	mu   sync.Mutex
	acks map[string]Ack
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{acks: map[string]Ack{}} }

func (s *MemoryStore) Acknowledge(_ context.Context, ruleID, by, note string) error {
	if !ValidRuleID(ruleID) {
		return ErrValidation
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acks[ruleID] = Ack{RuleID: ruleID, By: by, At: time.Now().UTC(), Note: note}
	return nil
}

func (s *MemoryStore) ListAcks(_ context.Context) (map[string]Ack, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]Ack, len(s.acks))
	for k, v := range s.acks {
		out[k] = v
	}
	return out, nil
}

// PostgresStore is the PostgreSQL Store (migration 0026,
// monitoring_alert_acks).
type PostgresStore struct{ Pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{Pool: pool} }

func (s *PostgresStore) Acknowledge(ctx context.Context, ruleID, by, note string) error {
	if !ValidRuleID(ruleID) {
		return ErrValidation
	}
	_, err := s.Pool.Exec(ctx, `INSERT INTO monitoring_alert_acks
		(rule_id, acknowledged_by, acknowledged_at, note) VALUES ($1,$2,now(),$3)
		ON CONFLICT (rule_id) DO UPDATE SET acknowledged_by=EXCLUDED.acknowledged_by,
		acknowledged_at=EXCLUDED.acknowledged_at, note=EXCLUDED.note`,
		ruleID, by, note)
	return err
}

func (s *PostgresStore) ListAcks(ctx context.Context) (map[string]Ack, error) {
	rows, err := s.Pool.Query(ctx, `SELECT rule_id, acknowledged_by, acknowledged_at, note
		FROM monitoring_alert_acks ORDER BY rule_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Ack{}
	for rows.Next() {
		var a Ack
		if err := rows.Scan(&a.RuleID, &a.By, &a.At, &a.Note); err != nil {
			return nil, err
		}
		out[a.RuleID] = a
	}
	return out, rows.Err()
}

// SortedAckRules is a helper for tests: ack rule ids in order.
func SortedAckRules(acks map[string]Ack) []string {
	out := make([]string, 0, len(acks))
	for k := range acks {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
