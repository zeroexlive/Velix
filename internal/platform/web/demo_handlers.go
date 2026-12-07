package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/demo"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

// Isolated demo trading HTTP surface. Demo routes only ever touch the
// demo ledger/engine; they never reach live order APIs, real balances,
// withdrawals, transfers, referral commission or copy stats. Guest
// demo sessions use an HttpOnly cookie + double-submit CSRF; signed-in
// customers get a customer-scoped demo account (customer.demo.own).
// Staff/CS realms have no demo permission and are denied.

const (
	demoSessionCookie = "velix_demo_session"
	demoCSRFCookie    = "velix_demo_csrf"
	demoNotice        = "DEMO: synthetic virtual balances only; not withdrawable, transferable or convertible; demo fills never count in real volume/stats"
)

func (s *Server) registerDemoRoutes() {
	s.mux.HandleFunc("POST /api/v1/demo/session", s.handleDemoSession)
	s.mux.HandleFunc("GET /api/v1/demo/account", s.demoAuth(s.handleDemoAccount))
	s.mux.HandleFunc("GET /api/v1/demo/balances", s.demoAuth(s.handleDemoBalances))
	s.mux.HandleFunc("POST /api/v1/demo/reset", s.demoAuth(s.handleDemoReset))
	s.mux.HandleFunc("POST /api/v1/demo/orders", s.demoAuth(s.handleDemoPlaceOrder))
	s.mux.HandleFunc("GET /api/v1/demo/orders", s.demoAuth(s.handleDemoOrders))
	s.mux.HandleFunc("POST /api/v1/demo/orders/{id}/cancel", s.demoAuth(s.handleDemoCancelOrder))
	s.mux.HandleFunc("GET /api/v1/demo/trades", s.demoAuth(s.handleDemoTrades))
	s.mux.HandleFunc("GET /api/v1/demo/markets", s.handleDemoMarkets)
	s.mux.HandleFunc("GET /api/v1/demo/markets/{symbol}/ticker", s.handleDemoTicker)
	s.mux.HandleFunc("GET /api/v1/demo/markets/{symbol}/depth", s.handleDemoDepth)
	s.mux.HandleFunc("GET /api/v1/demo/markets/{symbol}/trades", s.handleDemoPublicTrades)
	s.mux.HandleFunc("GET /api/v1/demo/markets/{symbol}/reference", s.handleDemoReference)
}

type demoCtx struct {
	Account demo.Account
	Guest   bool
}

type ctxKeyDemo struct{}

func contextWithDemo(r *http.Request, dc demoCtx) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), ctxKeyDemo{}, dc))
}

func demoFrom(r *http.Request) demoCtx {
	v, _ := r.Context().Value(ctxKeyDemo{}).(demoCtx)
	return v
}

func demoAccountView(a demo.Account, guest bool) map[string]any {
	return map[string]any{
		"id": a.ID, "guest": guest, "generation": a.Generation,
		"demo": true, "notice": demoNotice,
		"virtual_balance": demo.VirtualBalance,
		"created_at":      a.CreatedAt, "updated_at": a.UpdatedAt,
	}
}

