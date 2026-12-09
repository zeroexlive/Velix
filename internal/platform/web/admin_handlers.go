package web

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/support"
	"github.com/zeroexlive/Velix/internal/trading"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

// Phase 7 admin surface: operations overview from real aggregates, user
// management (freeze/unfreeze, session revoke; no balance editing —
// adjustments stay maker-checker), market/asset/fee config reads with
// halt/resume, order/trade/deposit surveillance, staff/role management
// with separation of duties, audit search, risk limits and content.
// Default-deny RBAC on every route; sensitive actions need step-up and
// write audit events. Markets/deposits/withdrawals stay disabled by
// default; enabling remains operator config, never an admin click.
func (s *Server) registerAdminRoutes() {
	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	anyOf := func(perms []rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requireAnyPerm(perms, h))
	}
	s.mux.HandleFunc("GET /staff/v1/admin/overview",
		staff(rbac.PermAdminUserRead, s.handleAdminOverview))
	s.mux.HandleFunc("GET /staff/v1/admin/users/{uid}",
		staff(rbac.PermAdminUserRead, s.handleAdminUserDetail))
	s.mux.HandleFunc("POST /staff/v1/admin/users/{uid}/freeze",
		staff(rbac.PermUserRestrictApprove, s.requireStepUp(s.handleAdminFreezeUser)))
	s.mux.HandleFunc("POST /staff/v1/admin/users/{uid}/unfreeze",
		staff(rbac.PermUserRestrictApprove, s.requireStepUp(s.handleAdminUnfreezeUser)))
	s.mux.HandleFunc("POST /staff/v1/admin/users/{uid}/sessions/revoke",
		staff(rbac.PermUserRestrictApprove, s.requireStepUp(s.handleAdminRevokeUserSessions)))
	s.mux.HandleFunc("GET /staff/v1/admin/markets",
		anyOf([]rbac.Permission{rbac.PermAdminUserRead, rbac.PermMarketList}, s.handleAdminMarkets))
	s.mux.HandleFunc("POST /staff/v1/admin/markets",
		staff(rbac.PermMarketCreate, s.requireStepUp(s.handleAdminCreateMarket)))
	s.mux.HandleFunc("POST /staff/v1/admin/markets/{symbol}/halt",
		staff(rbac.PermMarketPauseEmergency, s.requireStepUp(s.handleAdminMarketHalt(true))))
	s.mux.HandleFunc("POST /staff/v1/admin/markets/{symbol}/resume",
		staff(rbac.PermEmergencyResumeApprove, s.requireStepUp(s.handleAdminMarketHalt(false))))
	s.mux.HandleFunc("GET /staff/v1/admin/assets",
		anyOf([]rbac.Permission{rbac.PermAdminUserRead, rbac.PermMarketList}, s.handleAdminAssets))
	s.mux.HandleFunc("GET /staff/v1/admin/fees",
		anyOf([]rbac.Permission{rbac.PermAdminUserRead, rbac.PermMarketList, rbac.PermFinanceRead}, s.handleAdminFees))
	s.mux.HandleFunc("GET /staff/v1/admin/orders",
		staff(rbac.PermFinanceRead, s.handleAdminOrders))
	s.mux.HandleFunc("GET /staff/v1/admin/trades",
		staff(rbac.PermFinanceRead, s.handleAdminTrades))
	s.mux.HandleFunc("GET /staff/v1/admin/deposits",
		staff(rbac.PermFinanceRead, s.handleAdminDeposits))
	s.mux.HandleFunc("GET /staff/v1/admin/deposits/{id}",
		staff(rbac.PermFinanceRead, s.handleAdminDeposit))
	s.mux.HandleFunc("GET /staff/v1/admin/copy/subscriptions/{id}",
		staff(rbac.PermStrategyManage, s.handleAdminCopySubscription))
	s.mux.HandleFunc("GET /staff/v1/admin/dca/plans/{id}",
		staff(rbac.PermStrategyManage, s.handleAdminDCAPlan))
	s.mux.HandleFunc("GET /staff/v1/admin/strategy-runs/{id}",
		staff(rbac.PermStrategyManage, s.handleAdminStrategyRun))
	s.mux.HandleFunc("GET /staff/v1/admin/staff",
		anyOf([]rbac.Permission{rbac.PermStaffProvision, rbac.PermAdminUserRead}, s.handleAdminStaffList))
	s.mux.HandleFunc("GET /staff/v1/admin/roles",
		staff(rbac.PermAdminUserRead, s.handleAdminRoles))
	s.mux.HandleFunc("POST /staff/v1/admin/roles",
		staff(rbac.PermStaffProvision, s.requireStepUp(s.handleAdminCreateRole)))
	s.mux.HandleFunc("PATCH /staff/v1/admin/roles/{name}",
		staff(rbac.PermStaffProvision, s.requireStepUp(s.handleAdminUpdateRole)))
	s.mux.HandleFunc("DELETE /staff/v1/admin/roles/{name}",
		staff(rbac.PermStaffProvision, s.requireStepUp(s.handleAdminDeleteRole)))
	s.mux.HandleFunc("GET /staff/v1/admin/users/{uid}/ledger",
		staff(rbac.PermAdminUserRead, s.handleAdminUserLedger))
	s.mux.HandleFunc("POST /staff/v1/admin/staff/{uid}/roles",
		staff(rbac.PermStaffProvision, s.requireStepUp(s.handleAdminSetStaffRoles)))
	s.mux.HandleFunc("GET /staff/v1/admin/audit",
		staff(rbac.PermAuditRead, s.handleAdminAudit))
	s.mux.HandleFunc("GET /staff/v1/admin/risk-limits",
		anyOf([]rbac.Permission{rbac.PermFinanceRead, rbac.PermPolicyPropose, rbac.PermPolicyApprove}, s.handleAdminRiskLimits))
	s.mux.HandleFunc("GET /staff/v1/admin/content/announcements",
		staff(rbac.PermContentManage, s.handleAdminAnnouncements))
	s.mux.HandleFunc("POST /staff/v1/admin/content/announcements",
		staff(rbac.PermContentManage, s.requireStepUp(s.handleAdminCreateAnnouncement)))
	s.mux.HandleFunc("POST /staff/v1/admin/content/announcements/{id}/status",
		staff(rbac.PermContentManage, s.requireStepUp(s.handleAdminAnnouncementStatus)))
	s.mux.HandleFunc("POST /staff/v1/admin/content/announcements/{id}/category",
		staff(rbac.PermContentManage, s.requireStepUp(s.handleAdminAnnouncementCategory)))
	s.mux.HandleFunc("GET /api/v1/public/announcements", s.handlePublicAnnouncements)
}

