package web

// Coverage tranche 1 HTTP surface: help/KB, incidents, manual blacklist,
// verification-case records (KYC undecided), account closure, internal
// transfers (sandbox only), quarantined ticket attachments (malware scan
// unavailable), SLA policies, admin journals/reports/monitoring/
// webhooks/custody-health/policies, and dedicated detail reads.
// CS remains denied every admin/financial mutation by RBAC.

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/coverage"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/monitoring"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/support"
	"github.com/zeroexlive/Velix/internal/trading"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

func (s *Server) registerCoverageRoutes() {
	cust := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmCustomer, s.requirePerm(perm, h))
	}
	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	anyOf := func(perms []rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requireAnyPerm(perms, h))
	}
	profile, wallet, trade, ticket := rbac.PermCustomerProfileOwn, rbac.PermCustomerWalletOwn,
		rbac.PermCustomerTradeOwn, rbac.PermCustomerTicketOwn

	// Public help/incidents/coverage evidence.
	s.mux.HandleFunc("GET /api/v1/public/help", s.handlePublicHelp)
	s.mux.HandleFunc("GET /api/v1/public/help/{id}", s.handlePublicHelpArticle)
	s.mux.HandleFunc("GET /api/v1/public/incidents", s.handlePublicIncidents)
	s.mux.HandleFunc("GET /api/v1/public/coverage", s.handlePublicCoverage)

	// Trader dedicated views + new surfaces.
	s.mux.HandleFunc("GET /api/v1/account/open-orders", cust(trade, s.handleOpenOrders))
	s.mux.HandleFunc("GET /api/v1/copy/subscriptions/{id}", cust(trade, s.handleCopyDetail))
	s.mux.HandleFunc("GET /api/v1/copy/leader-dashboard", cust(trade, s.handleLeaderDashboard))
	s.mux.HandleFunc("GET /api/v1/dca/plans/{id}", cust(trade, s.handleDCADetail))
	s.mux.HandleFunc("GET /api/v1/account/verification", cust(profile, s.handleOwnVerification))
	s.mux.HandleFunc("POST /api/v1/account/verification/cases", cust(profile, s.handleCreateVerificationCase))
	s.mux.HandleFunc("GET /api/v1/account/transfers", cust(wallet, s.handleListTransfers))
	s.mux.HandleFunc("POST /api/v1/account/transfers", cust(wallet, s.requireStepUp(s.handleCreateTransfer)))
	s.mux.HandleFunc("GET /api/v1/account/closure", cust(profile, s.handleClosureStatus))
	s.mux.HandleFunc("POST /api/v1/account/closure", cust(profile, s.requireStepUp(s.handleCloseAccount)))
	s.mux.HandleFunc("GET /api/v1/support/tickets/{id}/attachments", cust(ticket, s.handleCustomerAttachments))
	s.mux.HandleFunc("POST /api/v1/support/tickets/{id}/attachments", cust(ticket, s.handleCustomerUploadAttachment))
	s.mux.HandleFunc("GET /api/v1/support/attachments/{id}/download", cust(ticket, s.handleAttachmentDownload))

	// CS knowledge/SLA/profile/attachments.
	s.mux.HandleFunc("GET /staff/v1/cs/knowledge", staff(rbac.PermSupportKnowledgeRead, s.handleCSKnowledge))
	s.mux.HandleFunc("POST /staff/v1/cs/knowledge", staff(rbac.PermSupportKnowledgeManage, s.handleCreateKB))
	s.mux.HandleFunc("POST /staff/v1/cs/knowledge/{id}/status", staff(rbac.PermSupportKnowledgeManage, s.handleKBStatus))
	s.mux.HandleFunc("GET /staff/v1/cs/sla", staff(rbac.PermSupportCaseRead, s.handleCSSLA))
	s.mux.HandleFunc("GET /staff/v1/cs/sla/breaches", staff(rbac.PermSupportCaseRead, s.handleCSSLABreaches))
	s.mux.HandleFunc("POST /staff/v1/cs/sla/policies", staff(rbac.PermSupportSLAManage, s.requireStepUp(s.handleCreateSLAPolicy)))
	s.mux.HandleFunc("GET /staff/v1/cs/profile", staff(rbac.PermSupportCaseRead, s.handleCSProfile))
	s.mux.HandleFunc("PATCH /staff/v1/cs/profile", staff(rbac.PermSupportCaseRead, s.handleCSProfileUpdate))
	s.mux.HandleFunc("GET /staff/v1/cs/tickets/{id}/attachments", staff(rbac.PermSupportCaseRead, s.handleCSAttachments))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/attachments", staff(rbac.PermSupportTicketReply, s.handleCSUploadAttachment))
	s.mux.HandleFunc("GET /staff/v1/cs/attachments/{id}/download", staff(rbac.PermSupportCaseRead, s.handleAttachmentDownload))

	// Admin coverage surfaces.
	s.mux.HandleFunc("GET /staff/v1/admin/content/knowledge",
		anyOf([]rbac.Permission{rbac.PermContentManage, rbac.PermSupportKnowledgeRead}, s.handleAdminKnowledge))
	s.mux.HandleFunc("POST /staff/v1/admin/content/knowledge",
		staff(rbac.PermContentManage, s.requireStepUp(s.handleCreateKB)))
	s.mux.HandleFunc("POST /staff/v1/admin/content/knowledge/{id}/status",
		staff(rbac.PermContentManage, s.requireStepUp(s.handleKBStatus)))
	s.mux.HandleFunc("GET /staff/v1/admin/incidents",
		anyOf([]rbac.Permission{rbac.PermIncidentManage, rbac.PermMonitoringRead}, s.handleAdminIncidents))
	s.mux.HandleFunc("POST /staff/v1/admin/incidents",
		staff(rbac.PermIncidentManage, s.requireStepUp(s.handleCreateIncident)))
	s.mux.HandleFunc("POST /staff/v1/admin/incidents/{id}/status",
		staff(rbac.PermIncidentManage, s.requireStepUp(s.handleIncidentStatus)))
	s.mux.HandleFunc("GET /staff/v1/admin/blacklist",
		anyOf([]rbac.Permission{rbac.PermBlacklistPropose, rbac.PermBlacklistApprove}, s.handleAdminBlacklist))
	s.mux.HandleFunc("POST /staff/v1/admin/blacklist",
		staff(rbac.PermBlacklistPropose, s.requireStepUp(s.handleProposeBlacklist)))
	s.mux.HandleFunc("POST /staff/v1/admin/blacklist/{id}/review",
		staff(rbac.PermBlacklistApprove, s.requireStepUp(s.handleReviewBlacklist)))
	s.mux.HandleFunc("POST /staff/v1/admin/blacklist/{id}/revoke",
		staff(rbac.PermBlacklistApprove, s.requireStepUp(s.handleRevokeBlacklist)))
	s.mux.HandleFunc("GET /staff/v1/admin/verification-queue",
		staff(rbac.PermVerificationRead, s.handleVerificationQueue))
	s.mux.HandleFunc("GET /staff/v1/admin/verification-cases/{id}",
		staff(rbac.PermVerificationRead, s.handleVerificationCase))
	s.mux.HandleFunc("POST /staff/v1/admin/verification-queue/{id}/status",
		staff(rbac.PermVerificationReview, s.requireStepUp(s.handleVerificationStatus)))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/journals",
		staff(rbac.PermFinanceRead, s.handleAdminJournals))
	s.mux.HandleFunc("GET /staff/v1/admin/reports",
		anyOf([]rbac.Permission{rbac.PermFinanceRead, rbac.PermAuditRead}, s.handleAdminReport))
	s.mux.HandleFunc("GET /staff/v1/admin/monitoring",
		staff(rbac.PermMonitoringRead, s.handleAdminMonitoring))
	s.mux.HandleFunc("POST /staff/v1/admin/monitoring/alerts/{rule_id}/acknowledge",
		staff(rbac.PermMonitoringRead, s.requireStepUp(s.handleAcknowledgeAlert)))
	s.mux.HandleFunc("GET /staff/v1/admin/webhooks",
		staff(rbac.PermWebhooksRead, s.handleAdminWebhooks))
	s.mux.HandleFunc("POST /staff/v1/admin/webhooks/{event_id}/retry",
		staff(rbac.PermWebhooksManage, s.requireStepUp(s.handleWebhookRetry)))
	s.mux.HandleFunc("POST /staff/v1/admin/webhooks/quarantine/release",
		staff(rbac.PermWebhooksManage, s.requireStepUp(s.handleQuarantineRelease)))
	s.mux.HandleFunc("GET /staff/v1/admin/custody-health",
		staff(rbac.PermCustodyRead, s.handleAdminCustodyHealth))
	s.mux.HandleFunc("GET /staff/v1/admin/gas",
		staff(rbac.PermCustodyRead, s.handleAdminGas))
	s.mux.HandleFunc("GET /staff/v1/admin/policies",
		anyOf([]rbac.Permission{rbac.PermPolicyPropose, rbac.PermPolicyApprove, rbac.PermFinanceRead}, s.handleAdminPolicies))
	s.mux.HandleFunc("POST /staff/v1/admin/policies",
		staff(rbac.PermPolicyPropose, s.requireStepUp(s.handleProposePolicy)))
	s.mux.HandleFunc("POST /staff/v1/admin/policies/{id}/review",
		staff(rbac.PermPolicyApprove, s.requireStepUp(s.handleReviewPolicy)))
}