// handleDemoSession starts (or resumes) a demo session: customer-scoped
// when a customer session cookie is present, otherwise a new guest
// demo account. Rate-limited per IP for guest creation.
func (s *Server) handleDemoSession(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName(identity.RealmCustomer)); err == nil && cookie.Value != "" {
		acc, sess, err := s.auth.Authenticate(r.Context(), identity.RealmCustomer, cookie.Value)
		if err != nil {
			writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "session invalid or expired")
			return
		}
		csrf := r.Header.Get("X-CSRF-Token")
		if csrf == "" || !bytes.Equal(auth.HashToken(csrf), sess.CSRFHash) {
			writeError(w, idFrom(r), http.StatusForbidden, "csrf_failed", "missing or invalid CSRF token")
			return
		}
		if !rbac.Authorize(acc.Principal(), rbac.PermCustomerDemoOwn) {
			writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
			return
		}
		account, err := s.demo.EnsureCustomerAccount(r.Context(), acc.UID)
		if err != nil {
			s.demoError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"account": demoAccountView(account, false)})
		return
	}
	// Resume an existing guest session if the cookie is valid.
	if cookie, err := r.Cookie(demoSessionCookie); err == nil && cookie.Value != "" {
		if account, err := s.demo.GuestAccount(r.Context(), cookie.Value); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"account": demoAccountView(account, true)})
			return
		}
	}
	if ok, _ := s.demoSessionLimiter.Allow(clientIP(r)); !ok {
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many demo sessions")
		return
	}
	account, token, err := s.demo.CreateGuestAccount(r.Context())
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	var b [24]byte
	_, _ = rand.Read(b[:])
	csrf := hex.EncodeToString(b[:])
	secure := s.cfg.Env != "sandbox"
	http.SetCookie(w, &http.Cookie{Name: demoSessionCookie, Value: token, Path: "/api/v1/demo",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure,
		Expires: time.Now().Add(30 * 24 * time.Hour)})
	http.SetCookie(w, &http.Cookie{Name: demoCSRFCookie, Value: csrf, Path: "/",
		SameSite: http.SameSiteLaxMode, Secure: secure,
		Expires: time.Now().Add(30 * 24 * time.Hour)})
	writeJSON(w, http.StatusCreated, map[string]any{"account": demoAccountView(account, true)})
}

// demoAuth resolves a customer or guest demo account. Staff cookies are
// never accepted here (staff/CS have no demo permission).
func (s *Server) demoAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionCookieName(identity.RealmCustomer)); err == nil && cookie.Value != "" {
			acc, sess, err := s.auth.Authenticate(r.Context(), identity.RealmCustomer, cookie.Value)
			if err != nil {
				writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "session invalid or expired")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				csrf := r.Header.Get("X-CSRF-Token")
				if csrf == "" || !bytes.Equal(auth.HashToken(csrf), sess.CSRFHash) {
					writeError(w, idFrom(r), http.StatusForbidden, "csrf_failed", "missing or invalid CSRF token")
					return
				}
			}
			if !rbac.Authorize(acc.Principal(), rbac.PermCustomerDemoOwn) {
				writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
				return
			}
			account, err := s.demo.EnsureCustomerAccount(r.Context(), acc.UID)
			if err != nil {
				s.demoError(w, r, err)
				return
			}
			ctx := contextWithDemo(r, demoCtx{Account: account, Guest: false})
			next(w, ctx)
			return
		}
		cookie, err := r.Cookie(demoSessionCookie)
		if err != nil || cookie.Value == "" {
			writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "demo session required")
			return
		}
		account, err := s.demo.GuestAccount(r.Context(), cookie.Value)
		if err != nil {
			writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "demo session invalid")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			csrfCookie, err := r.Cookie(demoCSRFCookie)
			header := r.Header.Get("X-CSRF-Token")
			if err != nil || header == "" || header != csrfCookie.Value {
				writeError(w, idFrom(r), http.StatusForbidden, "csrf_failed", "missing or invalid CSRF token")
				return
			}
		}
		next(w, contextWithDemo(r, demoCtx{Account: account, Guest: true}))
	}
}

func (s *Server) handleDemoAccount(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{"account": demoAccountView(dc.Account, dc.Guest)})
}

func (s *Server) handleDemoBalances(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	balances, err := s.demo.Balances(r.Context(), dc.Account)
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"balances": balances, "demo": true, "notice": demoNotice})
}

func (s *Server) handleDemoReset(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !body.Confirm {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "confirm:true required to reset demo balance")
		return
	}
	if ok, _ := s.demoOrderLimiter.Allow("reset:" + dc.Account.ID); !ok {
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many demo resets")
		return
	}
	account, err := s.demo.Reset(r.Context(), dc.Account)
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": demoAccountView(account, dc.Guest)})
}

func (s *Server) handleDemoPlaceOrder(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	if ok, _ := s.demoOrderLimiter.Allow(dc.Account.ID); !ok {
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many demo orders")
		return
	}
	var body placeOrderBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.TriggerPrice != "" || body.TrailingBps != 0 || body.OCOGroup != "" || body.DisplayQuantity != "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"advanced orders are not available in demo")
		return
	}
	req, err := s.parseDemoPlace(body)
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	order, replayed, err := s.demo.PlaceOrder(r.Context(), dc.Account, req)
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"order": order, "replayed": replayed, "demo": true, "notice": demoNotice})
}

