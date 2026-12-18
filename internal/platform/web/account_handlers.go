package web

// Phase 6 private account surface: overview, history with pagination,
// statements/exports, PnL report, API keys, notifications/preferences,
// security (password change, login history), profile locale. Own-object
// only (UID from session or API key, never the request). API keys
// (X-Velix-Api-Key) may use scoped private reads and order placement;
// they can never withdraw, manage keys, or change security settings.

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/account"
	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/email"
	"github.com/zeroexlive/Velix/internal/i18n"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

// customerAuth accepts either the customer session cookie (with CSRF on
// mutations) or a scoped API key header. API-key requests carry no
// session and skip CSRF (no ambient cookie authority).
func (s *Server) customerAuth(scope string, perm rbac.Permission, next http.HandlerFunc) http.HandlerFunc {
	session := s.authed(identity.RealmCustomer, s.requirePerm(perm, next))
	return func(w http.ResponseWriter, r *http.Request) {
		secret := r.Header.Get("X-Velix-Api-Key")
		if secret == "" {
			session(w, r)
			return
		}
		key, err := s.account.AuthenticateAPIKey(r.Context(), secret, clientIP(r))
		if err != nil || !key.HasScope(scope) {
			writeError(w, idFrom(r), http.StatusForbidden, "api_key_forbidden",
				"api key invalid, revoked, ip-denied or missing required scope")
			return
		}
		acc, err := s.auth.Store.AccountByUID(r.Context(), identity.RealmCustomer, key.OwnerUID)
		if err != nil || acc.Status == "restricted" || acc.Status == "closed" {
			writeError(w, idFrom(r), http.StatusForbidden, "api_key_forbidden", "account not active")
			return
		}
		if !s.authorize(acc.Principal(), perm) {
			writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
			return
		}
		k := key
		ctx := context.WithValue(r.Context(), ctxKeyAuth{},
			authCtx{Account: acc, APIKey: &k})
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) registerAccountRoutes() {
	cust := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmCustomer, s.requirePerm(perm, h))
	}
	profile := rbac.PermCustomerProfileOwn
	wallet := rbac.PermCustomerWalletOwn

	s.mux.HandleFunc("GET /api/v1/account/overview", cust(profile, s.handleOverview))
	s.mux.HandleFunc("GET /api/v1/account/profile", cust(profile, s.handleProfile))
	s.mux.HandleFunc("PATCH /api/v1/account/profile", cust(profile, s.handleProfileUpdate))
	s.mux.HandleFunc("GET /api/v1/account/history/orders", cust(rbac.PermCustomerTradeOwn, s.handleHistoryOrders))
	s.mux.HandleFunc("GET /api/v1/account/history/trades", cust(rbac.PermCustomerTradeOwn, s.handleHistoryTrades))
	s.mux.HandleFunc("GET /api/v1/account/history/deposits", cust(wallet, s.handleHistoryDeposits))
	s.mux.HandleFunc("GET /api/v1/account/history/withdrawals", cust(wallet, s.handleHistoryWithdrawals))
	s.mux.HandleFunc("GET /api/v1/account/statement", cust(wallet, s.handleStatement))
	s.mux.HandleFunc("GET /api/v1/account/statement.csv", cust(wallet, s.handleStatementCSV))
	s.mux.HandleFunc("GET /api/v1/account/reports/pnl", cust(rbac.PermCustomerTradeOwn, s.handlePnL))
	s.mux.HandleFunc("GET /api/v1/account/reports/trades.csv", cust(rbac.PermCustomerTradeOwn, s.handleTradesCSV))

	s.mux.HandleFunc("GET /api/v1/account/api-keys", cust(profile, s.handleListAPIKeys))
	s.mux.HandleFunc("POST /api/v1/account/api-keys", cust(profile, s.requireStepUp(s.handleCreateAPIKey)))
	s.mux.HandleFunc("DELETE /api/v1/account/api-keys/{id}", cust(profile, s.requireStepUp(s.handleRevokeAPIKey)))
	s.mux.HandleFunc("POST /api/v1/account/api-keys/{id}/rotate", cust(profile, s.requireStepUp(s.handleRotateAPIKey)))

	s.mux.HandleFunc("GET /api/v1/account/notifications", cust(profile, s.handleNotifications))
	s.mux.HandleFunc("POST /api/v1/account/notifications/{id}/read", cust(profile, s.handleNotificationRead))
	s.mux.HandleFunc("POST /api/v1/account/notifications/read-all", cust(profile, s.handleNotificationsReadAll))
	s.mux.HandleFunc("GET /api/v1/account/notification-preferences", cust(profile, s.handleGetPrefs))
	s.mux.HandleFunc("PUT /api/v1/account/notification-preferences", cust(profile, s.handlePutPrefs))

	s.mux.HandleFunc("GET /api/v1/account/security", cust(profile, s.handleSecurity))
	s.mux.HandleFunc("GET /api/v1/account/login-history", cust(profile, s.handleLoginHistory))
	s.mux.HandleFunc("POST /api/v1/auth/password/change",
		s.authed(identity.RealmCustomer, s.requireStepUp(s.handlePasswordChange)))
}

