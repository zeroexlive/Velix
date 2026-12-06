// Package web is the Phase 1 HTTP foundation: health/readiness, public
// locale and route registries, request IDs, security headers and the
// pack's error envelope {code,message,request_id,details}. No trading,
// wallet or auth endpoints exist yet; unknown paths return the envelope,
// never a fake success.
package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/i18n"
	"github.com/zeroexlive/Velix/internal/routes"
)

type Server struct {
	cfg config.Config
	log *slog.Logger
	mux *http.ServeMux
}

func New(cfg config.Config, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	s := &Server{cfg: cfg, log: log, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /readyz", s.ready)
	s.mux.HandleFunc("GET /api/v1/public/locales", s.locales)
	s.mux.HandleFunc("GET /api/v1/public/routes", s.routeRegistry)
	s.mux.HandleFunc("/", s.notFound)
	return s
}

func (s *Server) Handler() http.Handler {
	return s.middleware(s.mux)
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

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestID()
		w.Header().Set("X-Request-Id", id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		ctx := contextWithID(r, id)
		s.log.Info("request", "request_id", id, "method", r.Method, "path", r.URL.Path)
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "request_id", id, "panic", rec)
				writeError(w, id, http.StatusInternalServerError, "internal", "internal error")
			}
		}()
		next.ServeHTTP(w, ctx)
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

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "environment": s.cfg.Env})
}

// ready reports foundation readiness honestly: custody, ledger and
// matching are not implemented, so the service is not trade-ready.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "foundation",
		"environment": s.cfg.Env,
		"trade_ready": false,
		"components": map[string]string{
			"config": "ok", "locales": "ok", "routes": "ok",
			"custody": "not_implemented", "ledger": "not_implemented",
			"matching": "not_implemented", "database": databaseState(s.cfg),
		},
	})
}

func databaseState(cfg config.Config) string {
	if cfg.DatabaseURL == "" {
		return "not_configured"
	}
	return "configured_unverified"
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
