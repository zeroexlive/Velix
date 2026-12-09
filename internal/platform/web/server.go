// Package web is the Phase 1 HTTP layer: health/readiness/metrics, public
// registries, customer + staff auth (separate realms/cookies), CSRF,
// default-deny RBAC middleware and the error envelope
// {code,message,request_id,details}. No trading/wallet endpoints exist;
// unknown paths return the envelope, never a fake success.
package web

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/api"
	"github.com/zeroexlive/Velix/internal/account"
	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/coverage"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/demo"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/email"
	"github.com/zeroexlive/Velix/internal/i18n"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/launchgate"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/monitoring"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/referral"
	"github.com/zeroexlive/Velix/internal/routes"
	"github.com/zeroexlive/Velix/internal/strategy"
	"github.com/zeroexlive/Velix/internal/support"
	"github.com/zeroexlive/Velix/internal/trading"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

type Server struct {
	cfg                   config.Config
	log                   *slog.Logger
	mux                   *http.ServeMux
	auth                  *auth.Service
	ledger                *ledger.Service
	deposits              *deposits.Service
	trading               *trading.Service
	reference             *trading.ReferenceClient
	withdrawals           *withdrawals.Service
	account               *account.Service
	support               *support.Service
	strategy              *strategy.Service
	launchgate            *launchgate.Service
	coverage              *coverage.Service
	referral              *referral.Service
	demo                  *demo.Service
	email                 *email.Service
	demoSessionLimiter    *auth.Limiter
	demoOrderLimiter      *auth.Limiter
	referralVerifyLimiter *auth.Limiter
	publicIntakeLimiter   *auth.Limiter
	mmOrderLimiter        *auth.Limiter
	wsMu                  sync.Mutex
	wsClients             map[*wsClient]bool
	orderLimiter          *auth.Limiter
	withdrawalLimiter     *auth.Limiter
	storeKind             string // "postgres" | "memory_dev_only"
	metrics               *metrics
	// V22: custom-role definitions + alert acknowledgements. Defaults
	// are in-memory (NewWithTrading); cmd/api swaps in the PostgreSQL
	// stores via SetV22Stores.
	roleStore  rbac.RoleStore
	authorizer *rbac.Authorizer
	monitoring monitoring.Store
}

// New builds a server with an in-memory auth store (sandbox dev/tests).
func New(cfg config.Config, log *slog.Logger) *Server {
	store := auth.NewMemoryStore()
	return NewWithAuth(cfg, log, auth.NewService(store, nil, cfg.MFAKey), "memory_dev_only")
}

func NewWithAuth(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string) *Server {
	return NewWithLedger(cfg, log, svc, storeKind,
		ledger.NewService(ledger.NewMemoryStore(), cfg.Env == config.EnvSandbox))
}

func NewWithLedger(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service) *Server {
	dep := deposits.NewService(deposits.NewMemoryStore(), led, custody.Unavailable{},
		nil, "", string(cfg.Env))
	return NewWithDeposits(cfg, log, svc, storeKind, led, dep)
}

func NewWithDeposits(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service) *Server {
	var ref *trading.ReferenceClient
	if cfg.OurbitReference {
		ref = trading.NewReferenceClient("")
	}
	return NewWithTrading(cfg, log, svc, storeKind, led, dep,
		trading.NewService(trading.NewMemoryStore(), led, cfg.SandboxMarkets), ref)
}

// NewWithDemo is the isolated-demo constructor.
func NewWithDemo(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service, strat *strategy.Service, gates *launchgate.Service, cov *coverage.Service, refSvc *referral.Service, demoSvc *demo.Service) *Server {
	s := NewWithReferral(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct, sup, strat, gates, cov, refSvc)
	if demoSvc != nil {
		s.demo = demoSvc
	}
	return s
}

// NewWithEmail is the email-tranche constructor.
func NewWithEmail(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service, strat *strategy.Service, gates *launchgate.Service, cov *coverage.Service, refSvc *referral.Service, demoSvc *demo.Service, emailSvc *email.Service) *Server {
	s := NewWithDemo(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct, sup, strat, gates, cov, refSvc, demoSvc)
	if emailSvc != nil {
		s.email = emailSvc
	}
	return s
}