func (s *Server) requireAnyPerm(perms []rbac.Permission, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ac := authFrom(r)
		for _, perm := range perms {
			if s.authorize(ac.Account.Principal(), perm) {
				next(w, r)
				return
			}
		}
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	}
}

func (s *Server) auditStaff(r *http.Request, action, resource string) {
	ac := authFrom(r)
	_ = s.auth.Store.Audit(r.Context(), identity.RealmStaff, ac.Account.UID,
		action, resource, idFrom(r))
}

func countByStatus[T any](items []T, status func(T) string) map[string]int {
	out := map[string]int{}
	for _, it := range items {
		out[status(it)]++
	}
	return out
}

// handleAdminOverview aggregates real state only. Empty systems report
// honest zeros and unknown reconciliation; nothing is estimated.
func (s *Server) handleAdminOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	customers, err := s.auth.Store.ListAccounts(ctx, identity.RealmCustomer, 10000)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	staffAccs, err := s.auth.Store.ListAccounts(ctx, identity.RealmStaff, 10000)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	deps, err := s.deposits.Store.ListAllDeposits(ctx, 10000)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	wds, err := s.withdrawals.StaffList(ctx, "", 10000)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	orderCounts := map[string]int{}
	tradeCount := 0
	// Real per-day activity series (last 14 UTC days) from stored
	// timestamps only; empty days stay zero, nothing estimated.
	type activityDay struct {
		Date    string `json:"date"`
		Orders  int    `json:"orders"`
		Trades  int    `json:"trades"`
		Tickets int    `json:"tickets"`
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
			}
		}
	}
	for _, m := range s.trading.Markets() {
		orders, err := s.trading.Orders(ctx, m.Symbol, "")
		if err != nil {
			writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
			return
		}
		for status, n := range countByStatus(orders, func(o *trading.Order) string { return string(o.Status) }) {
			orderCounts[status] += n
		}
		for _, o := range orders {
			bump(o.CreatedAt, 0)
		}
		trades, _, err := s.trading.RecentTrades(ctx, m.Symbol, 10000)
		if err != nil {
			writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
			return
		}
		tradeCount += len(trades)
		for _, tr := range trades {
			bump(tr.CreatedAt, 1)
		}
	}
	recon, err := s.withdrawals.Reconcile(ctx)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	tickets, err := s.support.Queue(ctx, "", "", "", 10000)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	for _, t := range tickets {
		bump(t.CreatedAt, 2)
	}
	markets := s.trading.Markets()
	marketStates := make([]map[string]any, 0, len(markets))
	for _, m := range markets {
		marketStates = append(marketStates, map[string]any{
			"symbol": m.Symbol, "display": m.Display, "status": m.Status,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"environment": s.cfg.Env,
		"trade_ready": false,
		"users": map[string]any{
			"customers": len(customers),
			"by_status": countByStatus(customers, func(a auth.Account) string { return a.Status }),
			"staff":     len(staffAccs),
		},
		"orders_by_status":      orderCounts,
		"trades":                tradeCount,
		"deposits_by_status":    countByStatus(deps, func(d deposits.Deposit) string { return string(d.Status) }),
		"withdrawals_by_status": countByStatus(wds, func(wd withdrawals.Withdrawal) string { return string(wd.Status) }),
		"tickets_by_status":     countByStatus(tickets, func(t support.Ticket) string { return t.Status }),
		"activity_series":       series,
		"reconciliation":        recon,
		"markets":               marketStates,
		"components": map[string]string{
			"matching":    matchingStateOf(s),
			"withdrawals": withdrawalsStateOf(s),
			"custody":     custodyStateOf(s),
			"database":    s.storeKind,
		},
	})
}

