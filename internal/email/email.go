// Package email is the fail-closed transactional email subsystem.
//
// Unconfigured (no SMTP env) means delivery is unavailable exactly as
// before: nothing is enqueued as "sent", no fake success. When SMTP is
// configured, mail goes through a durable outbox: recipient + params
// (which may carry a one-time token) are AES-256-GCM encrypted at rest,
// idempotency keys dedupe, retries back off, and exhausted messages
// dead-letter. Bodies and tokens are never logged or returned by APIs.
package email

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/i18n"
	"github.com/zeroexlive/Velix/internal/identity"
)

var (
	ErrUnavailable = errors.New("email: delivery unavailable (SMTP not configured)")
	ErrValidation  = errors.New("email: validation failed")
)

type Kind string

const (
	KindVerifyEmail      Kind = "verify_email"
	KindPasswordReset    Kind = "password_reset"
	KindStaffInvite      Kind = "staff_invite"
	KindSecurityAlert    Kind = "security_alert"
	KindWithdrawalNotice Kind = "withdrawal_notice"
	KindDepositNotice    Kind = "deposit_notice"
	KindTicketReply      Kind = "ticket_reply"
)

func (k Kind) Valid() bool {
	switch k {
	case KindVerifyEmail, KindPasswordReset, KindStaffInvite, KindSecurityAlert,
		KindWithdrawalNotice, KindDepositNotice, KindTicketReply:
		return true
	}
	return false
}

type Status string

const (
	StatusPending Status = "pending"
	StatusSending Status = "sending"
	StatusRetry   Status = "retry"
	StatusSent    Status = "sent"
	StatusDead    Status = "dead"
)

// Record is one durable outbox row. PayloadEnc holds the encrypted
// {recipient, params}; MaskedRecipient is the only recipient form any
// API may show.
type Record struct {
	ID              string
	IdempotencyKey  string
	Kind            Kind
	Locale          string
	MaskedRecipient string
	PayloadEnc      []byte
	Status          Status
	Attempts        int
	NextAttemptAt   time.Time
	LastErrorClass  string // classified only; raw SMTP errors may carry PII
	CreatedAt       time.Time
	UpdatedAt       time.Time
	SentAt          *time.Time
}

type payload struct {
	Recipient string            `json:"recipient"`
	Params    map[string]string `json:"params,omitempty"`
}

// Sender delivers one rendered message. Implementations must not log
// the recipient, subject or body.
type Sender interface {
	Send(ctx context.Context, from, to, subject, textBody, htmlBody string) error
}

type Service struct {
	Store       Store
	Sender      Sender // nil = unconfigured = unavailable
	From        string
	BaseURL     string // optional public base for token links
	Key         []byte // 32-byte AES key for outbox payloads
	MaxAttempts int
	Now         func() time.Time
}

func NewService(store Store, sender Sender, from, baseURL string, key []byte) *Service {
	return &Service{Store: store, Sender: sender, From: from, BaseURL: strings.TrimRight(baseURL, "/"),
		Key: key, MaxAttempts: 5, Now: time.Now}
}

func (s *Service) Configured() bool {
	return s != nil && s.Sender != nil && len(s.Key) == 32 && s.From != ""
}

// State is the honest readiness value.
func (s *Service) State() string {
	if s.Configured() {
		return "smtp_configured"
	}
	return "unavailable"
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func MaskRecipient(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	local, domain := email[:at], email[at+1:]
	first := []rune(local)[0]
	return string(first) + "***@" + domain
}

// Enqueue durably records one message. Idempotent on key: a replay
// returns the existing record with created=false and never re-sends.
func (s *Service) Enqueue(ctx context.Context, kind Kind, recipient, locale string, params map[string]string, idempotencyKey string) (Record, bool, error) {
	if !s.Configured() {
		return Record{}, false, ErrUnavailable
	}
	if !kind.Valid() || strings.TrimSpace(idempotencyKey) == "" || len(idempotencyKey) > 200 {
		return Record{}, false, fmt.Errorf("%w: kind/idempotency", ErrValidation)
	}
	addr, err := mail.ParseAddress(strings.ToLower(strings.TrimSpace(recipient)))
	if err != nil || addr.Address != strings.ToLower(strings.TrimSpace(recipient)) {
		return Record{}, false, fmt.Errorf("%w: recipient", ErrValidation)
	}
	loc, ok := i18n.Lookup(locale)
	if !ok {
		loc, _ = i18n.Lookup(i18n.Default)
	}
	enc, err := s.encrypt(payload{Recipient: addr.Address, Params: params})
	if err != nil {
		return Record{}, false, err
	}
	now := s.now()
	rec := Record{
		ID: newID(), IdempotencyKey: idempotencyKey, Kind: kind, Locale: loc.ID,
		MaskedRecipient: MaskRecipient(addr.Address), PayloadEnc: enc,
		Status: StatusPending, NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
	}
	return s.Store.Enqueue(ctx, rec)
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "em_" + hex.EncodeToString(b[:])
}

func (s *Service) encrypt(p payload) ([]byte, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, raw, nil), nil
}

