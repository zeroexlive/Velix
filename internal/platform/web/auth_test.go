package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

type captureMailer struct{ tokens map[string]string }

func (m *captureMailer) Available() bool { return true }
func (m *captureMailer) SendToken(_ context.Context, _ identity.Realm, email string, purpose auth.TokenPurpose, token string) error {
	if m.tokens == nil {
		m.tokens = map[string]string{}
	}
	m.tokens[string(purpose)+"|"+email] = token
	return nil
}

func authTestServer(t *testing.T) (http.Handler, *auth.Service, *captureMailer) {
	t.Helper()
	cfg, err := config.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	cfg.MFAKey = key
	mailer := &captureMailer{}
	svc := auth.NewService(auth.NewMemoryStore(), mailer, key)
	svc.Params = auth.PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	log := slog.New(RedactingHandler(slog.NewTextHandler(io.Discard, nil)))
	return NewWithAuth(cfg, log, svc, "memory_dev_only").Handler(), svc, mailer
}

type client struct {
	t       *testing.T
	h       http.Handler
	cookies []*http.Cookie
	ua      string
}

func (c *client) do(method, path string, body any, csrf bool) (int, map[string]any, http.Header) {
	c.t.Helper()
	var buf io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		buf = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, buf)
	req.RemoteAddr = "127.0.0.1:1234"
	if c.ua != "" {
		req.Header.Set("User-Agent", c.ua)
	}
	for _, ck := range c.cookies {
		req.AddCookie(ck)
		if csrf && strings.Contains(ck.Name, "csrf") {
			req.Header.Set("X-CSRF-Token", ck.Value)
		}
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		replaced := false
		for i, old := range c.cookies {
			if old.Name == ck.Name {
				c.cookies[i] = ck
				replaced = true
			}
		}
		if !replaced {
			c.cookies = append(c.cookies, ck)
		}
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Header()
}

const pw = "correct horse battery staple"

func TestCustomerHTTPFlowAndCSRF(t *testing.T) {
	h, _, mailer := authTestServer(t)
	c := &client{t: t, h: h}
	code, body, _ := c.do("POST", "/api/v1/auth/register", map[string]any{"email": "web@example.com", "password": pw}, false)
	if code != 201 || body["email_delivery"] != "sent" {
		t.Fatalf("register %d %v", code, body)
	}
	code, _, _ = c.do("POST", "/api/v1/auth/verify-email", map[string]any{"token": mailer.tokens["verify_email|web@example.com"]}, false)
	if code != 200 {
		t.Fatalf("verify %d", code)
	}
	code, body, hdr := c.do("POST", "/api/v1/auth/login", map[string]any{"email": "web@example.com", "password": pw}, false)
	if code != 200 {
		t.Fatalf("login %d %v", code, body)
	}
	setCookie := strings.Join(hdr.Values("Set-Cookie"), ";")
	for _, want := range []string{"velix_session=", "HttpOnly", "Secure", "SameSite=Lax", "velix_csrf="} {
		if !strings.Contains(setCookie, want) {
			t.Errorf("cookie missing %q in %q", want, setCookie)
		}
	}
	code, body, _ = c.do("GET", "/api/v1/auth/me", nil, false)
	if code != 200 {
		t.Fatalf("me %d %v", code, body)
	}
	// Mutation without CSRF header must fail.
	code, body, _ = c.do("POST", "/api/v1/auth/logout", map[string]any{}, false)
	if code != 403 || body["code"] != "csrf_failed" {
		t.Fatalf("csrf gate %d %v", code, body)
	}
	code, body, _ = c.do("GET", "/api/v1/auth/sessions", nil, false)
	if code != 200 {
		t.Fatalf("sessions %d %v", code, body)
	}
	code, _, _ = c.do("POST", "/api/v1/auth/logout", map[string]any{}, true)
	if code != 200 {
		t.Fatalf("logout %d", code)
	}
	code, _, _ = c.do("GET", "/api/v1/auth/me", nil, false)
	if code != 401 {
		t.Fatalf("me after logout %d", code)
	}
}

func seedStaff(t *testing.T, svc *auth.Service, mailer *captureMailer, email string, roles []string) {
	t.Helper()
	ctx := context.Background()
	if _, err := svc.ProvisionStaff(ctx, email, roles, "en"); err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptStaffInvite(ctx, mailer.tokens["staff_invite|"+email], pw); err != nil {
		t.Fatal(err)
	}
}

