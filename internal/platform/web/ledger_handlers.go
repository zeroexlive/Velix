package web

import (
	"errors"
	"net/http"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Phase 2 ledger HTTP surface: public asset registry (all variants
// disabled), customer own balances, finance read models and maker/checker
// adjustments. No generic journal/balance CRUD, no deposit/withdrawal or
// transfer endpoints, no sandbox credit endpoint.
func (s *Server) registerLedgerRoutes() {
	s.mux.HandleFunc("GET /api/v1/public/assets", s.handlePublicAssets)
	s.mux.HandleFunc("GET /api/v1/wallet/balances",
		s.customerAuth("read", rbac.PermCustomerWalletOwn, s.handleOwnBalances))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/trial-balance", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermFinanceRead, s.handleTrialBalance)))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/reconciliation", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermFinanceRead, s.handleReconciliation)))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/journals/{id}", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermFinanceRead, s.handleJournal)))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/adjustments", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermFinanceRead, s.handleListAdjustments)))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/adjustments", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermJournalPropose, s.requireStepUp(s.handleProposeAdjustment))))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/adjustments/{id}/approve", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermJournalApprove, s.requireStepUp(s.handleApproveAdjustment))))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/adjustments/{id}/reject", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermJournalApprove, s.requireStepUp(s.handleRejectAdjustment))))
}

func (s *Server) handlePublicAssets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"assets":   assets.All(),
		"variants": assets.Variants(),
		"note":     "all network variants disabled until listing + custody verification; no BTC",
	})
}

func (s *Server) handleOwnBalances(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	// Own-object only: the UID comes from the session, never the request.
	balances, err := s.ledger.UserBalances(r.Context(), ac.Account.UID)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	if balances == nil {
		balances = []ledger.UserBalance{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"balances": balances, "trade_ready": false,
		"note": "ledger foundation; deposits/withdrawals not implemented",
	})
}

func (s *Server) handleTrialBalance(w http.ResponseWriter, r *http.Request) {
	rows, err := s.ledger.TrialBalance(r.Context())
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	if rows == nil {
		rows = []ledger.TrialBalanceRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trial_balance": rows})
}

func (s *Server) handleReconciliation(w http.ResponseWriter, r *http.Request) {
	// Phase 5 three-way reconciliation (ledger vs custody-reported vs
	// deposit/withdrawal records); unknown is fail-closed, never "ok"
	// without custody totals.
	s.handleReconThreeWay(w, r)
}

func (s *Server) handleJournal(w http.ResponseWriter, r *http.Request) {
	j, err := s.ledger.JournalByID(r.Context(), r.PathValue("id"))
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"journal": journalView(j)})
}

func (s *Server) handleListAdjustments(w http.ResponseWriter, r *http.Request) {
	adjs, err := s.ledger.ListAdjustments(r.Context(),
		r.URL.Query().Get("status"), limitParam(r, 100))
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adjustments": adjs})
}

type proposeAdjustmentBody struct {
	OwnerUID       string `json:"owner_uid"`
	AssetID        string `json:"asset_id"`
	Direction      string `json:"direction"`
	AmountAtomic   string `json:"amount_atomic"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotency_key"`
}

func (s *Server) handleProposeAdjustment(w http.ResponseWriter, r *http.Request) {
	var body proposeAdjustmentBody
	if !decodeJSON(w, r, &body) {
		return
	}
	amount, err := ledger.ParseAtomic(body.AmountAtomic)
	if err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "amount_atomic must be an integer string")
		return
	}
	ac := authFrom(r)
	ownerUID := body.OwnerUID
	if acc, rerr := s.resolveCustomerUID(r.Context(), ownerUID); rerr == nil {
		ownerUID = acc.UID
	}
	adj, replayed, err := s.ledger.ProposeAdjustment(r.Context(), ac.Account.Principal(),
		ownerUID, body.AssetID, body.Direction, amount, body.Reason, body.IdempotencyKey)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"adjustment": adj, "replayed": replayed})
}

type approveAdjustmentBody struct {
	IdempotencyKey string `json:"idempotency_key"`
}

func (s *Server) handleApproveAdjustment(w http.ResponseWriter, r *http.Request) {
	var body approveAdjustmentBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	adj, replayed, err := s.ledger.ApproveAdjustment(r.Context(), ac.Account.Principal(),
		r.PathValue("id"), body.IdempotencyKey)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adjustment": adj, "replayed": replayed})
}

func (s *Server) handleRejectAdjustment(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	adj, err := s.ledger.RejectAdjustment(r.Context(), ac.Account.Principal(), r.PathValue("id"))
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"adjustment": adj})
}

func (s *Server) ledgerError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ledger.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	case errors.Is(err, ledger.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, ledger.ErrIdempotencyConflict):
		writeError(w, idFrom(r), http.StatusConflict, "idempotency_conflict", "idempotency key reused with different payload")
	case errors.Is(err, ledger.ErrInsufficientFunds):
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "insufficient_funds", "insufficient funds")
	case errors.Is(err, ledger.ErrValidation), errors.Is(err, assets.ErrUnknownAsset):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, ledger.ErrAdjustmentState), errors.Is(err, ledger.ErrHoldState):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	default:
		s.log.Error("ledger handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}