func (s *Service) decrypt(enc []byte) (payload, error) {
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return payload{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return payload{}, err
	}
	if len(enc) < gcm.NonceSize() {
		return payload{}, errors.New("email: payload too short")
	}
	raw, err := gcm.Open(nil, enc[:gcm.NonceSize()], enc[gcm.NonceSize():], nil)
	if err != nil {
		return payload{}, err
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return payload{}, err
	}
	return p, nil
}

// backoff after attempt n (1-based): 1m, 5m, 25m, 2h, capped.
func backoff(attempt int) time.Duration {
	d := time.Minute
	for i := 1; i < attempt; i++ {
		d *= 5
		if d > 2*time.Hour {
			return 2 * time.Hour
		}
	}
	return d
}

// ProcessDue drains due outbox rows. It is a no-op error when
// unconfigured: the worker must never invent delivery.
func (s *Service) ProcessDue(ctx context.Context, limit int) (sent, retried, dead int, err error) {
	if !s.Configured() {
		return 0, 0, 0, ErrUnavailable
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.Store.ClaimDue(ctx, s.now(), limit)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, rec := range rows {
		p, derr := s.decrypt(rec.PayloadEnc)
		var sendErr error
		if derr != nil {
			sendErr = &classifiedError{class: "decrypt"}
		} else {
			subject, text, htmlBody := Render(rec.Kind, rec.Locale, p.Params)
			sendErr = s.Sender.Send(ctx, s.From, p.Recipient, subject, text, htmlBody)
		}
		now := s.now()
		if sendErr == nil {
			if err := s.Store.MarkSent(ctx, rec.ID, now); err != nil {
				return sent, retried, dead, err
			}
			sent++
			continue
		}
		class := classify(sendErr)
		if rec.Attempts >= s.MaxAttempts {
			if err := s.Store.MarkDead(ctx, rec.ID, class, now); err != nil {
				return sent, retried, dead, err
			}
			dead++
		} else {
			if err := s.Store.MarkRetry(ctx, rec.ID, class, now.Add(backoff(rec.Attempts)), now); err != nil {
				return sent, retried, dead, err
			}
			retried++
		}
	}
	return sent, retried, dead, nil
}

type classifiedError struct{ class string }

func (e *classifiedError) Error() string { return "email: " + e.class }

func classify(err error) string {
	var ce *classifiedError
	if errors.As(err, &ce) {
		return ce.class
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "535") || strings.Contains(msg, "auth"):
		return "smtp_auth"
	case strings.Contains(msg, "tls") || strings.Contains(msg, "certificate"):
		return "tls"
	case strings.Contains(msg, "550") || strings.Contains(msg, "551") ||
		strings.Contains(msg, "553") || strings.Contains(msg, "rejected"):
		return "smtp_rejected"
	default:
		return "network"
	}
}

// Health is the admin delivery-health read model: counts and masked
// recent rows only, never bodies, tokens or full recipients.
type Health struct {
	Configured bool           `json:"configured"`
	State      string         `json:"state"`
	Counts     map[string]int `json:"counts"`
	Recent     []RecentRow    `json:"recent"`
}

