package web

import (
	"context"
	"net/http"
	"strconv"

	"github.com/zeroexlive/Velix/internal/email"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Email delivery health: counts + masked recent rows only. Bodies,
// tokens and full recipients are never returned; CS has no
// admin.email.read permission and is denied.
func (s *Server) registerEmailRoutes() {
	s.mux.HandleFunc("GET /staff/v1/admin/email/health",
		s.authed(identity.RealmStaff, s.requirePerm(rbac.PermEmailRead, s.handleEmailHealth)))
}

func (s *Server) handleEmailHealth(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	h, err := s.email.Health(r.Context(), limit)
	if err != nil {
		s.log.Error("email health", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// emailNotice enqueues a transactional notice for a customer account.
// Unconfigured SMTP is a silent no-op here (in-app notification already
// recorded); delivery is never faked.
func (s *Server) emailNotice(ctx context.Context, uid string, kind email.Kind, detail, dedup string) {
	if s.email == nil || !s.email.Configured() {
		return
	}
	acc, err := s.auth.Store.AccountByUID(ctx, identity.RealmCustomer, uid)
	if err != nil {
		return
	}
	_ = s.email.Notice(ctx, kind, acc, detail, dedup)
}

