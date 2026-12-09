package web

import (
	"errors"
	"net/http"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/strategy"
)

// Phase 8 strategy HTTP surface. Copy/DCA/MM are disabled by default;
// reads return honest disabled/empty states, mutations 409 when gated
// off. Customer strategy mutations are session-only (API keys cannot
// allocate funds). CS gets a redacted read only, never a mutation.
func (s *Server) registerStrategyRoutes() {
	cust := func(h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmCustomer, s.requirePerm(rbac.PermCustomerTradeOwn, h))
	}
	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	anyOf := func(perms []rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requireAnyPerm(perms, h))
	}

	s.mux.HandleFunc("GET /api/v1/public/status", s.handlePublicStatus)
	s.mux.HandleFunc("GET /api/v1/public/copy/leaders", s.handlePublicLeaders)
	s.mux.HandleFunc("GET /api/v1/strategies/status", cust(s.handleStrategyStatus))
	s.mux.HandleFunc("POST /api/v1/copy/leader-applications", cust(s.handleApplyLeader))
	s.mux.HandleFunc("GET /api/v1/copy/leader-profile", cust(s.handleLeaderProfile))
	s.mux.HandleFunc("POST /api/v1/copy/leader-profile/pause", cust(s.handlePauseLeader(true)))
	s.mux.HandleFunc("POST /api/v1/copy/leader-profile/resume", cust(s.handlePauseLeader(false)))
	s.mux.HandleFunc("GET /api/v1/copy/earnings", cust(s.handleLeaderEarnings))
	s.mux.HandleFunc("POST /api/v1/lead/earnings/claim", cust(s.handleClaimLeaderEarnings))
	s.mux.HandleFunc("GET /api/v1/copy/subscriptions", cust(s.handleSubscriptions))
	s.mux.HandleFunc("POST /api/v1/copy/subscriptions", cust(s.handleSubscribe))
	s.mux.HandleFunc("POST /api/v1/copy/preview", cust(s.handleCopyPreview))
	s.mux.HandleFunc("POST /api/v1/copy/subscriptions/{id}/pause", cust(s.handleSubscriptionState("paused")))
	s.mux.HandleFunc("POST /api/v1/copy/subscriptions/{id}/resume", cust(s.handleSubscriptionState("active")))
	s.mux.HandleFunc("POST /api/v1/copy/subscriptions/{id}/stop", cust(s.handleSubscriptionState("stopped")))
	s.mux.HandleFunc("GET /api/v1/copy/executions", cust(s.handleExecutions))
	s.mux.HandleFunc("POST /api/v1/dca/preview", cust(s.handleDCAPreview))
	s.mux.HandleFunc("GET /api/v1/dca/plans", cust(s.handleDCAPlans))
	s.mux.HandleFunc("POST /api/v1/dca/plans", cust(s.handleCreateDCA))
	s.mux.HandleFunc("POST /api/v1/dca/plans/{id}/pause", cust(s.handleDCAState("paused")))
	s.mux.HandleFunc("POST /api/v1/dca/plans/{id}/resume", cust(s.handleDCAState("active")))
	s.mux.HandleFunc("POST /api/v1/dca/plans/{id}/stop", cust(s.handleDCAState("stopped")))
	s.mux.HandleFunc("GET /api/v1/dca/runs", cust(s.handleDCARuns))
	s.mux.HandleFunc("GET /api/v1/market-maker/programme", cust(s.handleOwnMMProgram))
	s.mux.HandleFunc("POST /api/v1/market-maker/programme/kill-switch", cust(s.handleOwnMMKill))

	s.mux.HandleFunc("GET /staff/v1/admin/strategies/overview",
		anyOf([]rbac.Permission{rbac.PermStrategyManage, rbac.PermMarketMakerManage, rbac.PermStrategyHalt}, s.handleAdminStrategyOverview))
	s.mux.HandleFunc("GET /staff/v1/admin/copy/leaders",
		staff(rbac.PermStrategyManage, s.handleAdminLeaders))
	s.mux.HandleFunc("POST /staff/v1/admin/copy/leaders/{id}/review",
		staff(rbac.PermStrategyManage, s.requireStepUp(s.handleAdminReviewLeader)))
	s.mux.HandleFunc("GET /staff/v1/admin/copy/subscriptions",
		staff(rbac.PermStrategyManage, s.handleAdminSubscriptions))
	s.mux.HandleFunc("GET /staff/v1/admin/dca/plans",
		staff(rbac.PermStrategyManage, s.handleAdminDCAPlans))
	s.mux.HandleFunc("GET /staff/v1/admin/dca/runs",
		staff(rbac.PermStrategyManage, s.handleAdminDCARuns))
	s.mux.HandleFunc("GET /staff/v1/admin/market-maker/programmes",
		staff(rbac.PermMarketMakerManage, s.handleAdminMMPrograms))
	s.mux.HandleFunc("POST /staff/v1/admin/market-maker/programmes",
		staff(rbac.PermMarketMakerManage, s.requireStepUp(s.handleAdminUpsertMM)))
	s.mux.HandleFunc("POST /staff/v1/admin/market-maker/programmes/{id}/kill-switch",
		anyOf([]rbac.Permission{rbac.PermMarketMakerManage, rbac.PermStrategyHalt},
			s.requireStepUp(s.handleAdminMMKill)))
	s.mux.HandleFunc("POST /staff/v1/admin/strategies/halt",
		staff(rbac.PermStrategyHalt, s.requireStepUp(s.handleAdminStrategyHalt(true))))
	s.mux.HandleFunc("POST /staff/v1/admin/strategies/resume",
		staff(rbac.PermStrategyHalt, s.requireStepUp(s.handleAdminStrategyHalt(false))))
	s.mux.HandleFunc("POST /staff/v1/admin/strategies/process",
		staff(rbac.PermStrategyManage, s.handleAdminStrategyProcess))
	s.mux.HandleFunc("GET /staff/v1/cs/strategies/{uid}",
		staff(rbac.PermSupportCaseRead, s.handleCSStrategyRead))
	s.mux.HandleFunc("GET /staff/v1/cs/strategy/subscriptions/{id}",
		staff(rbac.PermSupportCaseRead, s.handleCSSubscription))
	s.mux.HandleFunc("GET /staff/v1/cs/strategy/dca-plans/{id}",
		staff(rbac.PermSupportCaseRead, s.handleCSDCAPlan))
}

