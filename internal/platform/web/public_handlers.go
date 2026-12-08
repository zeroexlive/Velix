package web

// Public-site tranche: honest public surfaces from real records/policy
// only. No fake prices, volume, users, testimonials, events, jobs,
// channels or downloads; empty means none published. Legal documents are
// drafts (not approved/published law), reserves have no external
// evidence, demo trading is isolated synthetic (never routed to live spot),
// Ourbit is reference-only. Intake is rate-limited, consent-gated and
// returns only an opaque receipt; it never discloses account data.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/zeroexlive/Velix/internal/coverage"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/routes"
)

func (s *Server) registerPublicRoutes() {
	s.mux.HandleFunc("GET /api/v1/public/fees", s.handlePublicFees)
	s.mux.HandleFunc("GET /api/v1/public/faq", s.handlePublicFAQ)
	s.mux.HandleFunc("GET /api/v1/public/announcements/{id}", s.handlePublicAnnouncementDetail)
	s.mux.HandleFunc("GET /api/v1/public/events", s.publicRecords(coverage.KindEvent, "events"))
	s.mux.HandleFunc("GET /api/v1/public/events/{id}", s.publicRecordDetail(coverage.KindEvent, "event"))
	s.mux.HandleFunc("POST /api/v1/public/events/{id}/join",
		s.authed(identity.RealmCustomer, s.requirePerm(rbac.PermCustomerProfileOwn, s.handleJoinEvent)))
	s.mux.HandleFunc("GET /api/v1/public/careers", s.publicRecords(coverage.KindJob, "jobs"))
	s.mux.HandleFunc("GET /api/v1/public/community", s.publicRecords(coverage.KindChannel, "channels"))
	s.mux.HandleFunc("GET /api/v1/public/downloads", s.publicRecords(coverage.KindDownload, "downloads"))
	s.mux.HandleFunc("GET /api/v1/public/legal/{doc}", s.handlePublicLegal)
	s.mux.HandleFunc("GET /api/v1/public/pages/{slug}", s.handlePublicPage)
	s.mux.HandleFunc("GET /api/v1/public/copy/leaders/{id}", s.handlePublicLeaderDetail)
	s.mux.HandleFunc("POST /api/v1/public/verify-channel", s.handleVerifyChannel)
	s.mux.HandleFunc("POST /api/v1/public/inquiries", s.publicIntake(coverage.KindInquiry))
	s.mux.HandleFunc("POST /api/v1/public/feedback", s.publicIntake(coverage.KindFeedback))
	s.mux.HandleFunc("POST /api/v1/public/listing-applications", s.publicIntake(coverage.KindListing))
	s.mux.HandleFunc("GET /sitemap.xml", s.handleSitemap)
	s.mux.HandleFunc("GET /robots.txt", s.handleRobots)

	// Staff: CS triages inquiry/feedback (read-only here, no financial
	// mutation); content managers propose CMS records, a second staff
	// member publishes (maker-checker via coverage.Review).
	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	s.mux.HandleFunc("GET /staff/v1/cs/inquiries", staff(rbac.PermSupportCaseRead,
		s.staffRecords(coverage.KindInquiry, "inquiries")))
	s.mux.HandleFunc("GET /staff/v1/cs/feedback", staff(rbac.PermSupportCaseRead,
		s.staffRecords(coverage.KindFeedback, "feedback")))
	s.mux.HandleFunc("GET /staff/v1/admin/content/records", staff(rbac.PermContentManage, s.handleAdminContentRecords))
	s.mux.HandleFunc("POST /staff/v1/admin/content/records", staff(rbac.PermContentManage,
		s.requireStepUp(s.handleProposeContentRecord)))
	s.mux.HandleFunc("POST /staff/v1/admin/content/records/{kind}/{id}/review", staff(rbac.PermContentManage,
		s.requireStepUp(s.handleReviewContentRecord)))
	s.mux.HandleFunc("GET /staff/v1/admin/listing-applications", staff(rbac.PermContentManage,
		s.staffRecords(coverage.KindListing, "applications")))
}

func (s *Server) handlePublicFees(w http.ResponseWriter, r *http.Request) {
	type feeRow struct {
		Symbol      string `json:"symbol"`
		Schedule    string `json:"fee_schedule_version"`
		MakerFeeBps int64  `json:"maker_fee_bps"`
		TakerFeeBps int64  `json:"taker_fee_bps"`
		Status      string `json:"status"`
	}
	rows := []feeRow{}
	for _, m := range s.trading.Markets() {
		rows = append(rows, feeRow{m.Symbol, m.FeeSchedule, m.MakerFeeBps, m.TakerFeeBps, string(m.Status)})
	}
	network := map[string]any{}
	if s.withdrawals != nil {
		for assetID, p := range s.withdrawals.Policies {
			network[assetID] = map[string]any{"fee_atomic": p.Fee, "min_atomic": p.Min,
				"max_atomic": p.Max, "status": "withdrawals_disabled_by_default"}
		}
	}
	commission := map[string]any{"enabled": false, "rate_bps": 0,
		"note": "referral commission policy is disabled until approved by maker-checker"}
	if s.referral != nil {
		if pol, err := s.referral.EffectivePolicy(r.Context()); err == nil {
			commission = map[string]any{"enabled": pol.Enabled, "rate_bps": pol.RateBps,
				"note": "accrual only from actual trading-fee ledger entries"}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trading_fees": rows, "network_fees": network,
		"referral_commission": commission, "trade_ready": false,
		"note": "sandbox fee schedule from market policy; markets disabled by default",
	})
}

