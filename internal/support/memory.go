package support

import (
	"context"
	"sort"
	"sync"
)

// MemoryStore is the in-memory Store with the same semantics as the
// PostgreSQL store (tests/dev, sandbox only).
type MemoryStore struct {
	mu            sync.Mutex
	tickets       map[string]Ticket
	messages      map[string][]Message // ticket id -> messages
	macros        map[string]Macro
	announcements map[string]Announcement
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tickets: map[string]Ticket{}, messages: map[string][]Message{},
		macros: map[string]Macro{}, announcements: map[string]Announcement{},
	}
}

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) CreateTicket(_ context.Context, t Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tickets[t.ID] = t
	return nil
}

func (s *MemoryStore) UpdateTicket(_ context.Context, t Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tickets[t.ID]; !ok {
		return ErrNotFound
	}
	s.tickets[t.ID] = t
	return nil
}

func (s *MemoryStore) TicketByID(_ context.Context, id string) (Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tickets[id]
	if !ok {
		return Ticket{}, ErrNotFound
	}
	return t, nil
}

func sortTickets(out []Ticket) {
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastMessageAt.Equal(out[j].LastMessageAt) {
			return out[i].LastMessageAt.After(out[j].LastMessageAt)
		}
		return out[i].ID > out[j].ID
	})
}

func (s *MemoryStore) ListTicketsByOwner(_ context.Context, uid string, limit int) ([]Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Ticket
	for _, t := range s.tickets {
		if t.OwnerUID == uid {
			out = append(out, t)
		}
	}
	sortTickets(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) ListTickets(_ context.Context, status, assignee, escalatedTo string, limit int) ([]Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Ticket
	for _, t := range s.tickets {
		if status != "" && t.Status != status {
			continue
		}
		if assignee != "" && t.AssigneeUID != assignee {
			continue
		}
		if escalatedTo != "" && t.EscalatedTo != escalatedTo {
			continue
		}
		out = append(out, t)
	}
	sortTickets(out)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) AddMessage(_ context.Context, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tickets[m.TicketID]; !ok {
		return ErrNotFound
	}
	s.messages[m.TicketID] = append(s.messages[m.TicketID], m)
	return nil
}

func (s *MemoryStore) ListMessages(_ context.Context, ticketID string, includeInternal bool) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Message
	for _, m := range s.messages[ticketID] {
		if !includeInternal && m.Visibility == VisibilityInternal {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *MemoryStore) CreateMacro(_ context.Context, m Macro) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.macros[m.ID] = m
	return nil
}

func (s *MemoryStore) ListMacros(_ context.Context) ([]Macro, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Macro
	for _, m := range s.macros {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func (s *MemoryStore) DeleteMacro(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.macros[id]; !ok {
		return ErrNotFound
	}
	delete(s.macros, id)
	return nil
}

func cloneAnnouncement(a Announcement) Announcement {
	titles := map[string]string{}
	for k, v := range a.Titles {
		titles[k] = v
	}
	bodies := map[string]string{}
	for k, v := range a.Bodies {
		bodies[k] = v
	}
	a.Titles, a.Bodies = titles, bodies
	return a
}

func (s *MemoryStore) CreateAnnouncement(_ context.Context, a Announcement) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.announcements {
		if existing.Slug == a.Slug {
			return ErrValidation
		}
	}
	s.announcements[a.ID] = cloneAnnouncement(a)
	return nil
}

func (s *MemoryStore) UpdateAnnouncement(_ context.Context, a Announcement) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.announcements[a.ID]; !ok {
		return ErrNotFound
	}
	s.announcements[a.ID] = cloneAnnouncement(a)
	return nil
}

func (s *MemoryStore) AnnouncementByID(_ context.Context, id string) (Announcement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.announcements[id]
	if !ok {
		return Announcement{}, ErrNotFound
	}
	return cloneAnnouncement(a), nil
}

func (s *MemoryStore) ListAnnouncements(_ context.Context, status string, limit int) ([]Announcement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Announcement
	for _, a := range s.announcements {
		if status == "" || a.Status == status {
			out = append(out, cloneAnnouncement(a))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