func (s *Server) strategyError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, strategy.ErrDisabled):
		writeError(w, idFrom(r), http.StatusConflict, "strategies_disabled",
			"copy/DCA/MM strategies are disabled on this deployment")
	case errors.Is(err, strategy.ErrHalted):
		writeError(w, idFrom(r), http.StatusConflict, "strategies_halted", err.Error())
	case errors.Is(err, strategy.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, strategy.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, strategy.ErrValidation), errors.Is(err, strategy.ErrState):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	default:
		// Ledger/trading errors (insufficient funds etc.) keep their mapping.
		s.ledgerError(w, r, err)
	}
}

func (s *Server) handlePublicStatus(w http.ResponseWriter, r *http.Request) {
	matching := "disabled"
	if len(s.cfg.SandboxMarkets) > 0 {
		matching = "enabled_sandbox"
	}
	strategies := "disabled"
	if s.strategy != nil && s.strategy.Enabled {
		strategies = "enabled_sandbox"
	}
	withdrawals := "disabled"
	if len(s.cfg.WithdrawalNetworks) > 0 {
		withdrawals = "enabled_sandbox"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"environment": s.cfg.Env, "trade_ready": false,
		"components": map[string]string{
			"matching": matching, "strategies": strategies,
			"advanced_orders": "sandbox", "withdrawals": withdrawals,
			"deposits": "disabled_by_default", "sdk": "in_repo",
		},
		"note": "sandbox only; no real funds, mainnet or public launch",
	})
}

func (s *Server) handleStrategyStatus(w http.ResponseWriter, r *http.Request) {
	halts, _ := s.strategy.Halts(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.strategy.Enabled, "halts": halts,
		"risk_disclosure": "Copy trading and DCA can lose money. No profit share; fees apply.",
	})
}

