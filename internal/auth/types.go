// Package auth implements Phase 1 identity flows: customer registration,
// email verification, login/logout, password reset, TOTP MFA with recovery
// codes, hashed sessions, CSRF and rate limiting. Staff identities live in
// a separate realm with mandatory MFA; there is no public staff sign-up.
//
// Honesty rules: email delivery is an interface. The default mailer reports
// unavailable and records an outbox intent without the raw token; nothing
// claims an email was sent. Tokens and session secrets are stored only as
// SHA-256 hashes; passwords only as Argon2id PHC strings; TOTP secrets are
// AES-256-GCM encrypted with an operator-supplied key.
package auth

import (
	"context"
	"errors"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
)

var (
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	ErrEmailTaken         = errors.New("auth: email already registered")
	ErrUIDTaken           = errors.New("auth: public uid already taken")
	ErrTokenInvalid       = errors.New("auth: token invalid, expired or already used")
	ErrMFARequired        = errors.New("auth: mfa code required")
	ErrMFAInvalid         = errors.New("auth: mfa code invalid")
	ErrMFAUnavailable     = errors.New("auth: mfa unavailable (encryption key not configured)")
	ErrRateLimited        = errors.New("auth: rate limited")
	ErrAccountInactive    = errors.New("auth: account not active")
	ErrNotFound           = errors.New("auth: not found")
	ErrValidation         = errors.New("auth: validation failed")
)

type Account struct {
	ID              string // internal id (uuid in PostgreSQL)
	UID             string // opaque vx_ internal principal id (ledger/custody key, never customer input)
	PublicUID       string // customer-facing 10-digit UID (customers only; empty for staff)
	Nickname        string // optional display-only nickname, non-unique (customers only)
	AvatarID        string // preset avatar id from PresetAvatars (customers only)
	Realm           identity.Realm
	Email           string // normalized lowercase; never used as principal id
	PasswordHash    string
	Locale          string
	Timezone        string // IANA zone, e.g. Asia/Tehran; empty = unset
	Status          string // customer: pending_verification|active|restricted|closed; staff: provisioned|active|suspended|disabled
	Roles           []string
	MFARequired     bool
	TOTPSecretEnc   []byte // AES-GCM ciphertext, nil when not enrolled
	TOTPPendingEnc  []byte
	TOTPEnabled     bool
	EmailVerifiedAt *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// DisplayUID is the UID shown to humans: the 10-digit public UID for
// customers, the internal id for staff.
func (a Account) DisplayUID() string {
	if a.Realm == identity.RealmCustomer && a.PublicUID != "" {
		return a.PublicUID
	}
	return a.UID
}

func (a Account) Principal() identity.Principal {
	return identity.Principal{ID: a.UID, Realm: a.Realm, Roles: append([]string(nil), a.Roles...)}
}

type Session struct {
	ID          string
	Realm       identity.Realm
	SubjectUID  string
	TokenHash   []byte
	CSRFHash    []byte
	CreatedAt   time.Time
	ExpiresAt   time.Time
	RevokedAt   *time.Time
	LastSeenAt  time.Time
	StepUpUntil *time.Time
	// Coarse device description captured at login (see device.go).
	// Empty for sessions created before this was recorded.
	Browser     string
	OS          string
	DeviceClass string
	IPPrefix    string // masked prefix only; never a location
}

func (s Session) Active(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.ExpiresAt)
}
func (s Session) SteppedUp(now time.Time) bool {
	return s.StepUpUntil != nil && now.Before(*s.StepUpUntil)
}

type TokenPurpose string

const (
	PurposeVerifyEmail   TokenPurpose = "verify_email"
	PurposePasswordReset TokenPurpose = "password_reset"
	PurposeStaffInvite   TokenPurpose = "staff_invite"
)

type OutboxIntent struct {
	Realm     identity.Realm
	UID       string
	Purpose   TokenPurpose
	CreatedAt time.Time
}

// Mailer delivers a one-time token to the account holder. Implementations
// must not log the token. The default UnavailableMailer never sends.
type Mailer interface {
	SendToken(ctx context.Context, realm identity.Realm, email string, purpose TokenPurpose, token string) error
	Available() bool
}

