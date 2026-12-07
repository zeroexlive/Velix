package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

type Service struct {
	Store        Store
	Mailer       Mailer
	Params       PasswordParams
	MFAKey       []byte // 32 bytes or nil (MFA enrolment then unavailable)
	Now          func() time.Time
	SessionTTL   time.Duration
	StaffTTL     time.Duration
	StepUpTTL    time.Duration
	LoginLimiter *Limiter
	TokenLimiter *Limiter
	// PublicUIDGen is overridable in tests to force collisions.
	PublicUIDGen func() (string, error)
}

func NewService(store Store, mailer Mailer, mfaKey []byte) *Service {
	if mailer == nil {
		mailer = UnavailableMailer{Store: store}
	}
	return &Service{
		Store: store, Mailer: mailer, Params: DefaultPasswordParams(),
		MFAKey: mfaKey, Now: time.Now,
		SessionTTL: 7 * 24 * time.Hour, StaffTTL: 12 * time.Hour, StepUpTTL: 10 * time.Minute,
		LoginLimiter: NewLimiter(10, 15*time.Minute, time.Now),
		TokenLimiter: NewLimiter(5, 15*time.Minute, time.Now),
	}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func NormalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > 254 {
		return "", fmt.Errorf("%w: email too long", ErrValidation)
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email, "@") {
		return "", fmt.Errorf("%w: invalid email", ErrValidation)
	}
	return email, nil
}

func randomToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	tok := hex.EncodeToString(b)
	h := sha256.Sum256([]byte(tok))
	return tok, h[:], nil
}

func HashToken(tok string) []byte {
	h := sha256.Sum256([]byte(strings.TrimSpace(tok)))
	return h[:]
}

type RegisterResult struct {
	Account       Account
	EmailDelivery string // "sent" | "queued" | "unavailable"
}

// Register creates a customer account (pending verification) and issues a
// verification token through the mailer. Delivery state is reported
// honestly; the account exists either way.
func (s *Service) Register(ctx context.Context, email, password, locale string) (RegisterResult, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return RegisterResult{}, err
	}
	hash, err := HashPassword(password, s.Params)
	if err != nil {
		return RegisterResult{}, err
	}
	uid, err := identity.NewUID()
	if err != nil {
		return RegisterResult{}, err
	}
	gen := s.PublicUIDGen
	if gen == nil {
		gen = identity.NewPublicUID
	}
	now := s.now()
	var acc Account
	for attempt := 0; attempt < 20; attempt++ {
		publicUID, err := gen()
		if err != nil {
			return RegisterResult{}, err
		}
		if !identity.ValidPublicUID(publicUID) {
			return RegisterResult{}, ErrValidation
		}
		acc = Account{
			ID: newUUID(), UID: uid, PublicUID: publicUID, AvatarID: DefaultAvatarID, Realm: identity.RealmCustomer,
			Email: email, PasswordHash: hash,
			Locale: locale, Status: "pending_verification", Roles: []string{rbac.RoleCustomer},
			CreatedAt: now, UpdatedAt: now,
		}
		err = s.Store.CreateAccount(ctx, acc)
		if errors.Is(err, ErrUIDTaken) {
			continue // 10-digit collision: regenerate and retry
		}
		if err != nil {
			return RegisterResult{}, err
		}
		break
	}
	if acc.PublicUID == "" {
		return RegisterResult{}, ErrUIDTaken
	}
	delivery := s.issueToken(ctx, acc, PurposeVerifyEmail, 24*time.Hour)
	_ = s.Store.Audit(ctx, acc.Realm, acc.UID, "auth.register", acc.UID, "")
	return RegisterResult{Account: acc, EmailDelivery: delivery}, nil
}

