package web

import (
	"testing"
)

// V10 public site: homepage aggregate, seeded FAQ, markets tabs, and
// feedback without a subject (V10 fields are category/message/contact).
func TestPublicSiteV10(t *testing.T) {
	h, _, _ := authTestServer(t)
	base := &client{t: t, h: h}

	// Homepage aggregate: real sources only, no fake values.
	code, body, _ := base.do("GET", "/api/v1/public/home?locale=en", nil, false)
	if code != 200 {
		t.Fatalf("home %d %v", code, body)
	}
	if body["trade_ready"] != false || body["launch_gates"] != "blocked" ||
		body["pilot_decision"] != "no_go" {
		t.Fatalf("home honesty %v", body)
	}
	seeded, ok := body["seeded_faq"].([]any)
	if !ok || len(seeded) != 7 {
		t.Fatalf("seeded faq %v", body["seeded_faq"])
	}
	first := seeded[0].(map[string]any)
	if first["question"] != "What is Velix?" {
		t.Fatalf("seeded faq first %v", first)
	}
	if body["seeded_faq_locale"] != "en" || body["published_faq"] == nil {
		t.Fatalf("seeded faq meta %v", body)
	}
	// Non-English locale: seeded FAQ stays English, flagged as fallback.
	if code, body, _ := base.do("GET", "/api/v1/public/home?locale=fa", nil, false); code != 200 ||
		body["locale_fallback_en"] != true {
		t.Fatalf("home fa %d %v", code, body)
	}

	// FAQ endpoint: published faq stays empty (nothing seeded into CMS),
	// seeded_faq carries the pack copy.
	code, body, _ = base.do("GET", "/api/v1/public/faq?locale=en", nil, false)
	if code != 200 || len(body["faq"].([]any)) != 0 ||
		len(body["seeded_faq"].([]any)) != 7 {
		t.Fatalf("faq %d %v", code, body)
	}

	// Markets tabs: all five V10 tabs, honest null ranking metrics.
	for _, tab := range []string{"hot", "new", "gainers", "losers", "volume"} {
		code, body, _ := base.do("GET", "/api/v1/public/markets?tab="+tab, nil, false)
		if code != 200 || body["tab"] != tab || body["ranking_data_available"] != false {
			t.Fatalf("markets tab %s %d %v", tab, code, body)
		}
		rows, ok := body["tab_rows"].([]any)
		if !ok || len(rows) == 0 {
			t.Fatalf("markets tab %s rows %v", tab, body["tab_rows"])
		}
		row := rows[0].(map[string]any)
		if row["change_24h"] != nil || row["volume_24h"] != nil || row["last_trade"] != nil {
			t.Fatalf("markets tab %s invented metrics %v", tab, row)
		}
	}
	if code, _, _ := base.do("GET", "/api/v1/public/markets?tab=bogus", nil, false); code != 400 {
		t.Fatalf("markets bad tab %d want 400", code)
	}

	// Feedback needs no subject; inquiry still does.
	if code, _, _ := base.do("POST", "/api/v1/public/feedback",
		map[string]any{"category": "usability", "message": "dark mode", "consent": true}, false); code != 201 {
		t.Fatalf("feedback no subject %d want 201", code)
	}
	if code, _, _ := base.do("POST", "/api/v1/public/inquiries",
		map[string]any{"message": "question", "consent": true}, false); code != 400 {
		t.Fatalf("inquiry no subject %d want 400", code)
	}
	if code, _, _ := base.do("POST", "/api/v1/public/feedback",
		map[string]any{"category": "x", "message": "m", "consent": true,
			"contact_email": "a@example.com"}, false); code != 201 {
		t.Fatalf("feedback with email %d want 201", code)
	}
}

// V17: ?locale= is validated against the nine-locale registry on every
// locale-aware public endpoint. Unknown values are 400 (previously 200
// serving English while claiming locale_fallback_en); aliases normalize
// (zh -> zh-CN, en-US -> en, so en-US is NOT flagged as fallback).
func TestPublicLocaleValidation(t *testing.T) {
	h, _, _ := authTestServer(t)
	base := &client{t: t, h: h}
	endpoints := []string{"/api/v1/public/home", "/api/v1/public/faq",
		"/api/v1/public/announcements", "/api/v1/public/help"}
	locales := []string{"en", "fa", "zh-CN", "ar", "tr", "ru", "de", "vi", "ja"}
	for _, loc := range locales {
		for _, ep := range endpoints {
			code, body, _ := base.do("GET", ep+"?locale="+loc, nil, false)
			if code != 200 {
				t.Fatalf("%s?locale=%s %d want 200 (%v)", ep, loc, code, body)
			}
		}
		// home/faq carry the fallback flag at top level.
		if code, body, _ := base.do("GET", "/api/v1/public/home?locale="+loc, nil, false); code != 200 || body["locale_fallback_en"] != (loc != "en") {
			t.Fatalf("home?locale=%s flag %d %v", loc, code, body)
		}
		if code, body, _ := base.do("GET", "/api/v1/public/faq?locale="+loc, nil, false); code != 200 || body["locale_fallback_en"] != (loc != "en") {
			t.Fatalf("faq?locale=%s flag %d %v", loc, code, body)
		}
	}
	// Unknown locale: 400 with the invalid_locale code on all six
	// locale-aware endpoints (detail endpoints 400 before any lookup).
	for _, ep := range append(endpoints, "/api/v1/public/announcements/nope", "/api/v1/public/help/nope") {
		if code, body, _ := base.do("GET", ep+"?locale=xx", nil, false); code != 400 || body["code"] != "invalid_locale" {
			t.Fatalf("%s?locale=xx %d want 400 invalid_locale (%v)", ep, code, body)
		}
	}
	// Aliases normalize: zh -> zh-CN (fallback), en-US -> en (no fallback).
	if code, body, _ := base.do("GET", "/api/v1/public/home?locale=zh", nil, false); code != 200 || body["locale_fallback_en"] != true {
		t.Fatalf("home?locale=zh %d %v", code, body)
	}
	if code, body, _ := base.do("GET", "/api/v1/public/home?locale=en-US", nil, false); code != 200 || body["locale_fallback_en"] != false {
		t.Fatalf("home?locale=en-US %d %v", code, body)
	}
	// V23: the V22 live matrix probes saw home?locale=zh and
	// home?locale=en-US return 500 (transient — not reproducible on
	// PG16/PG17 with seeded data; the registry-id cells passed the
	// same handler with the same normalized locale). Lock the alias
	// behaviour down on every locale-aware endpoint, not just home,
	// so a future live 500 cannot hide behind a passing home cell.
	for _, ep := range append(endpoints, "/api/v1/public/announcements/nope", "/api/v1/public/help/nope") {
		for _, alias := range []string{"zh", "en-US"} {
			code, body, _ := base.do("GET", ep+"?locale="+alias, nil, false)
			if ep == "/api/v1/public/announcements/nope" || ep == "/api/v1/public/help/nope" {
				// Detail endpoints validate locale first, then 404.
				if code != 404 {
					t.Fatalf("%s?locale=%s %d want 404 (%v)", ep, alias, code, body)
				}
				continue
			}
			if code != 200 {
				t.Fatalf("%s?locale=%s %d want 200 (%v)", ep, alias, code, body)
			}
		}
	}
	// Valid locale + unknown id still 404s (locale check passes, lookup fails).
	if code, _, _ := base.do("GET", "/api/v1/public/announcements/nope?locale=fa", nil, false); code != 404 {
		t.Fatalf("announcement detail fa bogus id %d want 404", code)
	}
}