func pageParams(r *http.Request) (limit, offset int) {
	limit = limitParam(r, 50)
	if v := r.URL.Query().Get("cursor"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	return limit, offset
}

func pageSlice[T any](items []T, limit, offset int) ([]T, string) {
	if offset > len(items) {
		offset = len(items)
	}
	end := offset + limit
	next := ""
	if end < len(items) {
		next = strconv.Itoa(end)
	} else {
		end = len(items)
	}
	out := items[offset:end]
	if out == nil {
		out = []T{}
	}
	return out, next
}

func (s *Server) ownOrdersAll(ctx context.Context, uid string) ([]*trading.Order, error) {
	var all []*trading.Order
	for _, m := range s.trading.Markets() {
		orders, err := s.trading.Orders(ctx, m.Symbol, uid)
		if err != nil {
			return nil, err
		}
		all = append(all, orders...)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.After(all[j].CreatedAt)
		}
		return all[i].ID > all[j].ID
	})
	return all, nil
}

func (s *Server) ownTradesAll(ctx context.Context, uid string) ([]trading.Trade, error) {
	var all []trading.Trade
	for _, m := range s.trading.Markets() {
		trades, err := s.trading.OwnTrades(ctx, m.Symbol, uid, 100000)
		if err != nil {
			return nil, err
		}
		all = append(all, trades...)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.After(all[j].CreatedAt)
		}
		return all[i].ID > all[j].ID
	})
	return all, nil
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	balances, err := s.ledger.UserBalances(r.Context(), ac.Account.UID)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	if balances == nil {
		balances = []ledger.UserBalance{}
	}
	_, unread, _ := s.account.Notifications(r.Context(), ac.Account.UID, true, 1)
	orders, _ := s.ownOrdersAll(r.Context(), ac.Account.UID)
	open := 0
	for _, o := range orders {
		if o.Status.Resting() {
			open++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account": accountView(ac.Account), "balances": balances,
		"markets": s.trading.Markets(), "open_orders": open,
		"unread_notifications": unread, "trade_ready": false,
		"email_delivery": s.cfg.EmailDelivery,
		"note":           "sandbox; markets/deposits/withdrawals disabled by default; balances are ledger truth, no valuation without local trades",
	})
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"account": accountView(authFrom(r).Account)})
}