func (s *Server) coverageError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, coverage.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, coverage.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "maker cannot review own proposal")
	case errors.Is(err, coverage.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, coverage.ErrState):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	default:
		s.log.Error("coverage handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

type coverageBody struct {
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Locale      string            `json:"locale"`
	Status      string            `json:"status"`
	Slug        string            `json:"slug"`
	Severity    string            `json:"severity"`
	SubjectType string            `json:"subject_type"`
	Subject     string            `json:"subject"`
	Reason      string            `json:"reason"`
	Approve     bool              `json:"approve"`
	Document    string            `json:"document_type"`
	Reference   string            `json:"reference"`
	Note        string            `json:"note"`
	Priority    string            `json:"priority"`
	Network     string            `json:"network"`
	Category    string            `json:"category"`
	FirstResp   int               `json:"first_response_minutes"`
	Resolution  int               `json:"resolution_minutes"`
	Key         string            `json:"key"`
	Value       string            `json:"value"`
	DisplayName string            `json:"display_name"`
	Data        map[string]string `json:"data"`
}

// --- Public ---

func (s *Server) handlePublicHelp(w http.ResponseWriter, r *http.Request) {
	locale, ok := requireQueryLocale(w, r, s.cfg.DefaultLocale)
	if !ok {
		return
	}
	articles, err := s.coverage.PublicKB(r.Context(), locale)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"articles": articles,
		"note": "published knowledge-base articles only; empty means none published, nothing seeded"})
}

func (s *Server) handlePublicHelpArticle(w http.ResponseWriter, r *http.Request) {
	locale, ok := requireQueryLocale(w, r, s.cfg.DefaultLocale)
	if !ok {
		return
	}
	articles, err := s.coverage.PublicKB(r.Context(), locale)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	for _, a := range articles {
		if a.ID == r.PathValue("id") || a.Data["slug"] == r.PathValue("id") {
			writeJSON(w, http.StatusOK, map[string]any{"article": a})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "article not found")
}

func (s *Server) handlePublicIncidents(w http.ResponseWriter, r *http.Request) {
	records, err := s.coverage.List(r.Context(), coverage.KindIncident, "", "")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	active := []coverage.Record{}
	for _, rec := range records {
		if rec.Status != "resolved" {
			active = append(active, rec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": records, "active": active,
		"trade_ready": false, "launch_gates": "blocked", "pilot_decision": "no_go"})
}

func (s *Server) handlePublicCoverage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"trader": map[string]any{"implemented": 38, "partial": 1, "pending": 1, "total": 40},
		"admin":  map[string]any{"implemented": 34, "partial": 1, "pending": 0, "total": 35},
		"cs":     map[string]any{"implemented": 16, "partial": 0, "pending": 0, "total": 16},
		"public": map[string]any{"implemented": 35, "partial": 5, "pending": 0, "total": 40},
		"remaining": map[string]string{
			"trader.verification":      "records only; KYC provider/legal decision undecided",
			"trader.reserve-inclusion": "requires custody reserve evidence (external)",
			"admin.verification-queue": "records only; KYC provider/legal decision undecided",
			"public.terms":             "draft only; legal approval blocked",
			"public.privacy":           "draft only; legal approval blocked",
			"public.risk-disclosure":   "draft only; legal approval blocked",
			"public.reserves":          "no custody reserve evidence (external gate)",
			"public.download":          "no native release published",
		},
		"launch_gates": "blocked", "pilot_decision": "no_go", "trade_ready": false,
	})
}

// --- Trader detail views ---

func (s *Server) handleOpenOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := s.ownOrdersAll(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	open := []*trading.Order{}
	for _, o := range orders {
		if o.Status.Resting() || o.Status == trading.OrderPendingTrigger {
			open = append(open, o)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": open})
}

func (s *Server) handleCopyDetail(w http.ResponseWriter, r *http.Request) {
	sub, err := s.strategy.SubscriptionByID(r.Context(), authFrom(r).Account.UID, r.PathValue("id"))
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	val, _ := s.strategy.Valuation(r.Context(), sub)
	execs, _ := s.strategy.Executions(r.Context(), authFrom(r).Account.UID)
	own := []any{}
	for _, e := range execs {
		if e.SubscriptionID == sub.ID {
			own = append(own, e)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"subscription": sub, "valuation": val, "executions": own})
}

func (s *Server) handleLeaderDashboard(w http.ResponseWriter, r *http.Request) {
	leader, ok := s.ownLeader(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"leader": nil,
			"note": "no leader application; performance unavailable, never estimated"})
		return
	}
	stats, err := s.strategy.LeaderStats(r.Context(), leader.ID)
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"leader": leader, "stats": stats})
}

func (s *Server) handleDCADetail(w http.ResponseWriter, r *http.Request) {
	plan, err := s.strategy.DCAPlanByID(r.Context(), authFrom(r).Account.UID, r.PathValue("id"))
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	runs, _ := s.strategy.DCARuns(r.Context(), authFrom(r).Account.UID)
	own := []any{}
	for _, run := range runs {
		if run.PlanID == plan.ID {
			own = append(own, run)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan, "runs": own})
}