func (s *Server) handlePublicLeaders(w http.ResponseWriter, r *http.Request) {
	leaders, err := s.strategy.Leaders(r.Context(), true)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	stats := []strategy.LeaderStats{}
	for _, l := range leaders {
		if st, err := s.strategy.LeaderStats(r.Context(), l.ID); err == nil {
			stats = append(stats, st)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.strategy.Enabled, "leaders": stats,
		"note": "actual local fills only; performance unavailable, never estimated",
	})
}

type applyLeaderBody struct {
	Handle           string `json:"handle"`
	Bio              string `json:"bio"`
	AgreementVersion string `json:"agreement_version"`
}

func (s *Server) handleApplyLeader(w http.ResponseWriter, r *http.Request) {
	if !s.verifiedGate(w, r) {
		return
	}
	var body applyLeaderBody
	if !decodeJSON(w, r, &body) {
		return
	}
	leader, err := s.strategy.ApplyLeader(r.Context(), authFrom(r).Account.Principal(),
		body.Handle, body.Bio, body.AgreementVersion)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"leader": leader})
}

func (s *Server) ownLeader(r *http.Request) (strategy.CopyLeader, bool) {
	leaders, _ := s.strategy.Leaders(r.Context(), false)
	for _, l := range leaders {
		if l.OwnerUID == authFrom(r).Account.UID {
			return l, true
		}
	}
	return strategy.CopyLeader{}, false
}

func (s *Server) handleLeaderProfile(w http.ResponseWriter, r *http.Request) {
	leader, ok := s.ownLeader(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"leader": nil, "enabled": s.strategy.Enabled})
		return
	}
	stats, _ := s.strategy.LeaderStats(r.Context(), leader.ID)
	writeJSON(w, http.StatusOK, map[string]any{"leader": leader, "stats": stats})
}

func (s *Server) handlePauseLeader(pause bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		leader, ok := s.ownLeader(r)
		if !ok {
			writeError(w, idFrom(r), http.StatusNotFound, "not_found", "no leader profile")
			return
		}
		updated, err := s.strategy.PauseLeader(r.Context(), authFrom(r).Account.Principal(), leader.ID, pause)
		if err != nil {
			s.strategyError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"leader": updated})
	}
}

func (s *Server) handleLeaderEarnings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"earnings_atomic": "0", "profit_share": "none_by_default",
		"note": "no profit share is charged or paid in this phase",
	})
}

// auditCustomer records a customer-initiated action in the audit log
// (same store as auditStaff, customer realm).
func (s *Server) auditCustomer(r *http.Request, action, resource string) {
	ac := authFrom(r)
	_ = s.auth.Store.Audit(r.Context(), identity.RealmCustomer, ac.Account.UID,
		action, resource, idFrom(r))
}

type claimEarningsBody struct {
	AmountQuote    string `json:"amount_quote_atomic"`
	IdempotencyKey string `json:"idempotency_key"`
}

// handleClaimLeaderEarnings records the caller's claim against their
// leader profile's real accrued earnings for the current UTC month.
// The claim stays pending_review: no profit share is charged or paid
// in this phase, so no funds move and the claim is never paid.
func (s *Server) handleClaimLeaderEarnings(w http.ResponseWriter, r *http.Request) {
	if !s.verifiedGate(w, r) {
		return
	}
	var body claimEarningsBody
	if !decodeJSON(w, r, &body) {
		return
	}
	claim, replayed, err := s.strategy.ClaimLeaderEarnings(r.Context(),
		authFrom(r).Account.Principal(), body.IdempotencyKey, body.AmountQuote)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	s.auditCustomer(r, "strategy.leader.earnings_claim", claim.ID)
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"claim": claim, "replayed": replayed,
		"note": "recorded for review only; no payout, no funds moved"})
}

type subscribeBody struct {
	LeaderID        string `json:"leader_id"`
	Symbol          string `json:"symbol"`
	AllocationQuote string `json:"allocation_quote_atomic"`
	FixedQuote      string `json:"fixed_quote_atomic"`
	RatioBps        int64  `json:"ratio_bps"`
	MaxOrderQuote   string `json:"max_order_quote_atomic"`
	DailyCapQuote   string `json:"daily_cap_quote_atomic"`
	LossLimitQuote  string `json:"loss_limit_quote_atomic"`
	SlippageBps     int64  `json:"slippage_bps"`
	ConsentVersion  string `json:"consent_version"`
	IdempotencyKey  string `json:"idempotency_key"`
}

