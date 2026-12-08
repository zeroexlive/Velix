package web

// Referral/affiliate HTTP surface: trader dashboard (code/link, masked
// referrals, real commission records), verify-by-UID API (session or
// read-scoped API key, rate-limited, uniform non-referral response,
// audit-logged), affiliate applications, admin growth panel (policy
// maker-checker, accrual run over settled trades, payout maker-checker,
// abuse flags), CS redacted counts only. Commission policy defaults
// disabled/rate 0; nothing accrues until an approved policy enables it.

import (
	"errors"
	"math/big"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/referral"
)

func (s *Server) registerReferralRoutes() {
	cust := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmCustomer, s.requirePerm(perm, h))
	}
	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	profile := rbac.PermCustomerProfileOwn

	// Dashboard + verify accept session or read-scoped API key.
	s.mux.HandleFunc("GET /api/v1/referral/dashboard",
		s.customerAuth("read", profile, s.handleReferralDashboard))
	s.mux.HandleFunc("GET /api/v1/referral/verify",
		s.customerAuth("read", profile, s.handleReferralVerify))
	s.mux.HandleFunc("POST /api/v1/referral/affiliate/apply",
		cust(profile, s.handleAffiliateApply))

	// Admin growth.
	s.mux.HandleFunc("GET /staff/v1/admin/growth",
		staff(rbac.PermGrowthRead, s.handleAdminGrowth))
	s.mux.HandleFunc("GET /staff/v1/admin/growth/verify",
		staff(rbac.PermGrowthRead, s.handleAdminGrowthVerify))
	s.mux.HandleFunc("POST /staff/v1/admin/growth/policy",
		staff(rbac.PermGrowthPolicyPropose, s.requireStepUp(s.handleProposeReferralPolicy)))
	s.mux.HandleFunc("POST /staff/v1/admin/growth/policy/{id}/review",
		staff(rbac.PermGrowthPolicyApprove, s.requireStepUp(s.handleReviewReferralPolicy)))
	s.mux.HandleFunc("POST /staff/v1/admin/growth/affiliate/{id}/review",
		staff(rbac.PermGrowthAffiliateReview, s.requireStepUp(s.handleReviewAffiliate)))
	s.mux.HandleFunc("POST /staff/v1/admin/growth/accrue",
		staff(rbac.PermPayoutReview, s.requireStepUp(s.handleReferralAccrue)))
	s.mux.HandleFunc("POST /staff/v1/admin/growth/payouts",
		staff(rbac.PermPayoutReview, s.requireStepUp(s.handleProposeReferralPayout)))
	s.mux.HandleFunc("POST /staff/v1/admin/growth/payouts/{id}/review",
		staff(rbac.PermPayoutApprove, s.requireStepUp(s.handleReviewReferralPayout)))

	// CS: redacted counts only, no mutations.
	s.mux.HandleFunc("GET /staff/v1/cs/referral/counts",
		staff(rbac.PermSupportReferralRead, s.handleCSReferralCounts))
}