// --- Verification (records only) ---

func (s *Server) handleOwnVerification(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	cases, err := s.coverage.List(r.Context(), coverage.KindVerification, ac.Account.UID, "")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account_status": ac.Account.Status, "email_verified": ac.Account.EmailVerifiedAt != nil,
		"kyc_decision": "undecided", "provider": "unavailable", "cases": cases,
		"note": "records only; no KYC provider or legal decision exists, nothing here verifies identity",
	})
}

func (s *Server) handleCreateVerificationCase(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindVerification, OwnerUID: ac.Account.UID, Status: "submitted",
		CreatedBy: ac.Account.UID,
		Data: map[string]string{"document_type": body.Document, "reference": body.Reference,
			"kyc_decision": "undecided", "provider": "unavailable"},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"case": rec, "kyc_decision": "undecided"})
}

// --- Internal transfers (sandbox only) ---

type transferBody struct {
	ToUID          string `json:"to_uid"`
	AssetID        string `json:"asset_id"`
	Amount         string `json:"amount"` // decimal string in asset units
	IdempotencyKey string `json:"idempotency_key"`
}

func (s *Server) handleListTransfers(w http.ResponseWriter, r *http.Request) {
	uid := authFrom(r).Account.UID
	sent, err := s.coverage.List(r.Context(), coverage.KindTransfer, uid, "")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	all, _ := s.coverage.List(r.Context(), coverage.KindTransfer, "", "")
	received := []coverage.Record{}
	for _, rec := range all {
		if rec.Data["to_uid"] == uid || rec.Data["to_uid"] == authFrom(r).Account.PublicUID {
			received = append(received, rec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": sent, "received": received,
		"enabled": s.cfg.Env == config.EnvSandbox &&
			s.coverage.EffectivePolicy(r.Context(), "internal_transfers_enabled", "true") == "true",
		"fee": "0", "note": "sandbox internal ledger transfers only; no external payout"})
}

func (s *Server) handleCreateTransfer(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Env != config.EnvSandbox {
		writeError(w, idFrom(r), http.StatusConflict, "transfers_disabled",
			"internal transfers are sandbox-only")
		return
	}
	if s.coverage.EffectivePolicy(r.Context(), "internal_transfers_enabled", "true") != "true" {
		writeError(w, idFrom(r), http.StatusConflict, "transfers_disabled",
			"internal transfers disabled by approved policy")
		return
	}
	if !s.verifiedGate(w, r) {
		return
	}
	var body transferBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	if body.ToUID == "" || body.ToUID == ac.Account.UID || body.ToUID == ac.Account.PublicUID || body.IdempotencyKey == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"to_uid (not self) and idempotency_key required")
		return
	}
	asset, ok := assets.Lookup(strings.ToUpper(body.AssetID))
	if !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown asset")
		return
	}
	amtBig, err := assets.ParseDecimal(body.Amount, asset.Decimals)
	if err != nil || amtBig.Sign() <= 0 {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "amount must be a positive exact decimal")
		return
	}
	amount, err := ledger.FromBig(amtBig)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	recipient, err := s.resolveCustomerUID(r.Context(), body.ToUID)
	if err != nil || recipient.Status != "active" || recipient.EmailVerifiedAt == nil {
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "recipient_not_active",
			"recipient must be a verified active customer")
		return
	}
	for _, chk := range []struct{ typ, subj string }{
		{"user", ac.Account.UID}, {"email", ac.Account.Email},
		{"user", recipient.UID}, {"email", recipient.Email},
	} {
		blocked, err := s.coverage.Blacklisted(r.Context(), chk.typ, chk.subj)
		if err != nil {
			s.coverageError(w, r, err)
			return
		}
		if blocked {
			writeError(w, idFrom(r), http.StatusForbidden, "blacklisted", "transfer blocked by manual blacklist case")
			return
		}
	}
	actor := identity.Principal{ID: "svc_internal_transfer", Realm: identity.RealmService}
	journal, replayed, err := s.ledger.Transfer(r.Context(), actor, ac.Account.UID, recipient.UID,
		asset.ID, amount, ledger.Zero(), "internal-transfer:"+ac.Account.UID+":"+body.IdempotencyKey)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	recID := "itr_" + coverage.SHA256Hex([]byte(ac.Account.UID + "|" + body.IdempotencyKey))[:24]
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		ID: recID, Kind: coverage.KindTransfer, OwnerUID: ac.Account.UID, Status: "completed",
		CreatedBy: ac.Account.UID,
		Data: map[string]string{"to_uid": recipient.PublicUID, "asset_id": asset.ID,
			"amount_atomic": amount.String(), "fee_atomic": "0", "journal_id": journal.ID},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	_, _ = s.account.Notify(r.Context(), recipient.UID, "balance_changed", journal.ID,
		"internal transfer received", "internal-transfer:"+journal.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"transfer": rec, "journal_id": journal.ID, "replayed": replayed})
}

// --- Account closure ---

func (s *Server) closureBlockers(ctx context.Context, uid string) ([]string, error) {
	blockers := []string{}
	balances, err := s.ledger.UserBalances(ctx, uid)
	if err != nil {
		return nil, err
	}
	for _, b := range balances {
		if b.Available.Sign() != 0 || b.Hold.Sign() != 0 {
			blockers = append(blockers, "nonzero_balance:"+b.AssetID)
		}
	}
	orders, err := s.ownOrdersAll(ctx, uid)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		if o.Status.Resting() || o.Status == trading.OrderPendingTrigger {
			blockers = append(blockers, "open_order:"+o.ID)
		}
	}
	subs, _ := s.strategy.Subscriptions(ctx, uid)
	for _, sub := range subs {
		if sub.State == "active" || sub.State == "paused" {
			blockers = append(blockers, "strategy_subscription:"+sub.ID)
		}
	}
	plans, _ := s.strategy.DCAPlans(ctx, uid)
	for _, plan := range plans {
		if plan.State == "active" || plan.State == "paused" {
			blockers = append(blockers, "dca_plan:"+plan.ID)
		}
	}
	wds, _ := s.withdrawals.ListOwn(ctx, uid)
	for _, wd := range wds {
		st := string(wd.Status)
		if st != "completed" && st != "failed" && st != "rejected" && st != "cancelled" && st != "canceled" {
			blockers = append(blockers, "pending_withdrawal:"+wd.ID)
		}
	}
	if blocked, _ := s.coverage.Blacklisted(ctx, "user", uid); blocked {
		blockers = append(blockers, "manual_blacklist_case")
	}
	sort.Strings(blockers)
	return blockers, nil
}

func (s *Server) handleClosureStatus(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	blockers, err := s.closureBlockers(r.Context(), ac.Account.UID)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	records, _ := s.coverage.List(r.Context(), coverage.KindClosure, ac.Account.UID, "")
	writeJSON(w, http.StatusOK, map[string]any{"account_status": ac.Account.Status,
		"eligible": len(blockers) == 0, "blockers": blockers, "requests": records,
		"note": "closure preserves ledger/audit records; data-retention legal decision remains external"})
}

