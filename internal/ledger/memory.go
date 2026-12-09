package ledger

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is the in-memory Store with the same semantics as the
// PostgreSQL store: transactions clone state and commit atomically under
// a mutex (serializable for tests/dev; sandbox only).
type MemoryStore struct {
	mu    sync.Mutex
	state *memState
}

type memState struct {
	accounts    map[string]Account
	balances    map[string]Amount
	journals    map[string]Journal
	idempotency map[string]struct{ hash, journalID string }
	holds       map[string]Hold
	adjustments map[string]Adjustment
	outbox      []OutboxEvent
	sequence    int64
	inbox       map[string]struct {
		hash, status string
		attempts     int
	}
	quarantine []InboxRecord
}

func newMemState() *memState {
	return &memState{
		accounts: map[string]Account{}, balances: map[string]Amount{},
		journals:    map[string]Journal{},
		idempotency: map[string]struct{ hash, journalID string }{},
		holds:       map[string]Hold{}, adjustments: map[string]Adjustment{},
		inbox: map[string]struct {
			hash, status string
			attempts     int
		}{},
	}
}

func (st *memState) clone() *memState {
	out := newMemState()
	for k, v := range st.accounts {
		out.accounts[k] = v
	}
	for k, v := range st.balances {
		out.balances[k] = v
	}
	for k, v := range st.journals {
		out.journals[k] = v
	}
	for k, v := range st.idempotency {
		out.idempotency[k] = v
	}
	for k, v := range st.holds {
		out.holds[k] = v
	}
	for k, v := range st.adjustments {
		out.adjustments[k] = v
	}
	out.outbox = append([]OutboxEvent(nil), st.outbox...)
	out.sequence = st.sequence
	for k, v := range st.inbox {
		out.inbox[k] = v
	}
	out.quarantine = append([]InboxRecord(nil), st.quarantine...)
	return out
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{state: newMemState()} }

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) WithTx(_ context.Context, fn func(Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	work := s.state.clone()
	if err := fn(&memTx{st: work}); err != nil {
		return err
	}
	s.state = work
	return nil
}

func (s *MemoryStore) ListAccountBalances(context.Context) ([]AccountBalance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AccountBalance, 0, len(s.state.accounts))
	for id, acc := range s.state.accounts {
		out = append(out, AccountBalance{Account: acc, Balance: s.state.balances[id]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Account.ID < out[j].Account.ID })
	return out, nil
}

func (s *MemoryStore) JournalByID(_ context.Context, id string) (Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.state.journals[id]
	if !ok {
		return Journal{}, ErrNotFound
	}
	return j, nil
}

func (s *MemoryStore) ListJournals(_ context.Context, ownerUID string, limit int) ([]Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	var out []Journal
	for _, j := range s.state.journals {
		for _, l := range j.Lines {
			if l.Account.OwnerType == "user" && l.Account.OwnerID == ownerUID {
				out = append(out, j)
				break
			}
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if !out[i].CreatedAt.Equal(out[k].CreatedAt) {
			return out[i].CreatedAt.After(out[k].CreatedAt)
		}
		return out[i].ID > out[k].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ListAllJournals(_ context.Context, operation string, limit int) ([]Journal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	out := []Journal{}
	for _, j := range s.state.journals {
		if operation == "" || j.Operation == operation {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if !out[i].CreatedAt.Equal(out[k].CreatedAt) {
			return out[i].CreatedAt.After(out[k].CreatedAt)
		}
		return out[i].ID > out[k].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ListInbox(_ context.Context, limit int) ([]InboxRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	out := []InboxRecord{}
	for key, rec := range s.state.inbox {
		provider, eventID := key, ""
		for i := 0; i < len(key); i++ {
			if key[i] == 0 {
				provider, eventID = key[:i], key[i+1:]
				break
			}
		}
		out = append(out, InboxRecord{Provider: provider, EventID: eventID, BodyHash: rec.hash, Status: rec.status, Attempts: rec.attempts})
	}
	// Quarantine rows count altered deliveries for the same event id.
	qcount := map[string]int{}
	for _, q := range s.state.quarantine {
		qcount[q.Provider+"\x00"+q.EventID]++
	}
	out = append(out, s.state.quarantine...)
	for i := range out {
		if out[i].Status == "quarantined" || out[i].Status == "quarantine_released" {
			out[i].Attempts = qcount[out[i].Provider+"\x00"+out[i].EventID]
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Provider+out[i].EventID < out[k].Provider+out[k].EventID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ListAdjustments(_ context.Context, status string, limit int) ([]Adjustment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	out := []Adjustment{}
	for _, a := range s.state.adjustments {
		if status == "" || string(a.Status) == status {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if !out[i].CreatedAt.Equal(out[k].CreatedAt) {
			return out[i].CreatedAt.After(out[k].CreatedAt)
		}
		return out[i].ID > out[k].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ReleaseQuarantine(_ context.Context, provider, eventID, bodyHash, actor, reason string, now time.Time) (InboxRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.quarantine {
		q := &s.state.quarantine[i]
		if q.Provider == provider && q.EventID == eventID && q.BodyHash == bodyHash {
			if q.Status != "quarantined" {
				return InboxRecord{}, ErrAdjustmentState
			}
			q.Status = "quarantine_released"
			q.ReleasedBy, q.ReleaseReason = actor, reason
			at := now
			q.ReleasedAt = &at
			return *q, nil
		}
	}
	return InboxRecord{}, ErrNotFound
}

func (s *MemoryStore) OutboxPending(_ context.Context, limit int) ([]OutboxEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []OutboxEvent
	for _, e := range s.state.outbox {
		if e.PublishedAt == nil {
			out = append(out, e)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *MemoryStore) MarkOutboxPublished(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.state.outbox {
		if s.state.outbox[i].ID == id {
			s.state.outbox[i].PublishedAt = &now
			return nil
		}
	}
	return ErrNotFound
}

type memTx struct{ st *memState }

func (t *memTx) Idempotency(_ context.Context, key string) (string, string, bool, error) {
	rec, ok := t.st.idempotency[key]
	return rec.hash, rec.journalID, ok, nil
}
func (t *memTx) PutIdempotency(_ context.Context, key, hash, journalID string) error {
	t.st.idempotency[key] = struct{ hash, journalID string }{hash, journalID}
	return nil
}
func (t *memTx) EnsureAccounts(_ context.Context, accounts []Account) error {
	for _, a := range accounts {
		if existing, ok := t.st.accounts[a.ID]; ok {
			if existing != a {
				return ErrValidation
			}
			continue
		}
		t.st.accounts[a.ID] = a
		t.st.balances[a.ID] = Zero()
	}
	return nil
}
func (t *memTx) BalanceForUpdate(_ context.Context, accountID string) (Amount, error) {
	b, ok := t.st.balances[accountID]
	if !ok {
		return Amount{}, ErrNotFound
	}
	return b, nil
}
func (t *memTx) SetBalance(_ context.Context, accountID string, balance Amount) error {
	if _, ok := t.st.accounts[accountID]; !ok {
		return ErrNotFound
	}
	t.st.balances[accountID] = balance
	return nil
}
func (t *memTx) InsertJournal(_ context.Context, j Journal) error {
	if _, ok := t.st.journals[j.ID]; ok {
		return ErrValidation
	}
	t.st.journals[j.ID] = j
	return nil
}
func (t *memTx) JournalByID(_ context.Context, id string) (Journal, error) {
	j, ok := t.st.journals[id]
	if !ok {
		return Journal{}, ErrNotFound
	}
	return j, nil
}
func (t *memTx) InsertOutbox(_ context.Context, e OutboxEvent) error {
	t.st.sequence++
	e.Sequence = t.st.sequence
	t.st.outbox = append(t.st.outbox, e)
	return nil
}
func (t *memTx) CreateHold(_ context.Context, h Hold) error {
	t.st.holds[h.ID] = h
	return nil
}
func (t *memTx) HoldByID(_ context.Context, id string) (Hold, error) {
	h, ok := t.st.holds[id]
	if !ok {
		return Hold{}, ErrNotFound
	}
	return h, nil
}
func (t *memTx) HoldByJournal(_ context.Context, journalID string) (Hold, error) {
	for _, h := range t.st.holds {
		if h.JournalID == journalID {
			return h, nil
		}
	}
	return Hold{}, ErrNotFound
}
func (t *memTx) UpdateHold(_ context.Context, h Hold) error {
	if _, ok := t.st.holds[h.ID]; !ok {
		return ErrNotFound
	}
	t.st.holds[h.ID] = h
	return nil
}
func (t *memTx) CreateAdjustment(_ context.Context, a Adjustment) error {
	t.st.adjustments[a.ID] = a
	return nil
}
func (t *memTx) AdjustmentByID(_ context.Context, id string) (Adjustment, error) {
	a, ok := t.st.adjustments[id]
	if !ok {
		return Adjustment{}, ErrNotFound
	}
	return a, nil
}
func (t *memTx) AdjustmentByKey(_ context.Context, key string) (Adjustment, error) {
	for _, a := range t.st.adjustments {
		if a.IdempotencyKey == key {
			return a, nil
		}
	}
	return Adjustment{}, ErrNotFound
}
func (t *memTx) UpdateAdjustment(_ context.Context, a Adjustment) error {
	if _, ok := t.st.adjustments[a.ID]; !ok {
		return ErrNotFound
	}
	t.st.adjustments[a.ID] = a
	return nil
}
func (t *memTx) InboxByID(_ context.Context, provider, eventID string) (string, string, bool, error) {
	rec, ok := t.st.inbox[provider+"\x00"+eventID]
	return rec.hash, rec.status, ok, nil
}
func (t *memTx) InsertInbox(_ context.Context, provider, eventID, hash, status string, _ []byte) error {
	t.st.inbox[provider+"\x00"+eventID] = struct {
		hash, status string
		attempts     int
	}{hash, status, 1}
	return nil
}

func (t *memTx) RecordInboxDelivery(_ context.Context, provider, eventID string) error {
	key := provider + "\x00" + eventID
	rec, ok := t.st.inbox[key]
	if !ok {
		return ErrNotFound
	}
	rec.attempts++
	t.st.inbox[key] = rec
	return nil
}
func (t *memTx) InsertQuarantine(_ context.Context, provider, eventID, hash string, _ []byte) error {
	t.st.quarantine = append(t.st.quarantine, InboxRecord{
		Provider: provider, EventID: eventID, BodyHash: hash, Status: "quarantined"})
	return nil
}
