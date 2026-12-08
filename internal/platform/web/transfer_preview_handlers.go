package web

// V21 transfer preview: the same validation as the internal-transfer
// endpoint (sandbox-only, approved policy, verified account, known
// asset, positive exact amount, verified active recipient, manual
// blacklist on both parties) computed read-only. No journal, no
// record, no state change. The internal-transfer fee is 0 by the real
// transfer rule (fee_atomic "0" on every transfer record); no fee is
// invented here.

import (
	"net/http"
	"strings"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

func (s *Server) registerTransferPreviewRoutes() {
	s.mux.HandleFunc("POST /api/v1/transfers/preview",
		s.authed(identity.RealmCustomer,
			s.requirePerm(rbac.PermCustomerWalletOwn, s.handleTransferPreview)))
}

func (s *Server) handleTransferPreview(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Env != config.EnvSandbox {
		writeError(w, idFrom(r), http.StatusConflict, "transfers_disabled",
			"internal transfers are sandbox-only")
		return
	}
	if s.coverage.EffectivePolicy(r.Context(), "internal_transfers_enabled", "true") != "true" {
		writeError(w, idFrom(r), http.StatusConflict, "transfers_disabled",
			"internal transfers disabled by approved policy")
		return
	}
	if !s.verifiedGate(w, r) {
		return
	}
	var body transferBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	if body.ToUID == "" || body.ToUID == ac.Account.UID || body.ToUID == ac.Account.PublicUID || body.IdempotencyKey == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed",
			"to_uid (not self) and idempotency_key required")
		return
	}
	asset, ok := assets.Lookup(strings.ToUpper(body.AssetID))
	if !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown asset")
		return
	}
	amtBig, err := assets.ParseDecimal(body.Amount, asset.Decimals)
	if err != nil || amtBig.Sign() <= 0 {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "amount must be a positive exact decimal")
		return
	}
	amount, err := ledger.FromBig(amtBig)
	if err != nil {
		s.ledgerError(w, r, err)
		return
	}
	recipient, err := s.resolveCustomerUID(r.Context(), body.ToUID)
	if err != nil || recipient.Status != "active" || recipient.EmailVerifiedAt == nil {
		writeError(w, idFrom(r), http.StatusUnprocessableEntity, "recipient_not_active",
			"recipient must be a verified active customer")
		return
	}
	for _, chk := range []struct{ typ, subj string }{
		{"user", ac.Account.UID}, {"email", ac.Account.Email},
		{"user", recipient.UID}, {"email", recipient.Email},
	} {
		blocked, err := s.coverage.Blacklisted(r.Context(), chk.typ, chk.subj)
		if err != nil {
			s.coverageError(w, r, err)
			return
		}
		if blocked {
			writeError(w, idFrom(r), http.StatusForbidden, "blacklisted", "transfer blocked by manual blacklist case")
			return
		}
	}
	available := ledger.Zero()
	if balances, err := s.ledger.UserBalances(r.Context(), ac.Account.UID); err == nil {
		for _, b := range balances {
			if b.AssetID == asset.ID {
				available = b.Available
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preview": map[string]any{
			"to_uid": recipient.PublicUID, "asset_id": asset.ID,
			"amount": body.Amount, "amount_atomic": amount.String(),
			"fee_atomic": "0", "net_atomic": amount.String(),
			"available_atomic": available.String(),
			"sufficient_funds": available.Cmp(amount) >= 0,
		},
		"note": "preview only; no transfer executed, no state changed",
	})
}