func (s *Server) handleCloseAccount(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Confirm string `json:"confirm"`
		Reason  string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Confirm != "CLOSE" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "confirm must be CLOSE")
		return
	}
	reason := strings.TrimSpace(body.Reason)
	if len(reason) > 1000 {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "reason must be at most 1000 chars")
		return
	}
	ac := authFrom(r)
	blockers, err := s.closureBlockers(r.Context(), ac.Account.UID)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	status := "completed"
	if len(blockers) > 0 {
		status = "blocked"
	}
	data := map[string]string{"blockers": strings.Join(blockers, ",")}
	if reason != "" {
		data["reason"] = reason
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindClosure, OwnerUID: ac.Account.UID, Status: status,
		CreatedBy: ac.Account.UID, Data: data,
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	if len(blockers) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{"request": rec, "blockers": blockers})
		return
	}
	// Revoke API keys + sessions, then close. Records are preserved.
	if keys, err := s.account.ListAPIKeys(r.Context(), ac.Account.UID); err == nil {
		for _, k := range keys {
			if k.RevokedAt == nil {
				_ = s.account.RevokeAPIKey(r.Context(), ac.Account.UID, k.ID)
			}
		}
	}
	if err := s.auth.Store.UpdateStatus(r.Context(), identity.RealmCustomer, ac.Account.UID, "closed", nil); err != nil {
		s.authError(w, r, err)
		return
	}
	_ = s.auth.Store.RevokeSessionsForSubject(r.Context(), identity.RealmCustomer, ac.Account.UID, "", time.Now().UTC())
	_ = s.auth.Store.Audit(r.Context(), identity.RealmCustomer, ac.Account.UID, "account.closed", rec.ID, idFrom(r))
	writeJSON(w, http.StatusOK, map[string]any{"request": rec, "status": "closed", "sessions_revoked": true})
}

// --- Ticket attachments (quarantined) ---

var attachmentTypes = map[string]bool{
	"text/plain": true, "image/png": true, "image/jpeg": true,
	"image/webp": true, "application/pdf": true,
}

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request, ticketID, uploader string) {
	if s.coverage.EffectivePolicy(r.Context(), "ticket_attachments_enabled", "true") != "true" {
		writeError(w, idFrom(r), http.StatusConflict, "attachments_disabled",
			"ticket attachments disabled by approved policy")
		return
	}
	maxBytes, _ := strconv.Atoi(s.coverage.EffectivePolicy(r.Context(), "attachment_max_bytes", "1048576"))
	r.Body = http.MaxBytesReader(w, r.Body, int64(maxBytes)+64*1024)
	if err := r.ParseMultipartForm(int64(maxBytes)); err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "multipart file required within size limit")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "file field required")
		return
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, int64(maxBytes)+1))
	if err != nil || len(content) == 0 || len(content) > maxBytes {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "file empty or too large")
		return
	}
	contentType := http.DetectContentType(content)
	if i := strings.Index(contentType, ";"); i >= 0 {
		contentType = contentType[:i]
	}
	if !attachmentTypes[contentType] {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"only text/plain, png, jpeg, webp or pdf attachments")
		return
	}
	filename := filepath.Base(header.Filename)
	if filename == "." || filename == "/" || len(filename) > 120 {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "invalid filename")
		return
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindAttachment, OwnerUID: uploader, Status: "quarantined",
		CreatedBy: uploader, Content: content,
		Data: map[string]string{"ticket_id": ticketID, "filename": filename,
			"content_type": contentType, "size_bytes": strconv.Itoa(len(content)),
			"sha256": coverage.SHA256Hex(content), "malware_scan": "unavailable"},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"attachment": coverage.AttachmentMeta(rec),
		"malware_scan": "unavailable", "download": "quarantined_until_scanner_configured"})
}

func (s *Server) listAttachments(w http.ResponseWriter, r *http.Request, ticketID string) {
	all, err := s.coverage.List(r.Context(), coverage.KindAttachment, "", "")
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	out := []coverage.Record{}
	for _, rec := range all {
		if rec.Data["ticket_id"] == ticketID {
			out = append(out, coverage.AttachmentMeta(rec))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachments": out, "malware_scan": "unavailable"})
}

func (s *Server) handleCustomerAttachments(w http.ResponseWriter, r *http.Request) {
	if _, _, err := s.support.CustomerTicket(r.Context(), authFrom(r).Account.UID, r.PathValue("id")); err != nil {
		s.supportError(w, r, err)
		return
	}
	s.listAttachments(w, r, r.PathValue("id"))
}

func (s *Server) handleCustomerUploadAttachment(w http.ResponseWriter, r *http.Request) {
	if _, _, err := s.support.CustomerTicket(r.Context(), authFrom(r).Account.UID, r.PathValue("id")); err != nil {
		s.supportError(w, r, err)
		return
	}
	s.uploadAttachment(w, r, r.PathValue("id"), authFrom(r).Account.UID)
}

func (s *Server) handleCSAttachments(w http.ResponseWriter, r *http.Request) {
	if _, _, err := s.support.StaffTicket(r.Context(), r.PathValue("id")); err != nil {
		s.supportError(w, r, err)
		return
	}
	s.listAttachments(w, r, r.PathValue("id"))
}

func (s *Server) handleCSUploadAttachment(w http.ResponseWriter, r *http.Request) {
	if _, _, err := s.support.StaffTicket(r.Context(), r.PathValue("id")); err != nil {
		s.supportError(w, r, err)
		return
	}
	s.uploadAttachment(w, r, r.PathValue("id"), authFrom(r).Account.UID)
}

func (s *Server) handleAttachmentDownload(w http.ResponseWriter, r *http.Request) {
	// Quarantine: content is never served while malware scanning is
	// unavailable. Metadata + hash remain available on list endpoints.
	w.Header().Set("X-Velix-Malware-Scan", "unavailable")
	writeError(w, idFrom(r), http.StatusConflict, "attachment_quarantined",
		"attachment download quarantined: malware scanning unavailable")
}

// --- Knowledge base ---

func (s *Server) handleCSKnowledge(w http.ResponseWriter, r *http.Request) {
	records, err := s.coverage.List(r.Context(), coverage.KindKB, "", r.URL.Query().Get("status"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"articles": records})
}

func (s *Server) handleAdminKnowledge(w http.ResponseWriter, r *http.Request) {
	s.handleCSKnowledge(w, r)
}

func (s *Server) handleCreateKB(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	status := body.Status
	if status == "" {
		status = "draft"
	}
	slug := strings.ToLower(strings.TrimSpace(body.Slug))
	category := strings.ToLower(strings.TrimSpace(body.Category))
	if category == "" {
		category = "general"
	}
	if !support.ValidAnnouncementCategory(category) {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown category")
		return
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindKB, Status: status, Title: body.Title, Body: body.Body,
		Locale: body.Locale, CreatedBy: authFrom(r).Account.UID,
		Data: map[string]string{"slug": slug, "category": category},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "content.knowledge.create", rec.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"article": rec})
}

func (s *Server) handleKBStatus(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.UpdateStatus(r.Context(), coverage.KindKB, r.PathValue("id"),
		body.Status, authFrom(r).Account.UID, nil)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "content.knowledge.status", rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"article": rec})
}

// --- CS SLA + profile ---

