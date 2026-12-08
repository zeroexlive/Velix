// Package account is Velix Phase 6 customer-account services: scoped API
// keys (hashed at rest, shown once), in-app notifications generated from
// real ledger/account events, notification preferences, and own-account
// login history.
//
// Honesty rules: API key secrets are stored only as SHA-256 hashes and are
// never returned after creation; notifications are created only from real
// events (order fills, deposit credits, withdrawal state changes, security
// events) with dedup keys so replays never double-notify; the email channel
// is reported unavailable until a real provider is configured — a
// preference toggle never claims an email was sent.
package account

import (
	"context"
	"errors"
	"time"
)

var (
	ErrValidation = errors.New("account: validation failed")
	ErrNotFound   = errors.New("account: not found")
	ErrForbidden  = errors.New("account: forbidden")
)

// API key scopes. "read" permits private reads; "trade" additionally
// permits order placement/cancel. Keys can never withdraw, manage keys,
// or change security settings.
const (
	ScopeRead  = "read"
	ScopeTrade = "trade"
)

type APIKey struct {
	ID          string     `json:"id"`
	OwnerUID    string     `json:"-"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"` // first chars of the secret, for identification only
	SecretHash  []byte     `json:"-"`
	Scopes      []string   `json:"scopes"`
	IPAllowlist []string   `json:"ip_allowlist"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"` // nil = never expires
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

func (k APIKey) HasScope(scope string) bool {
	for _, s := range k.Scopes {
		if s == scope {
			return true
		}
		// trade implies read.
		if scope == ScopeRead && s == ScopeTrade {
			return true
		}
	}
	return false
}

// Notification kinds, generated from real events only.
const (
	KindOrderFilled     = "order_filled"
	KindDepositCredited = "deposit_credited"
	KindWithdrawalState = "withdrawal_state"
	KindSecurity        = "security"
	KindBalanceChanged  = "balance_changed"
)

type Notification struct {
	ID         string     `json:"id"`
	OwnerUID   string     `json:"-"`
	Kind       string     `json:"kind"`
	ResourceID string     `json:"resource_id,omitempty"`
	Detail     string     `json:"detail,omitempty"` // non-sensitive summary (ids/states, never secrets)
	DedupKey   string     `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	ReadAt     *time.Time `json:"read_at,omitempty"`
}

// Preferences gate in-app notification categories. EmailEnabled records
// intent only; delivery stays unavailable without a real provider.
type Preferences struct {
	OwnerUID    string `json:"-"`
	Trades      bool   `json:"trades"`
	Deposits    bool   `json:"deposits"`
	Withdrawals bool   `json:"withdrawals"`
	Security    bool   `json:"security"`
	Email       bool   `json:"email"`
}

func DefaultPreferences(uid string) Preferences {
	return Preferences{OwnerUID: uid, Trades: true, Deposits: true,
		Withdrawals: true, Security: true, Email: false}
}

func (p Preferences) Allows(kind string) bool {
	switch kind {
	case KindOrderFilled:
		return p.Trades
	case KindDepositCredited:
		return p.Deposits
	case KindWithdrawalState:
		return p.Withdrawals
	case KindSecurity:
		return p.Security
	default:
		return true
	}
}

// LoginEvent is one own-account sign-in attempt record. IP is stored for
// the account holder's own security review; user agent is truncated.
type LoginEvent struct {
	ID        string    `json:"id"`
	OwnerUID  string    `json:"-"`
	Realm     string    `json:"realm"`
	Success   bool      `json:"success"`
	Reason    string    `json:"reason,omitempty"` // ok | invalid_credentials | mfa_required | rate_limited | inactive
	IP        string    `json:"ip,omitempty"`
	UserAgent string    `json:"user_agent,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Store is the persistence port (memory + PostgreSQL, same semantics).
type Store interface {
	Ping(ctx context.Context) error

	CreateAPIKey(ctx context.Context, k APIKey) error
	ListAPIKeys(ctx context.Context, uid string) ([]APIKey, error)
	APIKeyByHash(ctx context.Context, hash []byte) (APIKey, error)
	RevokeAPIKey(ctx context.Context, uid, id string, now time.Time) error
	TouchAPIKey(ctx context.Context, id string, now time.Time) error

	// InsertNotification is idempotent on DedupKey: returns false when a
	// notification with the same dedup key already exists.
	InsertNotification(ctx context.Context, n Notification) (bool, error)
	ListNotifications(ctx context.Context, uid string, unreadOnly bool, limit int) ([]Notification, error)
	CountUnread(ctx context.Context, uid string) (int, error)
	MarkNotificationRead(ctx context.Context, uid, id string, now time.Time) error
	MarkAllNotificationsRead(ctx context.Context, uid string, now time.Time) error

	GetPreferences(ctx context.Context, uid string) (Preferences, bool, error)
	PutPreferences(ctx context.Context, p Preferences) error

	InsertLoginEvent(ctx context.Context, e LoginEvent) error
	ListLoginEvents(ctx context.Context, uid string, limit int) ([]LoginEvent, error)
}