func (s *Server) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	if !s.verifiedGate(w, r) {
		return
	}
	var body subscribeBody
	if !decodeJSON(w, r, &body) {
		return
	}
	sub, err := s.strategy.Subscribe(r.Context(), authFrom(r).Account.Principal(), strategy.SubscribeRequest{
		LeaderID: body.LeaderID, Symbol: body.Symbol, AllocationQuote: body.AllocationQuote,
		FixedQuote: body.FixedQuote, RatioBps: body.RatioBps, MaxOrderQuote: body.MaxOrderQuote,
		DailyCapQuote: body.DailyCapQuote, LossLimitQuote: body.LossLimitQuote,
		SlippageBps: body.SlippageBps, ConsentVersion: body.ConsentVersion,
		IdempotencyKey: body.IdempotencyKey})
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"subscription": sub})
}

func (s *Server) handleSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := s.strategy.Subscriptions(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": s.strategy.Enabled, "subscriptions": subs})
}

// handleCopyPreview computes the copy-setup preview from real data
// (leader, caps, caller quote balance) without creating a subscription
// or moving funds. Read-only: no verified gate, no consent or
// idempotency key required.
func (s *Server) handleCopyPreview(w http.ResponseWriter, r *http.Request) {
	var body subscribeBody
	if !decodeJSON(w, r, &body) {
		return
	}
	preview, err := s.strategy.CopyPreview(r.Context(), authFrom(r).Account.Principal(),
		strategy.SubscribeRequest{
			LeaderID: body.LeaderID, Symbol: body.Symbol, AllocationQuote: body.AllocationQuote,
			FixedQuote: body.FixedQuote, RatioBps: body.RatioBps, MaxOrderQuote: body.MaxOrderQuote,
			DailyCapQuote: body.DailyCapQuote, LossLimitQuote: body.LossLimitQuote,
			SlippageBps: body.SlippageBps})
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.strategy.Enabled, "preview": preview,
		"note": "preview only; no subscription created, no funds moved"})
}

func (s *Server) handleSubscriptionState(state string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sub, err := s.strategy.SetSubscriptionState(r.Context(),
			authFrom(r).Account.Principal(), r.PathValue("id"), state)
		if err != nil {
			s.strategyError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"subscription": sub})
	}
}

func (s *Server) handleExecutions(w http.ResponseWriter, r *http.Request) {
	execs, err := s.strategy.Executions(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"executions": execs})
}

type dcaBody struct {
	Symbol         string     `json:"symbol"`
	Interval       string     `json:"interval"`
	AnchorUTC      time.Time  `json:"anchor_utc"`
	EndAt          *time.Time `json:"end_at"`
	AmountQuote    string     `json:"amount_quote_atomic"`
	TotalCapQuote  string     `json:"total_cap_quote_atomic"`
	SlippageBps    int64      `json:"slippage_bps"`
	ConsentVersion string     `json:"consent_version"`
	IdempotencyKey string     `json:"idempotency_key"`
}

func (s *Server) handleDCAPreview(w http.ResponseWriter, r *http.Request) {
	var body dcaBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Interval != "daily" && body.Interval != "weekly" && body.Interval != "monthly" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "interval daily|weekly|monthly")
		return
	}
	slots := strategy.NextSlots(body.AnchorUTC, body.Interval, time.Now().UTC(), 3)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.strategy.Enabled, "next_slots_utc": slots,
		"amount_quote_atomic": body.AmountQuote, "total_cap_quote_atomic": body.TotalCapQuote,
		"note": "preview only; execution needs an enabled market and local liquidity",
	})
}

func (s *Server) handleCreateDCA(w http.ResponseWriter, r *http.Request) {
	if !s.verifiedGate(w, r) {
		return
	}
	var body dcaBody
	if !decodeJSON(w, r, &body) {
		return
	}
	plan, err := s.strategy.CreateDCAPlan(r.Context(), authFrom(r).Account.Principal(), strategy.DCARequest{
		Symbol: body.Symbol, Interval: body.Interval, AnchorUTC: body.AnchorUTC,
		EndAt: body.EndAt, AmountQuote: body.AmountQuote, TotalCapQuote: body.TotalCapQuote,
		SlippageBps: body.SlippageBps, ConsentVersion: body.ConsentVersion,
		IdempotencyKey: body.IdempotencyKey})
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plan": plan})
}

