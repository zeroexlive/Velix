package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

// Phase 4 trading HTTP surface. Public market data is local fills only
// (empty market = empty); reference endpoints are labelled
// external_reference and unavailable unless explicitly enabled. Private
// orders are own-object only, verified-account gated, CSRF + rate limited.
func (s *Server) registerTradingRoutes() {
	s.mux.HandleFunc("GET /api/v1/public/markets", s.handleMarkets)
	s.mux.HandleFunc("GET /api/v1/public/markets/{symbol}/ticker", s.handleTicker)
	s.mux.HandleFunc("GET /api/v1/public/markets/{symbol}/depth", s.handleDepth)
	s.mux.HandleFunc("GET /api/v1/public/markets/{symbol}/trades", s.handlePublicTrades)
	s.mux.HandleFunc("GET /api/v1/public/markets/{symbol}/candles", s.handleCandles)
	s.mux.HandleFunc("GET /api/v1/public/markets/{symbol}/reference", s.handleReference)
	s.mux.HandleFunc("GET /api/v1/public/markets/{symbol}/stream", s.handleStream)
	s.mux.HandleFunc("POST /api/v1/orders",
		s.customerAuth("trade", rbac.PermCustomerTradeOwn, s.handlePlaceOrder))
	s.mux.HandleFunc("GET /api/v1/orders",
		s.customerAuth("read", rbac.PermCustomerTradeOwn, s.handleOwnOrders))
	s.mux.HandleFunc("GET /api/v1/orders/{id}",
		s.customerAuth("read", rbac.PermCustomerTradeOwn, s.handleOwnOrder))
	s.mux.HandleFunc("POST /api/v1/orders/{id}/cancel",
		s.customerAuth("trade", rbac.PermCustomerTradeOwn, s.handleCancelOrder))
	s.mux.HandleFunc("POST /api/v1/orders/cancel-all",
		s.customerAuth("trade", rbac.PermCustomerTradeOwn, s.handleCancelAllOrders))
	s.mux.HandleFunc("POST /api/v1/orders/{id}/replace",
		s.customerAuth("trade", rbac.PermCustomerTradeOwn, s.handleReplaceOrder))
	s.mux.HandleFunc("GET /api/v1/trades",
		s.customerAuth("read", rbac.PermCustomerTradeOwn, s.handleOwnTrades))
	s.mux.HandleFunc("GET /staff/v1/admin/markets/{symbol}/orders", s.authed(identity.RealmStaff,
		s.handleStaffMarketOrders))
}

func (s *Server) handleMarkets(w http.ResponseWriter, r *http.Request) {
	// V10 markets tabs: hot/new/gainers/losers/volume, ranked by local
	// data only. Ranking metrics are null until local trades exist;
	// no Ourbit ticker/24hr, depth or trades are used for any tab.
	tab := r.URL.Query().Get("tab")
	if tab == "" {
		tab = "hot"
	}
	ranking, ok := marketTabs[tab]
	if !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"tab must be hot, new, gainers, losers or volume")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"markets": s.trading.Markets(), "tab": tab, "tab_rows": s.marketTabRows(tab),
		"ranking": ranking, "ranking_data_available": false,
		"trade_ready": false,
		"note":        "markets disabled by default; enabled_sandbox only by explicit sandbox config; local book/trades only",
	})
}

func limitParam(r *http.Request, def int) int {
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 500 {
			return n
		}
	}
	return def
}

func (s *Server) handleTicker(w http.ResponseWriter, r *http.Request) {
	ticker, err := s.trading.Ticker(r.Context(), r.PathValue("symbol"))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticker": ticker})
}

func (s *Server) handleDepth(w http.ResponseWriter, r *http.Request) {
	depth, err := s.trading.Depth(r.Context(), r.PathValue("symbol"), limitParam(r, 50))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"depth": depth})
}

func (s *Server) handlePublicTrades(w http.ResponseWriter, r *http.Request) {
	trades, seq, err := s.trading.RecentTrades(r.Context(), r.PathValue("symbol"), limitParam(r, 50))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"symbol": strings.ToUpper(r.PathValue("symbol")), "seq": seq,
		"source": "internal_execution", "trades": trades,
	})
}

func (s *Server) handleCandles(w http.ResponseWriter, r *http.Request) {
	interval := r.URL.Query().Get("interval")
	if interval == "" {
		interval = "1m"
	}
	candles, seq, err := s.trading.Candles(r.Context(), r.PathValue("symbol"), interval, limitParam(r, 100))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"symbol": strings.ToUpper(r.PathValue("symbol")), "seq": seq,
		"source": "internal_execution", "interval": interval, "candles": candles,
	})
}