// issueToken stores a hashed token and asks the mailer to deliver the raw
// value. Returns "sent" only when the mailer confirms.
func (s *Service) issueToken(ctx context.Context, acc Account, purpose TokenPurpose, ttl time.Duration) string {
	tok, hash, err := randomToken()
	if err != nil {
		return "unavailable"
	}
	if err := s.Store.CreateToken(ctx, acc.Realm, acc.UID, purpose, hash, s.now().Add(ttl)); err != nil {
		return "unavailable"
	}
	if err := s.Mailer.SendToken(ctx, acc.Realm, acc.Email, purpose, tok); err != nil {
		return "unavailable"
	}
	if q, ok := s.Mailer.(interface{ Queued() bool }); ok && q.Queued() {
		return "queued" // durable outbox; not yet delivered, never claimed sent
	}
	return "sent"
}

// ResendVerification is enumeration-safe: always reports the same shape.
func (s *Service) ResendVerification(ctx context.Context, email, rateKey string) string {
	if ok, _ := s.TokenLimiter.Allow("verify|" + rateKey); !ok {
		return "unavailable"
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return "unavailable"
	}
	acc, err := s.Store.AccountByEmail(ctx, identity.RealmCustomer, email)
	if err != nil || acc.Status != "pending_verification" {
		return "unavailable"
	}
	return s.issueToken(ctx, acc, PurposeVerifyEmail, 24*time.Hour)
}

func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	realm, uid, err := s.Store.ConsumeToken(ctx, PurposeVerifyEmail, HashToken(token), s.now())
	if err != nil {
		return err
	}
	now := s.now()
	if err := s.Store.UpdateStatus(ctx, realm, uid, "active", &now); err != nil {
		return err
	}
	_ = s.Store.Audit(ctx, realm, uid, "auth.email_verified", uid, "")
	return nil
}

// RequestPasswordReset is enumeration-safe and rate limited.
func (s *Service) RequestPasswordReset(ctx context.Context, realm identity.Realm, email, rateKey string) string {
	if ok, _ := s.TokenLimiter.Allow("reset|" + rateKey); !ok {
		return "unavailable"
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return "unavailable"
	}
	acc, err := s.Store.AccountByEmail(ctx, realm, email)
	if err != nil {
		return "unavailable"
	}
	return s.issueToken(ctx, acc, PurposePasswordReset, time.Hour)
}

// ConfirmPasswordReset consumes the token, sets the new password and
// revokes every existing session for the account.
func (s *Service) ConfirmPasswordReset(ctx context.Context, token, newPassword string) error {
	hash, err := HashPassword(newPassword, s.Params)
	if err != nil {
		return err
	}
	realm, uid, err := s.Store.ConsumeToken(ctx, PurposePasswordReset, HashToken(token), s.now())
	if err != nil {
		return err
	}
	if err := s.Store.UpdatePassword(ctx, realm, uid, hash); err != nil {
		return err
	}
	if err := s.Store.RevokeSessionsForSubject(ctx, realm, uid, "", s.now()); err != nil {
		return err
	}
	_ = s.Store.Audit(ctx, realm, uid, "auth.password_reset", uid, "")
	return nil
}

type LoginResult struct {
	Account      Account
	Session      Session
	SessionToken string // raw, only ever sent as cookie
	CSRFToken    string
	MFAEnrolment bool // staff without TOTP: restricted session
}

// Login verifies password (+ TOTP/recovery when enabled). rateKey should
// combine client IP and normalized email.
func (s *Service) Login(ctx context.Context, realm identity.Realm, email, password, mfaCode, rateKey string) (LoginResult, error) {
	return s.LoginWithDevice(ctx, realm, email, password, mfaCode, rateKey, DeviceInfo{})
}