type RecentRow struct {
	ID              string     `json:"id"`
	Kind            Kind       `json:"kind"`
	Locale          string     `json:"locale"`
	MaskedRecipient string     `json:"masked_recipient"`
	Status          Status     `json:"status"`
	Attempts        int        `json:"attempts"`
	LastErrorClass  string     `json:"last_error_class,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	SentAt          *time.Time `json:"sent_at,omitempty"`
}

func (s *Service) Health(ctx context.Context, limit int) (Health, error) {
	h := Health{Configured: s.Configured(), State: s.State(), Counts: map[string]int{}, Recent: []RecentRow{}}
	if s.Store == nil {
		return h, nil
	}
	counts, err := s.Store.Counts(ctx)
	if err != nil {
		return h, err
	}
	for st, n := range counts {
		h.Counts[string(st)] = n
	}
	rows, err := s.Store.ListRecent(ctx, limit)
	if err != nil {
		return h, err
	}
	for _, r := range rows {
		h.Recent = append(h.Recent, RecentRow{
			ID: r.ID, Kind: r.Kind, Locale: r.Locale, MaskedRecipient: r.MaskedRecipient,
			Status: r.Status, Attempts: r.Attempts, LastErrorClass: r.LastErrorClass,
			CreatedAt: r.CreatedAt, SentAt: r.SentAt,
		})
	}
	return h, nil
}

// Render builds subject + plain-text + HTML from the locale template.
// Params are escaped in HTML; no tracking pixels or external assets.
func Render(kind Kind, locale string, params map[string]string) (subject, text, htmlBody string) {
	loc, ok := i18n.Lookup(locale)
	if !ok {
		loc, _ = i18n.Lookup(i18n.Default)
	}
	t := templateFor(kind, loc.ID)
	subject = t.subject
	var lines []string
	lines = append(lines, t.intro)
	if d := strings.TrimSpace(params["detail"]); d != "" {
		lines = append(lines, d)
	}
	if link := strings.TrimSpace(params["link"]); link != "" {
		lines = append(lines, link)
	} else if tok := strings.TrimSpace(params["token"]); tok != "" {
		lines = append(lines, t.codeLabel+" "+tok)
	}
	lines = append(lines, t.ignore)
	text = strings.Join(lines, "\n\n") + "\n"
	dir := "ltr"
	if loc.RTL() {
		dir = "rtl"
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="` + html.EscapeString(loc.ID) + `" dir="` + dir + `"><body>`)
	for _, l := range lines {
		b.WriteString("<p>" + html.EscapeString(l) + "</p>")
	}
	b.WriteString("</body></html>")
	return subject, text, b.String()
}

// TokenMailer adapts the outbox to auth.Mailer. Enqueue success means
// queued, not sent; Queued() lets auth report that honestly.
type TokenMailer struct {
	Service *Service
	Lookup  func(ctx context.Context, realm identity.Realm, email string) (auth.Account, error)
}

func (m TokenMailer) Available() bool { return m.Service.Configured() }
func (m TokenMailer) Queued() bool    { return true }

func (m TokenMailer) SendToken(ctx context.Context, realm identity.Realm, emailAddr string, purpose auth.TokenPurpose, token string) error {
	if !m.Service.Configured() {
		return ErrUnavailable
	}
	kind := KindVerifyEmail
	switch purpose {
	case auth.PurposePasswordReset:
		kind = KindPasswordReset
	case auth.PurposeStaffInvite:
		kind = KindStaffInvite
	}
	locale := i18n.Default
	if m.Lookup != nil {
		if acc, err := m.Lookup(ctx, realm, emailAddr); err == nil && acc.Locale != "" {
			locale = acc.Locale
		}
	}
	params := map[string]string{"token": token}
	if m.Service.BaseURL != "" {
		params["link"] = m.Service.BaseURL + "/#token=" + token
	}
	sum := sha256.Sum256([]byte(token))
	key := "token:" + string(purpose) + ":" + hex.EncodeToString(sum[:16])
	_, _, err := m.Service.Enqueue(ctx, kind, emailAddr, locale, params, key)
	return err
}

// Notice enqueues a non-token notice for an account (best-effort at
// call sites; unconfigured returns ErrUnavailable and nothing is faked).
func (s *Service) Notice(ctx context.Context, kind Kind, acc auth.Account, detail, idempotencyKey string) error {
	_, _, err := s.Enqueue(ctx, kind, acc.Email, acc.Locale,
		map[string]string{"detail": detail}, idempotencyKey)
	return err
}

// SortedKinds is for docs/tests.
func SortedKinds() []string {
	out := []string{}
	for _, k := range []Kind{KindVerifyEmail, KindPasswordReset, KindStaffInvite,
		KindSecurityAlert, KindWithdrawalNotice, KindDepositNotice, KindTicketReply} {
		out = append(out, string(k))
	}
	sort.Strings(out)
	return out
}