func matchingStateOf(s *Server) string {
	if len(s.cfg.SandboxMarkets) > 0 {
		return "enabled_sandbox"
	}
	return "disabled"
}
func withdrawalsStateOf(s *Server) string {
	if len(s.cfg.WithdrawalNetworks) > 0 {
		return "enabled_sandbox"
	}
	return "disabled"
}
func custodyStateOf(s *Server) string {
	if s.cfg.CustodyEnabled {
		return "configured_sandbox"
	}
	return "not_configured"
}

func (s *Server) handleAdminUserDetail(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	acc, err := s.resolveCustomerUID(r.Context(), uid)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	uid = acc.UID // internal principal id for record lookups
	sessions, _ := s.auth.Store.ListSessions(r.Context(), identity.RealmCustomer, uid)
	active := 0
	now := time.Now().UTC()
	for _, sess := range sessions {
		if sess.Active(now) {
			active++
		}
	}
	balances, _ := s.ledger.UserBalances(r.Context(), uid)
	deps, _ := s.deposits.ListDeposits(r.Context(), uid)
	wds, _ := s.withdrawals.ListOwn(r.Context(), uid)
	tickets, _ := s.support.CustomerTickets(r.Context(), uid, 50)
	writeJSON(w, http.StatusOK, map[string]any{
		"customer":        accountView(acc),
		"active_sessions": active,
		"balances":        balances,
		"deposits":        len(deps),
		"withdrawals":     len(wds),
		"tickets":         len(tickets),
		"note":            "balances change only via maker-checker adjustments",
	})
}

// handleAdminUserLedger is the staff ledger view for one customer:
// read-only journals touching the user plus the transfer journals
// (operation "transfer") split out, so the View-ledger / View-transfers
// links on the user-detail page have a real destination. Balances are
// never edited here; adjustments stay maker-checker.
func (s *Server) handleAdminUserLedger(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	acc, err := s.resolveCustomerUID(r.Context(), uid)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	journals, err := s.ledger.Store.ListJournals(r.Context(), acc.UID, limitParam(r, 200))
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	if journals == nil {
		journals = []ledger.Journal{}
	}
	views := journalViews(journals)
	transfers := []journalViewT{}
	for _, v := range views {
		if v.Operation == "transfer" {
			transfers = append(transfers, v)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"customer":  accountView(acc),
		"journals":  views,
		"transfers": transfers,
	})
}

type reasonBody struct {
	Reason string `json:"reason"`
}

