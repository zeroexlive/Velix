package web

// V10 public site (PUBLIC-SITE-V10.md, pack v10): homepage aggregate,
// markets tabs per the V10 contract, and the seeded FAQ copy from the
// pack. Nothing here invents data:
//   - Markets tabs rank by local activity/return/volume, and every
//     ranking metric is null until local trades exist. Markets are
//     disabled by default; an empty local book stays empty.
//   - The seeded FAQ is the pack's own English copy (PUBLIC-SITE-V10.md
//     "FAQ English copy seed"), served as seeded_faq, English only, with
//     locale_fallback_en for other locales. Published CMS FAQ stays in
//     the separate faq field (handlePublicFAQ) and is never mixed in.
//   - Ourbit is never called here: reference price/candles live only on
//     /api/v1/public/markets/{symbol}/reference (Phase 4, off by default).

import (
	"net/http"

	"github.com/zeroexlive/Velix/internal/coverage"
)

// seededFAQ is the V10 FAQ English copy seed, verbatim from
// PUBLIC-SITE-V10.md. It is static product copy, not a claim about the
// deployment: it says the preview does not accept real funds.
var seededFAQ = []struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}{
	{"What is Velix?",
		"Velix is designed as an independent spot exchange using its own order book and matching engine. This preview does not accept real funds."},
	{"How do I deposit and trade?",
		"Sign in, choose a supported asset and network, wait for a valid deposit address and finality, then place a spot order using available funds."},
	{"Where do prices and charts come from?",
		"Ourbit supplies reference prices and historical reference candles only. Velix orders, trades, volume and execution prices come from its own engine."},
	{"How does Spot Copy Trading work?",
		"Choose a lead trader and approve a funded allocation and risk limits. Copy orders execute on Velix, and outcomes may differ from the lead."},
	{"What is DCA?",
		"A recurring spot purchase with a specified budget and schedule. Orders may fail or fill partially; no profit is guaranteed."},
	{"How do I check an official channel?",
		"Use the verification directory. Never share a password, recovery code or private key with anyone."},
	{"How can I get help?",
		"Use the help center or submit an inquiry. Sign in for account-specific investigations."},
}

// marketTabs is the V10 markets-tab contract: tab -> how it is ranked.
// All five tabs are defined by local data only; no Ourbit ticker/24hr,
// depth or trades are used for any of them.
var marketTabs = map[string]string{
	"hot":     "ranked by documented local activity; unavailable until local trades exist",
	"new":     "ranked by published listing timestamp; unavailable until a listing timestamp is published",
	"gainers": "ranked by local 24h return; unavailable until local 24h trades exist",
	"losers":  "ranked by local 24h return; unavailable until local 24h trades exist",
	"volume":  "ranked by local settled 24h volume; unavailable until local settled volume exists",
}

func (s *Server) registerPublicSiteV10Routes() {
	s.mux.HandleFunc("GET /api/v1/public/home", s.handlePublicHome)
}

// handlePublicHome aggregates the homepage sections from real sources
// only: published announcements, local markets, published events and
// verified channels, and the seeded FAQ. Empty lists stay empty.
func (s *Server) handlePublicHome(w http.ResponseWriter, r *http.Request) {
	locale, ok := requireQueryLocale(w, r, s.cfg.DefaultLocale)
	if !ok {
		return
	}
	announcements, err := s.publishedAnnouncements(r, locale)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	events, err := s.coverage.List(r.Context(), coverage.KindEvent, "", "published")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	channels, err := s.coverage.List(r.Context(), coverage.KindChannel, "", "published")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	faq, err := s.coverage.PublicKB(r.Context(), locale)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	publishedFAQ := 0
	for _, a := range faq {
		if a.Data["category"] == "faq" {
			publishedFAQ++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"announcements":      announcements,
		"markets":            s.trading.Markets(),
		"events":             events,
		"channels":           channels,
		"seeded_faq":         seededFAQ,
		"seeded_faq_source":  "PUBLIC-SITE-V10.md FAQ English copy seed",
		"seeded_faq_locale":  "en",
		"locale_fallback_en": locale != "en",
		"published_faq":      publishedFAQ,
		"trade_ready":        false,
		"launch_gates":       "blocked",
		"pilot_decision":     "no_go",
		"reference_note":     "Ourbit supplies reference price/klines only; execution and volume are Velix-local",
	})
}

// publishedAnnouncements returns published announcements in the requested
// locale with honest en fallback marking (shared by the home endpoint;
// the list endpoint in admin_handlers.go has its own copy).
func (s *Server) publishedAnnouncements(r *http.Request, locale string) ([]map[string]any, error) {
	list, err := s.support.Announcements(r.Context(), "published", 100)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, a := range list {
		title, tok := a.Titles[locale]
		body, bok := a.Bodies[locale]
		fallback := false
		if !tok || !bok {
			title, body, fallback = a.Titles["en"], a.Bodies["en"], locale != "en"
		}
		out = append(out, map[string]any{
			"id": a.ID, "slug": a.Slug, "title": title, "body": body,
			"category": a.Category,
			"locale":   locale, "locale_fallback_en": fallback,
			"published_at": a.PublishedAt,
		})
	}
	return out, nil
}

// marketTabRows returns one honest row per local market for a V10 tab:
// every ranking metric is null because no local 24h data exists yet.
// The tab is validated by the caller; unknown tabs are rejected there.
func (s *Server) marketTabRows(tab string) []map[string]any {
	rows := []map[string]any{}
	for _, m := range s.trading.Markets() {
		rows = append(rows, map[string]any{
			"symbol": m.Symbol, "display": m.Display, "status": string(m.Status),
			"tab": tab, "last_trade": nil, "change_24h": nil, "volume_24h": nil,
			"listed_at": nil, "sparkline": nil,
			"sparkline_note": "unavailable — no local candles yet; reference candles are reference-only and never execution data",
		})
	}
	return rows
}
