package support

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type Service struct {
	Store Store
	Now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{Store: store, Now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func validPriority(p string) bool {
	switch p {
	case PriorityLow, PriorityNormal, PriorityHigh, PriorityUrgent:
		return true
	}
	return false
}

var validCategories = map[string]bool{
	"account": true, "deposit": true, "withdrawal": true, "trading": true,
	"security": true, "other": true,
}

// CreateTicket opens a ticket for ownerUID with the first customer-visible
// message. createdBy is the customer themself or a CS agent acting on
// their behalf (recorded, never impersonation of financial actions).
func (s *Service) CreateTicket(ctx context.Context, ownerUID, createdBy, subject, category, priority, linkedKind, linkedID, body string) (Ticket, error) {
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	if ownerUID == "" || subject == "" || len(subject) > 200 || body == "" || len(body) > 8000 {
		return Ticket{}, fmt.Errorf("%w: subject/body required (bounded)", ErrValidation)
	}
	if category == "" {
		category = "other"
	}
	if !validCategories[category] {
		return Ticket{}, fmt.Errorf("%w: unknown category", ErrValidation)
	}
	if priority == "" {
		priority = PriorityNormal
	}
	if !validPriority(priority) {
		return Ticket{}, fmt.Errorf("%w: unknown priority", ErrValidation)
	}
	switch linkedKind {
	case "", "deposit", "withdrawal", "order":
	default:
		return Ticket{}, fmt.Errorf("%w: unknown linked kind", ErrValidation)
	}
	if (linkedKind == "") != (linkedID == "") {
		return Ticket{}, fmt.Errorf("%w: linked kind/id must come together", ErrValidation)
	}
	now := s.now()
	t := Ticket{
		ID: newID("tkt_"), OwnerUID: ownerUID, Subject: subject,
		Category: category, Status: StatusOpen, Priority: priority,
		LinkedKind: linkedKind, LinkedID: linkedID, CreatedBy: createdBy,
		CreatedAt: now, UpdatedAt: now, LastMessageAt: now,
	}
	if err := s.Store.CreateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	role := "customer"
	if createdBy != ownerUID {
		role = "cs"
	}
	msg := Message{
		ID: newID("msg_"), TicketID: t.ID, AuthorUID: createdBy,
		AuthorRole: role, Visibility: VisibilityCustomer, Body: body, CreatedAt: now,
	}
	if err := s.Store.AddMessage(ctx, msg); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// CustomerTicket returns the ticket only if owned by uid (IDOR-safe:
// other customers' tickets are indistinguishable from missing).
func (s *Service) CustomerTicket(ctx context.Context, uid, id string) (Ticket, []Message, error) {
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, nil, err
	}
	if t.OwnerUID != uid {
		return Ticket{}, nil, ErrNotFound
	}
	msgs, err := s.Store.ListMessages(ctx, id, false)
	return t, msgs, err
}

func (s *Service) CustomerTickets(ctx context.Context, uid string, limit int) ([]Ticket, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.Store.ListTicketsByOwner(ctx, uid, limit)
}

// CustomerReply appends a customer-visible message. Replying to a
// resolved/closed ticket reopens it; replying while waiting_customer
// moves it back to the queue (assigned/open).
func (s *Service) CustomerReply(ctx context.Context, uid, id, body string) (Ticket, error) {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 8000 {
		return Ticket{}, fmt.Errorf("%w: body required (bounded)", ErrValidation)
	}
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if t.OwnerUID != uid {
		return Ticket{}, ErrNotFound
	}
	now := s.now()
	if err := s.Store.AddMessage(ctx, Message{
		ID: newID("msg_"), TicketID: id, AuthorUID: uid, AuthorRole: "customer",
		Visibility: VisibilityCustomer, Body: body, CreatedAt: now,
	}); err != nil {
		return Ticket{}, err
	}
	switch t.Status {
	case StatusResolved, StatusClosed:
		t.Status = StatusReopened
		t.ResolvedAt, t.ClosedAt = nil, nil
	case StatusWaitingCustomer:
		if t.AssigneeUID != "" {
			t.Status = StatusAssigned
		} else {
			t.Status = StatusOpen
		}
	}
	t.UpdatedAt, t.LastMessageAt = now, now
	if err := s.Store.UpdateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// StaffTicket returns ticket + all messages including internal notes.
func (s *Service) StaffTicket(ctx context.Context, id string) (Ticket, []Message, error) {
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, nil, err
	}
	msgs, err := s.Store.ListMessages(ctx, id, true)
	return t, msgs, err
}

// LinkTicket links a case to another existing ticket (LinkedKind=ticket).
// A link is metadata, not a state change, so closed tickets may be linked.
func (s *Service) LinkTicket(ctx context.Context, id, targetID string) (Ticket, error) {
	if id == targetID {
		return Ticket{}, fmt.Errorf("%w: a ticket cannot link to itself", ErrValidation)
	}
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if _, err := s.Store.TicketByID(ctx, targetID); err != nil {
		return Ticket{}, err
	}
	t.LinkedKind = "ticket"
	t.LinkedID = targetID
	t.UpdatedAt = s.now()
	if err := s.Store.UpdateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

func (s *Service) Queue(ctx context.Context, status, assignee, escalatedTo string, limit int) ([]Ticket, error) {
	if status != "" && !validStatuses[status] {
		return nil, fmt.Errorf("%w: unknown status", ErrValidation)
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	return s.Store.ListTickets(ctx, status, assignee, escalatedTo, limit)
}

// StaffReply appends a CS/admin message. visibility=internal stores an
// internal note (never customer-visible). A customer-visible staff reply
// sets first-reply time and waiting_customer (unless resolved/closed,
// which staff must reopen explicitly via status change).
func (s *Service) StaffReply(ctx context.Context, staffUID, authorRole, id, body, visibility string) (Ticket, error) {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 8000 {
		return Ticket{}, fmt.Errorf("%w: body required (bounded)", ErrValidation)
	}
	if visibility == "" {
		visibility = VisibilityCustomer
	}
	if visibility != VisibilityCustomer && visibility != VisibilityInternal {
		return Ticket{}, fmt.Errorf("%w: unknown visibility", ErrValidation)
	}
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if t.Status == StatusClosed && visibility == VisibilityCustomer {
		return Ticket{}, fmt.Errorf("%w: closed ticket; reopen first", ErrState)
	}
	now := s.now()
	if err := s.Store.AddMessage(ctx, Message{
		ID: newID("msg_"), TicketID: id, AuthorUID: staffUID, AuthorRole: authorRole,
		Visibility: visibility, Body: body, CreatedAt: now,
	}); err != nil {
		return Ticket{}, err
	}
	if visibility == VisibilityCustomer {
		if t.FirstReplyAt == nil {
			t.FirstReplyAt = &now
		}
		if t.Status != StatusResolved {
			t.Status = StatusWaitingCustomer
		}
		t.LastMessageAt = now
	}
	t.UpdatedAt = now
	if err := s.Store.UpdateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// Assign sets (or clears, assignee="") the CS assignee.
func (s *Service) Assign(ctx context.Context, id, assignee string) (Ticket, error) {
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	t.AssigneeUID = assignee
	if assignee != "" && (t.Status == StatusOpen || t.Status == StatusReopened) {
		t.Status = StatusAssigned
	}
	t.UpdatedAt = s.now()
	if err := s.Store.UpdateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// SetStatus applies a staff status transition. Resolved/closed stamp
// their times; reopening clears them. Closed tickets cannot jump
// straight to resolved.
func (s *Service) SetStatus(ctx context.Context, id, status string) (Ticket, error) {
	if !validStatuses[status] {
		return Ticket{}, fmt.Errorf("%w: unknown status", ErrValidation)
	}
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if t.Status == StatusClosed && status != StatusReopened && status != StatusClosed {
		return Ticket{}, fmt.Errorf("%w: closed ticket must be reopened first", ErrState)
	}
	now := s.now()
	t.Status = status
	switch status {
	case StatusResolved:
		t.ResolvedAt = &now
	case StatusClosed:
		t.ClosedAt = &now
		if t.ResolvedAt == nil {
			t.ResolvedAt = &now
		}
	case StatusReopened, StatusOpen, StatusAssigned:
		t.ResolvedAt, t.ClosedAt = nil, nil
	}
	t.UpdatedAt = now
	if err := s.Store.UpdateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// Escalate routes the ticket to admin/finance/security for a decision.
// It grants no rights and performs no financial action.
func (s *Service) Escalate(ctx context.Context, staffUID, id, target, note string) (Ticket, error) {
	switch target {
	case EscalateAdmin, EscalateFinance, EscalateSecurity:
	default:
		return Ticket{}, fmt.Errorf("%w: unknown escalation target", ErrValidation)
	}
	t, err := s.Store.TicketByID(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	now := s.now()
	t.EscalatedTo = target
	if t.Status != StatusResolved && t.Status != StatusClosed {
		t.Status = StatusWaitingInternal
	}
	t.UpdatedAt = now
	if err := s.Store.UpdateTicket(ctx, t); err != nil {
		return Ticket{}, err
	}
	body := "Escalated to " + target
	if strings.TrimSpace(note) != "" {
		body += ": " + strings.TrimSpace(note)
	}
	_ = s.Store.AddMessage(ctx, Message{
		ID: newID("msg_"), TicketID: id, AuthorUID: staffUID, AuthorRole: "cs",
		Visibility: VisibilityInternal, Body: body, CreatedAt: now,
	})
	return t, nil
}

// --- Macros ---

func (s *Service) CreateMacro(ctx context.Context, createdBy, title, body, locale string) (Macro, error) {
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	if title == "" || len(title) > 200 || body == "" || len(body) > 8000 {
		return Macro{}, fmt.Errorf("%w: title/body required (bounded)", ErrValidation)
	}
	if locale == "" {
		locale = "en"
	}
	now := s.now()
	m := Macro{ID: newID("mac_"), Title: title, Body: body, Locale: locale,
		CreatedBy: createdBy, CreatedAt: now, UpdatedAt: now}
	if err := s.Store.CreateMacro(ctx, m); err != nil {
		return Macro{}, err
	}
	return m, nil
}

func (s *Service) Macros(ctx context.Context) ([]Macro, error) {
	return s.Store.ListMacros(ctx)
}

func (s *Service) DeleteMacro(ctx context.Context, id string) error {
	return s.Store.DeleteMacro(ctx, id)
}

// --- Announcements ---

func validSlug(slug string) bool {
	if slug == "" || len(slug) > 80 {
		return false
	}
	for _, c := range slug {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func (s *Service) CreateAnnouncement(ctx context.Context, createdBy, slug, category string, titles, bodies map[string]string) (Announcement, error) {
	if !validSlug(slug) {
		return Announcement{}, fmt.Errorf("%w: slug must be lowercase-hyphen", ErrValidation)
	}
	if category == "" {
		category = "general"
	}
	if !ValidAnnouncementCategory(category) {
		return Announcement{}, fmt.Errorf("%w: unknown category", ErrValidation)
	}
	if strings.TrimSpace(titles["en"]) == "" || strings.TrimSpace(bodies["en"]) == "" {
		return Announcement{}, fmt.Errorf("%w: en title/body required", ErrValidation)
	}
	now := s.now()
	a := Announcement{
		ID: newID("ann_"), Slug: slug, Status: "draft", Category: category,
		Titles: titles, Bodies: bodies, CreatedBy: createdBy,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.Store.CreateAnnouncement(ctx, a); err != nil {
		return Announcement{}, err
	}
	return a, nil
}

// SetAnnouncementStatus publishes/archives/unpublishes. Publishing is an
// explicit admin action recorded with the publisher.
func (s *Service) SetAnnouncementStatus(ctx context.Context, actorUID, id, status string) (Announcement, error) {
	if status != "draft" && status != "published" && status != "archived" {
		return Announcement{}, fmt.Errorf("%w: unknown status", ErrValidation)
	}
	a, err := s.Store.AnnouncementByID(ctx, id)
	if err != nil {
		return Announcement{}, err
	}
	now := s.now()
	a.Status = status
	a.UpdatedAt = now
	if status == "published" {
		a.PublishedBy = actorUID
		a.PublishedAt = &now
	}
	if err := s.Store.UpdateAnnouncement(ctx, a); err != nil {
		return Announcement{}, err
	}
	return a, nil
}

// SetAnnouncementCategory changes an announcement's category. Any
// status may be re-categorised; the category is operator metadata,
// not content, so no publish step is involved.
func (s *Service) SetAnnouncementCategory(ctx context.Context, id, category string) (Announcement, error) {
	if !ValidAnnouncementCategory(category) {
		return Announcement{}, fmt.Errorf("%w: unknown category", ErrValidation)
	}
	a, err := s.Store.AnnouncementByID(ctx, id)
	if err != nil {
		return Announcement{}, err
	}
	a.Category = category
	a.UpdatedAt = s.now()
	if err := s.Store.UpdateAnnouncement(ctx, a); err != nil {
		return Announcement{}, err
	}
	return a, nil
}

func (s *Service) Announcements(ctx context.Context, status string, limit int) ([]Announcement, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.Store.ListAnnouncements(ctx, status, limit)
}