// handleAdminFreezeUser restricts the account, freezes withdrawals and
// revokes sessions. Reason + step-up + audit are mandatory.
func (s *Server) handleAdminFreezeUser(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	var req reasonBody
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "freeze reason required")
		return
	}
	acc, err := s.resolveCustomerUID(r.Context(), uid)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	uid = acc.UID
	ac := authFrom(r)
	if err := s.withdrawals.SetFreeze(r.Context(), ac.Account.Principal(), uid, req.Reason); err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if err := s.auth.Store.UpdateStatus(r.Context(), identity.RealmCustomer, uid, "restricted", nil); err != nil {
		s.authError(w, r, err)
		return
	}
	_ = s.auth.Store.RevokeSessionsForSubject(r.Context(), identity.RealmCustomer, uid, "", time.Now().UTC())
	s.auditStaff(r, "admin.user.freeze", uid)
	acc.Status = "restricted"
	writeJSON(w, http.StatusOK, map[string]any{"customer": accountView(acc), "status": "restricted"})
}

func (s *Server) handleAdminUnfreezeUser(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	var req reasonBody
	if !decodeJSON(w, r, &req) {
		return
	}
	acc, err := s.resolveCustomerUID(r.Context(), uid)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	uid = acc.UID
	ac := authFrom(r)
	if err := s.withdrawals.ClearFreeze(r.Context(), ac.Account.Principal(), uid); err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	status := "pending_verification"
	if acc.EmailVerifiedAt != nil {
		status = "active"
	}
	if err := s.auth.Store.UpdateStatus(r.Context(), identity.RealmCustomer, uid, status, nil); err != nil {
		s.authError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.user.unfreeze", uid)
	acc.Status = status
	writeJSON(w, http.StatusOK, map[string]any{"customer": accountView(acc), "status": status})
}

func (s *Server) handleAdminRevokeUserSessions(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	acc, err := s.resolveCustomerUID(r.Context(), uid)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	uid = acc.UID
	if err := s.auth.Store.RevokeSessionsForSubject(r.Context(), identity.RealmCustomer, uid, "", time.Now().UTC()); err != nil {
		s.authError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.user.sessions_revoke", uid)
	writeJSON(w, http.StatusOK, map[string]any{"status": "sessions_revoked"})
}

func (s *Server) handleAdminMarkets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"markets": s.trading.Markets(),
		"note":    "enabling is operator sandbox config; halt/resume only here",
	})
}

