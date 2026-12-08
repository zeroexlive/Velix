package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

// Phase 5 HTTP surface: customer withdrawal quote/request/list/cancel and
// address book (verified-active + step-up for request), staff finance
// review/approve/reject/dispatch (maker-checker, step-up), treasury and
// reconciliation reads, CS redacted withdrawal read. Withdrawals are
// disabled by default: requests then fail 409 honestly.
func (s *Server) registerWithdrawalRoutes() {
	cust := func(h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmCustomer, s.requirePerm(rbac.PermCustomerWalletOwn, h))
	}
	s.mux.HandleFunc("POST /api/v1/wallet/withdrawal-quote", cust(s.handleWithdrawalQuote))
	s.mux.HandleFunc("POST /api/v1/wallet/fee-estimate", cust(s.handleFeeEstimate))
	s.mux.HandleFunc("POST /api/v1/wallet/address-validate", cust(s.handleAddressValidate))
	s.mux.HandleFunc("POST /api/v1/wallet/withdrawals", cust(s.requireStepUp(s.handleRequestWithdrawal)))
	s.mux.HandleFunc("GET /api/v1/wallet/withdrawals", s.customerAuth("read", rbac.PermCustomerWalletOwn, s.handleListWithdrawals))
	s.mux.HandleFunc("GET /api/v1/wallet/withdrawals/{id}", s.customerAuth("read", rbac.PermCustomerWalletOwn, s.handleGetWithdrawal))
	s.mux.HandleFunc("POST /api/v1/wallet/withdrawals/{id}/cancel", cust(s.requireStepUp(s.handleCancelWithdrawal)))
	s.mux.HandleFunc("GET /api/v1/wallet/address-book", cust(s.handleListAddressBook))
	s.mux.HandleFunc("POST /api/v1/wallet/address-book", cust(s.requireStepUp(s.handleAddAddressBook)))
	s.mux.HandleFunc("DELETE /api/v1/wallet/address-book/{id}", cust(s.requireStepUp(s.handleDeleteAddressBook)))
	s.mux.HandleFunc("PATCH /api/v1/wallet/address-book/{id}", cust(s.requireStepUp(s.handleUpdateAddressBookLabel)))

	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	s.mux.HandleFunc("GET /staff/v1/admin/finance/withdrawals",
		staff(rbac.PermFinanceRead, s.handleStaffWithdrawals))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/withdrawals/{id}",
		staff(rbac.PermFinanceRead, s.handleStaffWithdrawal))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/withdrawals/{id}/review",
		staff(rbac.PermPayoutReview, s.requireStepUp(s.handleReviewWithdrawal)))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/withdrawals/{id}/approve",
		staff(rbac.PermPayoutApprove, s.requireStepUp(s.handleApproveWithdrawal)))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/withdrawals/{id}/reject",
		staff(rbac.PermPayoutApprove, s.requireStepUp(s.handleRejectWithdrawal)))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/withdrawals/{id}/dispatch",
		staff(rbac.PermPayoutApprove, s.requireStepUp(s.handleDispatchWithdrawal)))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/withdrawals/{id}/poll",
		staff(rbac.PermFinanceRead, s.handlePollWithdrawal))
	// GET reconciliation route is registered in ledger_handlers.go and
	// delegates to handleReconThreeWay (Phase 5 three-way view).
	s.mux.HandleFunc("POST /staff/v1/admin/finance/reconciliation/snapshot",
		staff(rbac.PermFinanceRead, s.requireStepUp(s.handleReconSnapshot)))
	s.mux.HandleFunc("GET /staff/v1/admin/treasury",
		staff(rbac.PermTreasuryRead, s.handleTreasury))
	s.mux.HandleFunc("GET /staff/v1/admin/treasury/sweeps",
		staff(rbac.PermTreasuryRead, s.handleListSweeps))
	s.mux.HandleFunc("POST /staff/v1/admin/treasury/sweeps",
		staff(rbac.PermPayoutReview, s.requireStepUp(s.handleCreateSweep)))
	s.mux.HandleFunc("POST /staff/v1/admin/users/{uid}/withdrawal-freeze",
		staff(rbac.PermUserRestrictApprove, s.requireStepUp(s.handleFreeze)))
	s.mux.HandleFunc("DELETE /staff/v1/admin/users/{uid}/withdrawal-freeze",
		staff(rbac.PermUserRestrictApprove, s.requireStepUp(s.handleUnfreeze)))
	s.mux.HandleFunc("GET /staff/v1/admin/finance/fee-policies",
		staff(rbac.PermFinanceRead, s.handleListFeePolicies))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/fee-policies",
		staff(rbac.PermPayoutReview, s.requireStepUp(s.handleProposeFeePolicy)))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/fee-policies/{id}/approve",
		staff(rbac.PermPayoutApprove, s.requireStepUp(s.handleDecideFeePolicy(true))))
	s.mux.HandleFunc("POST /staff/v1/admin/finance/fee-policies/{id}/reject",
		staff(rbac.PermPayoutApprove, s.requireStepUp(s.handleDecideFeePolicy(false))))
	s.mux.HandleFunc("GET /staff/v1/cs/withdrawals/{id}",
		staff(rbac.PermSupportCaseRead, s.handleCSWithdrawal))
}

