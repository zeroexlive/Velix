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