// NewWithReferral is the referral/affiliate constructor.
func NewWithReferral(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service, strat *strategy.Service, gates *launchgate.Service, cov *coverage.Service, refSvc *referral.Service) *Server {
	s := NewWithCoverage(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct, sup, strat, gates, cov)
	if refSvc != nil {
		s.referral = refSvc
	}
	return s
}

// NewWithCoverage is the coverage-tranche constructor.
func NewWithCoverage(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service, strat *strategy.Service, gates *launchgate.Service, cov *coverage.Service) *Server {
	s := NewWithLaunchGate(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct, sup, strat, gates)
	if cov != nil {
		s.coverage = cov
	}
	return s
}

// NewWithLaunchGate is the full Phase 9 constructor.
func NewWithLaunchGate(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service, strat *strategy.Service, gates *launchgate.Service) *Server {
	s := NewWithStrategy(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct, sup, strat)
	if gates != nil {
		s.launchgate = gates
	}
	return s
}

// NewWithStrategy is the full Phase 8 constructor.
func NewWithStrategy(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service, strat *strategy.Service) *Server {
	s := NewWithSupport(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct, sup)
	if strat != nil {
		s.strategy = strat
	}
	return s
}

// NewWithSupport is the full Phase 7 constructor.
func NewWithSupport(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service, sup *support.Service) *Server {
	s := NewWithAccount(cfg, log, svc, storeKind, led, dep, trd, ref, wd, acct)
	if sup != nil {
		s.support = sup
	}
	return s
}

// NewWithAccount is the full Phase 6 constructor.
func NewWithAccount(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service, acct *account.Service) *Server {
	s := NewWithWithdrawals(cfg, log, svc, storeKind, led, dep, trd, ref, wd)
	if acct != nil {
		s.account = acct
	}
	return s
}

// NewWithWithdrawals is the full Phase 5 constructor.
func NewWithWithdrawals(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient, wd *withdrawals.Service) *Server {
	s := NewWithTrading(cfg, log, svc, storeKind, led, dep, trd, ref)
	s.withdrawals = wd
	return s
}

func NewWithTrading(cfg config.Config, log *slog.Logger, svc *auth.Service, storeKind string, led *ledger.Service, dep *deposits.Service, trd *trading.Service, ref *trading.ReferenceClient) *Server {
	if log == nil {
		log = slog.Default()
	}
	wd := withdrawals.NewService(withdrawals.NewMemoryStore(), led, dep.Custody,
		dep.Store, cfg.WithdrawalNetworks, cfg.TreasuryWallets,
		cfg.CustodiumWebhookKey, string(cfg.Env))
	s := &Server{cfg: cfg, log: log, mux: http.NewServeMux(), auth: svc, ledger: led, deposits: dep,
		trading: trd, reference: ref, withdrawals: wd,
		account:               account.NewService(account.NewMemoryStore()),
		support:               support.NewService(support.NewMemoryStore()),
		strategy:              strategy.NewService(strategy.NewMemoryStore(), trd, led, cfg.StrategiesEnabled),
		launchgate:            launchgate.NewService(launchgate.NewMemoryStore()),
		coverage:              coverage.NewService(coverage.NewMemoryStore()),
		referral:              referral.NewService(referral.NewMemoryStore(), led),
		demo:                  demo.NewMemoryService(),
		email:                 email.NewService(email.NewMemoryStore(), nil, "", "", nil),
		demoSessionLimiter:    auth.NewLimiter(10, time.Minute, nil),
		demoOrderLimiter:      auth.NewLimiter(60, time.Minute, nil),
		referralVerifyLimiter: auth.NewLimiter(30, time.Minute, nil),
		publicIntakeLimiter:   auth.NewLimiter(30, time.Minute, nil),
		mmOrderLimiter:        auth.NewLimiter(600, time.Minute, nil),
		wsClients:             map[*wsClient]bool{},
		orderLimiter:          auth.NewLimiter(60, time.Minute, nil),
		withdrawalLimiter:     auth.NewLimiter(10, time.Minute, nil),
		storeKind:             storeKind, metrics: newMetrics(),
		roleStore:  rbac.NewMemoryRoleStore(),
		monitoring: monitoring.NewMemoryStore()}
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /readyz", s.ready)
	s.mux.HandleFunc("GET /openapi.yaml", s.handleOpenAPI)
	s.mux.HandleFunc("GET /api/openapi.json", s.handleOpenAPIJSON)
	s.mux.HandleFunc("GET /metrics", s.metricsHandler)
	s.mux.HandleFunc("GET /api/v1/public/locales", s.locales)
	s.mux.HandleFunc("GET /api/v1/public/routes", s.routeRegistry)
	s.registerAuthRoutes()
	s.registerLedgerRoutes()
	s.registerDepositRoutes()
	s.registerTradingRoutes()
	s.registerWithdrawalRoutes()
	s.registerAccountRoutes()
	s.registerAdminRoutes()
	s.registerSupportRoutes()
	s.registerStrategyRoutes()
	s.registerLaunchGateRoutes()
	s.registerCoverageRoutes()
	s.registerTransferPreviewRoutes()
	s.registerReferralRoutes()
	s.registerPublicRoutes()
	s.registerPublicSiteV10Routes()
	s.registerDemoRoutes()
	s.registerEmailRoutes()
	s.registerWSRoutes()
	s.mux.HandleFunc("/", s.notFound)
	s.authorizer = rbac.NewAuthorizer(s.roleStore)
	return s
}