// LoginWithDevice is Login plus the coarse device description stored on
// the new session (browser/OS/device class + masked IP prefix).
func (s *Service) LoginWithDevice(ctx context.Context, realm identity.Realm, email, password, mfaCode, rateKey string, device DeviceInfo) (LoginResult, error) {
	if ok, _ := s.LoginLimiter.Allow("login|" + rateKey); !ok {
		return LoginResult{}, ErrRateLimited
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	acc, err := s.Store.AccountByEmail(ctx, realm, email)
	if err != nil {
		// Burn equivalent hashing work to blunt timing enumeration.
		_, _ = HashPassword("timing-equalizer-password", s.Params)
		return LoginResult{}, ErrInvalidCredentials
	}
	if acc.PasswordHash == "" || !VerifyPassword(password, acc.PasswordHash) {
		return LoginResult{}, ErrInvalidCredentials
	}
	switch acc.Status {
	case "restricted", "closed", "suspended", "disabled":
		return LoginResult{}, ErrAccountInactive
	}
	if acc.TOTPEnabled {
		if strings.TrimSpace(mfaCode) == "" {
			return LoginResult{}, ErrMFARequired
		}
		if err := s.verifyMFA(ctx, acc, mfaCode); err != nil {
			return LoginResult{}, err
		}
	}
	res, err := s.createSession(ctx, acc, device)
	if err != nil {
		return LoginResult{}, err
	}
	res.MFAEnrolment = realm == identity.RealmStaff && acc.MFARequired && !acc.TOTPEnabled
	_ = s.Store.Audit(ctx, realm, acc.UID, "auth.login", acc.UID, "")
	return res, nil
}

func (s *Service) verifyMFA(ctx context.Context, acc Account, code string) error {
	code = strings.TrimSpace(code)
	if len(code) == 6 {
		secret, err := DecryptSecret(s.MFAKey, acc.TOTPSecretEnc)
		if err != nil {
			return ErrMFAUnavailable
		}
		if VerifyTOTP(secret, code, s.now()) {
			return nil
		}
		return ErrMFAInvalid
	}
	// Recovery code path (single-use, hashed at rest).
	ok, err := s.Store.ConsumeRecoveryCode(ctx, acc.Realm, acc.UID, HashToken(strings.ToLower(code)), s.now())
	if err != nil {
		return err
	}
	if !ok {
		return ErrMFAInvalid
	}
	_ = s.Store.Audit(ctx, acc.Realm, acc.UID, "auth.recovery_code_used", acc.UID, "")
	return nil
}

func (s *Service) createSession(ctx context.Context, acc Account, device DeviceInfo) (LoginResult, error) {
	tok, hash, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	csrf, csrfHash, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}
	id := newUUID()
	ttl := s.SessionTTL
	if acc.Realm == identity.RealmStaff {
		ttl = s.StaffTTL
	}
	now := s.now()
	sess := Session{
		ID: id, Realm: acc.Realm, SubjectUID: acc.UID, TokenHash: hash, CSRFHash: csrfHash,
		CreatedAt: now, ExpiresAt: now.Add(ttl), LastSeenAt: now,
		Browser: device.Browser, OS: device.OS,
		DeviceClass: device.DeviceClass, IPPrefix: device.IPPrefix,
	}
	if err := s.Store.CreateSession(ctx, sess); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Account: acc, Session: sess, SessionToken: tok, CSRFToken: csrf}, nil
}

// Authenticate resolves a raw session token to account+session.
func (s *Service) Authenticate(ctx context.Context, realm identity.Realm, rawToken string) (Account, Session, error) {
	if strings.TrimSpace(rawToken) == "" {
		return Account{}, Session{}, ErrInvalidCredentials
	}
	sess, err := s.Store.SessionByTokenHash(ctx, HashToken(rawToken))
	if err != nil {
		return Account{}, Session{}, ErrInvalidCredentials
	}
	if sess.Realm != realm || !sess.Active(s.now()) {
		return Account{}, Session{}, ErrInvalidCredentials
	}
	acc, err := s.Store.AccountByUID(ctx, realm, sess.SubjectUID)
	if err != nil {
		return Account{}, Session{}, ErrInvalidCredentials
	}
	switch acc.Status {
	case "restricted", "closed", "suspended", "disabled":
		return Account{}, Session{}, ErrAccountInactive
	}
	_ = s.Store.TouchSession(ctx, sess.ID, s.now())
	return acc, sess, nil
}