// allUpperAsset is an uppercase asset code (2-10 A-Z letters).
func allUpperAsset(s string) bool {
	if len(s) < 2 || len(s) > 10 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

// handleAdminCreateMarket creates a market in DISABLED status (V21).
// The symbol must be base+quote (e.g. BNBUSDT) over known canonical
// assets; tick/lot/min-notional are required positive atomic integers
// and must form an exact lot-tick notional (trading.Market.validate).
// Fees default to the existing market defaults (v1, 10/20 bps). The
// market is persisted via the trading store and restored by
// LoadMarkets, but it is never added to the sandbox-enabled set:
// enabling stays operator sandbox config, never an admin click.
func (s *Server) handleAdminCreateMarket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Symbol      string  `json:"symbol"`
		BaseAsset   string  `json:"base_asset"`
		QuoteAsset  string  `json:"quote_asset"`
		TickAtomic  string  `json:"tick_atomic"`
		LotAtomic   string  `json:"lot_atomic"`
		MinNotional string  `json:"min_notional_atomic"`
		FeeSchedule *string `json:"fee_schedule"`
		MakerFeeBps *int64  `json:"maker_fee_bps"`
		TakerFeeBps *int64  `json:"taker_fee_bps"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Symbol = strings.ToUpper(strings.TrimSpace(req.Symbol))
	req.BaseAsset = strings.ToUpper(strings.TrimSpace(req.BaseAsset))
	req.QuoteAsset = strings.ToUpper(strings.TrimSpace(req.QuoteAsset))
	if !allUpperAsset(req.BaseAsset) || !allUpperAsset(req.QuoteAsset) ||
		req.Symbol != req.BaseAsset+req.QuoteAsset {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"symbol must be base+quote of uppercase asset codes, e.g. BNBUSDT")
		return
	}
	if _, ok := assets.Lookup(req.BaseAsset); !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"unknown base asset "+req.BaseAsset)
		return
	}
	if _, ok := assets.Lookup(req.QuoteAsset); !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"unknown quote asset "+req.QuoteAsset)
		return
	}
	if req.TickAtomic == "" || req.LotAtomic == "" || req.MinNotional == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"tick_atomic, lot_atomic and min_notional_atomic are required")
		return
	}
	if _, err := s.trading.Market(req.Symbol); err == nil {
		writeError(w, idFrom(r), http.StatusConflict, "conflict",
			"market "+req.Symbol+" already exists")
		return
	}
	feeSchedule := trading.DefaultFeeSchedule
	if req.FeeSchedule != nil && *req.FeeSchedule != "" {
		feeSchedule = *req.FeeSchedule
	}
	makerBps, takerBps := trading.DefaultMakerFeeBps, trading.DefaultTakerFeeBps
	if req.MakerFeeBps != nil {
		makerBps = *req.MakerFeeBps
	}
	if req.TakerFeeBps != nil {
		takerBps = *req.TakerFeeBps
	}
	m, err := s.trading.CreateMarket(r.Context(), trading.Market{
		Symbol: req.Symbol, BaseAsset: req.BaseAsset, QuoteAsset: req.QuoteAsset,
		TickAtomic: req.TickAtomic, LotAtomic: req.LotAtomic,
		MinNotional: req.MinNotional, FeeSchedule: feeSchedule,
		MakerFeeBps: makerBps, TakerFeeBps: takerBps,
	})
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.market.create", m.Symbol)
	writeJSON(w, http.StatusCreated, map[string]any{"market": m})
}

// handleAdminCopySubscription returns one copy subscription by id
// (V21, read-only; the list handler stays the collection read).
func (s *Server) handleAdminCopySubscription(w http.ResponseWriter, r *http.Request) {
	subs, err := s.strategy.Subscriptions(r.Context(), "")
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	for _, sub := range subs {
		if sub.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, map[string]any{"subscription": sub})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "subscription not found")
}

// handleAdminDCAPlan returns one DCA plan by id (V21, read-only).
func (s *Server) handleAdminDCAPlan(w http.ResponseWriter, r *http.Request) {
	plans, err := s.strategy.DCAPlans(r.Context(), "")
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	for _, p := range plans {
		if p.ID == r.PathValue("id") {
			writeJSON(w, http.StatusOK, map[string]any{"plan": p})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "dca plan not found")
}

// handleAdminStrategyRun returns one strategy run by id (V21,
// read-only). "Strategy runs" are the two run record kinds the admin
// surfaces already count: DCA runs (handleAdminDCARuns) and copy
// executions (AdminOverview copy_executions). The kind is reported so
// callers can tell them apart; no run type is invented.
func (s *Server) handleAdminStrategyRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runs, err := s.strategy.DCARuns(r.Context(), "")
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	for _, run := range runs {
		if run.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"run": run, "kind": "dca_run"})
			return
		}
	}
	execs, err := s.strategy.Executions(r.Context(), "")
	if err != nil {
		s.strategyError(w, r, err)
		return
	}
	for _, e := range execs {
		if e.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"run": e, "kind": "copy_execution"})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "strategy run not found")
}

func (s *Server) handleAdminMarketHalt(halt bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req reasonBody
		if !decodeJSON(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Reason) == "" {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "reason required")
			return
		}
		m, err := s.trading.SetHalted(r.Context(), r.PathValue("symbol"), halt)
		if err != nil {
			s.tradingError(w, r, err)
			return
		}
		action := "admin.market.resume"
		if halt {
			action = "admin.market.halt"
		}
		s.auditStaff(r, action, m.Symbol)
		writeJSON(w, http.StatusOK, map[string]any{"market": m})
	}
}

func (s *Server) handleAdminAssets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"assets":          assets.All(),
		"network_assets":  assets.Variants(),
		"network_status":  s.deposits.NetworkStatuses(r.Context()),
		"usdt_identity":   "unverified; enable-refused until pinned from Custodium",
		"enabling_policy": "operator config after funded testnet + listing decision",
	})
}

func (s *Server) handleAdminFees(w http.ResponseWriter, r *http.Request) {
	type feeRow struct {
		Symbol      string `json:"symbol"`
		Schedule    string `json:"fee_schedule_version"`
		MakerFeeBps int64  `json:"maker_fee_bps"`
		TakerFeeBps int64  `json:"taker_fee_bps"`
		Status      string `json:"status"`
	}
	var rows []feeRow
	for _, m := range s.trading.Markets() {
		rows = append(rows, feeRow{m.Symbol, m.FeeSchedule, m.MakerFeeBps, m.TakerFeeBps, string(m.Status)})
	}
	policies := map[string]any{}
	for assetID, p := range s.withdrawals.Policies {
		policies[assetID] = map[string]any{
			"fee": p.Fee, "min": p.Min, "max": p.Max,
			"review_above": p.ReviewAbove, "daily_limit": p.DailyLimit,
			"max_per_day_count": p.MaxPerDayCount,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"trading_fees": rows, "withdrawal_policies": policies,
		"policy_version": "sandbox-v1",
	})
}

func (s *Server) handleAdminOrders(w http.ResponseWriter, r *http.Request) {
	symbol := strings.ToUpper(r.URL.Query().Get("symbol"))
	uid := r.URL.Query().Get("uid")
	if uid != "" {
		acc, err := s.resolveCustomerUID(r.Context(), uid)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"orders": []*trading.Order{}})
			return
		}
		uid = acc.UID
	}
	var out []*trading.Order
	for _, m := range s.trading.Markets() {
		if symbol != "" && m.Symbol != symbol {
			continue
		}
		orders, err := s.trading.Orders(r.Context(), m.Symbol, uid)
		if err != nil {
			s.tradingError(w, r, err)
			return
		}
		out = append(out, orders...)
	}
	if out == nil {
		out = []*trading.Order{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	writeJSON(w, http.StatusOK, map[string]any{"orders": out})
}

func (s *Server) handleAdminTrades(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	trades, err := s.trading.AllTrades(r.Context(), limit)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	if trades == nil {
		trades = []trading.Trade{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trades": trades, "source": "internal_execution"})
}

func (s *Server) handleAdminDeposits(w http.ResponseWriter, r *http.Request) {
	deps, err := s.deposits.Store.ListAllDeposits(r.Context(), 500)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	status := r.URL.Query().Get("status")
	out := deps[:0]
	for _, d := range deps {
		if status == "" || string(d.Status) == status {
			out = append(out, d)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deposits": out})
}

func (s *Server) handleAdminDeposit(w http.ResponseWriter, r *http.Request) {
	d, err := s.deposits.GetDepositStaff(r.Context(), r.PathValue("id"))
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deposit": d})
}

func (s *Server) handleAdminStaffList(w http.ResponseWriter, r *http.Request) {
	staffAccs, err := s.auth.Store.ListAccounts(r.Context(), identity.RealmStaff, 1000)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, a := range staffAccs {
		out = append(out, accountView(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"staff": out})
}

func (s *Server) handleAdminRoles(w http.ResponseWriter, r *http.Request) {
	type roleRow struct {
		Role        string   `json:"role"`
		Realm       string   `json:"realm"`
		Builtin     bool     `json:"builtin"`
		Permissions []string `json:"permissions"`
		CreatedBy   string   `json:"created_by,omitempty"`
		CreatedAt   string   `json:"created_at,omitempty"`
		UpdatedAt   string   `json:"updated_at,omitempty"`
	}
	rows := []roleRow{}
	// Built-ins from the static map (authoritative); custom roles from
	// the store (authorizer snapshot covers enforcement).
	for role, realm := range rbac.AllRoles() {
		perms := []string{}
		for _, p := range rbac.RolePermissions(role) {
			perms = append(perms, string(p))
		}
		rows = append(rows, roleRow{role, string(realm), true, perms, "", "", ""})
	}
	if defs, err := s.roleStore.ListRoles(r.Context()); err == nil {
		for _, d := range defs {
			if d.Builtin {
				continue
			}
			perms := []string{}
			for _, p := range d.Permissions {
				perms = append(perms, string(p))
			}
			rows = append(rows, roleRow{d.Name, string(d.Realm), false, perms,
				d.CreatedBy, d.CreatedAt.Format(time.RFC3339), d.UpdatedAt.Format(time.RFC3339)})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Role < rows[j].Role })
	vocab := []string{}
	for _, p := range rbac.AllPermissions() {
		vocab = append(vocab, string(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"roles":       rows,
		"permissions": vocab,
		"never_granted": []string{
			string(rbac.PermBalanceDirectUpdate), string(rbac.PermSecretsReveal),
			string(rbac.PermCustodySign),
		},
		"staff_provision_excluded": true,
	})
}

// roleBody is the create/update body for a custom role.
type roleBody struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	Reason      string   `json:"reason"`
}

// handleAdminCreateRole creates a custom staff role. staff.provision +
// step-up + audit; the permission set is validated against the vocabulary
// (never-granted and staff.provision are refused by rbac validation).
func (s *Server) handleAdminCreateRole(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var req roleBody
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "reason required")
		return
	}
	perms := make([]rbac.Permission, 0, len(req.Permissions))
	for _, p := range req.Permissions {
		perms = append(perms, rbac.Permission(p))
	}
	role := rbac.CustomRole{Name: strings.TrimSpace(req.Name), Realm: identity.RealmStaff,
		Permissions: perms, CreatedBy: ac.Account.UID}
	if err := s.roleStore.CreateRole(r.Context(), role); err != nil {
		s.roleError(w, r, err)
		return
	}
	_ = s.authorizer.Refresh(r.Context())
	s.auditStaff(r, "admin.roles.create", role.Name)
	created, _ := s.roleStore.GetRole(r.Context(), role.Name)
	writeJSON(w, http.StatusCreated, map[string]any{"role": roleView(created)})
}

// handleAdminUpdateRole replaces a custom role's permission set.
// Built-in roles are refused (409); the set is validated like create.
func (s *Server) handleAdminUpdateRole(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req roleBody
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "reason required")
		return
	}
	perms := make([]rbac.Permission, 0, len(req.Permissions))
	for _, p := range req.Permissions {
		perms = append(perms, rbac.Permission(p))
	}
	updated, err := s.roleStore.UpdateRolePermissions(r.Context(), name, perms)
	if err != nil {
		s.roleError(w, r, err)
		return
	}
	_ = s.authorizer.Refresh(r.Context())
	s.auditStaff(r, "admin.roles.update", name)
	writeJSON(w, http.StatusOK, map[string]any{"role": roleView(updated)})
}

// handleAdminDeleteRole deletes a custom role. Blocked (409) while any
// staff account still holds the role — the assignment must be removed
// first via POST /staff/v1/admin/staff/{uid}/roles. Sessions of affected
// staff are unaffected: the role is gone, so it grants nothing.
func (s *Server) handleAdminDeleteRole(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rbac.IsBuiltinRole(name) {
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", "built-in roles cannot be deleted")
		return
	}
	staffAccs, err := s.auth.Store.ListAccounts(r.Context(), identity.RealmStaff, 10000)
	if err != nil {
		s.authError(w, r, err)
		return
	}
	for _, a := range staffAccs {
		for _, role := range a.Roles {
			if role == name {
				writeError(w, idFrom(r), http.StatusConflict, "state_conflict",
					"role is still assigned to staff; remove the assignment first")
				return
			}
		}
	}
	if err := s.roleStore.DeleteRole(r.Context(), name); err != nil {
		s.roleError(w, r, err)
		return
	}
	_ = s.authorizer.Refresh(r.Context())
	s.auditStaff(r, "admin.roles.delete", name)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}

func roleView(r rbac.CustomRole) map[string]any {
	perms := []string{}
	for _, p := range r.Permissions {
		perms = append(perms, string(p))
	}
	return map[string]any{
		"role": r.Name, "realm": string(r.Realm), "builtin": r.Builtin,
		"permissions": perms, "created_by": r.CreatedBy,
		"created_at": r.CreatedAt.Format(time.RFC3339),
		"updated_at": r.UpdatedAt.Format(time.RFC3339),
	}
}

func (s *Server) roleError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, rbac.ErrRoleValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, rbac.ErrRoleExists):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	case errors.Is(err, rbac.ErrRoleNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "role not found")
	case errors.Is(err, rbac.ErrRoleBuiltin):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	default:
		s.log.Error("role handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

// handleAdminSetStaffRoles assigns/revokes staff roles with SoD: nobody
// changes their own roles; only a platform owner may grant platform_owner;
// roles must be staff-realm. Sessions of the target are revoked so new
// permissions take effect on next sign-in.
func (s *Server) handleAdminSetStaffRoles(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	ac := authFrom(r)
	if uid == ac.Account.UID {
		writeError(w, idFrom(r), http.StatusForbidden, "separation_of_duties",
			"you cannot change your own roles")
		return
	}
	var req struct {
		Roles  []string `json:"roles"`
		Reason string   `json:"reason"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Reason) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "reason required")
		return
	}
	actorIsOwner := false
	for _, role := range ac.Account.Roles {
		if role == rbac.RolePlatformOwner {
			actorIsOwner = true
		}
	}
	for _, role := range req.Roles {
		realm, ok := s.authorizer.RoleRealm(role)
		if !ok || realm != identity.RealmStaff {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
				"roles must be staff roles")
			return
		}
		if role == rbac.RolePlatformOwner && !actorIsOwner {
			writeError(w, idFrom(r), http.StatusForbidden, "separation_of_duties",
				"only a platform owner may grant platform_owner")
			return
		}
	}
	if _, err := s.auth.Store.AccountByUID(r.Context(), identity.RealmStaff, uid); err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "staff account not found")
		return
	}
	if err := s.auth.Store.SetStaffRoles(r.Context(), uid, req.Roles, ac.Account.UID); err != nil {
		s.authError(w, r, err)
		return
	}
	_ = s.auth.Store.RevokeSessionsForSubject(r.Context(), identity.RealmStaff, uid, "", time.Now().UTC())
	s.auditStaff(r, "admin.staff.roles", uid)
	acc, _ := s.auth.Store.AccountByUID(r.Context(), identity.RealmStaff, uid)
	writeJSON(w, http.StatusOK, map[string]any{"staff": accountView(acc)})
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	events, err := s.auth.Store.ListAudit(r.Context(),
		r.URL.Query().Get("actor"), r.URL.Query().Get("action"),
		r.URL.Query().Get("q"), limit)
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if events == nil {
		events = []auth.AuditEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit_events": events})
}