func (s *Server) handleProfileUpdate(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var body struct {
		Locale   *string `json:"locale"`
		Timezone *string `json:"timezone"`
		Nickname *string `json:"nickname"`
		AvatarID *string `json:"avatar_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	acc := ac.Account
	if body.Locale != nil {
		if _, ok := i18n.Lookup(*body.Locale); !ok {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown locale")
			return
		}
		if err := s.auth.Store.UpdateLocale(r.Context(), identity.RealmCustomer, ac.Account.UID, *body.Locale); err != nil {
			s.authError(w, r, err)
			return
		}
		acc.Locale = *body.Locale
	}
	if body.Timezone != nil {
		if _, err := time.LoadLocation(*body.Timezone); err != nil {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown timezone")
			return
		}
		if err := s.auth.Store.UpdateTimezone(r.Context(), identity.RealmCustomer, ac.Account.UID, *body.Timezone); err != nil {
			s.authError(w, r, err)
			return
		}
		acc.Timezone = *body.Timezone
	}
	if body.Nickname != nil || body.AvatarID != nil {
		nickname, avatarID := acc.Nickname, acc.AvatarID
		if body.Nickname != nil {
			validated, err := auth.ValidateNickname(*body.Nickname)
			if err != nil {
				writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
				return
			}
			nickname = validated
		}
		if body.AvatarID != nil {
			if !auth.ValidAvatarID(*body.AvatarID) {
				writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
					"avatar_id must be one of the pre-provided preset avatars")
				return
			}
			avatarID = *body.AvatarID
		}
		if avatarID == "" {
			avatarID = auth.DefaultAvatarID
		}
		if err := s.auth.Store.UpdateProfile(r.Context(), ac.Account.UID, nickname, avatarID); err != nil {
			s.authError(w, r, err)
			return
		}
		acc.Nickname, acc.AvatarID = nickname, avatarID
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": accountView(acc)})
}

// parseHistoryDate accepts RFC3339 or a YYYY-MM-DD date (UTC day).
func parseHistoryDate(v string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, fmt.Errorf("date must be RFC3339 or YYYY-MM-DD")
	}
	if endOfDay {
		return d.Add(24*time.Hour - time.Nanosecond), nil
	}
	return d, nil
}

func (s *Server) handleHistoryOrders(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	symbol := strings.ToUpper(r.URL.Query().Get("symbol"))
	status := r.URL.Query().Get("status")
	var from, to time.Time
	if v := r.URL.Query().Get("from"); v != "" {
		t, err := parseHistoryDate(v, false)
		if err != nil {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
			return
		}
		from = t
	}
	if v := r.URL.Query().Get("to"); v != "" {
		t, err := parseHistoryDate(v, true)
		if err != nil {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
			return
		}
		to = t
	}
	// V31: filter + pagination push down (SQL on PostgreSQL);
	// cross-market fetches only offset+limit+1 per market.
	limit, offset := pageParams(r)
	var page []*trading.Order
	var hasMore bool
	var err error
	if symbol != "" {
		page, hasMore, err = s.trading.OrdersPage(r.Context(), symbol, ac.Account.UID, status, from, to, limit, offset)
	} else {
		var merged []*trading.Order
		for _, m := range s.trading.Markets() {
			part, _, err := s.trading.OrdersPage(r.Context(), m.Symbol, ac.Account.UID, status, from, to, offset+limit+1, 0)
			if err != nil {
				s.tradingError(w, r, err)
				return
			}
			merged = append(merged, part...)
		}
		sort.Slice(merged, func(i, j int) bool {
			if !merged[i].CreatedAt.Equal(merged[j].CreatedAt) {
				return merged[i].CreatedAt.After(merged[j].CreatedAt)
			}
			return merged[i].ID > merged[j].ID
		})
		page, _ = pageSlice(merged, limit, offset)
		hasMore = len(merged) > offset+limit
	}
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	if page == nil {
		page = []*trading.Order{}
	}
	next := ""
	if hasMore {
		next = strconv.Itoa(offset + limit)
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": page, "next_cursor": next})
}

func (s *Server) handleHistoryTrades(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	symbol := strings.ToUpper(r.URL.Query().Get("symbol"))
	// V31: fetch only offset+limit+1 newest (indexed archive
	// query) instead of up to 100,000 trades to slice one page.
	limit, offset := pageParams(r)
	var trades []trading.Trade
	var err error
	if symbol != "" {
		trades, err = s.trading.OwnTrades(r.Context(), symbol, ac.Account.UID, offset+limit+1)
	} else {
		for _, m := range s.trading.Markets() {
			part, err := s.trading.OwnTrades(r.Context(), m.Symbol, ac.Account.UID, offset+limit+1)
			if err != nil {
				s.tradingError(w, r, err)
				return
			}
			trades = append(trades, part...)
		}
		sort.Slice(trades, func(i, j int) bool {
			if !trades[i].CreatedAt.Equal(trades[j].CreatedAt) {
				return trades[i].CreatedAt.After(trades[j].CreatedAt)
			}
			return trades[i].ID > trades[j].ID
		})
	}
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	page, next := pageSlice(trades, limit, offset)
	writeJSON(w, http.StatusOK, map[string]any{"trades": page, "next_cursor": next})
}

func (s *Server) handleHistoryDeposits(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	list, err := s.deposits.ListDeposits(r.Context(), ac.Account.UID)
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" {
		var filtered []deposits.Deposit
		for _, d := range list {
			if string(d.Status) == status {
				filtered = append(filtered, d)
			}
		}
		list = filtered
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	limit, offset := pageParams(r)
	page, next := pageSlice(list, limit, offset)
	writeJSON(w, http.StatusOK, map[string]any{"deposits": page, "next_cursor": next})
}

func (s *Server) handleHistoryWithdrawals(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	list, err := s.withdrawals.ListOwn(r.Context(), ac.Account.UID)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" {
		var filtered []withdrawals.Withdrawal
		for _, wd := range list {
			if string(wd.Status) == status {
				filtered = append(filtered, wd)
			}
		}
		list = filtered
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	limit, offset := pageParams(r)
	page, next := pageSlice(list, limit, offset)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawals": page, "next_cursor": next})
}

func statementRange(r *http.Request) (from, to time.Time, err error) {
	if v := r.URL.Query().Get("from"); v != "" {
		from, err = time.Parse(time.RFC3339, v)
		if err != nil {
			return from, to, fmt.Errorf("from must be RFC3339")
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		to, err = time.Parse(time.RFC3339, v)
		if err != nil {
			return from, to, fmt.Errorf("to must be RFC3339")
		}
	}
	return from, to, nil
}

func (s *Server) handleStatement(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	from, to, err := statementRange(r)
	if err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
		return
	}
	entries, err := s.ledger.UserStatement(r.Context(), ac.Account.UID, from, to, 1000)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	limit, offset := pageParams(r)
	page, next := pageSlice(entries, limit, offset)
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": page, "next_cursor": next,
		"note": "own ledger journal lines only; amounts exact atomic units",
	})
}

func (s *Server) handleStatementCSV(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	from, to, err := statementRange(r)
	if err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
		return
	}
	entries, err := s.ledger.UserStatement(r.Context(), ac.Account.UID, from, to, 1000)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="velix-statement.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"created_at", "journal_id", "operation", "asset",
		"account_kind", "side", "amount_atomic", "delta_atomic", "decimals", "delta_decimal"})
	for _, e := range entries {
		_ = cw.Write([]string{e.CreatedAt.UTC().Format(time.RFC3339), e.JournalID,
			e.Operation, e.AssetID, e.AccountKind, string(e.Side),
			e.Amount.String(), e.Delta.String(), strconv.Itoa(e.Decimals),
			assets.FormatDecimal(e.Delta.Big(), e.Decimals)})
	}
	cw.Flush()
}

func (s *Server) handleTradesCSV(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	trades, err := s.ownTradesAll(r.Context(), ac.Account.UID)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="velix-trades.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"created_at", "trade_id", "symbol", "side", "price_ticks",
		"qty_lots", "base_amount_atomic", "quote_amount_atomic", "fee_atomic", "fee_asset"})
	for _, t := range trades {
		m, _ := s.trading.Market(t.Symbol)
		side, fee, feeAsset := "sell", t.SellerFeeQuote, m.QuoteAsset
		if t.BuyerUID == ac.Account.UID {
			side, fee, feeAsset = "buy", t.BuyerFeeBase, m.BaseAsset
		}
		_ = cw.Write([]string{t.CreatedAt.UTC().Format(time.RFC3339), t.ID, t.Symbol,
			side, strconv.FormatInt(t.PriceTicks, 10), strconv.FormatInt(t.QtyLots, 10),
			t.BaseAmount.String(), t.QuoteAmount.String(), fee.String(), feeAsset})
	}
	cw.Flush()
}

// handlePnL: average-cost realized PnL from actual local fills only.
// Fees are included (buyer fee reduces base received; seller fee reduces
// quote proceeds). Open positions are valued only from the local last
// trade; without one, valuation is reported unavailable — never invented
// or taken from the reference feed.
func (s *Server) handlePnL(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	trades, err := s.ownTradesAll(r.Context(), ac.Account.UID)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	// Chronological for cost-basis accounting.
	sort.Slice(trades, func(i, j int) bool {
		if !trades[i].CreatedAt.Equal(trades[j].CreatedAt) {
			return trades[i].CreatedAt.Before(trades[j].CreatedAt)
		}
		return trades[i].ID < trades[j].ID
	})
	type position struct {
		base     *big.Int // atomic base held from buys net of sells
		cost     *big.Rat // quote atomic cost basis of `base`
		realized *big.Rat // quote atomic
		buys     int
		sells    int
	}
	positions := map[string]*position{}
	for _, t := range trades {
		p := positions[t.Symbol]
		if p == nil {
			p = &position{base: big.NewInt(0), cost: new(big.Rat), realized: new(big.Rat)}
			positions[t.Symbol] = p
		}
		if t.BuyerUID == ac.Account.UID {
			received := new(big.Int).Sub(t.BaseAmount.Big(), t.BuyerFeeBase.Big())
			p.base.Add(p.base, received)
			p.cost.Add(p.cost, new(big.Rat).SetInt(t.QuoteAmount.Big()))
			p.buys++
		} else {
			sold := t.BaseAmount.Big()
			proceeds := new(big.Int).Sub(t.QuoteAmount.Big(), t.SellerFeeQuote.Big())
			var costOfSold *big.Rat
			if p.base.Sign() > 0 {
				costOfSold = new(big.Rat).Mul(p.cost,
					new(big.Rat).SetFrac(sold, new(big.Int).Set(p.base)))
				if costOfSold.Cmp(p.cost) > 0 {
					costOfSold = new(big.Rat).Set(p.cost)
				}
			} else {
				costOfSold = new(big.Rat) // sold without recorded buys: cost unknown, counted 0 (disclosed)
			}
			p.realized.Add(p.realized, new(big.Rat).Sub(new(big.Rat).SetInt(proceeds), costOfSold))
			p.cost.Sub(p.cost, costOfSold)
			p.base.Sub(p.base, sold)
			if p.base.Sign() <= 0 {
				p.cost.SetInt64(0)
			}
			p.sells++
		}
	}
	rows := []map[string]any{}
	for _, m := range s.trading.Markets() {
		p := positions[m.Symbol]
		if p == nil {
			continue
		}
		row := map[string]any{
			"symbol": m.Symbol, "base_asset": m.BaseAsset, "quote_asset": m.QuoteAsset,
			"position_base_atomic":        p.base.String(),
			"cost_basis_quote_atomic":     p.cost.RatString(),
			"realized_pnl_quote_atomic":   p.realized.RatString(),
			"buys":                        p.buys,
			"sells":                       p.sells,
			"valuation":                   "unavailable_no_local_last_trade",
			"unrealized_pnl_quote_atomic": nil,
		}
		if ticker, err := s.trading.Ticker(r.Context(), m.Symbol); err == nil && ticker.LastTrade != "" {
			if ticks, err := m.ParsePrice(ticker.LastTrade); err == nil && p.base.Sign() > 0 {
				// value = base_atomic * price_ticks * tick_atomic / 10^base_decimals
				baseAsset, _ := assets.Lookup(m.BaseAsset)
				num := new(big.Rat).SetInt(new(big.Int).Mul(p.base,
					new(big.Int).Mul(big.NewInt(ticks), mustBig(m.TickAtomic))))
				den := new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10),
					big.NewInt(int64(baseAsset.Decimals)), nil))
				value := new(big.Rat).Quo(num, den)
				row["valuation"] = "local_last_trade"
				row["last_trade_price"] = ticker.LastTrade
				row["position_value_quote_atomic"] = value.RatString()
				row["unrealized_pnl_quote_atomic"] =
					new(big.Rat).Sub(value, p.cost).RatString()
			}
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"method":    "average_cost_fees_included",
		"note":      "from actual local fills only; rational strings are exact quote atomic units; sells without recorded buys use zero cost basis; reference prices are never used for valuation",
		"positions": rows,
	})
}

func mustBig(s string) *big.Int {
	v, _ := new(big.Int).SetString(s, 10)
	if v == nil {
		return big.NewInt(0)
	}
	return v
}

// --- API keys ---

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.account.ListAPIKeys(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	if keys == nil {
		keys = []account.APIKey{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var body struct {
		Name        string   `json:"name"`
		Scopes      []string `json:"scopes"`
		IPAllowlist []string `json:"ip_allowlist"`
		ExpiresAt   string   `json:"expires_at"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var expiresAt *time.Time
	if strings.TrimSpace(body.ExpiresAt) != "" {
		t, err := time.Parse(time.RFC3339, body.ExpiresAt)
		if err != nil {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "expires_at must be RFC3339")
			return
		}
		expiresAt = &t
	}
	key, secret, err := s.account.CreateAPIKeyWithExpiry(r.Context(), ac.Account.UID,
		body.Name, body.Scopes, body.IPAllowlist, expiresAt)
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	s.notifySecurity(r.Context(), ac.Account.UID, "api_key_created:"+key.ID,
		"API key created: "+key.Name)
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": key, "secret": secret,
		"note": "secret is shown once and stored only as a hash; keys cannot withdraw or change security settings",
	})
}