type withdrawalBody struct {
	Network        string `json:"network"`
	AssetID        string `json:"asset_id"`
	Destination    string `json:"destination_address"`
	Memo           string `json:"memo"`
	Amount         string `json:"amount"`
	IdempotencyKey string `json:"idempotency_key"`
	Label          string `json:"label"`
	Reason         string `json:"reason"`
	Note           string `json:"note"`
	WalletID       string `json:"wallet_id"`
	Flat           string `json:"flat"`
	Min            string `json:"min"`
	Max            string `json:"max"`
	Bps            int    `json:"bps"`
}

func (b *withdrawalBody) normalize() {
	b.Network = strings.ToLower(strings.TrimSpace(b.Network))
	b.AssetID = strings.ToUpper(strings.TrimSpace(b.AssetID))
	b.Destination = strings.TrimSpace(b.Destination)
	b.Amount = strings.TrimSpace(b.Amount)
}

func (s *Server) requireActiveCustomer(w http.ResponseWriter, r *http.Request) bool {
	if authFrom(r).Account.Status != "active" {
		writeError(w, idFrom(r), http.StatusForbidden, "account_not_verified",
			"verified active account required for withdrawals")
		return false
	}
	return true
}

func (s *Server) handleWithdrawalQuote(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	quote, err := s.withdrawals.Quote(r.Context(), body.Network, body.AssetID, body.Amount)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quote": quote})
}

func (s *Server) handleRequestWithdrawal(w http.ResponseWriter, r *http.Request) {
	if !s.requireActiveCustomer(w, r) {
		return
	}
	if ok, _ := s.withdrawalLimiter.Allow(authFrom(r).Account.UID); !ok {
		writeError(w, idFrom(r), http.StatusTooManyRequests, "rate_limited", "too many withdrawal requests")
		return
	}
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	if s.coverage != nil {
		ac := authFrom(r)
		for _, chk := range []struct{ typ, subj string }{
			{"user", ac.Account.UID}, {"email", ac.Account.Email}, {"address", body.Destination},
		} {
			if blocked, _ := s.coverage.Blacklisted(r.Context(), chk.typ, chk.subj); blocked {
				writeError(w, idFrom(r), http.StatusForbidden, "blacklisted",
					"withdrawal blocked by manual blacklist case")
				return
			}
		}
	}
	key := body.IdempotencyKey
	if key == "" {
		key = r.Header.Get("Idempotency-Key")
	}
	wd, replayed, err := s.withdrawals.Request(r.Context(), authFrom(r).Account.UID,
		withdrawals.RequestInput{
			Network: body.Network, AssetID: body.AssetID,
			Destination: body.Destination, Memo: body.Memo,
			GrossDecimal: body.Amount, IdempotencyKey: key,
		})
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if !replayed {
		s.notifyWithdrawalState(r.Context(), wd)
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"withdrawal": wd, "replayed": replayed})
}