func (s *Server) handlePublicFAQ(w http.ResponseWriter, r *http.Request) {
	locale, ok := requireQueryLocale(w, r, s.cfg.DefaultLocale)
	if !ok {
		return
	}
	articles, err := s.coverage.PublicKB(r.Context(), locale)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	faq := []coverage.Record{}
	for _, a := range articles {
		if a.Data["category"] == "faq" {
			faq = append(faq, a)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"faq": faq,
		"seeded_faq":         seededFAQ,
		"seeded_faq_source":  "PUBLIC-SITE-V10.md FAQ English copy seed",
		"seeded_faq_locale":  "en",
		"locale_fallback_en": locale != "en",
		"note":               "published FAQ articles only in faq; empty means none published. seeded_faq is the pack's static English copy, not CMS content"})
}

func (s *Server) handlePublicAnnouncementDetail(w http.ResponseWriter, r *http.Request) {
	locale, ok := requireQueryLocale(w, r, "en")
	if !ok {
		return
	}
	list, err := s.support.Announcements(r.Context(), "published", 200)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	for _, a := range list {
		if a.ID == r.PathValue("id") || a.Slug == r.PathValue("id") {
			title, tok := a.Titles[locale]
			body, bok := a.Bodies[locale]
			fallback := false
			if !tok || !bok {
				title, body, fallback = a.Titles["en"], a.Bodies["en"], locale != "en"
			}
			writeJSON(w, http.StatusOK, map[string]any{"announcement": map[string]any{
				"id": a.ID, "slug": a.Slug, "title": title, "body": body,
				"category": a.Category,
				"locale":   locale, "locale_fallback_en": fallback, "published_at": a.PublishedAt}})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "announcement not found")
}

func (s *Server) publicRecords(kind, key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		records, err := s.coverage.List(r.Context(), kind, "", "published")
		if err != nil {
			s.coverageError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{key: records,
			"note": "published records only; empty means none published, nothing seeded"})
	}
}

func (s *Server) publicRecordDetail(kind, key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec, err := s.coverage.Get(r.Context(), kind, r.PathValue("id"))
		if err != nil || rec.Status != "published" {
			writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{key: rec})
	}
}

// handleJoinEvent records the caller's participation in a published
// event. Only published events are join-eligible; the join records
// participation only and grants no rewards. Idempotent per
// user+event: a repeat join replays the same record.
func (s *Server) handleJoinEvent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	eventID := r.PathValue("id")
	event, err := s.coverage.Get(ctx, coverage.KindEvent, eventID)
	if err != nil || event.Status != "published" {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "event not found or not joinable")
		return
	}
	uid := authFrom(r).Account.UID
	joinID := "evj_" + coverage.SHA256Hex([]byte(uid + "|" + eventID))[:24]
	if existing, err := s.coverage.Get(ctx, coverage.KindEventJoin, joinID); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"join": existing, "replayed": true,
			"note": "participation only; no rewards granted"})
		return
	}
	join, err := s.coverage.Create(ctx, coverage.Record{
		ID: joinID, Kind: coverage.KindEventJoin, OwnerUID: uid, Status: "joined",
		Title: event.Title, CreatedBy: uid,
		Data: map[string]string{"event_id": eventID},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"join": join, "replayed": false,
		"note": "participation only; no rewards granted"})
}

func (s *Server) staffRecords(kind, key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		records, err := s.coverage.List(r.Context(), kind, "", "")
		if err != nil {
			s.coverageError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{key: records})
	}
}

var legalDrafts = map[string]map[string]string{
	"terms": {"title": "Terms of service (draft)",
		"body": "DRAFT — not legal advice, not approved, not published terms. Spot crypto-to-crypto only; no leverage, margin, derivatives, fiat, staking or yield. Eligibility, jurisdictions, custody treatment, liability and governing law are TBD by counsel. Sandbox only; no real funds."},
	"privacy": {"title": "Privacy notice (draft)",
		"body": "DRAFT — not legal advice, not approved. Data categories, purposes, retention and subprocessors are TBD by counsel per jurisdiction. Email delivery is currently unavailable."},
	"risk-disclosure": {"title": "Trading risk disclosure (draft)",
		"body": "DRAFT — not legal advice, not approved. Crypto is volatile and can lose all value; internal-book liquidity, custody/provider, copy-trading and DCA risks apply; no deposit insurance; no performance guarantee."},
}