func (s *Server) handleDCAPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.strategy.DCAPlans(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": s.strategy.Enabled, "plans": plans})
}

func (s *Server) handleDCAState(state string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plan, err := s.strategy.SetDCAState(r.Context(),
			authFrom(r).Account.Principal(), r.PathValue("id"), state)
		if err != nil {
			s.strategyError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
	}
}

func (s *Server) handleDCARuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.strategy.DCARuns(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleOwnMMProgram(w http.ResponseWriter, r *http.Request) {
	programs, err := s.strategy.MMPrograms(r.Context())
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	for _, p := range programs {
		if p.OwnerUID == authFrom(r).Account.UID {
			report, _ := s.strategy.QuoteObligation(r.Context(), p.ID)
			writeJSON(w, http.StatusOK, map[string]any{"programme": p, "quote_report": report})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"programme": nil, "enabled": s.strategy.Enabled})
}

func (s *Server) handleOwnMMKill(w http.ResponseWriter, r *http.Request) {
	programs, _ := s.strategy.MMPrograms(r.Context())
	for _, p := range programs {
		if p.OwnerUID == authFrom(r).Account.UID {
			updated, canceled, err := s.strategy.KillSwitchMM(r.Context(),
				authFrom(r).Account.Principal(), p.ID)
			if err != nil {
				s.strategyError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"programme": updated, "canceled_order_ids": canceled})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "no MM programme")
}

// --- Staff ---

func (s *Server) handleAdminStrategyOverview(w http.ResponseWriter, r *http.Request) {
	overview, err := s.strategy.AdminOverview(r.Context())
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) handleAdminLeaders(w http.ResponseWriter, r *http.Request) {
	leaders, err := s.strategy.Leaders(r.Context(), false)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"leaders": leaders})
}

type reviewBody struct {
	Approve bool `json:"approve"`
}

func (s *Server) handleAdminReviewLeader(w http.ResponseWriter, r *http.Request) {
	var body reviewBody
	if !decodeJSON(w, r, &body) {
		return
	}
	leader, err := s.strategy.ReviewLeader(r.Context(), authFrom(r).Account.Principal(),
		r.PathValue("id"), body.Approve)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	s.auditStaff(r, "strategy.leader.review", leader.ID)
	writeJSON(w, http.StatusOK, map[string]any{"leader": leader})
}

func (s *Server) handleAdminSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := s.strategy.Subscriptions(r.Context(), "")
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscriptions": subs})
}

func (s *Server) handleAdminDCAPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.strategy.DCAPlans(r.Context(), "")
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (s *Server) handleAdminDCARuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.strategy.DCARuns(r.Context(), "")
	if err != nil {
		// DCARuns filters by owner plans; empty owner = all plans.
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleAdminMMPrograms(w http.ResponseWriter, r *http.Request) {
	programs, err := s.strategy.MMPrograms(r.Context())
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	reports := []strategy.QuoteReport{}
	for _, p := range programs {
		if rep, err := s.strategy.QuoteObligation(r.Context(), p.ID); err == nil {
			reports = append(reports, rep)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"programmes": programs, "quote_reports": reports})
}

func (s *Server) handleAdminUpsertMM(w http.ResponseWriter, r *http.Request) {
	var body strategy.MMProgram
	if !decodeJSON(w, r, &body) {
		return
	}
	program, err := s.strategy.UpsertMMProgram(r.Context(), authFrom(r).Account.Principal(), body)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	s.auditStaff(r, "strategy.mm.upsert", program.ID)
	writeJSON(w, http.StatusOK, map[string]any{"programme": program})
}

func (s *Server) handleAdminMMKill(w http.ResponseWriter, r *http.Request) {
	program, canceled, err := s.strategy.KillSwitchMM(r.Context(),
		authFrom(r).Account.Principal(), r.PathValue("id"))
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	s.auditStaff(r, "strategy.mm.kill_switch", program.ID)
	writeJSON(w, http.StatusOK, map[string]any{"programme": program, "canceled_order_ids": canceled})
}

type haltBody struct {
	Scope  string `json:"scope"`
	Reason string `json:"reason"`
}

func (s *Server) handleAdminStrategyHalt(active bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body haltBody
		if !decodeJSON(w, r, &body) {
			return
		}
		halt, err := s.strategy.SetHalt(r.Context(), authFrom(r).Account.Principal(),
			body.Scope, active, body.Reason)
		if err != nil {
			s.strategyError(w, r, err)
			return
		}
		s.auditStaff(r, "strategy.halt", body.Scope)
		writeJSON(w, http.StatusOK, map[string]any{"halt": halt})
	}
}