func (s *Server) referralError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, referral.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, referral.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "maker cannot review own proposal")
	case errors.Is(err, referral.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, referral.ErrState):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	default:
		s.log.Error("referral handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

func commissionTotals(commissions []referral.Commission) (accrued, paid []map[string]any) {
	acc, pai := map[string]*big.Int{}, map[string]*big.Int{}
	for _, c := range commissions {
		v, _ := new(big.Int).SetString(c.AmountAtomic, 10)
		switch c.Status {
		case "accrued":
			if acc[c.AssetID] == nil {
				acc[c.AssetID] = big.NewInt(0)
			}
			acc[c.AssetID].Add(acc[c.AssetID], v)
		case "paid":
			if pai[c.AssetID] == nil {
				pai[c.AssetID] = big.NewInt(0)
			}
			pai[c.AssetID].Add(pai[c.AssetID], v)
		}
	}
	toList := func(m map[string]*big.Int) []map[string]any {
		out := []map[string]any{}
		assets := make([]string, 0, len(m))
		for a := range m {
			assets = append(assets, a)
		}
		sort.Strings(assets)
		for _, a := range assets {
			out = append(out, map[string]any{"asset_id": a, "amount_atomic": m[a].String()})
		}
		return out
	}
	return toList(acc), toList(pai)
}

// tradedUIDs is the set of UIDs with at least one settled local trade:
// the dashboard "active" definition, from real records only.
func (s *Server) tradedUIDs(r *http.Request) map[string]bool {
	out := map[string]bool{}
	trades, err := s.trading.AllTrades(r.Context(), 100000)
	if err != nil {
		return out
	}
	for _, t := range trades {
		out[t.BuyerUID] = true
		out[t.SellerUID] = true
	}
	return out
}

func (s *Server) handleReferralDashboard(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	ctx := r.Context()
	code, err := s.referral.EnsureCode(ctx, ac.Account.UID)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	refs, err := s.referral.ReferralsOf(ctx, ac.Account.UID)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	commissions, err := s.referral.CommissionsOf(ctx, ac.Account.UID)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	traded := s.tradedUIDs(r)
	referrals := []map[string]any{}
	active := 0
	for _, ref := range refs {
		status := "unknown"
		masked := "***"
		if acc, err := s.auth.Store.AccountByUID(ctx, identity.RealmCustomer, ref.RefereeUID); err == nil {
			status = acc.Status
			masked = identity.MaskPublicUID(acc.PublicUID)
		}
		isActive := status == "active" && traded[ref.RefereeUID]
		if isActive {
			active++
		}
		// Per-referral reward from that referee's real commissions only;
		// reversed commissions are not rewards.
		var refCommissions []referral.Commission
		for _, c := range commissions {
			if c.RefereeUID == ref.RefereeUID {
				refCommissions = append(refCommissions, c)
			}
		}
		refAccrued, refPaid := commissionTotals(refCommissions)
		referrals = append(referrals, map[string]any{
			"uid_masked": masked,
			"joined_at":  ref.CreatedAt,
			"status":     status,
			"active":     isActive,
			"reward":     map[string]any{"accrued": refAccrued, "paid": refPaid},
		})
	}
	accrued, paid := commissionTotals(commissions)
	policy, err := s.referral.EffectivePolicy(ctx)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	affiliateStatus := "none"
	if app, err := s.referral.AffiliateFor(ctx, ac.Account.UID); err == nil {
		affiliateStatus = app.Status
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"code":              code.Code,
		"link_path":         "/register?ref=" + code.Code,
		"tier":              code.Tier,
		"custom_code":       code.Custom,
		"referred_count":    len(refs),
		"active_count":      active,
		"active_definition": "account status active and at least one settled local trade",
		"referrals":         referrals,
		"commission": map[string]any{
			"policy_enabled": policy.Enabled,
			"policy_version": policy.Version,
			"rate_bps":       policy.RateBps,
			"accrued":        accrued,
			"paid":           paid,
			"note":           "commission accrues only from actual trading fees under an approved policy; default is disabled with rate 0",
		},
		"affiliate_status": affiliateStatus,
		"trade_ready":      false,
		"launch_gates":     "blocked",
		"pilot_decision":   "no_go",
	})
}

// handleReferralVerify answers whether a UID is the caller's referral.
// Non-referrals (including nonexistent UIDs) get a uniform response, so
// the endpoint is not an account-enumeration oracle. Rate-limited and
// audit-logged.
func (s *Server) handleReferralVerify(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	uid := strings.TrimSpace(r.URL.Query().Get("uid"))
	if uid == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "uid query parameter required")
		return
	}
	if ok, _ := s.referralVerifyLimiter.Allow(ac.Account.UID + "|" + clientIP(r)); !ok {
		w.Header().Set("Retry-After", "60")
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many verify requests")
		return
	}
	refereeInternal := ""
	if acc, err := s.resolveCustomerUID(r.Context(), uid); err == nil {
		refereeInternal = acc.UID
	}
	attr, isReferral := s.referral.Verify(r.Context(), ac.Account.UID, refereeInternal)
	_ = s.auth.Store.Audit(r.Context(), identity.RealmCustomer, ac.Account.UID,
		"referral.verify", maskMiddle(uid), idFrom(r))
	resp := map[string]any{
		"is_referral": isReferral,
		"uid_masked":  maskMiddle(uid),
		"status":      "not_referral",
		"joined_at":   nil,
	}
	if isReferral {
		resp["status"] = "referral"
		resp["joined_at"] = attr.CreatedAt
	}
	writeJSON(w, http.StatusOK, resp)
}