func (s *Server) handleReference(w http.ResponseWriter, r *http.Request) {
	if s.reference == nil {
		writeError(w, idFrom(r), http.StatusServiceUnavailable, "reference_unavailable",
			"Ourbit reference feed is not enabled on this deployment")
		return
	}
	symbol := r.PathValue("symbol")
	price, err := s.reference.ReferencePrice(r.Context(), symbol)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	resp := map[string]any{"reference_price": price}
	if r.URL.Query().Get("candles") == "1" {
		candles, err := s.reference.ReferenceCandles(r.Context(), symbol, "1m", limitParam(r, 100))
		if err != nil {
			s.tradingError(w, r, err)
			return
		}
		resp["reference_candles"] = candles
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleStream is SSE: depth snapshot first (with seq), then depth updates
// when seq advances, heartbeats otherwise. Clients reconnect with
// ?after_seq= for gap recovery via EventsAfter semantics. ?once=1 returns
// snapshot + missed events and closes (polling).
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")
	depth, err := s.trading.Depth(r.Context(), symbol, 50)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	send := func(event string, v any) {
		raw, _ := json.Marshal(v)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		flusher.Flush()
	}
	var afterSeq int64
	if v := r.URL.Query().Get("after_seq"); v != "" {
		afterSeq, _ = strconv.ParseInt(v, 10, 64)
	}
	if afterSeq > 0 {
		events, seq, err := s.trading.EventsAfter(r.Context(), symbol, afterSeq)
		if err == nil {
			send("events", map[string]any{"seq": seq, "events": events})
		}
	}
	send("depth", depth)
	if r.URL.Query().Get("once") == "1" {
		return
	}
	lastSeq := depth.Seq
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			current, err := s.trading.Depth(r.Context(), symbol, 50)
			if err != nil {
				return
			}
			if current.Seq != lastSeq {
				lastSeq = current.Seq
				send("depth", current)
			} else {
				fmt.Fprintf(w, ": heartbeat\n\n")
				flusher.Flush()
			}
		}
	}
}

type placeOrderBody struct {
	Symbol        string `json:"symbol"`
	Side          string `json:"side"`
	Type          string `json:"type"`
	TimeInForce   string `json:"time_in_force"`
	Price         string `json:"price"`        // limit price or market collar, decimal
	Quantity      string `json:"quantity"`     // base decimal
	QuoteBudget   string `json:"quote_budget"` // market buy, quote decimal
	ClientOrderID string `json:"client_order_id"`
	// Phase 8 advanced orders. Trigger uses local last trade only.
	TriggerPrice    string `json:"trigger_price"`
	TrailingBps     int64  `json:"trailing_bps"`
	OCOGroup        string `json:"oco_group"`
	DisplayQuantity string `json:"display_quantity"`
	ExpiresAt       string `json:"expires_at"` // RFC3339
}

func (s *Server) parsePlace(body placeOrderBody) (trading.PlaceRequest, error) {
	m, err := s.trading.Market(body.Symbol)
	if err != nil {
		return trading.PlaceRequest{}, err
	}
	req := trading.PlaceRequest{
		Symbol: m.Symbol, Side: trading.Side(body.Side),
		Type: trading.OrderType(body.Type), TIF: trading.TimeInForce(body.TimeInForce),
		ClientOrderID: body.ClientOrderID,
	}
	if body.Price != "" {
		ticks, err := m.ParsePrice(body.Price)
		if err != nil {
			return req, err
		}
		req.PriceTicks = ticks
	}
	if body.Quantity != "" {
		lots, err := m.ParseQty(body.Quantity)
		if err != nil {
			return req, err
		}
		req.QtyLots = lots
	}
	if body.TriggerPrice != "" {
		ticks, err := m.ParsePrice(body.TriggerPrice)
		if err != nil {
			return req, err
		}
		req.TriggerTicks = ticks
	}
	if body.DisplayQuantity != "" {
		lots, err := m.ParseQty(body.DisplayQuantity)
		if err != nil {
			return req, err
		}
		req.DisplayLots = lots
	}
	req.TrailingBps = body.TrailingBps
	req.OCOGroup = body.OCOGroup
	if body.ExpiresAt != "" {
		expires, err := time.Parse(time.RFC3339, body.ExpiresAt)
		if err != nil {
			return req, fmt.Errorf("expires_at must be RFC3339")
		}
		req.ExpiresAt = &expires
	}
	if body.QuoteBudget != "" {
		budget, err := m.ParseQuoteBudget(body.QuoteBudget)
		if err != nil {
			return req, err
		}
		req.QuoteBudget = budget
	}
	return req, nil
}

func (s *Server) verifiedGate(w http.ResponseWriter, r *http.Request) bool {
	ac := authFrom(r)
	if ac.Account.Status != "active" || ac.Account.EmailVerifiedAt == nil {
		writeError(w, idFrom(r), http.StatusForbidden, "account_not_verified",
			"verified active account required for trading")
		return false
	}
	return true
}

