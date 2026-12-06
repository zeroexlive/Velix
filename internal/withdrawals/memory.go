package withdrawals

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

type MemoryStore struct {
	mu          sync.Mutex
	withdrawals map[string]Withdrawal
	addressBook map[string]AddressBookEntry
	freezes     map[string]Freeze
	audit       []AuditEvent
	sweeps      map[string]SweepJob
	snapshots   []ReconSnapshot
	events      map[string]CustodyEvent
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		withdrawals: map[string]Withdrawal{},
		addressBook: map[string]AddressBookEntry{},
		freezes:     map[string]Freeze{},
		sweeps:      map[string]SweepJob{},
		events:      map[string]CustodyEvent{},
	}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) CreateWithdrawal(_ context.Context, w Withdrawal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.withdrawals[w.ID]; ok {
		return ErrConflict
	}
	s.withdrawals[w.ID] = w
	return nil
}

func (s *MemoryStore) UpdateWithdrawal(_ context.Context, w Withdrawal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.withdrawals[w.ID]; !ok {
		return ErrNotFound
	}
	s.withdrawals[w.ID] = w
	return nil
}

func (s *MemoryStore) WithdrawalByID(_ context.Context, id string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.withdrawals[id]
	if !ok {
		return Withdrawal{}, ErrNotFound
	}
	return w, nil
}

func (s *MemoryStore) WithdrawalByIdempotencyKey(_ context.Context, uid, key string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.withdrawals {
		if w.OwnerUID == uid && w.IdempotencyKey == key {
			return w, nil
		}
	}
	return Withdrawal{}, ErrNotFound
}

func (s *MemoryStore) WithdrawalByCustodyID(_ context.Context, custodyID string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.withdrawals {
		if custodyID != "" && w.CustodyID == custodyID {
			return w, nil
		}
	}
	return Withdrawal{}, ErrNotFound
}

// WithdrawalByExternalRef: the external reference is the Velix id itself.
func (s *MemoryStore) WithdrawalByExternalRef(ctx context.Context, ref string) (Withdrawal, error) {
	return s.WithdrawalByID(ctx, ref)
}

func sortWithdrawals(list []Withdrawal) {
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.After(list[j].CreatedAt)
		}
		return list[i].ID > list[j].ID
	})
}

func (s *MemoryStore) ListWithdrawalsByUID(_ context.Context, uid string) ([]Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Withdrawal
	for _, w := range s.withdrawals {
		if w.OwnerUID == uid {
			out = append(out, w)
		}
	}
	sortWithdrawals(out)
	return out, nil
}

func (s *MemoryStore) ListWithdrawalsByStatus(_ context.Context, statuses []Status, limit int) ([]Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	want := map[Status]bool{}
	for _, st := range statuses {
		want[st] = true
	}
	var out []Withdrawal
	for _, w := range s.withdrawals {
		if want[w.Status] {
			out = append(out, w)
		}
	}
	sortWithdrawals(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ListAllWithdrawals(_ context.Context, limit int) ([]Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Withdrawal, 0, len(s.withdrawals))
	for _, w := range s.withdrawals {
		out = append(out, w)
	}
	sortWithdrawals(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) CreateAddressBookEntry(_ context.Context, e AddressBookEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addressBook[e.ID] = e
	return nil
}

func (s *MemoryStore) ListAddressBook(_ context.Context, uid string) ([]AddressBookEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []AddressBookEntry
	for _, e := range s.addressBook {
		if e.OwnerUID == uid {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) DeleteAddressBookEntry(_ context.Context, uid, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.addressBook[id]
	if !ok || e.OwnerUID != uid {
		return ErrNotFound
	}
	delete(s.addressBook, id)
	return nil
}

func (s *MemoryStore) AddressBookLookup(_ context.Context, uid, network, assetID, address string) (AddressBookEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.addressBook {
		if e.OwnerUID == uid && e.Network == network && e.AssetID == assetID &&
			strings.EqualFold(e.Address, address) {
			return e, nil
		}
	}
	return AddressBookEntry{}, ErrNotFound
}

func (s *MemoryStore) SetFreeze(_ context.Context, f Freeze) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.freezes[f.OwnerUID] = f
	return nil
}

func (s *MemoryStore) ClearFreeze(_ context.Context, uid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.freezes, uid)
	return nil
}

func (s *MemoryStore) FreezeFor(_ context.Context, uid string) (Freeze, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.freezes[uid]
	if !ok {
		return Freeze{}, ErrNotFound
	}
	return f, nil
}

func (s *MemoryStore) AppendAudit(_ context.Context, e AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, e)
	return nil
}

func (s *MemoryStore) ListAudit(_ context.Context, targetID string, limit int) ([]AuditEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []AuditEvent
	for i := len(s.audit) - 1; i >= 0; i-- {
		if targetID == "" || s.audit[i].TargetID == targetID {
			out = append(out, s.audit[i])
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) CreateSweepJob(_ context.Context, j SweepJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweeps[j.ID] = j
	return nil
}

func (s *MemoryStore) UpdateSweepJob(_ context.Context, j SweepJob) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sweeps[j.ID]; !ok {
		return ErrNotFound
	}
	s.sweeps[j.ID] = j
	return nil
}

func (s *MemoryStore) SweepJobByID(_ context.Context, id string) (SweepJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.sweeps[id]
	if !ok {
		return SweepJob{}, ErrNotFound
	}
	return j, nil
}

func (s *MemoryStore) ListSweepJobs(_ context.Context, limit int) ([]SweepJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SweepJob, 0, len(s.sweeps))
	for _, j := range s.sweeps {
		out = append(out, j)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].CreatedAt.After(out[k].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) SaveReconSnapshot(_ context.Context, snap ReconSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.snapshots {
		if s.snapshots[i].Day == snap.Day {
			s.snapshots[i] = snap
			return nil
		}
	}
	s.snapshots = append(s.snapshots, snap)
	return nil
}

func (s *MemoryStore) LatestReconSnapshot(_ context.Context) (ReconSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.snapshots) == 0 {
		return ReconSnapshot{}, ErrNotFound
	}
	return s.snapshots[len(s.snapshots)-1], nil
}

func (s *MemoryStore) ListReconSnapshots(_ context.Context, limit int) ([]ReconSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]ReconSnapshot(nil), s.snapshots...)
	sort.Slice(out, func(i, j int) bool { return out[i].Day > out[j].Day })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) InsertCustodyEvent(_ context.Context, eventID, eventType string, body []byte, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.events[eventID]; !ok {
		s.events[eventID] = CustodyEvent{
			EventID: eventID, EventType: eventType, Status: "pending",
			Body: append([]byte(nil), body...), CreatedAt: now, UpdatedAt: now,
		}
	}
	return nil
}

func (s *MemoryStore) PendingCustodyEvents(_ context.Context, limit int) ([]CustodyEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []CustodyEvent
	for _, e := range s.events {
		if e.Status == "pending" || e.Status == "failed" {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) UpdateCustodyEvent(_ context.Context, eventID, status, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[eventID]
	if !ok {
		return ErrNotFound
	}
	e.Status, e.Detail, e.UpdatedAt = status, detail, time.Now().UTC()
	s.events[eventID] = e
	return nil
}