func (s *Server) handleAdminStrategyProcess(w http.ResponseWriter, r *http.Request) {
	copyCreated, err := s.strategy.ProcessCopySignals(r.Context())
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	dcaCreated, err := s.strategy.RunDueDCA(r.Context())
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"copy_executions_created": copyCreated, "dca_runs_created": dcaCreated})
}

// handleCSStrategyRead is redacted: counts/states only, no balances,
// allocations or subaccount UIDs; CS cannot mutate strategy state.
func (s *Server) handleCSStrategyRead(w http.ResponseWriter, r *http.Request) {
	acc, err := s.resolveCustomerUID(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	uid := acc.UID
	subs, _ := s.strategy.Subscriptions(r.Context(), uid)
	plans, _ := s.strategy.DCAPlans(r.Context(), uid)
	subStates := map[string]int{}
	for _, sub := range subs {
		subStates[sub.State]++
	}
	planStates := map[string]int{}
	for _, p := range plans {
		planStates[p.State]++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"uid": identity.MaskPublicUID(acc.PublicUID), "enabled": s.strategy.Enabled,
		"copy_subscriptions_by_state": subStates,
		"dca_plans_by_state":          planStates,
		"note":                        "redacted; escalate for any strategy change",
	})
}

// redactCSSubscription is the CS view of one copy subscription: states
// and configuration only — no follower/account UIDs, no allocation or
// cap amounts. V23: the per-record endpoints returned the full record
// while the CS overview (handleCSStrategyRead) was deliberately redacted.
func redactCSSubscription(sub strategy.CopySubscription) map[string]any {
	return map[string]any{
		"id": sub.ID, "leader_id": sub.LeaderID, "symbol": sub.Symbol,
		"state": sub.State, "ratio_bps": sub.RatioBps,
		"slippage_bps": sub.SlippageBps, "consent_version": sub.ConsentVersion,
		"pause_reason": sub.PauseReason, "version": sub.Version,
		"created_at": sub.CreatedAt, "updated_at": sub.UpdatedAt,
		"note": "redacted; escalate for any strategy change",
	}
}

// redactCSDCAPlan is the CS view of one DCA plan: schedule and state
// only — no owner/account UIDs, no amount, cap or spent figures.
func redactCSDCAPlan(plan strategy.DCAPlan) map[string]any {
	return map[string]any{
		"id": plan.ID, "symbol": plan.Symbol, "interval": plan.Interval,
		"anchor_utc": plan.AnchorUTC, "next_slot_utc": plan.NextSlotUTC,
		"end_at": plan.EndAt, "slippage_bps": plan.SlippageBps,
		"state": plan.State, "consent_version": plan.ConsentVersion,
		"version": plan.Version, "created_at": plan.CreatedAt,
		"updated_at": plan.UpdatedAt,
		"note":       "redacted; escalate for any strategy change",
	}
}

// handleCSSubscription returns one copy subscription by id for CS
// investigation (any owner). Read-only and redacted; CS cannot mutate
// strategy state.
func (s *Server) handleCSSubscription(w http.ResponseWriter, r *http.Request) {
	sub, err := s.strategy.GetSubscription(r.Context(), r.PathValue("id"))
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscription": redactCSSubscription(sub)})
}

// handleCSDCAPlan returns one DCA plan by id for CS investigation
// (any owner). Read-only and redacted; CS cannot mutate strategy state.
func (s *Server) handleCSDCAPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := s.strategy.GetDCAPlan(r.Context(), r.PathValue("id"))
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": redactCSDCAPlan(plan)})
}