// parseDemoPlace converts decimals against the DEMO market registry
// (same definitions, separate book).
func (s *Server) parseDemoPlace(body placeOrderBody) (trading.PlaceRequest, error) {
	m, err := s.demo.Trading().Market(body.Symbol)
	if err != nil {
		return trading.PlaceRequest{}, err
	}
	req := trading.PlaceRequest{Symbol: m.Symbol, Side: trading.Side(body.Side),
		Type: trading.OrderType(body.Type), TIF: trading.TimeInForce(body.TimeInForce),
		ClientOrderID: body.ClientOrderID}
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
	if body.QuoteBudget != "" {
		budget, err := m.ParseQuoteBudget(body.QuoteBudget)
		if err != nil {
			return req, err
		}
		req.QuoteBudget = budget
	}
	return req, nil
}

func (s *Server) handleDemoOrders(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "ETHUSDT"
	}
	orders, err := s.demo.Orders(r.Context(), dc.Account, symbol)
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	if orders == nil {
		orders = []*trading.Order{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": orders, "demo": true})
}

func (s *Server) handleDemoCancelOrder(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	var body struct {
		Symbol string `json:"symbol"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Symbol == "" {
		body.Symbol = "ETHUSDT"
	}
	order, err := s.demo.CancelOrder(r.Context(), dc.Account, body.Symbol, r.PathValue("id"))
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": order, "demo": true})
}

func (s *Server) handleDemoTrades(w http.ResponseWriter, r *http.Request) {
	dc := demoFrom(r)
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "ETHUSDT"
	}
	trades, err := s.demo.OwnTrades(r.Context(), dc.Account, symbol, limitParam(r, 50))
	if err != nil {
		s.demoError(w, r, err)
		return
	}
	if trades == nil {
		trades = []trading.Trade{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trades": trades, "demo": true, "notice": demoNotice})
}

// Demo market data is labelled demo and comes only from demo fills.
func (s *Server) handleDemoMarkets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"markets": s.demo.Trading().Markets(), "demo": true, "notice": demoNotice,
		"source": "demo_internal_execution",
	})
}

func (s *Server) handleDemoTicker(w http.ResponseWriter, r *http.Request) {
	ticker, err := s.demo.Trading().Ticker(r.Context(), r.PathValue("symbol"))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	ticker.Source = "demo_internal_execution"
	writeJSON(w, http.StatusOK, map[string]any{"ticker": ticker, "demo": true})
}

func (s *Server) handleDemoDepth(w http.ResponseWriter, r *http.Request) {
	depth, err := s.demo.Trading().Depth(r.Context(), r.PathValue("symbol"), limitParam(r, 50))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	depth.Source = "demo_internal_execution"
	writeJSON(w, http.StatusOK, map[string]any{"depth": depth, "demo": true})
}

func (s *Server) handleDemoPublicTrades(w http.ResponseWriter, r *http.Request) {
	trades, seq, err := s.demo.Trading().RecentTrades(r.Context(), r.PathValue("symbol"), limitParam(r, 50))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"seq": seq, "trades": trades,
		"source": "demo_internal_execution", "demo": true})
}

// Reference price in demo is Ourbit reference-only, never execution.
func (s *Server) handleDemoReference(w http.ResponseWriter, r *http.Request) {
	if s.reference == nil {
		writeError(w, idFrom(r), http.StatusServiceUnavailable, "reference_unavailable",
			"Ourbit reference feed is not enabled on this deployment")
		return
	}
	price, err := s.reference.ReferencePrice(r.Context(), r.PathValue("symbol"))
	if err != nil {
		s.tradingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reference_price": price, "demo": true,
		"note": "external_reference only; never demo or real execution"})
}

func (s *Server) demoError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, demo.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "demo account not found")
	case errors.Is(err, demo.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, demo.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	default:
		s.tradingError(w, r, err)
	}
}
