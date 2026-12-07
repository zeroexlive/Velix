package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

type captureMailer struct {
	tokens map[string]string // purpose|email -> token
}

func (m *captureMailer) Available() bool { return true }
func (m *captureMailer) SendToken(_ context.Context, _ identity.Realm, email string, purpose TokenPurpose, token string) error {
	if m.tokens == nil {
		m.tokens = map[string]string{}
	}
	m.tokens[string(purpose)+"|"+email] = token
	return nil
}

func testService() (*Service, *captureMailer, *MemoryStore) {
	store := NewMemoryStore()
	mailer := &captureMailer{}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	svc := NewService(store, mailer, key)
	svc.Params = PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	return svc, mailer, store
}

const testPassword = "correct horse battery staple"

func registerVerified(t *testing.T, svc *Service, mailer *captureMailer, email string) Account {
	t.Helper()
	res, err := svc.Register(context.Background(), email, testPassword, "en")
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailDelivery != "sent" {
		t.Fatalf("delivery %q", res.EmailDelivery)
	}
	tok := mailer.tokens["verify_email|"+email]
	if err := svc.VerifyEmail(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
	acc, err := svc.Store.AccountByUID(context.Background(), identity.RealmCustomer, res.Account.UID)
	if err != nil {
		t.Fatal(err)
	}
	if acc.Status != "active" || acc.EmailVerifiedAt == nil {
		t.Fatalf("not active/verified: %+v", acc)
	}
	return acc
}

func TestRegisterVerifyLoginLogout(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	res, err := svc.Register(ctx, "User@Example.com", testPassword, "en")
	if err != nil {
		t.Fatal(err)
	}
	if res.Account.Email != "user@example.com" || !strings.HasPrefix(res.Account.UID, "vx_") ||
		!identity.ValidPublicUID(res.Account.PublicUID) {
		t.Fatalf("bad account %+v", res.Account)
	}
	if _, err := svc.Register(ctx, "user@example.com", testPassword, "en"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate: %v", err)
	}
	tok := mailer.tokens["verify_email|user@example.com"]
	if err := svc.VerifyEmail(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if err := svc.VerifyEmail(ctx, tok); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("token must be single-use: %v", err)
	}
	login, err := svc.Login(ctx, identity.RealmCustomer, "user@example.com", testPassword, "", "ip|user@example.com")
	if err != nil {
		t.Fatal(err)
	}
	acc, sess, err := svc.Authenticate(ctx, identity.RealmCustomer, login.SessionToken)
	if err != nil || acc.UID != res.Account.UID {
		t.Fatalf("authenticate %v %+v", err, acc)
	}
	if _, _, err := svc.Authenticate(ctx, identity.RealmStaff, login.SessionToken); err == nil {
		t.Fatal("customer session must not authenticate in staff realm")
	}
	if err := svc.Logout(ctx, sess); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, identity.RealmCustomer, login.SessionToken); err == nil {
		t.Fatal("revoked session still authenticates")
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "user@example.com", "wrong password here", "", "ip2|user@example.com"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
}

func TestPasswordHashingArgon2id(t *testing.T) {
	svc, _, _ := testService()
	hash, err := HashPassword(testPassword, svc.Params)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") || strings.Contains(hash, testPassword) {
		t.Fatalf("bad hash format %q", hash)
	}
	if !VerifyPassword(testPassword, hash) || VerifyPassword("nope nope nope", hash) {
		t.Fatal("verify mismatch")
	}
	if _, err := HashPassword("short", svc.Params); err == nil {
		t.Fatal("short password accepted")
	}
}

func TestPasswordResetRevokesSessions(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	registerVerified(t, svc, mailer, "reset@example.com")
	login, err := svc.Login(ctx, identity.RealmCustomer, "reset@example.com", testPassword, "", "ip|reset@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if d := svc.RequestPasswordReset(ctx, identity.RealmCustomer, "reset@example.com", "ip"); d != "sent" {
		t.Fatalf("delivery %q", d)
	}
	// Enumeration-safe: unknown email same shape, no token issued.
	if d := svc.RequestPasswordReset(ctx, identity.RealmCustomer, "ghost@example.com", "ip"); d != "unavailable" {
		t.Fatalf("unknown delivery %q", d)
	}
	tok := mailer.tokens["password_reset|reset@example.com"]
	if err := svc.ConfirmPasswordReset(ctx, tok, "new password phrase 42"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(ctx, identity.RealmCustomer, login.SessionToken); err == nil {
		t.Fatal("reset must revoke sessions")
	}
	if err := svc.ConfirmPasswordReset(ctx, tok, "another password 42"); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("reset token single-use: %v", err)
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "reset@example.com", "new password phrase 42", "", "ip|reset@example.com"); err != nil {
		t.Fatal(err)
	}
}

