package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// V23 polish: body-locale validation (register + staff provision),
// API-key expiry in the security active count, OpenAPI JSON, and CS
// per-record strategy redaction.

// TestV23BodyLocaleValidation: register and staff-provision body
// locales follow the same rules as ?locale= (aliases normalised,
// unknown values 400 invalid_locale).
func TestV23BodyLocaleValidation(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}

	// Unknown locale on register: 400 invalid_locale, no account.
	if code, body, _ := base.do("POST", "/api/v1/auth/register",
		map[string]any{"email": "bad23@example.com", "password": pw, "locale": "xx"}, false); code != 400 || body["code"] != "invalid_locale" {
		t.Fatalf("register xx %d %v", code, body)
	}
	if _, err := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "bad23@example.com"); err == nil {
		t.Fatal("register with invalid locale must not create an account")
	}
	// Alias normalises: zh -> zh-CN, stored on the account.
	code, body, _ := base.do("POST", "/api/v1/auth/register",
		map[string]any{"email": "zh23@example.com", "password": pw, "locale": "zh"}, false)
	if code != 201 {
		t.Fatalf("register zh %d %v", code, body)
	}
	acc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "zh23@example.com")
	if err != nil || acc.Locale != "zh-CN" {
		t.Fatalf("register zh stored locale %q err %v", acc.Locale, err)
	}
	// en-US -> en.
	code, _, _ = base.do("POST", "/api/v1/auth/register",
		map[string]any{"email": "us23@example.com", "password": pw, "locale": "en-US"}, false)
	if code != 201 {
		t.Fatalf("register en-US %d", code)
	}
	acc, _ = svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "us23@example.com")
	if acc.Locale != "en" {
		t.Fatalf("register en-US stored locale %q, want en", acc.Locale)
	}

	// Staff provision: same validation (owner role + step-up).
	seedStaff(t, svc, mailer, "owner23@example.com", []string{rbac.RolePlatformOwner})
	owner := enrolStaffMFA(t, h, svc, "owner23@example.com")
	stepUp(t, owner)
	if code, body, _ := owner.do("POST", "/staff/v1/admin/staff",
		map[string]any{"email": "n23@example.com", "roles": []string{"cs_agent"}, "locale": "xx"}, true); code != 400 || body["code"] != "invalid_locale" {
		t.Fatalf("provision xx %d %v", code, body)
	}
	code, body, _ = owner.do("POST", "/staff/v1/admin/staff",
		map[string]any{"email": "n23@example.com", "roles": []string{"cs_agent"}, "locale": "zh"}, true)
	if code != 201 {
		t.Fatalf("provision zh %d %v", code, body)
	}
	staffAcc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmStaff, "n23@example.com")
	if err != nil || staffAcc.Locale != "zh-CN" {
		t.Fatalf("provision zh stored locale %q err %v", staffAcc.Locale, err)
	}
}

// TestV23SecurityExpiredKeysNotActive: an expired API key is not
// counted active in GET /api/v1/account/security.
func TestV23SecurityExpiredKeysNotActive(t *testing.T) {
	srv, mailer, _ := accountTestServer(t)
	h := srv.Handler()
	alice, _ := registerVerified(t, h, mailer, "alice23@example.com")
	alice.do("POST", "/api/v1/auth/step-up", map[string]any{"password": pw}, true)

	// One never-expiring key and one expiring in 1h.
	if code, _, _ := alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "forever", "scopes": []string{"read"}}, true); code != 201 {
		t.Fatalf("create forever key %d", code)
	}
	future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if code, _, _ := alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "short", "scopes": []string{"read"}, "expires_at": future}, true); code != 201 {
		t.Fatalf("create expiring key %d", code)
	}
	_, body, _ := alice.do("GET", "/api/v1/account/security", nil, false)
	if body["active_api_keys"] != float64(2) {
		t.Fatalf("active keys before expiry %v, want 2", body["active_api_keys"])
	}
	// Advance the account service clock past the expiry: the expiring
	// key must drop out of the active count; the forever key stays.
	realNow := srv.account.Now
	srv.account.Now = func() time.Time { return realNow().Add(2 * time.Hour) }
	defer func() { srv.account.Now = realNow }()
	_, body, _ = alice.do("GET", "/api/v1/account/security", nil, false)
	if body["active_api_keys"] != float64(1) {
		t.Fatalf("active keys after expiry %v, want 1", body["active_api_keys"])
	}
}

// TestV23OpenAPIJSON: GET /api/openapi.json serves the same spec as
// /openapi.yaml, as JSON, with no auth.
func TestV23OpenAPIJSON(t *testing.T) {
	h, _, _ := authTestServer(t)
	base := &client{t: t, h: h}
	code, body, hdr := base.do("GET", "/api/openapi.json", nil, false)
	if code != 200 {
		t.Fatalf("openapi.json %d %v", code, body)
	}
	if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("openapi.json content-type %q", ct)
	}
	if body["openapi"] != "3.1.0" {
		t.Fatalf("openapi.json version %v", body["openapi"])
	}
	paths, ok := body["paths"].(map[string]any)
	if !ok || len(paths) < 200 || paths["/healthz"] == nil {
		t.Fatalf("openapi.json paths %d, want >= 200 with /healthz", len(paths))
	}
}