// SetV22Stores swaps the in-memory V22 stores for the PostgreSQL ones
// (cmd/api only, before the server starts serving).
func (s *Server) SetV22Stores(roleStore rbac.RoleStore, monStore monitoring.Store) {
	if roleStore != nil {
		s.roleStore = roleStore
		s.authorizer = rbac.NewAuthorizer(roleStore)
	}
	if monStore != nil {
		s.monitoring = monStore
	}
}

// authorize enforces a permission against built-in roles first and
// custom-role definitions second (see internal/rbac.Authorizer).
func (s *Server) authorize(p identity.Principal, perm rbac.Permission) bool {
	if s.authorizer == nil {
		return rbac.Authorize(p, perm)
	}
	return s.authorizer.Authorize(p, perm)
}

func (s *Server) Handler() http.Handler { return s.middleware(s.mux) }

// RedactingHandler wraps a slog handler, replacing sensitive attribute
// values. Use for all Velix logging.
func RedactingHandler(next slog.Handler) slog.Handler {
	return &redactHandler{next: next}
}

type redactHandler struct{ next slog.Handler }

func (h *redactHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}
func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &redactHandler{next: h.next.WithAttrs(redactAttrs(attrs))}
}
func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{next: h.next.WithGroup(name)}
}
func (h *redactHandler) Handle(ctx context.Context, r slog.Record) error {
	nr := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		nr.AddAttrs(redactAttrs([]slog.Attr{a})...)
		return true
	})
	return h.next.Handle(ctx, nr)
}

func redactAttrs(attrs []slog.Attr) []slog.Attr {
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		k := strings.ToLower(a.Key)
		if strings.Contains(k, "password") || strings.Contains(k, "token") ||
			strings.Contains(k, "secret") || strings.Contains(k, "cookie") ||
			strings.Contains(k, "authorization") || strings.Contains(k, "email") ||
			strings.Contains(k, "database_url") || strings.Contains(k, "mfa_key") ||
			strings.Contains(k, "smtp") || strings.Contains(k, "outbox_key") || strings.Contains(k, "body") ||
			strings.Contains(k, "signature") || strings.Contains(k, "api_key") {
			out[i] = slog.String(a.Key, "[redacted]")
		} else {
			out[i] = a
		}
	}
	return out
}

func requestID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req_unknown"
	}
	return "req_" + hex.EncodeToString(b[:])
}

type ctxKey string