type affiliateApplyReq struct {
	RequestedCode string `json:"requested_code"`
	Note          string `json:"note"`
}

func (s *Server) handleAffiliateApply(w http.ResponseWriter, r *http.Request) {
	var req affiliateApplyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	app, err := s.referral.ApplyAffiliate(r.Context(), authFrom(r).Account.UID,
		req.RequestedCode, req.Note)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"application": app})
}

// --- Admin growth ---

func (s *Server) handleAdminGrowth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stats, err := s.referral.Stats(ctx)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	policy, err := s.referral.EffectivePolicy(ctx)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	policies, err := s.referral.Policies(ctx)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	apps, err := s.referral.AffiliateApplications(ctx, "")
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	payouts, err := s.referral.AllPayouts(ctx)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	abuse, err := s.referral.AbuseEvents(ctx, 100)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats": stats, "effective_policy": policy, "policies": policies,
		"affiliate_applications": apps, "payouts": payouts, "abuse_events": abuse,
		"note":           "commission policy defaults disabled with rate 0; accrual only from actual fee ledger entries",
		"launch_gates":   "blocked",
		"pilot_decision": "no_go",
		"trade_ready":    false,
	})
}

func (s *Server) handleAdminGrowthVerify(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	referrer := strings.TrimSpace(r.URL.Query().Get("referrer_uid"))
	referee := strings.TrimSpace(r.URL.Query().Get("referee_uid"))
	if referrer == "" || referee == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"referrer_uid and referee_uid query parameters required")
		return
	}
	referrerInternal, refereeInternal := "", ""
	if acc, err := s.resolveCustomerUID(r.Context(), referrer); err == nil {
		referrerInternal = acc.UID
	}
	if acc, err := s.resolveCustomerUID(r.Context(), referee); err == nil {
		refereeInternal = acc.UID
	}
	attr, ok := s.referral.Verify(r.Context(), referrerInternal, refereeInternal)
	_ = s.auth.Store.Audit(r.Context(), identity.RealmStaff, ac.Account.UID,
		"referral.admin_verify", maskMiddle(referee), idFrom(r))
	resp := map[string]any{"is_referral": ok, "referee_uid_masked": maskMiddle(referee),
		"referrer_uid_masked": maskMiddle(referrer), "joined_at": nil}
	if ok {
		resp["joined_at"] = attr.CreatedAt
		resp["code"] = attr.Code
	}
	writeJSON(w, http.StatusOK, resp)
}

type referralPolicyReq struct {
	Enabled          bool   `json:"enabled"`
	RateBps          int64  `json:"rate_bps"`
	AffiliateRateBps int64  `json:"affiliate_rate_bps"`
	CapPerReferee    string `json:"cap_per_referee_atomic"`
	CapDaily         string `json:"cap_daily_atomic"`
	WindowDays       int    `json:"attribution_window_days"`
}

func (s *Server) handleProposeReferralPolicy(w http.ResponseWriter, r *http.Request) {
	var req referralPolicyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.referral.ProposePolicy(r.Context(), authFrom(r).Account.UID, referral.Policy{
		Enabled: req.Enabled, RateBps: req.RateBps, AffiliateRateBps: req.AffiliateRateBps,
		CapPerReferee: req.CapPerReferee, CapDaily: req.CapDaily, WindowDays: req.WindowDays,
	})
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"policy": p})
}

type reviewReq struct {
	Approve bool `json:"approve"`
}

func (s *Server) handleReviewReferralPolicy(w http.ResponseWriter, r *http.Request) {
	var req reviewReq
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.referral.ReviewPolicy(r.Context(), r.PathValue("id"),
		authFrom(r).Account.UID, req.Approve)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": p})
}

