package web

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Phase 3 deposit HTTP surface: customer deposit-address provisioning and
// own deposit reads, public network status, Custodium webhook intake, and
// CS redacted deposit read. There is no credit-by-hand endpoint.
func (s *Server) registerDepositRoutes() {
	s.mux.HandleFunc("POST /api/v1/wallet/deposit-addresses", s.authed(identity.RealmCustomer,
		s.requirePerm(rbac.PermCustomerWalletOwn, s.handleRequestDepositAddress)))
	s.mux.HandleFunc("GET /api/v1/wallet/deposit-addresses",
		s.customerAuth("read", rbac.PermCustomerWalletOwn, s.handleListDepositAddresses))
	s.mux.HandleFunc("GET /api/v1/wallet/deposits",
		s.customerAuth("read", rbac.PermCustomerWalletOwn, s.handleListDeposits))
	s.mux.HandleFunc("GET /api/v1/wallet/deposits/{id}",
		s.customerAuth("read", rbac.PermCustomerWalletOwn, s.handleGetDeposit))
	s.mux.HandleFunc("GET /api/v1/public/network-status", s.handleNetworkStatus)
	s.mux.HandleFunc("POST /api/v1/webhooks/custodium", s.handleCustodiumWebhook)
	s.mux.HandleFunc("GET /staff/v1/cs/deposits/{id}", s.authed(identity.RealmStaff,
		s.requirePerm(rbac.PermSupportCaseRead, s.handleCSDeposit)))
}

type depositAddressBody struct {
	Network string `json:"network"`
	AssetID string `json:"asset_id"`
}

func (s *Server) handleRequestDepositAddress(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	if ac.Account.Status != "active" {
		writeError(w, idFrom(r), http.StatusForbidden, "account_not_verified",
			"verified active account required for deposits")
		return
	}
	var body depositAddressBody
	if !decodeJSON(w, r, &body) {
		return
	}
	rec, err := s.deposits.RequestAddress(r.Context(), ac.Account.UID,
		strings.ToLower(strings.TrimSpace(body.Network)),
		strings.ToUpper(strings.TrimSpace(body.AssetID)))
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	status := http.StatusOK
	if rec.Status == deposits.AddressProvisioning {
		status = http.StatusAccepted // pending; poll, never a fake address
	}
	writeJSON(w, status, map[string]any{"deposit_address": rec})
}

func (s *Server) handleListDepositAddresses(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	list, err := s.deposits.ListAddresses(r.Context(), ac.Account.UID)
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	if list == nil {
		list = []deposits.AddressRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deposit_addresses": list})
}

func (s *Server) handleListDeposits(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	list, err := s.deposits.ListDeposits(r.Context(), ac.Account.UID)
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	if list == nil {
		list = []deposits.Deposit{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deposits": list})
}

func (s *Server) handleGetDeposit(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	d, err := s.deposits.GetDeposit(r.Context(), ac.Account.UID, r.PathValue("id"))
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	resp := map[string]any{"deposit": d}
	if s.cfg.ExplorerURL != "" {
		resp["explorer_url"] = s.cfg.ExplorerURL
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleNetworkStatus(w http.ResponseWriter, r *http.Request) {
	networks := s.deposits.NetworkStatuses(r.Context())
	for i := range networks {
		if s.withdrawals != nil && s.withdrawals.EnabledVariant(networks[i].Network, networks[i].AssetID) {
			networks[i].WithdrawalStatus = "enabled_sandbox"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"networks": networks,
		"note":     "unknown is never healthy; withdrawals disabled unless enabled_sandbox",
	})
}

// handleCustodiumWebhook persists the validated inbox row before ack;
// processing is async (worker re-fetches canonical state before credit).
func (s *Server) handleCustodiumWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, idFrom(r), http.StatusRequestEntityTooLarge, "validation_failed", "webhook body too large")
		return
	}
	eventType := r.Header.Get("X-WaaS-Event-Type")
	var status string
	if strings.HasPrefix(eventType, "withdrawal.") || strings.HasPrefix(eventType, "sweep.") {
		status, err = s.withdrawals.ReceiveWebhook(r.Context(),
			r.Header.Get("X-WaaS-Event-Id"), eventType,
			r.Header.Get("WaaS-Signature"), body)
	} else {
		status, err = s.deposits.ReceiveWebhook(r.Context(),
			r.Header.Get("X-WaaS-Event-Id"), eventType,
			r.Header.Get("WaaS-Signature"), body)
	}
	if err != nil {
		if errors.Is(err, ledger.ErrInboxAltered) {
			writeError(w, idFrom(r), http.StatusConflict, "event_quarantined",
				"event id reused with different body; quarantined")
			return
		}
		writeError(w, idFrom(r), http.StatusBadRequest, "webhook_rejected", "webhook verification failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

func maskMiddle(v string) string {
	if identity.ValidPublicUID(v) {
		return identity.MaskPublicUID(v)
	}
	if len(v) <= 10 {
		return "***"
	}
	return v[:6] + "***" + v[len(v)-4:]
}

// handleCSDeposit is redacted: no full addresses, no email, no credit path.
func (s *Server) handleCSDeposit(w http.ResponseWriter, r *http.Request) {
	d, err := s.deposits.GetDepositStaff(r.Context(), r.PathValue("id"))
	if err != nil {
		s.depositError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deposit": map[string]any{
		"id": d.ID, "custody_deposit_id": d.CustodyDepositID,
		"owner_uid": s.maskedCustomerUID(r.Context(), d.OwnerUID), "network": d.Network,
		"asset_id": d.AssetID, "tx_hash": maskMiddle(d.TxHash),
		"to_address":    maskMiddle(d.ToAddress),
		"amount_atomic": d.AmountAtomic, "status": d.Status, "held": d.Held,
		"block_number":           d.BlockNumber,
		"confirmations":          d.Confirmations,
		"confirmations_required": d.ConfirmationsRequired,
		"journal_id":             d.JournalID, "freeze_required": d.FreezeRequired,
		"reason": d.Reason, "created_at": d.CreatedAt, "updated_at": d.UpdatedAt,
	}})
}

func (s *Server) depositError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, deposits.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, deposits.ErrDisabled), errors.Is(err, deposits.ErrUnsupported):
		writeError(w, idFrom(r), http.StatusConflict, "deposit_unavailable", err.Error())
	case errors.Is(err, custody.ErrNotConfigured):
		writeError(w, idFrom(r), http.StatusServiceUnavailable, "custody_unavailable",
			"custody is not configured in this sandbox")
	case errors.Is(err, deposits.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	default:
		s.log.Error("deposit handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusBadGateway, "custody_error", "custody upstream error")
	}
}