// enrolStaffMFA completes TOTP enrolment over HTTP and returns a client
// whose session passes the staff MFA gate.
func enrolStaffMFA(t *testing.T, h http.Handler, svc *auth.Service, email string) *client {
	t.Helper()
	c := &client{t: t, h: h}
	code, body, _ := c.do("POST", "/staff/v1/auth/login", map[string]any{"email": email, "password": pw}, false)
	if code != 200 || body["mfa_enrolment_required"] != true {
		t.Fatalf("staff login %d %v", code, body)
	}
	// Gate: admin surface blocked before enrolment.
	code, body, _ = c.do("GET", "/staff/v1/admin/users", nil, false)
	if code != 403 || body["code"] != "mfa_enrolment_required" {
		t.Fatalf("mfa gate %d %v", code, body)
	}
	code, body, _ = c.do("POST", "/staff/v1/auth/mfa/enrol", map[string]any{}, true)
	if code != 200 {
		t.Fatalf("enrol %d %v", code, body)
	}
	secret, _ := body["secret"].(string)
	// Compute the live code via a fresh login challenge is not exposed;
	// use the service's TOTP through ConfirmMFA by trying the code from
	// the exported verifier path: generate with same algorithm via auth
	// test helper is unavailable, so confirm through service directly.
	acc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmStaff, email)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := auth.DecryptSecret(svc.MFAKey, acc.TOTPPendingEnc)
	if err != nil || plain != secret {
		t.Fatalf("pending secret mismatch %v", err)
	}
	code2 := totpCodeForTest(t, secret)
	code, body, _ = c.do("POST", "/staff/v1/auth/mfa/confirm", map[string]any{"code": code2}, true)
	if code != 200 || body["status"] != "mfa_enabled" {
		t.Fatalf("confirm %d %v", code, body)
	}
	return c
}

func TestHTTPDenyMatrix(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cs@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "owner@example.com", []string{rbac.RolePlatformOwner})

	cs := enrolStaffMFA(t, h, svc, "cs@example.com")
	// CS may read cases, never admin users or staff provisioning.
	if code, _, _ := cs.do("GET", "/staff/v1/cs/cases", nil, false); code != 200 {
		t.Fatalf("cs cases %d", code)
	}
	if code, body, _ := cs.do("GET", "/staff/v1/admin/users", nil, false); code != 403 || body["code"] != "forbidden" {
		t.Fatalf("cs admin users must deny: %d %v", code, body)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true); code != 200 {
		t.Fatalf("cs step-up %d", code)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/admin/staff", map[string]any{"email": "n@example.com", "roles": []string{"cs_agent"}}, true); code != 403 {
		t.Fatalf("cs provision must deny: %d", code)
	}

	owner := enrolStaffMFA(t, h, svc, "owner@example.com")
	if code, _, _ := owner.do("GET", "/staff/v1/admin/users", nil, false); code != 200 {
		t.Fatalf("owner admin users %d", code)
	}
	// Provisioning also requires step-up.
	if code, body, _ := owner.do("POST", "/staff/v1/admin/staff", map[string]any{"email": "n2@example.com", "roles": []string{"cs_agent"}}, true); code != 403 || body["code"] != "step_up_required" {
		t.Fatalf("step-up gate %d %v", code, body)
	}
	if code, _, _ := owner.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true); code != 200 {
		t.Fatalf("owner step-up %d", code)
	}
	if code, body, _ := owner.do("POST", "/staff/v1/admin/staff", map[string]any{"email": "n2@example.com", "roles": []string{"cs_agent"}}, true); code != 201 {
		t.Fatalf("owner provision %d %v", code, body)
	}

	// Customer session cannot reach staff surfaces (different cookie/realm).
	cust := &client{t: t, h: h}
	cust.do("POST", "/api/v1/auth/register", map[string]any{"email": "cust@example.com", "password": pw}, false)
	cust.do("POST", "/api/v1/auth/verify-email", map[string]any{"token": mailer.tokens["verify_email|cust@example.com"]}, false)
	if code, _, _ := cust.do("POST", "/api/v1/auth/login", map[string]any{"email": "cust@example.com", "password": pw}, false); code != 200 {
		t.Fatalf("customer login %d", code)
	}
	if code, _, _ := cust.do("GET", "/staff/v1/admin/users", nil, false); code != 401 {
		t.Fatalf("customer on staff route %d", code)
	}
	if code, _, _ := cust.do("GET", "/staff/v1/cs/cases", nil, false); code != 401 {
		t.Fatalf("customer on cs route %d", code)
	}
}

func TestMetricsAndReadiness(t *testing.T) {
	h, _, _ := authTestServer(t)
	c := &client{t: t, h: h}
	c.do("GET", "/healthz", nil, false)
	req := httptest.NewRequest("GET", "/metrics", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{"velix_http_requests_total", "velix_trade_ready 0", "velix_http_request_duration_ms_bucket"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
	code, ready, _ := c.do("GET", "/readyz", nil, false)
	if code != 200 || ready["trade_ready"] != false {
		t.Fatalf("readyz %d %v", code, ready)
	}
	comps, _ := ready["components"].(map[string]any)
	if comps["database"] != "memory_dev_only" || comps["email_delivery"] != "unavailable" {
		t.Fatalf("ready components %v", comps)
	}
}

func TestStaffHostGate(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		if k == "VELIX_STAFF_HOSTS" {
			return "admin.velix.example"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	h := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))).Handler()
	req := httptest.NewRequest("POST", "/staff/v1/auth/login", strings.NewReader(`{"email":"a@b.co","password":"x"}`))
	req.Host = "velix.example"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("staff host gate %d", rec.Code)
	}
}