func (s *Server) handleRotateAPIKey(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var body struct {
		ExpiresAt string `json:"expires_at"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var expiresAt *time.Time
	if strings.TrimSpace(body.ExpiresAt) != "" {
		t, err := time.Parse(time.RFC3339, body.ExpiresAt)
		if err != nil {
			writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "expires_at must be RFC3339")
			return
		}
		expiresAt = &t
	}
	key, secret, err := s.account.RotateAPIKey(r.Context(), ac.Account.UID, r.PathValue("id"), expiresAt)
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	s.notifySecurity(r.Context(), ac.Account.UID, "api_key_rotated:"+key.ID,
		"API key rotated: "+key.Name)
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": key, "secret": secret,
		"note": "old secret revoked; new secret is shown once and stored only as a hash",
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	if err := s.account.RevokeAPIKey(r.Context(), ac.Account.UID, r.PathValue("id")); err != nil {
		s.accountError(w, r, err)
		return
	}
	s.notifySecurity(r.Context(), ac.Account.UID, "api_key_revoked:"+r.PathValue("id"),
		"API key revoked")
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
}

// --- Notifications ---

func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	// Drain ledger outbox first so notifications reflect real events.
	_, _ = s.consumeOutbox(r.Context())
	unreadOnly := r.URL.Query().Get("unread") == "1"
	list, unread, err := s.account.Notifications(r.Context(), ac.Account.UID,
		unreadOnly, limitParam(r, 50))
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	if list == nil {
		list = []account.Notification{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": list, "unread": unread,
		"email_delivery": s.cfg.EmailDelivery,
	})
}

func (s *Server) handleNotificationRead(w http.ResponseWriter, r *http.Request) {
	if err := s.account.MarkRead(r.Context(), authFrom(r).Account.UID, r.PathValue("id")); err != nil {
		s.accountError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "read"})
}

func (s *Server) handleNotificationsReadAll(w http.ResponseWriter, r *http.Request) {
	if err := s.account.MarkAllRead(r.Context(), authFrom(r).Account.UID); err != nil {
		s.accountError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "all_read"})
}

func (s *Server) handleGetPrefs(w http.ResponseWriter, r *http.Request) {
	prefs, err := s.account.Preferences(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preferences": prefs, "email_delivery": s.cfg.EmailDelivery,
		"note": "email preference records intent only; delivery is unavailable without a real provider",
	})
}

func (s *Server) handlePutPrefs(w http.ResponseWriter, r *http.Request) {
	var body account.Preferences
	if !decodeJSON(w, r, &body) {
		return
	}
	body.OwnerUID = authFrom(r).Account.UID
	prefs, err := s.account.PutPreferences(r.Context(), body)
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preferences": prefs, "email_delivery": s.cfg.EmailDelivery,
	})
}

// --- Security ---

func (s *Server) handleSecurity(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	sessions, _ := s.auth.Store.ListSessions(r.Context(), identity.RealmCustomer, ac.Account.UID)
	active := 0
	// V23: use the account service clock (wall clock in production) so
	// expiry counting is consistent with key creation/authentication
	// and testable by advancing the service clock.
	now := s.account.Now().UTC()
	for _, sess := range sessions {
		if sess.Active(now) {
			active++
		}
	}
	keys, _ := s.account.ListAPIKeys(r.Context(), ac.Account.UID)
	activeKeys := 0
	for _, k := range keys {
		// V23: an expired key is not active. Previously only RevokedAt
		// was checked, so expired keys were still counted active.
		if k.RevokedAt == nil && (k.ExpiresAt == nil || now.Before(*k.ExpiresAt)) {
			activeKeys++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email_verified":  ac.Account.EmailVerifiedAt != nil,
		"status":          ac.Account.Status,
		"mfa_enabled":     ac.Account.TOTPEnabled,
		"active_sessions": active,
		"active_api_keys": activeKeys,
		"email_delivery":  s.cfg.EmailDelivery,
		"stepped_up":      ac.Session.SteppedUp(now),
	})
}

func (s *Server) handleLoginHistory(w http.ResponseWriter, r *http.Request) {
	events, err := s.account.LoginEvents(r.Context(), authFrom(r).Account.UID, limitParam(r, 50))
	if err != nil {
		s.accountError(w, r, err)
		return
	}
	if events == nil {
		events = []account.LoginEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"login_events": events})
}

func (s *Server) handlePasswordChange(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.auth.ChangePassword(r.Context(), ac.Account, ac.Session.ID,
		body.CurrentPassword, body.NewPassword); err != nil {
		s.authError(w, r, err)
		return
	}
	s.notifySecurity(r.Context(), ac.Account.UID,
		"password_changed:"+strconv.FormatInt(time.Now().Unix(), 10),
		"Password changed; other sessions revoked")
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "password_changed", "other_sessions_revoked": true,
	})
}

func (s *Server) notifySecurity(ctx context.Context, uid, dedup, detail string) {
	_, _ = s.account.Notify(ctx, uid, account.KindSecurity, "", detail, "security:"+uid+":"+dedup)
	s.emailNotice(ctx, uid, email.KindSecurityAlert, detail, "email:security:"+uid+":"+dedup)
	s.publishUser(uid, "notifications")
}

// ConsumeOutbox drains ledger events into notifications (periodic worker).
func (s *Server) ConsumeOutbox(ctx context.Context) (int, error) {
	return s.consumeOutbox(ctx)
}

// consumeOutbox drains ledger journal events into in-app notifications.
// Mapping is by journal operation; dedup keys make redelivery safe.
// Hold placement/release noise is not notified.
func (s *Server) consumeOutbox(ctx context.Context) (int, error) {
	return s.ledger.DrainOutbox(ctx, 200, func(e ledger.OutboxEvent) error {
		var payload struct {
			JournalID string `json:"journal_id"`
			Operation string `json:"operation"`
		}
		if err := json.Unmarshal([]byte(e.Payload), &payload); err != nil {
			return nil // unknown payload: ack, nothing honest to notify
		}
		var kind string
		switch payload.Operation {
		case "trade_settlement":
			kind = account.KindOrderFilled
		case "deposit_credit":
			kind = account.KindDepositCredited
		case "withdrawal_settle":
			kind = account.KindWithdrawalState
		case "adjustment", "reversal", "transfer", "sandbox_credit":
			kind = account.KindBalanceChanged
		default:
			return nil
		}
		journal, err := s.ledger.JournalByID(ctx, payload.JournalID)
		if err != nil {
			return err
		}
		owners := map[string]bool{}
		for _, l := range journal.Lines {
			if l.Account.OwnerType == "user" {
				owners[l.Account.OwnerID] = true
			}
		}
		for uid := range owners {
			_, err := s.account.Notify(ctx, uid, kind, journal.ID,
				payload.Operation, "journal:"+journal.ID+":"+uid+":"+kind)
			if err != nil {
				return err
			}
			s.publishUser(uid, "notifications")
			s.publishUser(uid, "balances")
		}
		return nil
	})
}

// notifyWithdrawalState records a withdrawal state notification (called
// from withdrawal handlers after real state transitions).
func (s *Server) notifyWithdrawalState(ctx context.Context, wd withdrawals.Withdrawal) {
	_, _ = s.account.Notify(ctx, wd.OwnerUID, account.KindWithdrawalState, wd.ID,
		"withdrawal "+string(wd.Status),
		"withdrawal:"+wd.ID+":"+string(wd.Status))
	s.emailNotice(ctx, wd.OwnerUID, email.KindWithdrawalNotice,
		"withdrawal "+string(wd.Status), "email:withdrawal:"+wd.ID+":"+string(wd.Status))
	s.publishUser(wd.OwnerUID, "withdrawals")
	s.publishUser(wd.OwnerUID, "notifications")
}

func (s *Server) accountError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, account.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, account.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, account.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, auth.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	default:
		s.log.Error("account handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}