const requestIDKey ctxKey = "request_id"

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Flush delegates for SSE streaming.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack delegates for WebSocket upgrade.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hj.Hijack()
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := requestID()
		w.Header().Set("X-Request-Id", id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		sw := &statusWriter{ResponseWriter: w, status: 200}
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "request_id", id, "panic", rec)
				writeError(sw, id, http.StatusInternalServerError, "internal", "internal error")
			}
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			s.metrics.observe(route, sw.status, time.Since(start))
			s.log.Info("request", "request_id", id, "method", r.Method,
				"path", r.URL.Path, "status", sw.status,
				"duration_ms", time.Since(start).Milliseconds())
		}()
		// Staff routes may be pinned to admin/support hostnames.
		if strings.HasPrefix(r.URL.Path, "/staff/") && len(s.cfg.StaffHosts) > 0 {
			host := strings.ToLower(r.Host)
			allowed := false
			for _, h := range s.cfg.StaffHosts {
				if host == h {
					allowed = true
				}
			}
			if !allowed {
				writeError(sw, id, http.StatusForbidden, "staff_host_denied", "staff routes are not served on this host")
				return
			}
		}
		next.ServeHTTP(sw, contextWithID(r, id))
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, reqID string, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"code": code, "message": message, "request_id": reqID,
		"details": map[string]any{},
	})
}

// handleOpenAPI serves the repo's published OpenAPI spec verbatim; it is
// the public contract, so no auth is required.
func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(api.Spec)
}

// handleOpenAPIJSON serves the same spec as JSON (mechanical conversion
// of api/openapi.yaml at first use; see api.SpecJSONBytes). V23.
func (s *Server) handleOpenAPIJSON(w http.ResponseWriter, r *http.Request) {
	body, err := api.SpecJSONBytes()
	if err != nil {
		s.log.Error("openapi json", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "environment": s.cfg.Env})
}

// ready reports readiness honestly: trade_ready stays false until ledger,
// matching and custody exist and pass their gates.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	dbState := s.storeKind
	status := http.StatusOK
	if s.storeKind == "postgres" {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.auth.Store.Ping(ctx); err != nil {
			dbState = "unreachable"
			status = http.StatusServiceUnavailable
		} else {
			dbState = "ok"
		}
	}
	matchingState := "disabled"
	if len(s.cfg.SandboxMarkets) > 0 {
		matchingState = "enabled_sandbox"
	}
	strategiesState := "disabled"
	if s.cfg.StrategiesEnabled {
		strategiesState = "enabled_sandbox"
	}
	withdrawalsState := "disabled"
	if len(s.cfg.WithdrawalNetworks) > 0 {
		withdrawalsState = "enabled_sandbox"
	}
	custodyState := "not_configured"
	if s.cfg.CustodyEnabled {
		custodyState = "configured_sandbox"
	}
	mfa := "unavailable_no_key"
	if len(s.cfg.MFAKey) == 32 {
		mfa = "ok"
	}
	writeJSON(w, status, map[string]any{
		"status":      "foundation",
		"environment": s.cfg.Env,
		"trade_ready": false,
		"components": map[string]string{
			"config": "ok", "locales": "ok", "routes": "ok", "auth": "ok",
			"mfa": mfa, "email_delivery": s.email.State(),
			"custody": custodyState, "ledger": "foundation",
			"matching": matchingState, "database": dbState,
			"withdrawals": withdrawalsState, "websocket": "ok",
			"notifications": "in_app", "support": "tickets",
			"admin": "console", "strategies": strategiesState,
			"advanced_orders": "sandbox", "sdk": "in_repo",
			"launch_gates": "blocked", "pilot_decision": "no_go", "coverage": "sandbox_records", "referral": "sandbox_default_off", "demo": "isolated_synthetic",
		},
	})
}

func (s *Server) locales(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"default": s.cfg.DefaultLocale, "locales": i18n.All(),
	})
}

func (s *Server) routeRegistry(w http.ResponseWriter, r *http.Request) {
	all, err := routes.All()
	if err != nil {
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "route registry unavailable")
		return
	}
	counts, _ := routes.Counts()
	writeJSON(w, http.StatusOK, map[string]any{"counts": counts, "routes": all})
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "route not found")
}
