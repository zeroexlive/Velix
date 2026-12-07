package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

func TestPublicSiteHonestSurfaces(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cspub@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "opspub@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "opspub2@example.com", []string{rbac.RoleAdminOperations})
	base := &client{t: t, h: h}

	// Coverage now scores public 35/5/0 (demo implemented).
	code, body, _ := base.do("GET", "/api/v1/public/coverage", nil, false)
	if code != 200 || body["public"].(map[string]any)["implemented"].(float64) != 35 {
		t.Fatalf("coverage %d %v", code, body)
	}
	// Fees from market policy; commission default off.
	code, body, _ = base.do("GET", "/api/v1/public/fees", nil, false)
	if code != 200 || len(body["trading_fees"].([]any)) == 0 ||
		body["referral_commission"].(map[string]any)["enabled"] != false {
		t.Fatalf("fees %d %v", code, body)
	}
	// Honest empties: nothing seeded.
	for path, key := range map[string]string{
		"/api/v1/public/faq": "faq", "/api/v1/public/events": "events",
		"/api/v1/public/careers": "jobs", "/api/v1/public/community": "channels",
		"/api/v1/public/downloads": "downloads",
	} {
		if code, body, _ := base.do("GET", path, nil, false); code != 200 ||
			len(body[key].([]any)) != 0 {
			t.Fatalf("%s %d %v", path, code, body)
		}
	}
	// Legal is draft-only; reserves/demo honest; unknown page 404.
	if code, body, _ := base.do("GET", "/api/v1/public/legal/terms", nil, false); code != 200 ||
		body["status"] != "draft_not_approved" {
		t.Fatalf("legal %d %v", code, body)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/pages/reserves", nil, false); code != 200 ||
		body["page"].(map[string]any)["status"] != "evidence_unavailable" {
		t.Fatalf("reserves %d %v", code, body)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/pages/demo-trading", nil, false); code != 200 ||
		body["page"].(map[string]any)["status"] != "isolated_synthetic" {
		t.Fatalf("demo %d %v", code, body)
	}
	if code, _, _ := base.do("GET", "/api/v1/public/pages/nope", nil, false); code != 404 {
		t.Fatalf("unknown page %d", code)
	}
	if code, _, _ := base.do("GET", "/api/v1/public/announcements/nope", nil, false); code != 404 {
		t.Fatalf("unknown announcement %d", code)
	}
	if code, _, _ := base.do("GET", "/api/v1/public/copy/leaders/nope", nil, false); code != 404 {
		t.Fatalf("unknown leader %d", code)
	}

	// Intake requires consent; receipt is opaque.
	if code, _, _ := base.do("POST", "/api/v1/public/inquiries",
		map[string]any{"subject": "Hi", "message": "question"}, false); code != 400 {
		t.Fatalf("inquiry without consent %d", code)
	}
	code, body, _ = base.do("POST", "/api/v1/public/inquiries",
		map[string]any{"category": "account", "subject": "Hi", "message": "question",
			"contact_email": "a@example.com", "consent": true}, false)
	if code != 201 || body["receipt_id"] == "" || body["receipt_id"] == nil {
		t.Fatalf("inquiry %d %v", code, body)
	}
	if code, _, _ := base.do("POST", "/api/v1/public/feedback",
		map[string]any{"subject": "Idea", "message": "dark mode", "consent": true}, false); code != 201 {
		t.Fatalf("feedback %d", code)
	}
	if code, _, _ := base.do("POST", "/api/v1/public/listing-applications",
		map[string]any{"subject": "List XYZ", "message": "details", "consent": true}, false); code != 201 {
		t.Fatalf("listing %d", code)
	}

	// Verify-channel: empty registry -> not_listed, never fetched.
	code, body, _ = base.do("POST", "/api/v1/public/verify-channel",
		map[string]any{"channel_type": "domain", "identifier": "https://velix.example/"}, false)
	if code != 200 || body["status"] != "not_listed" || body["registry_empty"] != true {
		t.Fatalf("verify empty %d %v", code, body)
	}

	// CS triages inquiries but cannot publish content.
	cs := enrolStaffMFA(t, h, svc, "cspub@example.com")
	if code, body, _ := cs.do("GET", "/staff/v1/cs/inquiries", nil, false); code != 200 ||
		len(body["inquiries"].([]any)) != 1 {
		t.Fatalf("cs inquiries %d %v", code, body)
	}
	stepUp(t, cs)
	if code, _, _ := cs.do("POST", "/staff/v1/admin/content/records",
		map[string]any{"kind": "verified_channel", "title": "x",
			"data": map[string]string{"channel_type": "domain", "identifier": "velix.example"}}, true); code != 403 {
		t.Fatalf("cs content propose %d want 403", code)
	}

	// Maker-checker publish: ops proposes channel, same ops cannot
	// review, second ops publishes; then exact verify succeeds and a
	// lookalike substring does not.
	ops := enrolStaffMFA(t, h, svc, "opspub@example.com")
	stepUp(t, ops)
	code, body, _ = ops.do("POST", "/staff/v1/admin/content/records",
		map[string]any{"kind": "verified_channel", "title": "Official domain",
			"data": map[string]string{"channel_type": "domain", "identifier": "velix.example"}}, true)
	if code != 201 {
		t.Fatalf("propose channel %d %v", code, body)
	}
	chnID := body["record"].(map[string]any)["id"].(string)
	if code, body, _ := base.do("GET", "/api/v1/public/community", nil, false); code != 200 ||
		len(body["channels"].([]any)) != 0 {
		t.Fatalf("unpublished channel leaked %d %v", code, body)
	}
	if code, _, _ := ops.do("POST", "/staff/v1/admin/content/records/verified_channel/"+chnID+"/review",
		map[string]any{"approve": true}, true); code != 403 {
		t.Fatalf("maker review own %d want 403", code)
	}
	ops2 := enrolStaffMFA(t, h, svc, "opspub2@example.com")
	stepUp(t, ops2)
	if code, body, _ := ops2.do("POST", "/staff/v1/admin/content/records/verified_channel/"+chnID+"/review",
		map[string]any{"approve": true}, true); code != 200 ||
		body["record"].(map[string]any)["status"] != "published" {
		t.Fatalf("publish channel %d %v", code, body)
	}
	if code, body, _ := base.do("POST", "/api/v1/public/verify-channel",
		map[string]any{"channel_type": "domain", "identifier": "https://velix.example/"}, false); code != 200 ||
		body["status"] != "verified" {
		t.Fatalf("verify exact %d %v", code, body)
	}
	if code, body, _ := base.do("POST", "/api/v1/public/verify-channel",
		map[string]any{"channel_type": "domain", "identifier": "velix.example.evil.test"}, false); code != 200 ||
		body["status"] != "not_listed" {
		t.Fatalf("verify lookalike %d %v", code, body)
	}

	// Sitemap/robots list public routes only.
	for path, want := range map[string]string{
		"/sitemap.xml": "#/markets", "/robots.txt": "Disallow: /staff/",
	} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		out, _ := io.ReadAll(rec.Result().Body)
		if rec.Code != http.StatusOK || !strings.Contains(string(out), want) {
			t.Fatalf("%s %d %s", path, rec.Code, out)
		}
		if path == "/sitemap.xml" && strings.Contains(string(out), "#/admin") {
			t.Fatalf("sitemap leaks non-public route: %s", out)
		}
	}
}
