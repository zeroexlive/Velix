package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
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

// V18 detail views: per-announcement and per-leader detail served from
// the real backend endpoints. Draft/pending items stay invisible (404);
// published/approved items serve their real fields; unknown ids 404;
// unknown locales 400. No category exists on announcements, so none is
// asserted (and none is shown in the UI).
func TestPublicDetailViewsV18(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		if k == "VELIX_STRATEGIES" {
			return "1"
		}
		return ""
	})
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
	h := NewWithAuth(cfg, log, svc, "memory_dev_only").Handler()
	base := &client{t: t, h: h}

	seedStaff(t, svc, mailer, "ops18@example.com", []string{rbac.RoleAdminOperations})
	ops := enrolStaffMFA(t, h, svc, "ops18@example.com")
	stepUp(t, ops)

	// Announcement: draft is invisible, published serves real fields.
	code, body, _ := ops.do("POST", "/staff/v1/admin/content/announcements", map[string]any{
		"slug":   "v18-detail-note",
		"titles": map[string]any{"en": "V18 detail check"},
		"bodies": map[string]any{"en": "Detail views now serve real data."},
	}, true)
	if code != 201 {
		t.Fatalf("create announcement %d %v", code, body)
	}
	annID := body["announcement"].(map[string]any)["id"].(string)
	if code, _, _ := base.do("GET", "/api/v1/public/announcements/"+annID, nil, false); code != 404 {
		t.Fatalf("draft detail %d, want 404", code)
	}
	if code, _, _ := ops.do("POST", "/staff/v1/admin/content/announcements/"+annID+"/status",
		map[string]any{"status": "published"}, true); code != 200 {
		t.Fatalf("publish %d", code)
	}
	code, body, _ = base.do("GET", "/api/v1/public/announcements/"+annID+"?locale=en", nil, false)
	if code != 200 {
		t.Fatalf("detail by id %d %v", code, body)
	}
	ann := body["announcement"].(map[string]any)
	if ann["title"] != "V18 detail check" || ann["body"] != "Detail views now serve real data." ||
		ann["slug"] != "v18-detail-note" || ann["locale_fallback_en"] != false ||
		ann["published_at"] == nil {
		t.Fatalf("detail fields %v", ann)
	}
	// Same record by slug, fa locale falls back to English honestly.
	code, body, _ = base.do("GET", "/api/v1/public/announcements/v18-detail-note?locale=fa", nil, false)
	if code != 200 || body["announcement"].(map[string]any)["locale_fallback_en"] != true {
		t.Fatalf("detail by slug fa %d %v", code, body)
	}
	if code, _, _ := base.do("GET", "/api/v1/public/announcements/nope?locale=en", nil, false); code != 404 {
		t.Fatalf("unknown announcement %d, want 404", code)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/announcements/"+annID+"?locale=xx", nil, false); code != 400 ||
		body["code"] != "invalid_locale" {
		t.Fatalf("bad locale %d %v, want 400 invalid_locale", code, body)
	}

	// Leader: pending is invisible, approved serves real stats.
	alice := makeCustomer(t, base, mailer, "alice18@example.com")
	code, body, _ = alice.do("POST", "/api/v1/copy/leader-applications",
		map[string]any{"handle": "v18leader", "bio": "", "agreement_version": "v1"}, true)
	if code != 201 {
		t.Fatalf("apply leader %d %v", code, body)
	}
	leaderID := body["leader"].(map[string]any)["id"].(string)
	if code, _, _ := base.do("GET", "/api/v1/public/copy/leaders/"+leaderID, nil, false); code != 404 {
		t.Fatalf("pending leader detail %d, want 404", code)
	}
	if code, _, _ := ops.do("POST", "/staff/v1/admin/copy/leaders/"+leaderID+"/review",
		map[string]any{"approve": true}, true); code != 200 {
		t.Fatalf("review leader %d", code)
	}
	code, body, _ = base.do("GET", "/api/v1/public/copy/leaders/"+leaderID, nil, false)
	if code != 200 || body["enabled"] != true {
		t.Fatalf("leader detail %d %v", code, body)
	}
	leader := body["leader"].(map[string]any)
	if leader["handle"] != "v18leader" || leader["leader_id"] != leaderID ||
		leader["status"] != "approved" || leader["followers"] != float64(0) ||
		leader["local_fills"] != float64(0) ||
		leader["performance"] != "unavailable_no_verified_track_record" ||
		leader["risk_disclosure"] == "" || leader["risk_disclosure"] == nil {
		t.Fatalf("leader fields %v", leader)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/copy/leaders", nil, false); code != 200 ||
		len(body["leaders"].([]any)) != 1 {
		t.Fatalf("leaders list %d %v", code, body)
	}
	if code, _, _ := base.do("GET", "/api/v1/public/copy/leaders/nope", nil, false); code != 404 {
		t.Fatalf("unknown leader %d, want 404", code)
	}
}

// V19 announcement category: served end-to-end (list, detail, home
// aggregate) from the backend field added by migration 0022; create
// accepts a category, unknown categories are rejected, and the
// category can be changed on an existing announcement. Empty
// category on create defaults to "general".
func TestPublicAnnouncementCategoryV19(t *testing.T) {
	cfg, err := config.Load(func(k string) string {
		if k == "VELIX_STRATEGIES" {
			return "1"
		}
		return ""
	})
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
	h := NewWithAuth(cfg, log, svc, "memory_dev_only").Handler()
	base := &client{t: t, h: h}

	seedStaff(t, svc, mailer, "ops19@example.com", []string{rbac.RoleAdminOperations})
	ops := enrolStaffMFA(t, h, svc, "ops19@example.com")
	stepUp(t, ops)

	// Unknown category rejected at create; empty category defaults.
	if code, body, _ := ops.do("POST", "/staff/v1/admin/content/announcements", map[string]any{
		"slug": "bad-category", "category": "urgent",
		"titles": map[string]any{"en": "x"}, "bodies": map[string]any{"en": "y"},
	}, true); code != 400 {
		t.Fatalf("bad category create %d %v, want 400", code, body)
	}
	code, body, _ := ops.do("POST", "/staff/v1/admin/content/announcements", map[string]any{
		"slug": "v19-maintenance", "category": "maintenance",
		"titles": map[string]any{"en": "V19 maintenance check"},
		"bodies": map[string]any{"en": "Category now served end-to-end."},
	}, true)
	if code != 201 {
		t.Fatalf("create announcement %d %v", code, body)
	}
	ann := body["announcement"].(map[string]any)
	if ann["category"] != "maintenance" {
		t.Fatalf("created category %v, want maintenance", ann["category"])
	}
	annID := ann["id"].(string)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/content/announcements/"+annID+"/status",
		map[string]any{"status": "published"}, true); code != 200 {
		t.Fatalf("publish %d", code)
	}
	// List, detail and home aggregate all serve the category.
	code, body, _ = base.do("GET", "/api/v1/public/announcements?locale=en", nil, false)
	if code != 200 {
		t.Fatalf("list %d %v", code, body)
	}
	list := body["announcements"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["category"] != "maintenance" {
		t.Fatalf("list categories %v", list)
	}
	code, body, _ = base.do("GET", "/api/v1/public/announcements/"+annID+"?locale=fa", nil, false)
	if code != 200 || body["announcement"].(map[string]any)["category"] != "maintenance" {
		t.Fatalf("detail category %d %v", code, body)
	}
	code, body, _ = base.do("GET", "/api/v1/public/home?locale=en", nil, false)
	if code != 200 {
		t.Fatalf("home %d %v", code, body)
	}
	home := body["announcements"].([]any)
	if len(home) != 1 || home[0].(map[string]any)["category"] != "maintenance" {
		t.Fatalf("home categories %v", home)
	}
	// Category change: unknown rejected, valid change served everywhere.
	if code, _, _ := ops.do("POST", "/staff/v1/admin/content/announcements/"+annID+"/category",
		map[string]any{"category": "bogus"}, true); code != 400 {
		t.Fatalf("bad category update %d, want 400", code)
	}
	code, body, _ = ops.do("POST", "/staff/v1/admin/content/announcements/"+annID+"/category",
		map[string]any{"category": "policy"}, true)
	if code != 200 || body["announcement"].(map[string]any)["category"] != "policy" {
		t.Fatalf("category update %d %v", code, body)
	}
	code, body, _ = base.do("GET", "/api/v1/public/announcements/"+annID+"?locale=en", nil, false)
	if code != 200 || body["announcement"].(map[string]any)["category"] != "policy" {
		t.Fatalf("detail after update %d %v", code, body)
	}
}
