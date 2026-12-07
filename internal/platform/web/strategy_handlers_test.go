package web

import (
	"context"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Phase 8 deny matrix: strategies disabled by default, CS read-only
// redacted, admin permissions granular, advanced orders on a disabled
// market conflict instead of faking acceptance.
func TestStrategyPhase8DenyMatrix(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cs8@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "ops8@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "sec8@example.com", []string{rbac.RoleSecurityAdmin})
	seedStaff(t, svc, mailer, "list8@example.com", []string{rbac.RoleListingAdmin})

	base := &client{t: t, h: h}
	// Public status/leaders honest disabled/empty.
	code, body, _ := base.do("GET", "/api/v1/public/status", nil, false)
	if code != 200 || body["trade_ready"] != false ||
		body["components"].(map[string]any)["strategies"] != "disabled" {
		t.Fatalf("status %d %v", code, body)
	}
	code, body, _ = base.do("GET", "/api/v1/public/copy/leaders", nil, false)
	if code != 200 || body["enabled"] != false || len(body["leaders"].([]any)) != 0 {
		t.Fatalf("leaders %d %v", code, body)
	}
	// Anonymous private strategy routes deny.
	if code, _, _ := base.do("GET", "/api/v1/copy/subscriptions", nil, false); code != 401 {
		t.Fatalf("anon subscriptions %d", code)
	}
	if code, _, _ := base.do("GET", "/staff/v1/admin/strategies/overview", nil, false); code != 401 {
		t.Fatalf("anon admin overview %d", code)
	}

	alice := makeCustomer(t, base, mailer, "alice8@example.com")
	aliceAcc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "alice8@example.com")
	if err != nil {
		t.Fatal(err)
	}
	// Disabled gate: mutations 409, reads honest empty.
	if code, body, _ := alice.do("POST", "/api/v1/copy/leader-applications",
		map[string]any{"handle": "alpha", "agreement_version": "v1"}, true); code != 409 ||
		body["code"] != "strategies_disabled" {
		t.Fatalf("apply disabled %d %v", code, body)
	}
	if code, _, _ := alice.do("POST", "/api/v1/dca/plans", map[string]any{
		"symbol": "ETHUSDT", "interval": "daily", "anchor_utc": "2026-12-07T00:00:00Z",
		"amount_quote_atomic": "1", "total_cap_quote_atomic": "1",
		"consent_version": "v1", "idempotency_key": "k-12345678"}, true); code != 409 {
		t.Fatalf("dca disabled %d", code)
	}
	if code, body, _ := alice.do("GET", "/api/v1/copy/subscriptions", nil, false); code != 200 ||
		body["enabled"] != false {
		t.Fatalf("subscriptions %d %v", code, body)
	}
	// Advanced order on disabled market: 409, never accepted.
	if code, _, _ := alice.do("POST", "/api/v1/orders", map[string]any{
		"symbol": "ETHUSDT", "side": "sell", "type": "limit", "time_in_force": "GTC",
		"price": "2850", "quantity": "0.5", "client_order_id": "adv-1",
		"trigger_price": "2900"}, true); code != 409 {
		t.Fatalf("advanced disabled market %d", code)
	}
	// Customer cannot reach staff strategy routes.
	if code, _, _ := alice.do("GET", "/staff/v1/admin/strategies/overview", nil, false); code != 401 {
		t.Fatalf("customer staff route %d", code)
	}

	cs := enrolStaffMFA(t, h, svc, "cs8@example.com")
	// CS: redacted read only; every mutation/admin read denies.
	code, body, _ = cs.do("GET", "/staff/v1/cs/strategies/"+aliceAcc.PublicUID, nil, false)
	if code != 200 || !strings.Contains(body["note"].(string), "redacted") {
		t.Fatalf("cs read %d %v", code, body)
	}
	if _, leaked := body["account_uid"]; leaked {
		t.Fatalf("cs read leaked subaccount: %v", body)
	}
	for _, attempt := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/staff/v1/admin/strategies/overview", nil},
		{"GET", "/staff/v1/admin/market-maker/programmes", nil},
		{"POST", "/staff/v1/admin/strategies/halt", map[string]any{"scope": "copy", "reason": "x"}},
		{"POST", "/staff/v1/admin/copy/leaders/lead_x/review", map[string]any{"approve": true}},
	} {
		if code, _, _ := cs.do(attempt.method, attempt.path, attempt.body, true); code != 403 {
			t.Fatalf("cs %s %s: %d", attempt.method, attempt.path, code)
		}
	}

	ops := enrolStaffMFA(t, h, svc, "ops8@example.com")
	if code, body, _ := ops.do("GET", "/staff/v1/admin/strategies/overview", nil, false); code != 200 ||
		body["enabled"] != false {
		t.Fatalf("ops overview %d %v", code, body)
	}
	// Ops manages strategies but cannot halt (security) or run MM (listing).
	stepUp(t, ops)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/strategies/halt",
		map[string]any{"scope": "copy", "reason": "x"}, true); code != 403 {
		t.Fatalf("ops halt %d", code)
	}
	if code, _, _ := ops.do("GET", "/staff/v1/admin/market-maker/programmes", nil, false); code != 403 {
		t.Fatalf("ops mm %d", code)
	}

	sec := enrolStaffMFA(t, h, svc, "sec8@example.com")
	stepUp(t, sec)
	if code, body, _ := sec.do("POST", "/staff/v1/admin/strategies/halt",
		map[string]any{"scope": "global", "reason": "incident drill"}, true); code != 200 {
		t.Fatalf("sec halt %d %v", code, body)
	}
	if code, _, _ := sec.do("POST", "/staff/v1/admin/strategies/resume",
		map[string]any{"scope": "global"}, true); code != 200 {
		t.Fatalf("sec resume %d", code)
	}

	listing := enrolStaffMFA(t, h, svc, "list8@example.com")
	if code, body, _ := listing.do("GET", "/staff/v1/admin/market-maker/programmes", nil, false); code != 200 ||
		len(body["programmes"].([]any)) != 0 {
		t.Fatalf("listing mm %d %v", code, body)
	}
}
