// Package support is Velix Phase 7: support tickets (customer + CS),
// canned responses (macros) and announcements/content.
//
// Honesty rules: tickets exist only when a customer (or CS on their
// behalf) creates one; internal notes are stored with visibility
// "internal" and are never returned on customer reads; announcements are
// drafts until explicitly published by an authorized admin — nothing is
// auto-published and no fixture content is seeded. Attachments are out
// of scope (metadata only is not implemented either; recorded in
// docs/admin-cs.md).
package support

import (
	"context"
	"errors"
	"time"
)

var (
	ErrValidation = errors.New("support: validation failed")
	ErrNotFound   = errors.New("support: not found")
	ErrForbidden  = errors.New("support: forbidden")
	ErrState      = errors.New("support: ticket state does not allow this operation")
)

// Ticket lifecycle (MASTER-PROMPT §8): open -> assigned ->
// waiting_customer/waiting_internal -> resolved -> closed/reopened.
const (
	StatusOpen            = "open"
	StatusAssigned        = "assigned"
	StatusWaitingCustomer = "waiting_customer"
	StatusWaitingInternal = "waiting_internal"
	StatusResolved        = "resolved"
	StatusClosed          = "closed"
	StatusReopened        = "reopened"
)

var validStatuses = map[string]bool{
	StatusOpen: true, StatusAssigned: true, StatusWaitingCustomer: true,
	StatusWaitingInternal: true, StatusResolved: true, StatusClosed: true,
	StatusReopened: true,
}

const (
	PriorityLow    = "low"
	PriorityNormal = "normal"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"
)

// Escalation targets. Escalation never grants financial rights; it only
// routes the case for a decision by that team.
const (
	EscalateNone     = ""
	EscalateAdmin    = "admin"
	EscalateFinance  = "finance"
	EscalateSecurity = "security"
)

type Ticket struct {
	ID            string     `json:"id"`
	OwnerUID      string     `json:"owner_uid"`
	Subject       string     `json:"subject"`
	Category      string     `json:"category"`
	Status        string     `json:"status"`
	Priority      string     `json:"priority"`
	AssigneeUID   string     `json:"assignee_uid,omitempty"`
	EscalatedTo   string     `json:"escalated_to,omitempty"`
	LinkedKind    string     `json:"linked_kind,omitempty"` // deposit|withdrawal|order
	LinkedID      string     `json:"linked_id,omitempty"`
	CreatedBy     string     `json:"created_by"` // customer uid or staff uid
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	FirstReplyAt  *time.Time `json:"first_reply_at,omitempty"`
	ResolvedAt    *time.Time `json:"resolved_at,omitempty"`
	ClosedAt      *time.Time `json:"closed_at,omitempty"`
	LastMessageAt time.Time  `json:"last_message_at"`
}

const (
	VisibilityCustomer = "customer"
	VisibilityInternal = "internal" // CS/admin only; never customer-visible
)

type Message struct {
	ID         string    `json:"id"`
	TicketID   string    `json:"ticket_id"`
	AuthorUID  string    `json:"author_uid"`
	AuthorRole string    `json:"author_role"` // customer|cs|admin|system
	Visibility string    `json:"visibility"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// Macro is a canned CS response. Macros are created by CS leads; the
// catalogue starts empty (no seeded fixture text).
type Macro struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Locale    string    `json:"locale"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AnnouncementCategories is the pack vocabulary for announcement
// categories (PAGE-SPEC.md announcement-detail: "listing, delisting,
// maintenance and policy updates"; announcements list: "listings,
// maintenance and policy notices"). "general" is the V19 default for
// rows created without a category and for pre-V19 rows, which had no
// category column; it is not a pack label, it is the uncategorized
// fallback.
var AnnouncementCategories = []string{"listing", "delisting", "maintenance", "policy", "general"}

// ValidAnnouncementCategory reports whether cat is in the allowed set.
func ValidAnnouncementCategory(cat string) bool {
	for _, c := range AnnouncementCategories {
		if c == cat {
			return true
		}
	}
	return false
}

// Announcement is admin-managed content. Draft until published;
// per-locale title/body maps (missing locale = not translated, the
// public read falls back to en and says so).
type Announcement struct {
	ID          string            `json:"id"`
	Slug        string            `json:"slug"`
	Status      string            `json:"status"`   // draft|published|archived
	Category    string            `json:"category"` // listing|delisting|maintenance|policy|general
	Titles      map[string]string `json:"titles"`
	Bodies      map[string]string `json:"bodies"`
	CreatedBy   string            `json:"created_by"`
	PublishedBy string            `json:"published_by,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
	PublishedAt *time.Time        `json:"published_at,omitempty"`
}

// Store is the persistence port (memory + PostgreSQL, same semantics).
type Store interface {
	Ping(ctx context.Context) error

	CreateTicket(ctx context.Context, t Ticket) error
	UpdateTicket(ctx context.Context, t Ticket) error
	TicketByID(ctx context.Context, id string) (Ticket, error)
	ListTicketsByOwner(ctx context.Context, uid string, limit int) ([]Ticket, error)
	// ListTickets is the staff queue read (status/assignee/escalation
	// filters; empty filter = all).
	ListTickets(ctx context.Context, status, assignee, escalatedTo string, limit int) ([]Ticket, error)

	AddMessage(ctx context.Context, m Message) error
	// ListMessages returns messages oldest-first; includeInternal=false
	// must exclude internal notes at the store level.
	ListMessages(ctx context.Context, ticketID string, includeInternal bool) ([]Message, error)

	CreateMacro(ctx context.Context, m Macro) error
	ListMacros(ctx context.Context) ([]Macro, error)
	DeleteMacro(ctx context.Context, id string) error

	CreateAnnouncement(ctx context.Context, a Announcement) error
	UpdateAnnouncement(ctx context.Context, a Announcement) error
	AnnouncementByID(ctx context.Context, id string) (Announcement, error)
	ListAnnouncements(ctx context.Context, status string, limit int) ([]Announcement, error)
}