func (s *Server) handleAdminRiskLimits(w http.ResponseWriter, r *http.Request) {
	policies := map[string]any{}
	for assetID, p := range s.withdrawals.Policies {
		policies[assetID] = map[string]any{
			"fee": p.Fee, "min": p.Min, "max": p.Max,
			"review_above": p.ReviewAbove, "daily_limit": p.DailyLimit,
			"max_per_day_count": p.MaxPerDayCount,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"withdrawal_policies":   policies,
		"address_book_cooling":  s.withdrawals.CoolingPeriod.String(),
		"require_allowlist":     s.withdrawals.RequireAllowlist,
		"treasury_policy":       s.withdrawals.TreasuryPolicy(),
		"withdrawals_enabled":   len(s.cfg.WithdrawalNetworks) > 0,
		"deposits_enabled":      len(s.cfg.DepositNetworks) > 0,
		"sandbox_markets":       s.cfg.SandboxMarkets,
		"policy_change_process": "operator config + maker-checker policy approval (not a UI toggle)",
	})
}

func (s *Server) handleAdminAnnouncements(w http.ResponseWriter, r *http.Request) {
	list, err := s.support.Announcements(r.Context(), r.URL.Query().Get("status"), 200)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	if list == nil {
		list = []support.Announcement{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"announcements": list})
}