func (s *Service) Logout(ctx context.Context, sess Session) error {
	_ = s.Store.Audit(ctx, sess.Realm, sess.SubjectUID, "auth.logout", sess.SubjectUID, "")
	return s.Store.RevokeSession(ctx, sess.ID, s.now())
}

// StepUp re-verifies password or MFA and marks the session stepped up for
// StepUpTTL. Sensitive actions require this (see web middleware).
func (s *Service) StepUp(ctx context.Context, acc Account, sess Session, password, mfaCode string) error {
	if ok, _ := s.LoginLimiter.Allow("stepup|" + acc.UID); !ok {
		return ErrRateLimited
	}
	verified := false
	if password != "" && VerifyPassword(password, acc.PasswordHash) {
		verified = true
	}
	if !verified && acc.TOTPEnabled && mfaCode != "" {
		if err := s.verifyMFA(ctx, acc, mfaCode); err == nil {
			verified = true
		}
	}
	if !verified {
		return ErrInvalidCredentials
	}
	_ = s.Store.Audit(ctx, acc.Realm, acc.UID, "auth.step_up", acc.UID, "")
	return s.Store.UpdateSessionStepUp(ctx, sess.ID, s.now().Add(s.StepUpTTL))
}

// EnrolMFA starts TOTP enrolment; the secret is returned once and stored
// encrypted as pending until confirmed with a valid code.
func (s *Service) EnrolMFA(ctx context.Context, acc Account) (secret, otpauth string, err error) {
	if len(s.MFAKey) != 32 {
		return "", "", ErrMFAUnavailable
	}
	secret, err = NewTOTPSecret()
	if err != nil {
		return "", "", err
	}
	enc, err := EncryptSecret(s.MFAKey, secret)
	if err != nil {
		return "", "", err
	}
	if err := s.Store.SetTOTPPending(ctx, acc.Realm, acc.UID, enc); err != nil {
		return "", "", err
	}
	return secret, TOTPAuthURL(secret, acc.UID), nil
}

// ConfirmMFA enables TOTP after a valid code and returns recovery codes
// exactly once (only hashes are stored).
func (s *Service) ConfirmMFA(ctx context.Context, acc Account, code string) ([]string, error) {
	if len(acc.TOTPPendingEnc) == 0 {
		return nil, fmt.Errorf("%w: no pending enrolment", ErrValidation)
	}
	secret, err := DecryptSecret(s.MFAKey, acc.TOTPPendingEnc)
	if err != nil {
		return nil, ErrMFAUnavailable
	}
	if !VerifyTOTP(secret, code, s.now()) {
		return nil, ErrMFAInvalid
	}
	if err := s.Store.SetTOTPEnabled(ctx, acc.Realm, acc.UID, acc.TOTPPendingEnc, true); err != nil {
		return nil, err
	}
	codes, hashes, err := newRecoveryCodes(10)
	if err != nil {
		return nil, err
	}
	if err := s.Store.ReplaceRecoveryCodes(ctx, acc.Realm, acc.UID, hashes); err != nil {
		return nil, err
	}
	_ = s.Store.Audit(ctx, acc.Realm, acc.UID, "auth.mfa_enabled", acc.UID, "")
	return codes, nil
}

func newRecoveryCodes(n int) ([]string, [][]byte, error) {
	codes := make([]string, 0, n)
	hashes := make([][]byte, 0, n)
	for i := 0; i < n; i++ {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return nil, nil, err
		}
		code := hex.EncodeToString(b) // 16 hex chars
		codes = append(codes, code)
		hashes = append(hashes, HashToken(code))
	}
	return codes, hashes, nil
}