// TestV23CSStrategyRedaction: CS per-record strategy reads return the
// redacted view (states/config only), never UIDs or amounts — the same
// redaction the CS overview already applied.
func TestV23CSStrategyRedaction(t *testing.T) {
	srv, h, svc, mailer := v21TestServer(t)
	seedStaff(t, svc, mailer, "ops23@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "cs23@example.com", []string{rbac.RoleCSAgent})
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "alice23@example.com")
	bob := makeCustomer(t, base, mailer, "bob23@example.com")
	bobAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "bob23@example.com")
	v21Fund(t, srv, bobAcc.UID, "USDT", "100000000000000000000000", "v23-fund-bob")

	code, body, _ := alice.do("POST", "/api/v1/copy/leader-applications",
		map[string]any{"handle": "alpha23", "agreement_version": "v1"}, true)
	if code != 201 {
		t.Fatalf("apply leader %d %v", code, body)
	}
	leaderID := body["leader"].(map[string]any)["id"].(string)
	ops := enrolStaffMFA(t, h, svc, "ops23@example.com")
	stepUp(t, ops)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/copy/leaders/"+leaderID+"/review",
		map[string]any{"approve": true}, true); code != 200 {
		t.Fatalf("review leader %d", code)
	}
	code, body, _ = bob.do("POST", "/api/v1/copy/subscriptions", map[string]any{
		"leader_id": leaderID, "symbol": "ETHUSDT",
		"allocation_quote_atomic": "10000000000000000000",
		"fixed_quote_atomic":      "1000000000000000000",
		"max_order_quote_atomic":  "10000000000000000000",
		"daily_cap_quote_atomic":  "10000000000000000000",
		"loss_limit_quote_atomic": "10000000000000000000",
		"slippage_bps":            100, "consent_version": "v1", "idempotency_key": "v23-sub-1",
	}, true)
	if code != 201 {
		t.Fatalf("subscribe %d %v", code, body)
	}
	subID := body["subscription"].(map[string]any)["id"].(string)
	anchor := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	code, body, _ = bob.do("POST", "/api/v1/dca/plans", map[string]any{
		"symbol": "ETHUSDT", "interval": "daily", "anchor_utc": anchor,
		"amount_quote_atomic":    "1000000000000000000",
		"total_cap_quote_atomic": "10000000000000000000",
		"slippage_bps":           100, "consent_version": "v1", "idempotency_key": "v23-dca-1",
	}, true)
	if code != 201 {
		t.Fatalf("create dca plan %d %v", code, body)
	}
	planID := body["plan"].(map[string]any)["id"].(string)

	cs := enrolStaffMFA(t, h, svc, "cs23@example.com")
	// CS subscription read: redacted fields must be absent.
	code, body, _ = cs.do("GET", "/staff/v1/cs/strategy/subscriptions/"+subID, nil, false)
	if code != 200 {
		t.Fatalf("cs subscription %d %v", code, body)
	}
	sub, ok := body["subscription"].(map[string]any)
	if !ok {
		t.Fatalf("cs subscription shape %v", body)
	}
	for _, leaked := range []string{"follower_uid", "account_uid", "owner_uid",
		"allocation_quote_atomic", "fixed_quote_atomic", "max_order_quote_atomic",
		"daily_cap_quote_atomic", "loss_limit_quote_atomic"} {
		if _, present := sub[leaked]; present {
			t.Fatalf("cs subscription leaks %q: %v", leaked, sub)
		}
	}
	if sub["id"] != subID || sub["state"] == nil || sub["symbol"] != "ETHUSDT" ||
		!strings.Contains(sub["note"].(string), "redacted") {
		t.Fatalf("cs subscription redacted view wrong: %v", sub)
	}
	// CS DCA plan read: same redaction.
	code, body, _ = cs.do("GET", "/staff/v1/cs/strategy/dca-plans/"+planID, nil, false)
	if code != 200 {
		t.Fatalf("cs dca plan %d %v", code, body)
	}
	plan, ok := body["plan"].(map[string]any)
	if !ok {
		t.Fatalf("cs dca plan shape %v", body)
	}
	for _, leaked := range []string{"owner_uid", "account_uid",
		"amount_quote_atomic", "total_cap_quote_atomic", "spent_quote_atomic"} {
		if _, present := plan[leaked]; present {
			t.Fatalf("cs dca plan leaks %q: %v", leaked, plan)
		}
	}
	if plan["id"] != planID || plan["state"] == nil || plan["symbol"] != "ETHUSDT" ||
		!strings.Contains(plan["note"].(string), "redacted") {
		t.Fatalf("cs dca plan redacted view wrong: %v", plan)
	}
}