func (s *Server) handleAdminCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug     string            `json:"slug"`
		Category string            `json:"category"`
		Titles   map[string]string `json:"titles"`
		Bodies   map[string]string `json:"bodies"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	a, err := s.support.CreateAnnouncement(r.Context(), ac.Account.UID, req.Slug, req.Category, req.Titles, req.Bodies)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.content.announcement_create", a.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"announcement": a})
}

// handleAdminAnnouncementCategory re-categorises an announcement.
// Unknown categories are rejected (400 via supportError); the audit
// trail records the change like any other content mutation.
func (s *Server) handleAdminAnnouncementCategory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Category string `json:"category"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	a, err := s.support.SetAnnouncementCategory(r.Context(), r.PathValue("id"), req.Category)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.content.announcement_category", a.ID)
	writeJSON(w, http.StatusOK, map[string]any{"announcement": a})
}

func (s *Server) handleAdminAnnouncementStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	a, err := s.support.SetAnnouncementStatus(r.Context(), ac.Account.UID, r.PathValue("id"), req.Status)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "admin.content.announcement_"+req.Status, a.ID)
	writeJSON(w, http.StatusOK, map[string]any{"announcement": a})
}

// handlePublicAnnouncements serves published announcements only, in the
// requested locale with honest en fallback marking.
func (s *Server) handlePublicAnnouncements(w http.ResponseWriter, r *http.Request) {
	locale, ok := requireQueryLocale(w, r, "en")
	if !ok {
		return
	}
	list, err := s.support.Announcements(r.Context(), "published", 100)
	if err != nil {
		s.supportError(w, r, err)
		return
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
	writeJSON(w, http.StatusOK, map[string]any{"announcements": out})
}