// DisableMFA is customer-only; staff MFA is mandatory and cannot be
// disabled through the API.
func (s *Service) DisableMFA(ctx context.Context, acc Account, code string) error {
	if acc.Realm == identity.RealmStaff && acc.MFARequired {
		return fmt.Errorf("%w: staff mfa is mandatory", ErrValidation)
	}
	if err := s.verifyMFA(ctx, acc, code); err != nil {
		return err
	}
	if err := s.Store.SetTOTPEnabled(ctx, acc.Realm, acc.UID, nil, false); err != nil {
		return err
	}
	_ = s.Store.ReplaceRecoveryCodes(ctx, acc.Realm, acc.UID, nil)
	_ = s.Store.Audit(ctx, acc.Realm, acc.UID, "auth.mfa_disabled", acc.UID, "")
	return nil
}

// ChangePassword verifies the current password, sets the new one and
// revokes every other session for the account (the current session,
// exceptSessionID, survives). Caller must enforce step-up at HTTP layer.
func (s *Service) ChangePassword(ctx context.Context, acc Account, exceptSessionID, current, next string) error {
	if acc.PasswordHash == "" || !VerifyPassword(current, acc.PasswordHash) {
		return ErrInvalidCredentials
	}
	if len(next) < 12 || len(next) > 256 {
		return fmt.Errorf("%w: password must be 12-256 characters", ErrValidation)
	}
	if next == current {
		return fmt.Errorf("%w: new password must differ from current", ErrValidation)
	}
	hash, err := HashPassword(next, s.Params)
	if err != nil {
		return err
	}
	if err := s.Store.UpdatePassword(ctx, acc.Realm, acc.UID, hash); err != nil {
		return err
	}
	if err := s.Store.RevokeSessionsForSubject(ctx, acc.Realm, acc.UID, exceptSessionID, s.now()); err != nil {
		return err
	}
	_ = s.Store.Audit(ctx, acc.Realm, acc.UID, "auth.password_changed", acc.UID, "")
	return nil
}

// ProvisionStaff creates a staff account (admin-only at HTTP layer). The
// invite token sets the initial password via the reset-purpose flow.
func (s *Service) ProvisionStaff(ctx context.Context, email string, roles []string, locale string) (RegisterResult, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return RegisterResult{}, err
	}
	for _, r := range roles {
		realm, ok := rbac.RoleRealm(r)
		if !ok || realm != identity.RealmStaff {
			return RegisterResult{}, fmt.Errorf("%w: invalid staff role %q", ErrValidation, r)
		}
	}
	if len(roles) == 0 {
		return RegisterResult{}, fmt.Errorf("%w: at least one staff role required", ErrValidation)
	}
	uid, err := identity.NewUID()
	if err != nil {
		return RegisterResult{}, err
	}
	now := s.now()
	acc := Account{
		ID: newUUID(), UID: uid, Realm: identity.RealmStaff, Email: email, Locale: locale,
		Status: "provisioned", Roles: roles, MFARequired: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.Store.CreateAccount(ctx, acc); err != nil {
		return RegisterResult{}, err
	}
	delivery := s.issueToken(ctx, acc, PurposeStaffInvite, 72*time.Hour)
	_ = s.Store.Audit(ctx, identity.RealmStaff, acc.UID, "auth.staff_provisioned", acc.UID, "")
	return RegisterResult{Account: acc, EmailDelivery: delivery}, nil
}

// AcceptStaffInvite sets the initial staff password from an invite token.
func (s *Service) AcceptStaffInvite(ctx context.Context, token, password string) error {
	hash, err := HashPassword(password, s.Params)
	if err != nil {
		return err
	}
	realm, uid, err := s.Store.ConsumeToken(ctx, PurposeStaffInvite, HashToken(token), s.now())
	if err != nil {
		return err
	}
	if realm != identity.RealmStaff {
		return ErrTokenInvalid
	}
	if err := s.Store.UpdatePassword(ctx, realm, uid, hash); err != nil {
		return err
	}
	now := s.now()
	return s.Store.UpdateStatus(ctx, realm, uid, "active", &now)
}

var _ = errors.Is

// newUUID returns a random RFC 4122 v4 UUID string (session/account ids).
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
