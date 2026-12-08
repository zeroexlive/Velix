package web

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

func customerStepUp(t *testing.T, c *client) {
	t.Helper()
	if code, body, _ := c.do("POST", "/api/v1/auth/step-up",
		map[string]any{"password": pw}, true); code != 200 {
		t.Fatalf("customer step-up %d %v", code, body)
	}
}

func TestCoverageTrancheDenyAndFlows(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cscov@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "leadcov@example.com", []string{rbac.RoleCSLead})
	seedStaff(t, svc, mailer, "opscov@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "seccov@example.com", []string{rbac.RoleSecurityAdmin})
	seedStaff(t, svc, mailer, "seccov2@example.com", []string{rbac.RoleSecurityAdmin})

	base := &client{t: t, h: h}
	code, body, _ := base.do("GET", "/api/v1/public/coverage", nil, false)
	if code != 200 || body["launch_gates"] != "blocked" ||
		body["trader"].(map[string]any)["implemented"].(float64) != 38 ||
		body["admin"].(map[string]any)["implemented"].(float64) != 34 ||
		body["admin"].(map[string]any)["partial"].(float64) != 1 {
		t.Fatalf("coverage %d %v", code, body)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/help", nil, false); code != 200 ||
		len(body["articles"].([]any)) != 0 {
		t.Fatalf("empty help %d %v", code, body)
	}

	alice := makeCustomer(t, base, mailer, "alicecov@example.com")
	bob := makeCustomer(t, base, mailer, "bobcov@example.com")
	aliceAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "alicecov@example.com")
	bobAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "bobcov@example.com")

	// Verification records only.
	code, body, _ = alice.do("POST", "/api/v1/account/verification/cases",
		map[string]any{"document_type": "passport", "reference": "ref-1"}, true)
	if code != 201 || body["kyc_decision"] != "undecided" {
		t.Fatalf("verification case %d %v", code, body)
	}
	// Transfer: self refused, insufficient funds honest.
	customerStepUp(t, alice)
	if code, _, _ := alice.do("POST", "/api/v1/account/transfers", map[string]any{
		"to_uid": aliceAcc.PublicUID, "asset_id": "USDT", "amount": "1", "idempotency_key": "t-self"}, true); code != 400 {
		t.Fatalf("self transfer %d", code)
	}
	if code, _, _ := alice.do("POST", "/api/v1/account/transfers", map[string]any{
		"to_uid": bobAcc.PublicUID, "asset_id": "USDT", "amount": "1", "idempotency_key": "t-1"}, true); code != 422 {
		t.Fatalf("insufficient transfer %d", code)
	}
	if code, body, _ := alice.do("GET", "/api/v1/account/open-orders", nil, false); code != 200 ||
		len(body["orders"].([]any)) != 0 {
		t.Fatalf("open orders %d %v", code, body)
	}

	// Ticket attachment quarantined.
	code, body, _ = alice.do("POST", "/api/v1/support/tickets", map[string]any{
		"subject": "Help", "category": "account", "body": "see attachment"}, true)
	if code != 201 {
		t.Fatalf("ticket %d %v", code, body)
	}
	ticketID := body["ticket"].(map[string]any)["id"].(string)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "note.txt")
	_, _ = fw.Write([]byte("hello attachment"))
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/support/tickets/"+ticketID+"/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, ck := range alice.cookies {
		req.AddCookie(ck)
		if strings.Contains(ck.Name, "csrf") {
			req.Header.Set("X-CSRF-Token", ck.Value)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), "quarantined") {
		t.Fatalf("attachment upload %d %s", rec.Code, rec.Body.String())
	}
	if code, body, _ := alice.do("GET", "/api/v1/support/tickets/"+ticketID+"/attachments", nil, false); code != 200 ||
		len(body["attachments"].([]any)) != 1 || body["malware_scan"] != "unavailable" {
		t.Fatalf("attachments list %d %v", code, body)
	}
	if code, _, _ := alice.do("GET", "/api/v1/support/attachments/any/download", nil, false); code != 409 {
		t.Fatalf("attachment download must quarantine, got %d", code)
	}
	_ = bob

	// CS: knowledge read ok, admin/financial coverage denied.
	cs := enrolStaffMFA(t, h, svc, "cscov@example.com")
	stepUp(t, cs)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/staff/v1/admin/blacklist"},
		{"POST", "/staff/v1/admin/blacklist"},
		{"GET", "/staff/v1/admin/incidents"},
		{"GET", "/staff/v1/admin/finance/journals"},
		{"GET", "/staff/v1/admin/reports"},
		{"GET", "/staff/v1/admin/monitoring"},
		{"GET", "/staff/v1/admin/webhooks"},
		{"GET", "/staff/v1/admin/custody-health"},
		{"GET", "/staff/v1/admin/gas"},
		{"GET", "/staff/v1/admin/policies"},
		{"POST", "/staff/v1/admin/policies"},
		{"GET", "/staff/v1/admin/verification-queue"},
		{"POST", "/staff/v1/cs/knowledge"},
		{"POST", "/staff/v1/cs/sla/policies"},
	} {
		if code, _, _ := cs.do(tc.method, tc.path, map[string]any{
			"title": "x", "body": "x", "locale": "en", "subject_type": "email",
			"subject": "a@b.c", "reason": "x", "key": "internal_transfers_enabled",
			"value": "false", "priority": "high", "first_response_minutes": 60,
			"resolution_minutes": 600}, true); code != 403 {
			t.Fatalf("CS %s %s = %d want 403", tc.method, tc.path, code)
		}
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/knowledge", nil, false); code != 200 {
		t.Fatalf("cs knowledge read %d", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/sla", nil, false); code != 200 {
		t.Fatalf("cs sla %d", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/profile", nil, false); code != 200 {
		t.Fatalf("cs profile %d", code)
	}

	// CS lead publishes KB + SLA policy; public help shows it.
	lead := enrolStaffMFA(t, h, svc, "leadcov@example.com")
	stepUp(t, lead)
	code, body, _ = lead.do("POST", "/staff/v1/cs/knowledge", map[string]any{
		"title": "Fees", "body": "Sandbox fees", "locale": "en", "slug": "fees", "status": "published"}, true)
	if code != 201 {
		t.Fatalf("kb create %d %v", code, body)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/help/fees?locale=fa", nil, false); code != 200 ||
		body["article"].(map[string]any)["data"].(map[string]any)["locale_fallback_en"] != "true" {
		t.Fatalf("public kb fallback %d %v", code, body)
	}
	if code, _, _ := lead.do("POST", "/staff/v1/cs/sla/policies", map[string]any{
		"priority": "normal", "first_response_minutes": 240, "resolution_minutes": 1440}, true); code != 201 {
		t.Fatalf("sla policy %d", code)
	}

	// Ops incident + blacklist/policy proposals; security reviews.
	ops := enrolStaffMFA(t, h, svc, "opscov@example.com")
	stepUp(t, ops)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/incidents", map[string]any{
		"title": "Sandbox maintenance", "body": "planned", "severity": "minor"}, true); code != 201 {
		t.Fatalf("incident %d", code)
	}
	code, body, _ = ops.do("POST", "/staff/v1/admin/blacklist", map[string]any{
		"subject_type": "email", "subject": "blocked@example.com", "reason": "manual case"}, true)
	if code != 201 {
		t.Fatalf("blacklist propose %d %v", code, body)
	}
	blkID := body["blacklist"].(map[string]any)["id"].(string)
	// Ops cannot approve (no blacklist.approve).
	if code, _, _ := ops.do("POST", "/staff/v1/admin/blacklist/"+blkID+"/review",
		map[string]any{"approve": true}, true); code != 403 {
		t.Fatalf("ops blacklist review %d", code)
	}
	sec := enrolStaffMFA(t, h, svc, "seccov@example.com")
	stepUp(t, sec)
	if code, body, _ := sec.do("POST", "/staff/v1/admin/blacklist/"+blkID+"/review",
		map[string]any{"approve": true}, true); code != 200 ||
		body["blacklist"].(map[string]any)["status"] != "active" {
		t.Fatalf("sec blacklist review %d %v", code, body)
	}
	// Policy maker-checker: ops proposes, ops cannot approve, sec can.
	code, body, _ = ops.do("POST", "/staff/v1/admin/policies", map[string]any{
		"key": "ticket_attachments_enabled", "value": "false", "reason": "test"}, true)
	if code != 201 {
		t.Fatalf("policy propose %d %v", code, body)
	}
	polID := body["policy"].(map[string]any)["id"].(string)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/policies/"+polID+"/review",
		map[string]any{"approve": true}, true); code != 403 {
		t.Fatalf("policy maker review %d", code)
	}
	sec2 := enrolStaffMFA(t, h, svc, "seccov2@example.com")
	stepUp(t, sec2)
	if code, body, _ := sec2.do("POST", "/staff/v1/admin/policies/"+polID+"/review",
		map[string]any{"approve": true}, true); code != 200 || body["effective"] != "false" {
		t.Fatalf("policy review %d %v", code, body)
	}
	// Gas policy maker-checker: ops proposes an ethereum threshold, sec
	// approves; the gas endpoint then shows it per network with balances
	// unknown and top-ups unavailable (no deployed custody).
	code, body, _ = ops.do("POST", "/staff/v1/admin/policies", map[string]any{
		"key": "gas_threshold_atomic_ethereum", "value": "1000000000000000000", "reason": "gas test"}, true)
	if code != 201 {
		t.Fatalf("gas policy propose %d %v", code, body)
	}
	gasPolID := body["policy"].(map[string]any)["id"].(string)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/policies", map[string]any{
		"key": "gas_threshold_atomic_bitcoin", "value": "1", "reason": "bad network"}, true); code != 400 {
		t.Fatalf("gas policy bad network %d want 400", code)
	}
	if code, body, _ := sec2.do("POST", "/staff/v1/admin/policies/"+gasPolID+"/review",
		map[string]any{"approve": true}, true); code != 200 || body["effective"] != "1000000000000000000" {
		t.Fatalf("gas policy review %d %v", code, body)
	}
	code, body, _ = sec.do("GET", "/staff/v1/admin/gas", nil, false)
	if code != 200 || body["gas_station_status"] != "unknown" {
		t.Fatalf("gas endpoint %d %v", code, body)
	}
	networks, ok := body["networks"].([]any)
	if !ok || len(networks) != 5 {
		t.Fatalf("gas networks %v", body["networks"])
	}
	var eth map[string]any
	for _, n := range networks {
		row := n.(map[string]any)
		if row["network"] == "ethereum" {
			eth = row
		}
		if row["native_balance"] != "unknown" || row["top_up"] != "unavailable" ||
			row["gas_station_status"] != "unknown" {
			t.Fatalf("gas row must stay unknown/unavailable: %v", row)
		}
	}
	if eth == nil || eth["asset_id"] != "ETH" || eth["threshold_atomic"] != "1000000000000000000" ||
		eth["topup_atomic"] != nil {
		t.Fatalf("gas ethereum row %v", eth)
	}
	// Admin reads.
	for _, path := range []string{
		"/staff/v1/admin/finance/journals", "/staff/v1/admin/reports?type=operations",
		"/staff/v1/admin/monitoring", "/staff/v1/admin/webhooks",
		"/staff/v1/admin/custody-health", "/staff/v1/admin/gas", "/staff/v1/admin/verification-queue",
		"/staff/v1/admin/policies", "/staff/v1/admin/incidents",
	} {
		if code, _, _ := sec.do("GET", path, nil, false); code != 200 {
			// journals/reports need finance.read: security lacks it.
			if strings.Contains(path, "journals") || strings.Contains(path, "reports") {
				if code != 403 {
					t.Fatalf("sec GET %s = %d want 403", path, code)
				}
				continue
			}
			t.Fatalf("sec GET %s = %d", path, code)
		}
	}
	if code, body, _ := base.do("GET", "/api/v1/public/incidents", nil, false); code != 200 ||
		len(body["active"].([]any)) != 1 {
		t.Fatalf("public incidents %d %v", code, body)
	}

	// Closure: bob has no balances/orders -> closes, login then fails.
	customerStepUp(t, bob)
	if code, body, _ := bob.do("POST", "/api/v1/account/closure",
		map[string]any{"confirm": "CLOSE"}, true); code != 200 || body["status"] != "closed" {
		t.Fatalf("closure %d %v", code, body)
	}
	fresh := &client{t: t, h: h}
	if code, _, _ := fresh.do("POST", "/api/v1/auth/login",
		map[string]any{"email": "bobcov@example.com", "password": pw}, false); code == 200 {
		t.Fatal("closed account must not log in")
	}
	var _ = http.StatusOK
}