func TestTokenExpiry(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	now := time.Now().UTC()
	svc.Now = func() time.Time { return now }
	if _, err := svc.Register(ctx, "exp@example.com", testPassword, "en"); err != nil {
		t.Fatal(err)
	}
	tok := mailer.tokens["verify_email|exp@example.com"]
	now = now.Add(25 * time.Hour)
	if err := svc.VerifyEmail(ctx, tok); !errors.Is(err, ErrTokenInvalid) {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestMFAEnrolLoginRecoverySingleUse(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	acc := registerVerified(t, svc, mailer, "mfa@example.com")
	secret, otpauth, err := svc.EnrolMFA(ctx, acc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(otpauth, "otpauth://totp/") {
		t.Fatalf("otpauth %q", otpauth)
	}
	acc, _ = svc.Store.AccountByUID(ctx, identity.RealmCustomer, acc.UID)
	code, err := totpAt(secret, svc.now())
	if err != nil {
		t.Fatal(err)
	}
	codes, err := svc.ConfirmMFA(ctx, acc, code)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 10 {
		t.Fatalf("recovery codes %d", len(codes))
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "mfa@example.com", testPassword, "", "ip|mfa@example.com"); !errors.Is(err, ErrMFARequired) {
		t.Fatalf("mfa required: %v", err)
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "mfa@example.com", testPassword, "000000", "ip|mfa@example.com"); err == nil {
		// 000000 could theoretically be the live code; only fail if it
		// differs from the real one.
		if code != "000000" {
			t.Fatal("wrong mfa accepted")
		}
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "mfa@example.com", testPassword, codes[0], "ip|mfa@example.com"); err != nil {
		t.Fatalf("recovery login: %v", err)
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "mfa@example.com", testPassword, codes[0], "ip|mfa@example.com"); !errors.Is(err, ErrMFAInvalid) {
		t.Fatalf("recovery code must be single-use: %v", err)
	}
}

func TestStaffProvisionInviteAndMandatoryMFA(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	res, err := svc.ProvisionStaff(ctx, "cs@example.com", []string{rbac.RoleCSAgent}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Account.MFARequired {
		t.Fatal("staff MFA must be required")
	}
	if _, err := svc.ProvisionStaff(ctx, "x@example.com", []string{rbac.RoleCustomer}, "en"); err == nil {
		t.Fatal("customer role accepted for staff")
	}
	tok := mailer.tokens["staff_invite|cs@example.com"]
	if err := svc.AcceptStaffInvite(ctx, tok, testPassword); err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, identity.RealmStaff, "cs@example.com", testPassword, "", "ip|cs@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !login.MFAEnrolment {
		t.Fatal("staff without TOTP must be flagged for enrolment")
	}
	acc, _ := svc.Store.AccountByUID(ctx, identity.RealmStaff, res.Account.UID)
	if err := svc.DisableMFA(ctx, acc, "000000"); err == nil {
		t.Fatal("staff MFA disable must be refused")
	}
	// Realm separation: staff credentials do not log in as customer.
	if _, err := svc.Login(ctx, identity.RealmCustomer, "cs@example.com", testPassword, "", "ip|cs@example.com"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("cross-realm login: %v", err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	registerVerified(t, svc, mailer, "rl@example.com")
	svc.LoginLimiter = NewLimiter(3, time.Minute, time.Now)
	for i := 0; i < 3; i++ {
		_, _ = svc.Login(ctx, identity.RealmCustomer, "rl@example.com", "wrong password here", "", "ip|rl@example.com")
	}
	if _, err := svc.Login(ctx, identity.RealmCustomer, "rl@example.com", testPassword, "", "ip|rl@example.com"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected rate limit: %v", err)
	}
}

func TestStepUp(t *testing.T) {
	svc, mailer, _ := testService()
	ctx := context.Background()
	registerVerified(t, svc, mailer, "step@example.com")
	login, err := svc.Login(ctx, identity.RealmCustomer, "step@example.com", testPassword, "", "ip|step@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.StepUp(ctx, login.Account, login.Session, "wrong password here", ""); err == nil {
		t.Fatal("step-up with wrong password accepted")
	}
	if err := svc.StepUp(ctx, login.Account, login.Session, testPassword, ""); err != nil {
		t.Fatal(err)
	}
	_, sess, err := svc.Authenticate(ctx, identity.RealmCustomer, login.SessionToken)
	if err != nil || !sess.SteppedUp(svc.now()) {
		t.Fatalf("not stepped up: %v", err)
	}
}

func TestUnavailableMailerHonest(t *testing.T) {
	store := NewMemoryStore()
	svc := NewService(store, nil, nil)
	svc.Params = PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	res, err := svc.Register(context.Background(), "nomail@example.com", testPassword, "en")
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailDelivery != "unavailable" {
		t.Fatalf("delivery must be honest: %q", res.EmailDelivery)
	}
	if _, _, err := svc.EnrolMFA(context.Background(), res.Account); !errors.Is(err, ErrMFAUnavailable) {
		t.Fatalf("mfa without key: %v", err)
	}
}

func TestRegisterPublicUIDCollisionRetry(t *testing.T) {
	svc, _, store := testService()
	ctx := context.Background()
	first, err := svc.Register(ctx, "first@example.com", testPassword, "en")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc.PublicUIDGen = func() (string, error) {
		calls++
		if calls == 1 {
			return first.Account.PublicUID, nil // forced collision
		}
		return "5555555555", nil
	}
	second, err := svc.Register(ctx, "second@example.com", testPassword, "en")
	if err != nil {
		t.Fatal(err)
	}
	if second.Account.PublicUID != "5555555555" || calls != 2 {
		t.Fatalf("collision retry failed: %+v calls=%d", second.Account, calls)
	}
	byPublic, err := store.AccountByPublicUID(ctx, "5555555555")
	if err != nil || byPublic.UID != second.Account.UID {
		t.Fatalf("lookup by public uid: %v %+v", err, byPublic)
	}
	if _, err := store.AccountByPublicUID(ctx, "12345678"); err == nil {
		t.Fatal("8-digit uid must not resolve")
	}
}
