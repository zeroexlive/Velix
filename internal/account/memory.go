package account

import (
	"bytes"
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is the in-memory Store with the same semantics as the
// PostgreSQL store (tests/dev, sandbox only).
type MemoryStore struct {
	mu            sync.Mutex
	keys          map[string]APIKey
	notifications map[string]Notification
	dedup         map[string]string // dedup key -> notification id
	prefs         map[string]Preferences
	loginEvents   []LoginEvent
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		keys: map[string]APIKey{}, notifications: map[string]Notification{},
		dedup: map[string]string{}, prefs: map[string]Preferences{},
	}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) CreateAPIKey(_ context.Context, k APIKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[k.ID] = k
	return nil
}

func (s *MemoryStore) ListAPIKeys(_ context.Context, uid string) ([]APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []APIKey
	for _, k := range s.keys {
		if k.OwnerUID == uid {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *MemoryStore) APIKeyByHash(_ context.Context, hash []byte) (APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.keys {
		if bytes.Equal(k.SecretHash, hash) {
			return k, nil
		}
	}
	return APIKey{}, ErrNotFound
}

func (s *MemoryStore) RevokeAPIKey(_ context.Context, uid, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.keys[id]
	if !ok || k.OwnerUID != uid {
		return ErrNotFound
	}
	if k.RevokedAt == nil {
		k.RevokedAt = &now
		s.keys[id] = k
	}
	return nil
}

func (s *MemoryStore) TouchAPIKey(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k, ok := s.keys[id]; ok {
		k.LastUsedAt = &now
		s.keys[id] = k
	}
	return nil
}

func (s *MemoryStore) InsertNotification(_ context.Context, n Notification) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.dedup[n.DedupKey]; exists {
		return false, nil
	}
	s.dedup[n.DedupKey] = n.ID
	s.notifications[n.ID] = n
	return true, nil
}

func (s *MemoryStore) ListNotifications(_ context.Context, uid string, unreadOnly bool, limit int) ([]Notification, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Notification
	for _, n := range s.notifications {
		if n.OwnerUID != uid {
			continue
		}
		if unreadOnly && n.ReadAt != nil {
			continue
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) CountUnread(_ context.Context, uid string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, notif := range s.notifications {
		if notif.OwnerUID == uid && notif.ReadAt == nil {
			n++
		}
	}
	return n, nil
}

func (s *MemoryStore) MarkNotificationRead(_ context.Context, uid, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.notifications[id]
	if !ok || n.OwnerUID != uid {
		return ErrNotFound
	}
	if n.ReadAt == nil {
		n.ReadAt = &now
		s.notifications[id] = n
	}
	return nil
}

func (s *MemoryStore) MarkAllNotificationsRead(_ context.Context, uid string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, n := range s.notifications {
		if n.OwnerUID == uid && n.ReadAt == nil {
			n.ReadAt = &now
			s.notifications[id] = n
		}
	}
	return nil
}

func (s *MemoryStore) GetPreferences(_ context.Context, uid string) (Preferences, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.prefs[uid]
	return p, ok, nil
}

func (s *MemoryStore) PutPreferences(_ context.Context, p Preferences) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prefs[p.OwnerUID] = p
	return nil
}

func (s *MemoryStore) InsertLoginEvent(_ context.Context, e LoginEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loginEvents = append(s.loginEvents, e)
	return nil
}

func (s *MemoryStore) ListLoginEvents(_ context.Context, uid string, limit int) ([]LoginEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []LoginEvent
	for i := len(s.loginEvents) - 1; i >= 0 && len(out) < limit; i-- {
		if s.loginEvents[i].OwnerUID == uid {
			out = append(out, s.loginEvents[i])
		}
	}
	return out, nil
}