func (s *Server) handleCSSLA(w http.ResponseWriter, r *http.Request) {
	policies, err := s.coverage.SLAPolicies(r.Context())
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	tickets, err := s.support.Queue(r.Context(), "", "", "", 500)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	now := time.Now().UTC()
	type breach struct {
		TicketID string `json:"ticket_id"`
		Priority string `json:"priority"`
		Kind     string `json:"kind"` // first_response | resolution
		AgeMin   int    `json:"age_minutes"`
		Target   int    `json:"target_minutes"`
	}
	breaches := []breach{}
	evaluated, noPolicy := 0, 0
	var firstRespSecs, resolutionSecs []float64
	medianByPriority := map[string]map[string]any{}
	frByPrio, resByPrio := map[string][]float64{}, map[string][]float64{}
	for _, t := range tickets {
		if t.FirstReplyAt != nil {
			d := t.FirstReplyAt.Sub(t.CreatedAt).Seconds()
			firstRespSecs = append(firstRespSecs, d)
			frByPrio[t.Priority] = append(frByPrio[t.Priority], d)
		}
		if t.ResolvedAt != nil {
			d := t.ResolvedAt.Sub(t.CreatedAt).Seconds()
			resolutionSecs = append(resolutionSecs, d)
			resByPrio[t.Priority] = append(resByPrio[t.Priority], d)
		}
	}
	median := func(xs []float64) *float64 {
		if len(xs) == 0 {
			return nil
		}
		sort.Float64s(xs)
		m := xs[len(xs)/2]
		if len(xs)%2 == 0 {
			m = (xs[len(xs)/2-1] + m) / 2
		}
		return &m
	}
	for prio := range frByPrio {
		medianByPriority[prio] = map[string]any{
			"median_first_response_seconds": median(frByPrio[prio]),
			"first_response_count":          len(frByPrio[prio]),
		}
	}
	for prio := range resByPrio {
		if medianByPriority[prio] == nil {
			medianByPriority[prio] = map[string]any{}
		}
		medianByPriority[prio]["median_resolution_seconds"] = median(resByPrio[prio])
		medianByPriority[prio]["resolution_count"] = len(resByPrio[prio])
	}
	for _, d := range slaBreachDetails(tickets, policies, now) {
		breaches = append(breaches, breach{d.Ticket.ID, d.Ticket.Priority, d.Kind, d.AgeMin, d.Target})
	}
	for _, t := range tickets {
		if t.Status == support.StatusResolved || t.Status == support.StatusClosed {
			continue
		}
		if _, ok := policies[t.Priority]; !ok {
			noPolicy++
			continue
		}
		evaluated++
	}
	policyList := []coverage.Record{}
	for _, p := range policies {
		policyList = append(policyList, p)
	}
	sort.Slice(policyList, func(i, j int) bool { return policyList[i].Data["priority"] < policyList[j].Data["priority"] })
	writeJSON(w, http.StatusOK, map[string]any{"policies": policyList, "breaches": breaches,
		"evaluated_open_tickets": evaluated, "open_without_policy": noPolicy,
		"median_first_response_seconds": median(firstRespSecs),
		"first_response_count":          len(firstRespSecs),
		"median_resolution_seconds":     median(resolutionSecs),
		"resolution_count":              len(resolutionSecs),
		"medians_by_priority":           medianByPriority,
		"note":                          "breaches computed from real tickets and operator-set targets; no policy = not evaluated, never assumed"})
}

// slaBreachDetail is one breached SLA target on an open ticket, computed
// from real tickets and operator-set policies; tickets without a policy
// are never evaluated, never assumed.
type slaBreachDetail struct {
	Ticket                 support.Ticket
	Kind                   string // first_response | resolution
	AgeMin                 int
	Target                 int
	FirstResponseTargetMin int
	ResolutionTargetMin    int
}

func slaBreachDetails(tickets []support.Ticket, policies map[string]coverage.Record, now time.Time) []slaBreachDetail {
	out := []slaBreachDetail{}
	for _, t := range tickets {
		if t.Status == support.StatusResolved || t.Status == support.StatusClosed {
			continue
		}
		pol, ok := policies[t.Priority]
		if !ok {
			continue
		}
		age := int(now.Sub(t.CreatedAt).Minutes())
		frTarget, _ := strconv.Atoi(pol.Data["first_response_minutes"])
		resTarget, _ := strconv.Atoi(pol.Data["resolution_minutes"])
		if t.FirstReplyAt == nil && age > frTarget {
			out = append(out, slaBreachDetail{t, "first_response", age, frTarget, frTarget, resTarget})
		}
		if age > resTarget {
			out = append(out, slaBreachDetail{t, "resolution", age, resTarget, frTarget, resTarget})
		}
	}
	return out
}

// handleCSSLABreaches is the SLA drilldown: breaching tickets with their
// full ticket record plus SLA fields, or an honest empty list.
func (s *Server) handleCSSLABreaches(w http.ResponseWriter, r *http.Request) {
	policies, err := s.coverage.SLAPolicies(r.Context())
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	tickets, err := s.support.Queue(r.Context(), "", "", "", 500)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	details := slaBreachDetails(tickets, policies, time.Now().UTC())
	out := []map[string]any{}
	for _, d := range details {
		out = append(out, map[string]any{
			"ticket": d.Ticket, "breached_kind": d.Kind,
			"age_minutes": d.AgeMin, "target_minutes": d.Target,
			"first_response_target_minutes": d.FirstResponseTargetMin,
			"resolution_target_minutes":     d.ResolutionTargetMin,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"breaches": out})
}

func (s *Server) handleCreateSLAPolicy(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindSLAPolicy, Status: "active", CreatedBy: authFrom(r).Account.UID,
		Data: map[string]string{"priority": body.Priority,
			"first_response_minutes": strconv.Itoa(body.FirstResp),
			"resolution_minutes":     strconv.Itoa(body.Resolution)},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "support.sla.policy", rec.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"policy": rec})
}

func (s *Server) handleCSProfile(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	sessions, _ := s.auth.Store.ListSessions(r.Context(), identity.RealmStaff, ac.Account.UID)
	active := 0
	for _, sess := range sessions {
		if sess.Active(time.Now().UTC()) {
			active++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": accountView(ac.Account),
		"active_sessions": active, "display_name": ac.Account.Email})
}