func (s *Server) handleReviewAffiliate(w http.ResponseWriter, r *http.Request) {
	var req reviewReq
	if !decodeJSON(w, r, &req) {
		return
	}
	app, err := s.referral.ReviewAffiliate(r.Context(), r.PathValue("id"),
		authFrom(r).Account.UID, req.Approve)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"application": app})
}

// handleReferralAccrue scans settled local trades and accrues commission
// for each fee side, verified against the settlement journal. Reversed
// settlement journals reverse their commissions. Idempotent: re-running
// accrues nothing twice.
func (s *Server) handleReferralAccrue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	trades, err := s.trading.AllTrades(ctx, 100000)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	accrued, skipped := 0, map[string]int{}
	for _, t := range trades {
		market, err := s.trading.Market(t.Symbol)
		if err != nil || t.JournalID == "" {
			skipped["unknown_market_or_journal"]++
			continue
		}
		events := []referral.FeeEvent{
			{TradeID: t.ID, JournalID: t.JournalID, PayerUID: t.BuyerUID,
				CounterpartyUID: t.SellerUID, AssetID: market.BaseAsset,
				FeeAtomic: t.BuyerFeeBase.String()},
			{TradeID: t.ID, JournalID: t.JournalID, PayerUID: t.SellerUID,
				CounterpartyUID: t.BuyerUID, AssetID: market.QuoteAsset,
				FeeAtomic: t.SellerFeeQuote.String()},
		}
		for _, ev := range events {
			res, err := s.referral.AccrueFee(ctx, ev)
			if err != nil {
				s.referralError(w, r, err)
				return
			}
			if res.Skip == "" {
				accrued++
			} else {
				skipped[res.Skip]++
			}
		}
	}
	reversed := 0
	reversals, err := s.ledger.ListAllJournals(ctx, "reversal", 1000)
	if err == nil {
		for _, j := range reversals {
			if j.ReversalOf == "" {
				continue
			}
			n, err := s.referral.ReverseCommissionsForJournal(ctx, j.ReversalOf)
			if err == nil {
				reversed += n
			}
		}
	}
	policy, _ := s.referral.EffectivePolicy(ctx)
	writeJSON(w, http.StatusOK, map[string]any{
		"trades_scanned": len(trades), "accrued": accrued, "skipped": skipped,
		"commissions_reversed": reversed,
		"policy_enabled":       policy.Enabled, "policy_version": policy.Version,
		"at": time.Now().UTC(),
	})
}

type referralPayoutReq struct {
	ReferrerUID  string `json:"referrer_uid"`
	AssetID      string `json:"asset_id"`
	AmountAtomic string `json:"amount_atomic"`
}

func (s *Server) handleProposeReferralPayout(w http.ResponseWriter, r *http.Request) {
	var req referralPayoutReq
	if !decodeJSON(w, r, &req) {
		return
	}
	referrer, err := s.resolveCustomerUID(r.Context(), req.ReferrerUID)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "referrer not found")
		return
	}
	p, err := s.referral.ProposePayout(r.Context(), authFrom(r).Account.UID,
		referrer.UID, req.AssetID, req.AmountAtomic)
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"payout": p})
}

func (s *Server) handleReviewReferralPayout(w http.ResponseWriter, r *http.Request) {
	var req reviewReq
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.referral.ReviewPayout(r.Context(), r.PathValue("id"),
		authFrom(r).Account.UID, req.Approve)
	if err != nil {
		if p.ID != "" { // ledger failure recorded on the payout
			writeJSON(w, http.StatusConflict, map[string]any{
				"payout": p, "code": "payout_failed", "message": err.Error()})
			return
		}
		s.referralError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"payout": p})
}

func (s *Server) handleCSReferralCounts(w http.ResponseWriter, r *http.Request) {
	stats, err := s.referral.Stats(r.Context())
	if err != nil {
		s.referralError(w, r, err)
		return
	}
	// Counts only: no UIDs, codes, amounts or mutations for CS.
	writeJSON(w, http.StatusOK, map[string]any{
		"attributions":                   stats.Attributions,
		"affiliates_approved":            stats.Affiliates,
		"affiliate_applications_pending": stats.PendingApps,
		"abuse_by_kind":                  stats.AbuseByKind,
		"note":                           "redacted counts only",
	})
}
