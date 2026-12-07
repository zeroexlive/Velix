package web

import (
	"context"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

func makeCustomer(t *testing.T, h *client, mailer *captureMailer, email string) *client {
	t.Helper()
	c := &client{t: t, h: h.h}
	if code, body, _ := c.do("POST", "/api/v1/auth/register",
		map[string]any{"email": email, "password": pw}, false); code != 201 {
		t.Fatalf("register %s: %d %v", email, code, body)
	}
	if code, _, _ := c.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|"+email]}, false); code != 200 {
		t.Fatalf("verify %s: %d", email, code)
	}
	if code, body, _ := c.do("POST", "/api/v1/auth/login",
		map[string]any{"email": email, "password": pw}, false); code != 200 {
		t.Fatalf("login %s: %d %v", email, code, body)
	}
	return c
}

func stepUp(t *testing.T, c *client) {
	t.Helper()
	if code, body, _ := c.do("POST", "/staff/v1/auth/step-up",
		map[string]any{"password": pw}, true); code != 200 {
		t.Fatalf("step-up %d %v", code, body)
	}
}

// Phase 7 gate: staff escalation + prohibited-action tests. CS can work
// tickets but every financial/admin mutation denies; internal notes
// never reach the customer; admin SoD holds.
func TestAdminCSPhase7(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cs7@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "lead7@example.com", []string{rbac.RoleCSLead})
	seedStaff(t, svc, mailer, "owner7@example.com", []string{rbac.RolePlatformOwner})
	seedStaff(t, svc, mailer, "sec7@example.com", []string{rbac.RoleSecurityAdmin})
	seedStaff(t, svc, mailer, "ops7@example.com", []string{rbac.RoleAdminOperations})

	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "alice7@example.com")
	bob := makeCustomer(t, base, mailer, "bob7@example.com")
	aliceAcc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "alice7@example.com")
	if err != nil {
		t.Fatal(err)
	}

	// Customer ticket flow + cross-customer isolation.
	code, body, _ := alice.do("POST", "/api/v1/support/tickets", map[string]any{
		"subject": "Withdrawal stuck", "category": "withdrawal",
		"body": "It has been an hour",
	}, true)
	if code != 201 {
		t.Fatalf("create ticket %d %v", code, body)
	}
	ticketID := body["ticket"].(map[string]any)["id"].(string)
	if code, _, _ := bob.do("GET", "/api/v1/support/tickets/"+ticketID, nil, false); code != 404 {
		t.Fatalf("bob reads alice ticket: %d", code)
	}
	if code, _, _ := bob.do("POST", "/api/v1/support/tickets/"+ticketID+"/reply",
		map[string]any{"body": "me too"}, true); code != 404 {
		t.Fatalf("bob replies alice ticket: %d", code)
	}

	cs := enrolStaffMFA(t, h, svc, "cs7@example.com")
	// CS queue + internal note + reply + escalate.
	if code, body, _ := cs.do("GET", "/staff/v1/cs/tickets", nil, false); code != 200 ||
		len(body["tickets"].([]any)) != 1 {
		t.Fatalf("cs queue %d %v", code, body)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/cs/tickets/"+ticketID+"/note",
		map[string]any{"body": "internal: suspected delay"}, true); code != 200 {
		t.Fatalf("cs note %d", code)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/cs/tickets/"+ticketID+"/reply",
		map[string]any{"body": "We are investigating"}, true); code != 200 {
		t.Fatalf("cs reply %d", code)
	}
	code, body, _ = alice.do("GET", "/api/v1/support/tickets/"+ticketID, nil, false)
	if code != 200 {
		t.Fatalf("alice ticket %d", code)
	}
	for _, m := range body["messages"].([]any) {
		msg := m.(map[string]any)
		if msg["visibility"] == "internal" || strings.Contains(msg["body"].(string), "internal:") {
			t.Fatalf("internal note leaked: %v", msg)
		}
	}
	if code, _, _ := cs.do("POST", "/staff/v1/cs/tickets/"+ticketID+"/freeze-request",
		map[string]any{"note": "possible compromise"}, true); code != 200 {
		t.Fatalf("cs freeze request %d", code)
	}
	// CS prohibited actions: financial mutations, admin, content, macros.
	stepUp(t, cs)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/staff/v1/admin/overview"},
		{"GET", "/staff/v1/admin/users"},
		{"GET", "/staff/v1/admin/audit"},
		{"GET", "/staff/v1/admin/finance/withdrawals"},
		{"GET", "/staff/v1/admin/finance/reconciliation"},
		{"GET", "/staff/v1/admin/treasury"},
		{"POST", "/staff/v1/admin/users/" + aliceAcc.PublicUID + "/freeze"},
		{"POST", "/staff/v1/admin/markets/ETHUSDT/halt"},
		{"POST", "/staff/v1/admin/content/announcements"},
		{"POST", "/staff/v1/cs/macros"},
		{"POST", "/staff/v1/admin/finance/adjustments"},
	} {
		if code, _, _ := cs.do(tc.method, tc.path,
			map[string]any{"reason": "x", "slug": "x", "title": "x", "body": "x"}, true); code != 403 {
			t.Fatalf("CS %s %s = %d, want 403", tc.method, tc.path, code)
		}
	}
	// CS redacted lookup: masked email, no full address.
	code, body, _ = cs.do("GET", "/staff/v1/cs/lookup?q=alice7@example.com", nil, false)
	if code != 200 || body["kind"] != "customer" {
		t.Fatalf("cs lookup %d %v", code, body)
	}
	masked := body["customer"].(map[string]any)["email_masked"].(string)
	if masked == "alice7@example.com" || !strings.Contains(masked, "***") {
		t.Fatalf("email not masked: %s", masked)
	}
	// CS lead can manage macros; agent cannot (checked above).
	lead := enrolStaffMFA(t, h, svc, "lead7@example.com")
	if code, _, _ := lead.do("POST", "/staff/v1/cs/macros",
		map[string]any{"title": "Pending", "body": "Confirming…"}, true); code != 201 {
		t.Fatalf("lead macro %d", code)
	}

	// Admin overview: real aggregates, honest zeros elsewhere.
	owner := enrolStaffMFA(t, h, svc, "owner7@example.com")
	code, body, _ = owner.do("GET", "/staff/v1/admin/overview", nil, false)
	if code != 200 || body["trade_ready"] != false {
		t.Fatalf("overview %d %v", code, body)
	}
	if body["users"].(map[string]any)["customers"].(float64) != 2 {
		t.Fatalf("overview customers %v", body["users"])
	}
	series, ok := body["activity_series"].([]any)
	if !ok || len(series) != 14 {
		t.Fatalf("overview activity_series %v", body["activity_series"])
	}
	for _, day := range series {
		d := day.(map[string]any)
		if d["date"] == "" || d["orders"].(float64) != 0 || d["trades"].(float64) != 0 {
			t.Fatalf("overview series day not honest zero: %v", d)
		}
	}
	// User search + detail.
	if code, body, _ := owner.do("GET", "/staff/v1/admin/users?search=alice7", nil, false); code != 200 ||
		len(body["customers"].([]any)) != 1 {
		t.Fatalf("user search %d %v", code, body)
	}
	if code, _, _ := owner.do("GET", "/staff/v1/admin/users/"+aliceAcc.PublicUID, nil, false); code != 200 {
		t.Fatalf("user detail %d", code)
	}
	// Roles catalogue: never-granted listed.
	code, body, _ = owner.do("GET", "/staff/v1/admin/roles", nil, false)
	if code != 200 || len(body["never_granted"].([]any)) != 3 {
		t.Fatalf("roles %d %v", code, body)
	}
	// SoD: owner cannot change own roles.
	stepUp(t, owner)
	ownerAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmStaff, "owner7@example.com")
	if code, body, _ := owner.do("POST", "/staff/v1/admin/staff/"+ownerAcc.UID+"/roles",
		map[string]any{"roles": []string{"platform_owner"}, "reason": "x"}, true); code != 403 ||
		body["code"] != "separation_of_duties" {
		t.Fatalf("self role change %d %v", code, body)
	}
	// Ops (content.manage, no staff.provision) cannot assign roles;
	// owner can assign non-owner roles to others.
	ops := enrolStaffMFA(t, h, svc, "ops7@example.com")
	stepUp(t, ops)
	csAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmStaff, "cs7@example.com")
	if code, _, _ := ops.do("POST", "/staff/v1/admin/staff/"+csAcc.UID+"/roles",
		map[string]any{"roles": []string{"cs_lead"}, "reason": "promote"}, true); code != 403 {
		t.Fatalf("ops assign roles %d", code)
	}
	// Content: ops creates + publishes; public sees published only.
	code, body, _ = ops.do("POST", "/staff/v1/admin/content/announcements", map[string]any{
		"slug":   "sandbox-note",
		"titles": map[string]any{"en": "Sandbox"},
		"bodies": map[string]any{"en": "Sandbox only, no real funds"},
	}, true)
	if code != 201 {
		t.Fatalf("create announcement %d %v", code, body)
	}
	annID := body["announcement"].(map[string]any)["id"].(string)
	if code, body, _ := base.do("GET", "/api/v1/public/announcements", nil, false); code != 200 ||
		len(body["announcements"].([]any)) != 0 {
		t.Fatalf("draft public %d %v", code, body)
	}
	if code, _, _ := ops.do("POST", "/staff/v1/admin/content/announcements/"+annID+"/status",
		map[string]any{"status": "published"}, true); code != 200 {
		t.Fatalf("publish %d", code)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/announcements?locale=fa", nil, false); code != 200 ||
		len(body["announcements"].([]any)) != 1 ||
		body["announcements"].([]any)[0].(map[string]any)["locale_fallback_en"] != true {
		t.Fatalf("published public %d %v", code, body)
	}

	// Security admin: freeze (reason+step-up), market halt/resume.
	sec := enrolStaffMFA(t, h, svc, "sec7@example.com")
	if code, body, _ := sec.do("POST", "/staff/v1/admin/users/"+aliceAcc.PublicUID+"/freeze",
		map[string]any{"reason": "compromise report"}, true); code != 403 ||
		body["code"] != "step_up_required" {
		t.Fatalf("freeze step-up gate %d %v", code, body)
	}
	stepUp(t, sec)
	if code, _, _ := sec.do("POST", "/staff/v1/admin/users/"+aliceAcc.PublicUID+"/freeze",
		map[string]any{"reason": ""}, true); code != 400 {
		t.Fatalf("freeze no reason %d", code)
	}
	if code, body, _ := sec.do("POST", "/staff/v1/admin/users/"+aliceAcc.PublicUID+"/freeze",
		map[string]any{"reason": "compromise report"}, true); code != 200 ||
		body["status"] != "restricted" {
		t.Fatalf("freeze %d %v", code, body)
	}
	// Alice's session was revoked by the freeze.
	if code, _, _ := alice.do("GET", "/api/v1/auth/me", nil, false); code != 401 {
		t.Fatalf("alice session after freeze %d", code)
	}
	if code, body, _ := sec.do("POST", "/staff/v1/admin/markets/ETHUSDT/halt",
		map[string]any{"reason": "incident drill"}, true); code != 200 ||
		body["market"].(map[string]any)["status"] != "halted" {
		t.Fatalf("halt %d %v", code, body)
	}
	if code, body, _ := sec.do("POST", "/staff/v1/admin/markets/ETHUSDT/resume",
		map[string]any{"reason": "drill over"}, true); code != 200 ||
		body["market"].(map[string]any)["status"] != "disabled" {
		t.Fatalf("resume must return to disabled (config-gated): %d %v", code, body)
	}
	// Audit search finds the freeze.
	code, body, _ = sec.do("GET", "/staff/v1/admin/audit?q=freeze", nil, false)
	if code != 200 || len(body["audit_events"].([]any)) == 0 {
		t.Fatalf("audit search %d %v", code, body)
	}
	// Unfreeze restores active (email was verified).
	if code, body, _ := sec.do("POST", "/staff/v1/admin/users/"+aliceAcc.PublicUID+"/unfreeze",
		map[string]any{"reason": "cleared"}, true); code != 200 || body["status"] != "active" {
		t.Fatalf("unfreeze %d %v", code, body)
	}
}