func (s *Server) handlePublicLegal(w http.ResponseWriter, r *http.Request) {
	doc, ok := legalDrafts[r.PathValue("doc")]
	if !ok {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "document not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"document": r.PathValue("doc"), "title": doc["title"], "body": doc["body"],
		"status": "draft_not_approved", "legal_gate": "blocked",
		"note": "draft outline for counsel; does not satisfy legal_compliance_approval"})
}

// handlePublicPage serves structured honest status for informational
// public concepts. Content is status, not marketing claims.
func (s *Server) handlePublicPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	pages := map[string]map[string]any{
		"home":              {"status": "sandbox", "summary": "Independent spot exchange preview. Markets disabled by default; no real funds."},
		"about":             {"status": "sandbox", "summary": "Velix is an independent crypto-to-crypto spot exchange: own order book and matching, Custodium MPC custody, Ourbit reference price/klines only."},
		"trust-center":      {"status": "gates_blocked", "summary": "Launch gates are BLOCKED and pilot is NO-GO pending independent security review, pentest, legal approval and written sign-off. No audit badge or reserve claim is made."},
		"reserve-inclusion": {"status": "evidence_unavailable", "summary": "Reserve inclusion cannot be verified: no custody reserve evidence is published and the custody reconciliation gate is BLOCKED. No inclusion proof is shown."},
		"reserves":          {"status": "evidence_unavailable", "summary": "No reserve evidence is published; custody reconciliation evidence is an external blocked gate. No 1:1 reserve claim."},
		"referral":          {"status": "sandbox_default_off", "summary": "Invite with your referral code after sign-in. Commission policy is disabled (rate 0) until approved."},
		"affiliate":         {"status": "sandbox_default_off", "summary": "Apply for affiliate review after sign-in. No commission is promised; policy defaults disabled."},
		"download":          {"status": "no_release", "summary": "No native app release is published. Use the responsive web app; no QR or store links are shown."},
		"developer":         {"status": "sandbox", "summary": "REST + WebSocket API and Go/TypeScript SDKs in-repo; OpenAPI describes the sandbox surface. API keys are read/trade scoped, never withdraw."},
		"listing":           {"status": "intake_open_sandbox", "summary": "Submit a listing application for review. Submission is not a listing promise; assets stay disabled until custody verification."},
		"buy-crypto":        {"status": "crypto_deposit_only", "summary": "Fund with a supported crypto deposit after sign-in, then trade spot. Fiat/card/P2P are not offered; deposits disabled by default."},
		"demo-trading":      {"status": "isolated_synthetic", "summary": "Isolated demo trading with synthetic virtual balances in a separate demo ledger/book; never routed to live spot, never withdrawable or counted in real volume."},
		"copy-trading":      {"status": "disabled_by_default", "summary": "Spot copy trading is gated and disabled by default. Leader stats use actual local fills only; performance unavailable."},
		"dca":               {"status": "disabled_by_default", "summary": "Recurring buys are gated and disabled by default; no return is promised."},
		"strategy-risk":     {"status": "risk_disclosure_draft", "summary": "Copy trading and DCA can lose money; outcomes differ from leaders; fees apply; no profit share by default."},
		"events":            {"status": "none_published_unless_listed", "summary": "Only published events are listed; no campaigns are invented."},
		"careers":           {"status": "none_published_unless_listed", "summary": "Only published roles are listed; no openings are invented."},
		"community":         {"status": "verified_channels_only", "summary": "Only reviewed verified channels are listed; unknown links are hidden."},
	}
	page, ok := pages[slug]
	if !ok {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "page not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slug": slug, "page": page,
		"launch_gates": "blocked", "pilot_decision": "no_go", "trade_ready": false,
		"reference_note": "Ourbit supplies reference price/klines only; execution and volume are Velix-local"})
}

func (s *Server) handlePublicLeaderDetail(w http.ResponseWriter, r *http.Request) {
	leaders, err := s.strategy.Leaders(r.Context(), true)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	for _, l := range leaders {
		if l.ID == r.PathValue("id") {
			stats, err := s.strategy.LeaderStats(r.Context(), l.ID)
			if err != nil {
				s.strategyError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"leader": stats, "enabled": s.strategy.Enabled,
				"note": "actual local fills only; performance unavailable, never estimated"})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "leader not found")
}

type intakeBody struct {
	Category     string `json:"category"`
	Subject      string `json:"subject"`
	Message      string `json:"message"`
	ContactEmail string `json:"contact_email"`
	Consent      bool   `json:"consent"`
	ChannelType  string `json:"channel_type"`
	Identifier   string `json:"identifier"`
}