func (s *Server) handleCSProfileUpdate(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	if body.Locale != "" {
		if err := s.auth.Store.UpdateLocale(r.Context(), identity.RealmStaff, ac.Account.UID, body.Locale); err != nil {
			s.authError(w, r, err)
			return
		}
		ac.Account.Locale = body.Locale
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": accountView(ac.Account)})
}

// --- Admin incidents/blacklist/verification ---

func (s *Server) handleAdminIncidents(w http.ResponseWriter, r *http.Request) {
	records, err := s.coverage.List(r.Context(), coverage.KindIncident, "", r.URL.Query().Get("status"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"incidents": records})
}

func (s *Server) handleCreateIncident(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	status := body.Status
	if status == "" {
		status = "investigating"
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindIncident, Status: status, Title: body.Title, Body: body.Body,
		CreatedBy: authFrom(r).Account.UID, Data: map[string]string{"severity": body.Severity},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.incident.create", rec.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"incident": rec})
}

func (s *Server) handleIncidentStatus(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.UpdateStatus(r.Context(), coverage.KindIncident, r.PathValue("id"),
		body.Status, authFrom(r).Account.UID, map[string]string{"note": body.Note})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.incident.status", rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"incident": rec})
}

func (s *Server) handleAdminBlacklist(w http.ResponseWriter, r *http.Request) {
	records, err := s.coverage.List(r.Context(), coverage.KindBlacklist, "", r.URL.Query().Get("status"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blacklist": records,
		"note": "manual cases only, maker-checker; enforced on customer login, internal transfers and withdrawal requests"})
}

func (s *Server) handleProposeBlacklist(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	network := strings.ToLower(strings.TrimSpace(body.Network))
	data := map[string]string{"subject_type": body.SubjectType, "subject": body.Subject, "reason": body.Reason}
	if network != "" {
		known := false
		for _, v := range assets.Variants() {
			if v.Network == network {
				known = true
				break
			}
		}
		if !known {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown network")
			return
		}
		data["network"] = network
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindBlacklist, Status: "proposed", CreatedBy: authFrom(r).Account.UID,
		Data: data,
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.blacklist.propose", rec.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"blacklist": rec})
}

func (s *Server) handleReviewBlacklist(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.Review(r.Context(), coverage.KindBlacklist, r.PathValue("id"),
		authFrom(r).Account.UID, body.Approve)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.blacklist.review", rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"blacklist": rec})
}

func (s *Server) handleRevokeBlacklist(w http.ResponseWriter, r *http.Request) {
	rec, err := s.coverage.Get(r.Context(), coverage.KindBlacklist, r.PathValue("id"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	if rec.Status != "active" {
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", "only active blacklist entries can be revoked")
		return
	}
	rec, err = s.coverage.UpdateStatus(r.Context(), coverage.KindBlacklist, rec.ID,
		"revoked", authFrom(r).Account.UID, nil)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.blacklist.revoke", rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"blacklist": rec})
}

func (s *Server) handleVerificationQueue(w http.ResponseWriter, r *http.Request) {
	cases, err := s.coverage.List(r.Context(), coverage.KindVerification, "", r.URL.Query().Get("status"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	customers, _ := s.auth.Store.ListAccounts(r.Context(), identity.RealmCustomer, 10000)
	byStatus := map[string]int{}
	for _, c := range customers {
		byStatus[c.Status]++
	}
	writeJSON(w, http.StatusOK, map[string]any{"cases": cases, "customers_by_status": byStatus,
		"kyc_decision": "undecided", "provider": "unavailable",
		"note": "records-only queue; reviewing a case never verifies identity"})
}

// handleVerificationCase returns one verification case by id (V21,
// admin verification-queue open-case). Same permission as the queue
// read; records-only, KYC undecided — reading a case never verifies
// identity.
func (s *Server) handleVerificationCase(w http.ResponseWriter, r *http.Request) {
	rec, err := s.coverage.Get(r.Context(), coverage.KindVerification, r.PathValue("id"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"case": rec, "kyc_decision": "undecided",
		"provider": "unavailable",
		"note":     "records-only; reviewing a case never verifies identity"})
}

func (s *Server) handleVerificationStatus(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.UpdateStatus(r.Context(), coverage.KindVerification, r.PathValue("id"),
		body.Status, authFrom(r).Account.UID, map[string]string{"note": body.Note,
			"kyc_decision": "undecided", "provider": "unavailable"})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.verification.status", rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"case": rec, "kyc_decision": "undecided"})
}

// --- Admin journals/reports/monitoring/webhooks/custody/policies ---

// journalTotals is the exact per-asset debit/credit sum of a journal's
// lines (atomic strings, never float).
type journalTotal struct {
	AssetID      string `json:"asset_id"`
	DebitAtomic  string `json:"debit_atomic"`
	CreditAtomic string `json:"credit_atomic"`
	Decimals     int    `json:"decimals"`
}

type journalViewT struct {
	ledger.Journal
	Totals []journalTotal `json:"totals"`
}

func journalView(j ledger.Journal) journalViewT {
	byAsset := map[string]*journalTotal{}
	debit := map[string]ledger.Amount{}
	credit := map[string]ledger.Amount{}
	for _, l := range j.Lines {
		id := l.Account.AssetID
		if _, ok := byAsset[id]; !ok {
			a, _ := assets.Lookup(id)
			byAsset[id] = &journalTotal{AssetID: id, Decimals: a.Decimals}
			debit[id], credit[id] = ledger.Zero(), ledger.Zero()
		}
		if l.Side == ledger.Debit {
			debit[id] = debit[id].Add(l.Amount)
		} else {
			credit[id] = credit[id].Add(l.Amount)
		}
	}
	totals := []journalTotal{}
	for id, t := range byAsset {
		t.DebitAtomic, t.CreditAtomic = debit[id].String(), credit[id].String()
		totals = append(totals, *t)
	}
	sort.Slice(totals, func(i, k int) bool { return totals[i].AssetID < totals[k].AssetID })
	return journalViewT{Journal: j, Totals: totals}
}

func journalViews(js []ledger.Journal) []journalViewT {
	out := make([]journalViewT, 0, len(js))
	for _, j := range js {
		out = append(out, journalView(j))
	}
	return out
}

func (s *Server) handleAdminJournals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var journals []ledger.Journal
	var err error
	if owner := q.Get("owner_uid"); owner != "" {
		if acc, rerr := s.resolveCustomerUID(r.Context(), owner); rerr == nil {
			owner = acc.UID
		}
		journals, err = s.ledger.Store.ListJournals(r.Context(), owner, limitParam(r, 100))
	} else {
		journals, err = s.ledger.ListAllJournals(r.Context(), q.Get("operation"), limitParam(r, 100))
	}
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	if journals == nil {
		journals = []ledger.Journal{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"journals": journalViews(journals)})
}

func (s *Server) handleAdminReport(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("type")
	if kind == "" {
		kind = "operations"
	}
	format := r.URL.Query().Get("format")
	ctx := r.Context()
	report := map[string]any{"type": kind, "generated_at": time.Now().UTC(),
		"source": "real_local_stores", "trade_ready": false}
	switch kind {
	case "trial_balance":
		rows, err := s.ledger.TrialBalance(ctx)
		if err != nil {
			s.ledgerError(w, r, err)
			return
		}
		report["rows"] = rows
	case "reconciliation":
		rows, err := s.withdrawals.Reconcile(ctx)
		if err != nil {
			s.ledgerError(w, r, err)
			return
		}
		report["rows"] = rows
		report["note"] = "unknown without custody totals; never auto-adjusted"
	case "journals":
		journals, err := s.ledger.ListAllJournals(ctx, r.URL.Query().Get("operation"), limitParam(r, 200))
		if err != nil {
			s.ledgerError(w, r, err)
			return
		}
		byOp := map[string]int{}
		for _, j := range journals {
			byOp[j.Operation]++
		}
		report["journals_by_operation"] = byOp
		report["journals"] = journalViews(journals)
	case "operations":
		customers, _ := s.auth.Store.ListAccounts(ctx, identity.RealmCustomer, 10000)
		deps, _ := s.deposits.Store.ListAllDeposits(ctx, 10000)
		wds, _ := s.withdrawals.StaffList(ctx, "", 10000)
		tickets, _ := s.support.Queue(ctx, "", "", "", 500)
		report["customers"] = len(customers)
		report["deposits"] = len(deps)
		report["withdrawals"] = len(wds)
		report["tickets"] = len(tickets)
		report["markets"] = s.trading.Markets()
	default:
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"type must be operations|trial_balance|reconciliation|journals")
		return
	}
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=velix-report-"+kind+".csv")
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"key", "value"})
		keys := make([]string, 0, len(report))
		for k := range report {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			raw, _ := json.Marshal(report[k])
			_ = cw.Write([]string{k, string(raw)})
		}
		cw.Flush()
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleAdminMonitoring(w http.ResponseWriter, r *http.Request) {
	s.metrics.mu.Lock()
	requests := map[string]uint64{}
	for k, v := range s.metrics.requests {
		requests[k] = v
	}
	latency := map[string]any{}
	slow := []monitoring.SlowRoute{}
	for route, h := range s.metrics.latency {
		avg := 0.0
		if h.count > 0 {
			avg = h.sumMs / float64(h.count)
		}
		latency[route] = map[string]any{"count": h.count, "avg_ms": avg}
		slow = append(slow, monitoring.SlowRoute{Route: route, AvgMs: avg, Count: int64(h.count)})
	}
	s.metrics.mu.Unlock()
	db := s.storeKind
	if s.storeKind == "postgres" {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.auth.Store.Ping(ctx); err != nil {
			db = "unreachable"
		} else {
			db = "ok"
		}
	}
	incidents, _ := s.coverage.List(r.Context(), coverage.KindIncident, "", "")
	active := 0
	for _, rec := range incidents {
		if rec.Status != "resolved" {
			active++
		}
	}
	// Real per-day activity series (last 14 UTC days) from stored
	// timestamps only; empty days stay zero, nothing estimated.
	type activityDay struct {
		Date        string `json:"date"`
		Orders      int    `json:"orders"`
		Trades      int    `json:"trades"`
		Tickets     int    `json:"tickets"`
		Deposits    int    `json:"deposits"`
		Withdrawals int    `json:"withdrawals"`
	}
	series := make([]activityDay, 14)
	dayIndex := map[string]int{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for i := range series {
		d := today.AddDate(0, 0, i-13)
		series[i].Date = d.Format("2006-01-02")
		dayIndex[series[i].Date] = i
	}
	bump := func(t time.Time, kind int) {
		if i, ok := dayIndex[t.UTC().Format("2006-01-02")]; ok {
			switch kind {
			case 0:
				series[i].Orders++
			case 1:
				series[i].Trades++
			case 2:
				series[i].Tickets++
			case 3:
				series[i].Deposits++
			case 4:
				series[i].Withdrawals++
			}
		}
	}
	ctx := r.Context()
	for _, m := range s.trading.Markets() {
		orders, err := s.trading.Orders(ctx, m.Symbol, "")
		if err != nil {
			writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
			return
		}
		for _, o := range orders {
			bump(o.CreatedAt, 0)
		}
		trades, _, err := s.trading.RecentTrades(ctx, m.Symbol, 10000)
		if err != nil {
			writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
			return
		}
		for _, tr := range trades {
			bump(tr.CreatedAt, 1)
		}
	}
	tickets, err := s.support.Queue(ctx, "", "", "", 10000)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	for _, t := range tickets {
		bump(t.CreatedAt, 2)
	}
	deps, err := s.deposits.Store.ListAllDeposits(ctx, 10000)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	for _, d := range deps {
		bump(d.CreatedAt, 3)
	}
	wds, err := s.withdrawals.StaffList(ctx, "", 10000)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	for _, wd := range wds {
		bump(wd.CreatedAt, 4)
	}
	// V22: alert rules evaluated against the real data above (database
	// ping, unresolved incidents, failed custody events, recorded mean
	// latencies). No pager is wired; alerts are listed here and can be
	// acknowledged (durable, audited).
	failedWebhooks := 0
	if evs, err := s.deposits.Store.ListCustodyEvents(ctx, 10000); err == nil {
		for _, e := range evs {
			if e.Status == "failed" {
				failedWebhooks++
			}
		}
	}
	if evs, err := s.withdrawals.Store.PendingCustodyEvents(ctx, 10000); err == nil {
		for _, e := range evs {
			if e.Status == "failed" {
				failedWebhooks++
			}
		}
	}
	alerts := monitoring.Evaluate(monitoring.Snapshot{
		DatabaseOK: db == "ok" || db == "memory_dev_only",
		// The memory_dev_only storeKind reports "memory_dev_only" above;
		// a PostgreSQL ping failure reports "unreachable".
		ActiveIncidents: active, FailedWebhookEvents: failedWebhooks, SlowRoutes: slow,
	})
	if acks, err := s.monitoring.ListAcks(ctx); err == nil {
		for i := range alerts {
			if alerts[i].Firing {
				if ack, ok := acks[alerts[i].RuleID]; ok {
					alerts[i].AcknowledgedBy = ack.By
					at := ack.At
					alerts[i].AcknowledgedAt = &at
					alerts[i].AcknowledgeNote = ack.Note
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"environment": s.cfg.Env, "trade_ready": false, "database": db,
		"requests": requests, "latency": latency, "markets": s.trading.Markets(),
		"active_incidents": active, "launch_gates": "blocked", "pilot_decision": "no_go",
		"activity_series": series, "alerts": alerts,
		"note": "in-process metrics since start; activity from stored timestamps; no pager wired",
	})
}

// handleAcknowledgeAlert records a durable acknowledgement for one alert
// rule (firing or not — the ack is shown while the rule fires).
func (s *Server) handleAcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	ruleID := r.PathValue("rule_id")
	if !monitoring.ValidRuleID(ruleID) {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown alert rule")
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if r.ContentLength > 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	ac := authFrom(r)
	if err := s.monitoring.Acknowledge(r.Context(), ruleID, ac.Account.UID, req.Note); err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	s.auditStaff(r, "admin.monitoring.alert.acknowledge", ruleID)
	writeJSON(w, http.StatusOK, map[string]any{"rule_id": ruleID, "acknowledged_by": ac.Account.UID})
}

func (s *Server) handleAdminWebhooks(w http.ResponseWriter, r *http.Request) {
	events, err := s.deposits.Store.ListCustodyEvents(r.Context(), limitParam(r, 100))
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	inbox, err := s.ledger.ListInbox(r.Context(), limitParam(r, 100))
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"custody_events": events, "inbox": inbox,
		"note": "bodies never exposed; altered duplicates are quarantined"})
}

// handleWebhookRetry reprocesses one failed/pending custody event via
// canonical re-fetch (exactly-once keys unchanged). Processed/ignored
// events conflict; bodies are never exposed.
func (s *Server) handleWebhookRetry(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("event_id")
	// Dispatch by stored type: withdrawal/sweep events belong to the
	// withdrawals service, everything else to deposits. In PostgreSQL
	// both share custody_events; in memory each store holds its own.
	if ev, err := s.withdrawals.Store.CustodyEventByID(r.Context(), eventID); err == nil &&
		(strings.HasPrefix(ev.EventType, "withdrawal.") || strings.HasPrefix(ev.EventType, "sweep.")) {
		out, err := s.withdrawals.RetryEvent(r.Context(), eventID)
		if err != nil {
			s.webhookActionError(w, r, err)
			return
		}
		s.auditStaff(r, "admin.webhooks.retry", eventID)
		writeJSON(w, http.StatusOK, map[string]any{"event": map[string]any{
			"event_id": out.EventID, "event_type": out.EventType,
			"status": out.Status, "detail": out.Detail}})
		return
	}
	out, err := s.deposits.RetryEvent(r.Context(), eventID)
	if err != nil {
		// Memory mode: a withdrawal event lives only in the withdrawals
		// store, which the type check above already covered; a plain
		// not-found here is a real 404.
		s.webhookActionError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.webhooks.retry", eventID)
	writeJSON(w, http.StatusOK, map[string]any{"event": out})
}

func (s *Server) webhookActionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, deposits.ErrNotFound), errors.Is(err, withdrawals.ErrNotFound),
		errors.Is(err, ledger.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "event not found")
	case errors.Is(err, deposits.ErrState), errors.Is(err, withdrawals.ErrState),
		errors.Is(err, ledger.ErrAdjustmentState):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict",
			"event state does not allow this action (processed/ignored never reprocessed; quarantine already released)")
	case errors.Is(err, ledger.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	default:
		s.log.Error("webhook action", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

type quarantineReleaseBody struct {
	Provider string `json:"provider"`
	EventID  string `json:"event_id"`
	BodyHash string `json:"body_hash"`
	Reason   string `json:"reason"`
}

// handleQuarantineRelease discards one quarantined altered duplicate
// with an operator reason. The altered body is never processed and the
// original accepted event is untouched (canonical polling is recovery).
func (s *Server) handleQuarantineRelease(w http.ResponseWriter, r *http.Request) {
	var body quarantineReleaseBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.ledger.ReleaseQuarantine(r.Context(), body.Provider, body.EventID,
		body.BodyHash, authFrom(r).Account.UID, strings.TrimSpace(body.Reason))
	if err != nil {
		s.webhookActionError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.webhooks.quarantine_release", body.Provider+"/"+body.EventID)
	writeJSON(w, http.StatusOK, map[string]any{"inbox": rec,
		"note": "altered duplicate discarded, never processed; original accepted event untouched"})
}

func (s *Server) handleAdminCustodyHealth(w http.ResponseWriter, r *http.Request) {
	health := "not_configured"
	if s.cfg.CustodyEnabled {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.deposits.Custody.Health(ctx); err != nil {
			health = "unreachable_or_error"
		} else {
			health = "ok_sandbox"
		}
	}
	events, _ := s.deposits.Store.ListCustodyEvents(r.Context(), 500)
	byStatus := map[string]int{}
	for _, e := range events {
		byStatus[e.Status]++
	}
	recon, _ := s.withdrawals.Reconcile(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": "Custodium", "configured": s.cfg.CustodyEnabled, "health": health,
		"networks":                 s.deposits.NetworkStatuses(r.Context()),
		"custody_events_by_status": byStatus, "reconciliation": recon,
		"gas_station_status": "unknown",
		"note":               "sole custody provider; unknown is never green; no production signing",
	})
}

// gasNetwork is one native-network gas-station row. Native balances and
// top-ups are unknown/unavailable without deployed Custodium custody;
// thresholds and top-up amounts are operator policy only (maker-checker
// approved, nil until set) and are never treated as breached while the
// balance is unknown.
type gasNetwork struct {
	Network          string  `json:"network"`
	AssetID          string  `json:"asset_id"`
	Decimals         int     `json:"decimals"`
	DepositStatus    string  `json:"deposit_status"`
	WithdrawalStatus string  `json:"withdrawal_status"`
	NativeBalance    string  `json:"native_balance"`
	ThresholdAtomic  *string `json:"threshold_atomic"`
	TopupAtomic      *string `json:"topup_atomic"`
	TopUp            string  `json:"top_up"`
	GasStationStatus string  `json:"gas_station_status"`
}

func (s *Server) handleAdminGas(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	statuses := s.deposits.NetworkStatuses(ctx)
	byVariant := map[string]deposits.NetworkStatus{}
	for _, st := range statuses {
		byVariant[st.Network+":"+st.AssetID] = st
	}
	networks := []gasNetwork{}
	for _, v := range assets.Variants() {
		if v.Kind != "native" {
			continue
		}
		row := gasNetwork{
			Network: v.Network, AssetID: v.AssetID, Decimals: v.Decimals,
			DepositStatus: "disabled", WithdrawalStatus: "unavailable",
			NativeBalance: "unknown", TopUp: "unavailable", GasStationStatus: "unknown",
		}
		if st, ok := byVariant[v.Network+":"+v.AssetID]; ok {
			row.DepositStatus, row.WithdrawalStatus = st.DepositStatus, st.WithdrawalStatus
		}
		if v := s.coverage.EffectivePolicy(ctx, coverage.GasThresholdPrefix+v.Network, ""); v != "" {
			v := v
			row.ThresholdAtomic = &v
		}
		if v := s.coverage.EffectivePolicy(ctx, coverage.GasTopupPrefix+v.Network, ""); v != "" {
			v := v
			row.TopupAtomic = &v
		}
		networks = append(networks, row)
	}
	sort.Slice(networks, func(i, j int) bool { return networks[i].Network < networks[j].Network })
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": "Custodium", "configured": s.cfg.CustodyEnabled,
		"gas_station_status": "unknown", "networks": networks,
		"note": "native balances unknown without deployed custody; top-ups unavailable; " +
			"thresholds/top-up amounts are approved operator policy only, never treated as breached while the balance is unknown",
	})
}

func (s *Server) handleAdminPolicies(w http.ResponseWriter, r *http.Request) {
	records, err := s.coverage.List(r.Context(), coverage.KindPolicy, "", r.URL.Query().Get("status"))
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	effective := map[string]string{}
	for _, key := range []string{"internal_transfers_enabled", "ticket_attachments_enabled", "attachment_max_bytes"} {
		def := "true"
		if key == "attachment_max_bytes" {
			def = "1048576"
		}
		effective[key] = s.coverage.EffectivePolicy(r.Context(), key, def)
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": records, "effective": effective,
		"note": "maker-checker proposals; approved value is enforced by handlers"})
}

func (s *Server) handleProposePolicy(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.Create(r.Context(), coverage.Record{
		Kind: coverage.KindPolicy, Status: "proposed", CreatedBy: authFrom(r).Account.UID,
		Data: map[string]string{"key": body.Key, "value": body.Value, "reason": body.Reason},
	})
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.policy.propose", rec.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"policy": rec})
}

func (s *Server) handleReviewPolicy(w http.ResponseWriter, r *http.Request) {
	var body coverageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.coverage.Review(r.Context(), coverage.KindPolicy, r.PathValue("id"),
		authFrom(r).Account.UID, body.Approve)
	if err != nil {
		s.coverageError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.policy.review", rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"policy": rec,
		"effective": s.coverage.EffectivePolicy(r.Context(), rec.Data["key"], "")})
}