func (s *Server) handleListWithdrawals(w http.ResponseWriter, r *http.Request) {
	list, err := s.withdrawals.ListOwn(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if list == nil {
		list = []withdrawals.Withdrawal{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawals": list})
}

func (s *Server) handleGetWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.GetOwn(r.Context(), authFrom(r).Account.UID, r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleCancelWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.Cancel(r.Context(), authFrom(r).Account.UID, r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	s.notifyWithdrawalState(r.Context(), wd)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleListAddressBook(w http.ResponseWriter, r *http.Request) {
	list, err := s.withdrawals.ListAddressBook(r.Context(), authFrom(r).Account.UID)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if list == nil {
		list = []withdrawals.AddressBookEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"address_book": list})
}

func (s *Server) handleAddAddressBook(w http.ResponseWriter, r *http.Request) {
	if !s.requireActiveCustomer(w, r) {
		return
	}
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	entry, err := s.withdrawals.AddAddressBookEntry(r.Context(), authFrom(r).Account.UID,
		body.Network, body.AssetID, body.Destination, body.Memo, body.Label)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) handleDeleteAddressBook(w http.ResponseWriter, r *http.Request) {
	if err := s.withdrawals.DeleteAddressBookEntry(r.Context(),
		authFrom(r).Account.UID, r.PathValue("id")); err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func (s *Server) handleUpdateAddressBookLabel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label string `json:"label"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	entry, err := s.withdrawals.UpdateAddressBookLabel(r.Context(),
		authFrom(r).Account.UID, r.PathValue("id"), body.Label)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"address_book_entry": entry})
}

// --- Staff finance ---

func (s *Server) handleStaffWithdrawals(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.withdrawals.StaffList(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if list == nil {
		list = []withdrawals.Withdrawal{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawals": list})
}

func (s *Server) handleStaffWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.StaffGet(r.Context(), r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	audit, _ := s.withdrawals.AuditTrail(r.Context(), wd.ID, 50)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd, "audit": audit})
}

func (s *Server) handleReviewWithdrawal(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	_ = decodeJSON(w, r, &body)
	wd, err := s.withdrawals.Review(r.Context(), authFrom(r).Account.Principal(),
		r.PathValue("id"), body.Note)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	s.notifyWithdrawalState(r.Context(), wd)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleApproveWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.Approve(r.Context(), authFrom(r).Account.Principal(), r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	s.notifyWithdrawalState(r.Context(), wd)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleRejectWithdrawal(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	wd, err := s.withdrawals.Reject(r.Context(), authFrom(r).Account.Principal(),
		r.PathValue("id"), body.Reason)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	s.notifyWithdrawalState(r.Context(), wd)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleDispatchWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.Dispatch(r.Context(), r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	s.notifyWithdrawalState(r.Context(), wd)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handlePollWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.PollWithdrawal(r.Context(), r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	s.notifyWithdrawalState(r.Context(), wd)
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleReconThreeWay(w http.ResponseWriter, r *http.Request) {
	rows, err := s.withdrawals.Reconcile(r.Context())
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	latest, _ := s.withdrawals.LatestSnapshot(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"reconciliation": rows, "latest_snapshot": latest,
		"note": "unknown is fail-closed; breaks are never auto-adjusted",
	})
}

func (s *Server) handleReconSnapshot(w http.ResponseWriter, r *http.Request) {
	snap, err := s.withdrawals.SnapshotDaily(r.Context())
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"snapshot": snap})
}

func (s *Server) handleTreasury(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"treasury": s.withdrawals.TreasuryStatus(r.Context())})
}

func (s *Server) handleListSweeps(w http.ResponseWriter, r *http.Request) {
	list, err := s.withdrawals.ListSweepJobs(r.Context(), 100)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if list == nil {
		list = []withdrawals.SweepJob{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sweeps": list})
}

func (s *Server) handleCreateSweep(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	// Destination fields are refused outright, mirroring Custodium's
	// resolver discipline (the service type has no destination at all).
	if body.Destination != "" {
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "destination_not_allowed",
			"sweep destinations come only from the registered Custodium resolver/static policy")
		return
	}
	job, err := s.withdrawals.CreateSweepJob(r.Context(), authFrom(r).Account.Principal(),
		body.WalletID, body.Network, body.AssetID)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"sweep": job})
}

func (s *Server) handleFreeze(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	acc, err := s.resolveCustomerUID(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	if err := s.withdrawals.SetFreeze(r.Context(), authFrom(r).Account.Principal(),
		acc.UID, body.Reason); err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "frozen"})
}

func (s *Server) handleUnfreeze(w http.ResponseWriter, r *http.Request) {
	acc, err := s.resolveCustomerUID(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	if err := s.withdrawals.ClearFreeze(r.Context(), authFrom(r).Account.Principal(),
		acc.UID); err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "unfrozen"})
}

// handleCSWithdrawal is redacted: no full destination/UID, no actions.
func (s *Server) handleCSWithdrawal(w http.ResponseWriter, r *http.Request) {
	wd, err := s.withdrawals.StaffGet(r.Context(), r.PathValue("id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": map[string]any{
		"id": wd.ID, "owner_uid": s.maskedCustomerUID(r.Context(), wd.OwnerUID), "network": wd.Network,
		"asset_id": wd.AssetID, "destination_address": maskMiddle(wd.DestinationAddress),
		"gross_atomic": wd.GrossAtomic, "fee_atomic": wd.FeeAtomic,
		"net_atomic": wd.NetAtomic, "status": wd.Status,
		"memo_present": wd.Memo != "", "fee_recon_status": wd.FeeReconStatus,
		"custody_status": wd.CustodyStatus, "chain_tx_hash": maskMiddle(wd.ChainTxHash),
		"reason": wd.Reason, "created_at": wd.CreatedAt, "updated_at": wd.UpdatedAt,
	}})
}

func (s *Server) withdrawalError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, withdrawals.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, withdrawals.ErrDisabled), errors.Is(err, withdrawals.ErrUnsupported):
		writeError(w, idFrom(r), http.StatusConflict, "withdrawal_unavailable", err.Error())
	case errors.Is(err, withdrawals.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "forbidden")
	case errors.Is(err, withdrawals.ErrFrozen):
		writeError(w, idFrom(r), http.StatusForbidden, "account_frozen", err.Error())
	case errors.Is(err, withdrawals.ErrState), errors.Is(err, withdrawals.ErrConflict):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	case errors.Is(err, withdrawals.ErrLimit), errors.Is(err, withdrawals.ErrAllowlist):
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "policy_rejected", err.Error())
	case errors.Is(err, withdrawals.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, ledger.ErrInsufficientFunds):
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "insufficient_funds", "insufficient available balance")
	case errors.Is(err, custody.ErrNotConfigured):
		writeError(w, idFrom(r), http.StatusServiceUnavailable, "custody_unavailable",
			"custody is not configured in this sandbox")
	default:
		s.log.Error("withdrawal handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusBadGateway, "custody_error", "custody upstream error")
	}
}

// handleFeeEstimate previews the network fee; unavailable (no approved
// policy) is a 200 with status unavailable and no invented numbers.
func (s *Server) handleFeeEstimate(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	est, err := s.withdrawals.EstimateFee(r.Context(), body.Network, body.AssetID, body.Amount)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"estimate": est})
}

// handleAddressValidate gives GUI feedback: canonical normalized
// destination + memo, or a validation error. Nothing is stored.
func (s *Server) handleAddressValidate(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	canonical, memo, err := withdrawals.NormalizeDestination(body.Network, body.Destination, body.Memo)
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid": true, "network": body.Network, "asset_id": body.AssetID,
		"destination_address": canonical, "memo": memo,
	})
}

func (s *Server) handleListFeePolicies(w http.ResponseWriter, r *http.Request) {
	list, err := s.withdrawals.ListFeePolicies(r.Context(),
		authFrom(r).Account.Principal(),
		r.URL.Query().Get("network"), r.URL.Query().Get("asset_id"))
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	if list == nil {
		list = []withdrawals.NetworkFeePolicy{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"fee_policies": list})
}

func (s *Server) handleProposeFeePolicy(w http.ResponseWriter, r *http.Request) {
	var body withdrawalBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.normalize()
	pol, err := s.withdrawals.ProposeFeePolicy(r.Context(),
		authFrom(r).Account.Principal(), withdrawals.FeePolicyInput{
			Network: body.Network, AssetID: body.AssetID, Flat: body.Flat,
			Min: body.Min, Max: body.Max, Bps: body.Bps, Reason: body.Reason,
		})
	if err != nil {
		s.withdrawalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"fee_policy": pol})
}

func (s *Server) handleDecideFeePolicy(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body withdrawalBody
		_ = decodeJSON(w, r, &body)
		pol, err := s.withdrawals.DecideFeePolicy(r.Context(),
			authFrom(r).Account.Principal(), r.PathValue("id"), approve, body.Reason)
		if err != nil {
			s.withdrawalError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"fee_policy": pol})
	}
}