func (s *Server) handlePlaceOrder(w http.ResponseWriter, r *http.Request) {
	if !s.verifiedGate(w, r) {
		return
	}
	ac := authFrom(r)
	var body placeOrderBody
	if !decodeJSON(w, r, &body) {
		return
	}
	// MM rate-limit tier: active programme accounts get the higher tier.
	limiter := s.orderLimiter
	if program, ok := s.strategy.MMProgramFor(r.Context(), ac.Account.UID, body.Symbol); ok &&
		program.RateLimitPerMin > 60 {
		limiter = s.mmOrderLimiter
	}
	if ok, _ := limiter.Allow(ac.Account.UID); !ok {
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many orders")
		return
	}
	req, err := s.parsePlace(body)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	if m, err := s.trading.Market(req.Symbol); err == nil && req.PriceTicks > 0 && req.QtyLots > 0 {
		if err := s.strategy.CheckMMOrder(r.Context(), ac.Account.UID, req.Symbol,
			m.Notional(req.QtyLots, req.PriceTicks)); err != nil {
			s.strategyError(w, r, err)
			return
		}
	}
	order, replayed, err := s.trading.PlaceOrder(r.Context(), ac.Account.Principal(), req)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	_, _ = s.consumeOutbox(r.Context())
	// Best-effort copy dispatch from settled local fills (gated inside).
	_, _ = s.strategy.ProcessCopySignals(r.Context())
	s.publishUser(ac.Account.UID, "orders")
	s.publishUser(ac.Account.UID, "balances")
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"order": order, "replayed": replayed})
}

func (s *Server) handleOwnOrders(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "ETHUSDT"
	}
	orders, err := s.trading.Orders(r.Context(), symbol, ac.Account.UID)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	if orders == nil {
		orders = []*trading.Order{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

func (s *Server) handleOwnOrder(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "ETHUSDT"
	}
	order, err := s.trading.OrderByID(r.Context(), symbol, ac.Account.UID, r.PathValue("id"))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": order})
}

type cancelOrderBody struct {
	Symbol string `json:"symbol"`
}

func (s *Server) handleCancelOrder(w http.ResponseWriter, r *http.Request) {
	var body cancelOrderBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Symbol == "" {
		body.Symbol = "ETHUSDT"
	}
	ac := authFrom(r)
	order, err := s.trading.CancelOrder(r.Context(), ac.Account.Principal(), body.Symbol, r.PathValue("id"))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	s.publishUser(ac.Account.UID, "orders")
	writeJSON(w, http.StatusOK, map[string]any{"order": order})
}

type cancelAllBody struct {
	Symbol string `json:"symbol"` // empty = all symbols
}

// handleCancelAllOrders cancels every resting/pending order of the
// caller, on one symbol or (empty symbol) on every market. Like
// handleCancelOrder it needs no verified gate: cancelling never moves
// funds in. Returns the cancelled order ids from the trading service.
func (s *Server) handleCancelAllOrders(w http.ResponseWriter, r *http.Request) {
	var body cancelAllBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	symbols := []string{}
	if body.Symbol != "" {
		if _, err := s.trading.Market(body.Symbol); err != nil {
			s.tradingError(w, r, err)
			return
		}
		symbols = []string{strings.ToUpper(body.Symbol)}
	} else {
		for _, m := range s.trading.Markets() {
			symbols = append(symbols, m.Symbol)
		}
	}
	canceled := []string{}
	for _, sym := range symbols {
		ids, err := s.trading.CancelAllForOwner(r.Context(), sym, ac.Account.UID)
		if err != nil {
			s.tradingError(w, r, err)
			return
		}
		canceled = append(canceled, ids...)
	}
	if canceled == nil {
		canceled = []string{}
	}
	s.publishUser(ac.Account.UID, "orders")
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled_order_ids": canceled, "count": len(canceled)})
}

func (s *Server) handleReplaceOrder(w http.ResponseWriter, r *http.Request) {
	if !s.verifiedGate(w, r) {
		return
	}
	var body placeOrderBody
	if !decodeJSON(w, r, &body) {
		return
	}
	req, err := s.parsePlace(body)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	ac := authFrom(r)
	order, err := s.trading.ReplaceOrder(r.Context(), ac.Account.Principal(),
		req.Symbol, r.PathValue("id"), req)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"order": order})
}

func (s *Server) handleOwnTrades(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "ETHUSDT"
	}
	trades, err := s.trading.OwnTrades(r.Context(), symbol, ac.Account.UID, limitParam(r, 50))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	if trades == nil {
		trades = []trading.Trade{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trades": trades})
}

// Staff market read: finance.read or market.list; CS holds neither.
func (s *Server) handleStaffMarketOrders(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	principal := ac.Account.Principal()
	if !rbac.Authorize(principal, rbac.PermFinanceRead) &&
		!rbac.Authorize(principal, rbac.PermMarketList) {
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
		return
	}
	orders, err := s.trading.Orders(r.Context(), r.PathValue("symbol"), "")
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	if orders == nil {
		orders = []*trading.Order{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders})
}

func (s *Server) tradingError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, trading.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, trading.ErrNotFound), errors.Is(err, trading.ErrUnknownMarket):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, trading.ErrMarketDisabled), errors.Is(err, trading.ErrMarketHalted),
		errors.Is(err, trading.ErrOrderState), errors.Is(err, trading.ErrIdempotencyClash):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	case errors.Is(err, ledger.ErrInsufficientFunds):
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "insufficient_funds", "insufficient funds")
	case errors.Is(err, trading.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, trading.ErrFenced):
		writeError(w, idFrom(r), http.StatusServiceUnavailable, "engine_fenced", "matching engine writer fenced; retry")
	default:
		s.log.Error("trading handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}
