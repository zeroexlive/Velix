package deposits

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

type MemoryStore struct {
	mu        sync.Mutex
	addresses map[string]AddressRecord // uid|network|asset
	deposits  map[string]Deposit       // custody id
	events    map[string]CustodyEvent
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		addresses: map[string]AddressRecord{},
		deposits:  map[string]Deposit{},
		events:    map[string]CustodyEvent{},
	}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func addrKey(uid, network, asset string) string { return uid + "|" + network + "|" + asset }

func (s *MemoryStore) UpsertAddress(_ context.Context, a AddressRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.addresses[addrKey(a.OwnerUID, a.Network, a.AssetID)] = a
	return nil
}

func (s *MemoryStore) AddressByUIDNetwork(_ context.Context, uid, network, assetID string) (AddressRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.addresses[addrKey(uid, network, assetID)]
	if !ok {
		return AddressRecord{}, ErrNotFound
	}
	return a, nil
}

func (s *MemoryStore) AddressByWallet(_ context.Context, walletID, network string) (AddressRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.addresses {
		if a.WalletID == walletID && (network == "" || a.Network == network) {
			return a, nil
		}
	}
	return AddressRecord{}, ErrNotFound
}

func (s *MemoryStore) ListAddresses(_ context.Context, uid string) ([]AddressRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []AddressRecord
	for _, a := range s.addresses {
		if a.OwnerUID == uid {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *MemoryStore) DueProvisioning(_ context.Context, now time.Time, limit int) ([]AddressRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []AddressRecord
	for _, a := range s.addresses {
		if a.Status == AddressProvisioning && (a.NextRetryAt == nil || !a.NextRetryAt.After(now)) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) UpsertDeposit(_ context.Context, d Deposit) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deposits[d.CustodyDepositID] = d
	return nil
}

func (s *MemoryStore) DepositByCustodyID(_ context.Context, custodyID string) (Deposit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.deposits[custodyID]
	if !ok {
		return Deposit{}, ErrNotFound
	}
	return d, nil
}

func (s *MemoryStore) DepositByID(_ context.Context, id string) (Deposit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.deposits {
		if d.ID == id || d.CustodyDepositID == id {
			return d, nil
		}
	}
	return Deposit{}, ErrNotFound
}

func (s *MemoryStore) ListDepositsByUID(_ context.Context, uid string) ([]Deposit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Deposit
	for _, d := range s.deposits {
		if d.OwnerUID == uid {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) ListWalletIDs(_ context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, a := range s.addresses {
		if a.WalletID != "" && !seen[a.WalletID] {
			seen[a.WalletID] = true
			out = append(out, a.WalletID)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (s *MemoryStore) InsertCustodyEvent(_ context.Context, e CustodyEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.events[e.EventID]; !ok {
		if e.Attempts == 0 {
			e.Attempts = 1 // the delivery itself
		}
		s.events[e.EventID] = e
	}
	return nil
}

// RecordCustodyEventAttempt counts one processing pass over the event.
func (s *MemoryStore) RecordCustodyEventAttempt(_ context.Context, eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[eventID]
	if !ok {
		return ErrNotFound
	}
	e.Attempts++
	now := time.Now().UTC()
	e.LastAttemptAt = &now
	s.events[eventID] = e
	return nil
}

func (s *MemoryStore) PendingCustodyEvents(_ context.Context, limit int) ([]CustodyEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []CustodyEvent
	for _, e := range s.events {
		if (e.Status == "pending" || e.Status == "failed") &&
			!strings.HasPrefix(e.EventType, "withdrawal.") && !strings.HasPrefix(e.EventType, "sweep.") {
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

func (s *MemoryStore) ListAllDeposits(_ context.Context, limit int) ([]Deposit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Deposit, 0, len(s.deposits))
	for _, d := range s.deposits {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ListCustodyEvents(_ context.Context, limit int) ([]CustodyEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CustodyEvent, 0, len(s.events))
	for _, e := range s.events {
		e.Body = nil
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) CustodyEventByID(_ context.Context, eventID string) (CustodyEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[eventID]
	if !ok {
		return CustodyEvent{}, ErrNotFound
	}
	return e, nil
}