func decodeIntake(w http.ResponseWriter, r *http.Request) (intakeBody, bool) {
	var body intakeBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := dec.Decode(&body); err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "invalid JSON body")
		return body, false
	}
	return body, true
}

func (s *Server) publicIntake(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, _ := s.publicIntakeLimiter.Allow(kind + "|" + clientIP(r)); !ok {
			writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many submissions")
			return
		}
		body, ok := decodeIntake(w, r)
		if !ok {
			return
		}
		// V10 feedback fields are category/message/contact email; it has
		// no subject. Inquiries and listings keep requiring one.
		subject := strings.TrimSpace(body.Subject)
		if kind == coverage.KindFeedback && subject == "" {
			subject = "Product feedback"
		}
		if !body.Consent || subject == "" ||
			strings.TrimSpace(body.Message) == "" || len(body.Message) > 5000 ||
			len(body.Category) > 100 || len(body.ContactEmail) > 254 {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
				"subject (not required for feedback), message (max 5000), category (max 100), contact email (max 254) and consent are required")
			return
		}
		rec, err := s.coverage.Create(r.Context(), coverage.Record{
			Kind: kind, Status: "received", Title: subject, Body: body.Message,
			CreatedBy: "public",
			Data: map[string]string{"category": body.Category,
				"contact_email": body.ContactEmail, "consent": "true"},
		})
		if err != nil {
			s.coverageError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"receipt_id": rec.ID,
			"status": "received", "note": "opaque receipt; no account data disclosed"})
	}
}

func normalizeChannel(channelType, identifier string) string {
	v := strings.ToLower(strings.TrimSpace(identifier))
	if channelType == "domain" {
		v = strings.TrimPrefix(v, "https://")
		v = strings.TrimPrefix(v, "http://")
		v = strings.TrimSuffix(v, "/")
	}
	return v
}

func (s *Server) handleVerifyChannel(w http.ResponseWriter, r *http.Request) {
	if ok, _ := s.publicIntakeLimiter.Allow("verify-channel|" + clientIP(r)); !ok {
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many checks")
		return
	}
	body, ok := decodeIntake(w, r)
	if !ok {
		return
	}
	if body.ChannelType != "domain" && body.ChannelType != "email" && body.ChannelType != "social" ||
		strings.TrimSpace(body.Identifier) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"channel_type domain/email/social and identifier required")
		return
	}
	// Exact normalized match only; the submitted identifier is never fetched.
	want := normalizeChannel(body.ChannelType, body.Identifier)
	channels, err := s.coverage.List(r.Context(), coverage.KindChannel, "", "published")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	for _, ch := range channels {
		if ch.Data["channel_type"] == body.ChannelType &&
			normalizeChannel(body.ChannelType, ch.Data["identifier"]) == want {
			writeJSON(w, http.StatusOK, map[string]any{"status": "verified",
				"channel_type": body.ChannelType})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "not_listed",
		"channel_type": body.ChannelType, "registry_empty": len(channels) == 0,
		"note": "exact-match directory only; not listed does not prove fraud"})
}

var contentKinds = map[string]bool{
	coverage.KindEvent: true, coverage.KindJob: true,
	coverage.KindChannel: true, coverage.KindDownload: true,
}

func (s *Server) handleAdminContentRecords(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	for kind := range contentKinds {
		records, err := s.coverage.List(r.Context(), kind, "", "")
		if err != nil {
			s.coverageError(w, r, err)
			return
		}
		out[kind] = records
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleProposeContentRecord(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind   string            `json:"kind"`
		Title  string            `json:"title"`
		Body   string            `json:"body"`
		Locale string            `json:"locale"`
		Data   map[string]string `json:"data"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil ||
		!contentKinds[body.Kind] {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "kind must be event/job/verified_channel/download_release")
		return
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: body.Kind, Status: "proposed", Title: body.Title, Body: body.Body,
		Locale: body.Locale, Data: body.Data, CreatedBy: authFrom(r).Account.UID,
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"record": rec})
}

func (s *Server) handleReviewContentRecord(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !contentKinds[kind] {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown content kind")
		return
	}
	var body struct {
		Approve bool `json:"approve"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body)
	rec, err := s.coverage.Review(r.Context(), kind, r.PathValue("id"),
		authFrom(r).Account.UID, body.Approve)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec})
}

func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	all, _ := routes.All()
	for _, route := range all {
		if route.Role != "Public" {
			continue
		}
		fmt.Fprintf(&b, "  <url><loc>https://%s/#%s</loc></url>\n", r.Host, route.Route)
	}
	b.WriteString("</urlset>\n")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /api/\nDisallow: /staff/\nSitemap: https://%s/sitemap.xml\n", r.Host)
}