type UnavailableMailer struct{ Store Store }

func (m UnavailableMailer) Available() bool { return false }
func (m UnavailableMailer) SendToken(ctx context.Context, realm identity.Realm, email string, purpose TokenPurpose, token string) error {
	// Record intent only (no token, no email body). Delivery is honestly
	// unavailable until an operator configures a real provider.
	if m.Store != nil {
		acc, err := m.Store.AccountByEmail(ctx, realm, email)
		if err == nil {
			_ = m.Store.CreateOutbox(ctx, OutboxIntent{Realm: realm, UID: acc.UID, Purpose: purpose, CreatedAt: time.Now().UTC()})
		}
	}
	return errors.New("auth: email delivery unavailable")
}

// Store is the persistence port. MemoryStore serves tests/dev; PostgresStore
// is the production-shaped implementation. All token/session secrets arrive
// pre-hashed.
type Store interface {
	Ping(ctx context.Context) error
	CreateAccount(ctx context.Context, a Account) error
	AccountByEmail(ctx context.Context, realm identity.Realm, email string) (Account, error)
	AccountByUID(ctx context.Context, realm identity.Realm, uid string) (Account, error)
	// AccountByPublicUID resolves a customer 10-digit public UID.
	AccountByPublicUID(ctx context.Context, publicUID string) (Account, error)
	ListAccounts(ctx context.Context, realm identity.Realm, limit int) ([]Account, error)
	UpdatePassword(ctx context.Context, realm identity.Realm, uid, hash string) error
	UpdateLocale(ctx context.Context, realm identity.Realm, uid, locale string) error
	UpdateTimezone(ctx context.Context, realm identity.Realm, uid, timezone string) error
	UpdateProfile(ctx context.Context, uid, nickname, avatarID string) error
	UpdateStatus(ctx context.Context, realm identity.Realm, uid, status string, verifiedAt *time.Time) error
	SetTOTPPending(ctx context.Context, realm identity.Realm, uid string, enc []byte) error
	SetTOTPEnabled(ctx context.Context, realm identity.Realm, uid string, enc []byte, enabled bool) error
	SetStaffRoles(ctx context.Context, uid string, roles []string, grantedBy string) error

	CreateSession(ctx context.Context, s Session) error
	SessionByTokenHash(ctx context.Context, hash []byte) (Session, error)
	ListSessions(ctx context.Context, realm identity.Realm, uid string) ([]Session, error)
	RevokeSession(ctx context.Context, id string, now time.Time) error
	RevokeSessionsForSubject(ctx context.Context, realm identity.Realm, uid, exceptID string, now time.Time) error
	UpdateSessionStepUp(ctx context.Context, id string, until time.Time) error
	TouchSession(ctx context.Context, id string, now time.Time) error

	CreateToken(ctx context.Context, realm identity.Realm, uid string, purpose TokenPurpose, hash []byte, expires time.Time) error
	// ConsumeToken atomically marks a matching unexpired token used and
	// returns its subject UID. Single-use is enforced by the store.
	ConsumeToken(ctx context.Context, purpose TokenPurpose, hash []byte, now time.Time) (identity.Realm, string, error)

	ReplaceRecoveryCodes(ctx context.Context, realm identity.Realm, uid string, hashes [][]byte) error
	ConsumeRecoveryCode(ctx context.Context, realm identity.Realm, uid string, hash []byte, now time.Time) (bool, error)

	CreateOutbox(ctx context.Context, o OutboxIntent) error
	Audit(ctx context.Context, realm identity.Realm, actorUID, action, resource, requestID string) error
	// ListAudit searches the append-only audit trail (newest first).
	// Empty filters match all; query matches action/resource/actor.
	ListAudit(ctx context.Context, actorUID, action, query string, limit int) ([]AuditEvent, error)
}

// AuditEvent is one append-only audit record (Phase 7 admin search).
type AuditEvent struct {
	ID         string    `json:"id"`
	ActorRealm string    `json:"actor_realm"`
	ActorUID   string    `json:"actor_uid"`
	Action     string    `json:"action"`
	Resource   string    `json:"resource"`
	RequestID  string    `json:"request_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}
