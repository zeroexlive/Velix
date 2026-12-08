package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/email"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/support"
	"github.com/zeroexlive/Velix/internal/trading"
)

// Phase 7 support surface: customer tickets (own-object only, internal
// notes never returned), CS queue/case workspace (assign, reply,
// internal note, status, escalate, macros), redacted customer lookup
// and order investigation. CS is denied every financial mutation by
// RBAC (no finance/payout/journal/market/content permissions); CS can
// request a freeze only via escalation — security/admin decide.
func (s *Server) registerSupportRoutes() {
	cust := func(h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmCustomer, s.requirePerm(rbac.PermCustomerTicketOwn, h))
	}
	s.mux.HandleFunc("GET /api/v1/support/tickets", cust(s.handleCustomerTickets))
	s.mux.HandleFunc("POST /api/v1/support/tickets", cust(s.handleCustomerCreateTicket))
	s.mux.HandleFunc("GET /api/v1/support/tickets/{id}", cust(s.handleCustomerTicket))
	s.mux.HandleFunc("POST /api/v1/support/tickets/{id}/reply", cust(s.handleCustomerTicketReply))

	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	s.mux.HandleFunc("GET /staff/v1/cs/overview",
		staff(rbac.PermSupportCaseRead, s.handleCSOverview))
	s.mux.HandleFunc("GET /staff/v1/cs/tickets",
		staff(rbac.PermSupportCaseRead, s.handleCSQueue))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets",
		staff(rbac.PermSupportTicketReply, s.handleCSCreateTicket))
	s.mux.HandleFunc("GET /staff/v1/cs/tickets/{id}",
		staff(rbac.PermSupportCaseRead, s.handleCSTicket))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/reply",
		staff(rbac.PermSupportTicketReply, s.handleCSTicketReply))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/note",
		staff(rbac.PermSupportTicketReply, s.handleCSTicketNote))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/assign",
		staff(rbac.PermSupportTicketReply, s.handleCSTicketAssign))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/status",
		staff(rbac.PermSupportTicketReply, s.handleCSTicketStatus))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/escalate",
		staff(rbac.PermSupportEscalate, s.handleCSTicketEscalate))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/freeze-request",
		staff(rbac.PermSupportFreezeRequest, s.handleCSFreezeRequest))
	s.mux.HandleFunc("GET /staff/v1/cs/escalations",
		staff(rbac.PermSupportCaseRead, s.handleCSEscalations))
	s.mux.HandleFunc("GET /staff/v1/cs/macros",
		staff(rbac.PermSupportCaseRead, s.handleCSMacros))
	s.mux.HandleFunc("POST /staff/v1/cs/macros",
		staff(rbac.PermSupportMacroManage, s.handleCSCreateMacro))
	s.mux.HandleFunc("DELETE /staff/v1/cs/macros/{id}",
		staff(rbac.PermSupportMacroManage, s.handleCSDeleteMacro))
	s.mux.HandleFunc("GET /staff/v1/cs/lookup",
		staff(rbac.PermSupportCaseRead, s.handleCSLookup))
	s.mux.HandleFunc("POST /staff/v1/cs/tickets/{id}/link",
		staff(rbac.PermSupportTicketReply, s.handleCSLinkTicket))
	s.mux.HandleFunc("GET /staff/v1/cs/customers/{uid}",
		staff(rbac.PermSupportCaseRead, s.handleCSCustomer))
	s.mux.HandleFunc("GET /staff/v1/cs/orders/{id}",
		staff(rbac.PermSupportCaseRead, s.handleCSOrder))
}

func (s *Server) supportError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, support.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, support.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, support.ErrState):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	case errors.Is(err, support.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", "permission denied")
	default:
		s.log.Error("support handler", "request_id", idFrom(r), "error", err.Error())
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

type ticketBody struct {
	Subject    string `json:"subject"`
	Category   string `json:"category"`
	Priority   string `json:"priority"`
	LinkedKind string `json:"linked_kind"`
	LinkedID   string `json:"linked_id"`
	Body       string `json:"body"`
	OwnerUID   string `json:"owner_uid"`
	Assignee   string `json:"assignee_uid"`
	Status     string `json:"status"`
	Target     string `json:"target"`
	Note       string `json:"note"`
	Title      string `json:"title"`
	Locale     string `json:"locale"`
}

func emptyTickets(t []support.Ticket) []support.Ticket {
	if t == nil {
		return []support.Ticket{}
	}
	return t
}
func emptyMessages(m []support.Message) []support.Message {
	if m == nil {
		return []support.Message{}
	}
	return m
}

func (s *Server) handleCustomerTickets(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	tickets, err := s.support.CustomerTickets(r.Context(), ac.Account.UID, 100)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": emptyTickets(tickets)})
}

func (s *Server) handleCustomerCreateTicket(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	t, err := s.support.CreateTicket(r.Context(), ac.Account.UID, ac.Account.UID,
		req.Subject, req.Category, req.Priority, req.LinkedKind, req.LinkedID, req.Body)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ticket": t})
}

func (s *Server) handleCustomerTicket(w http.ResponseWriter, r *http.Request) {
	ac := authFrom(r)
	t, msgs, err := s.support.CustomerTicket(r.Context(), ac.Account.UID, r.PathValue("id"))
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket": t, "messages": emptyMessages(msgs),
	})
}

func (s *Server) handleCustomerTicketReply(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	t, err := s.support.CustomerReply(r.Context(), ac.Account.UID, r.PathValue("id"), req.Body)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": t})
}

func (s *Server) handleCSOverview(w http.ResponseWriter, r *http.Request) {
	tickets, err := s.support.Queue(r.Context(), "", "", "", 200)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	now := time.Now().UTC()
	open, unassigned, escalated, awaitingFirstReply := 0, 0, 0, 0
	var firstReplyTotal time.Duration
	firstReplies := 0
	for _, t := range tickets {
		if t.Status != support.StatusResolved && t.Status != support.StatusClosed {
			open++
			if t.AssigneeUID == "" {
				unassigned++
			}
			if t.FirstReplyAt == nil {
				awaitingFirstReply++
			}
		}
		if t.EscalatedTo != "" {
			escalated++
		}
		if t.FirstReplyAt != nil {
			firstReplyTotal += t.FirstReplyAt.Sub(t.CreatedAt)
			firstReplies++
		}
	}
	avgFirstReply := ""
	if firstReplies > 0 {
		avgFirstReply = (firstReplyTotal / time.Duration(firstReplies)).Round(time.Second).String()
	}
	_ = now
	writeJSON(w, http.StatusOK, map[string]any{
		"tickets_by_status":    countByStatus(tickets, func(t support.Ticket) string { return t.Status }),
		"open":                 open,
		"unassigned":           unassigned,
		"escalated":            escalated,
		"awaiting_first_reply": awaitingFirstReply,
		"sla": map[string]any{
			"first_replies":   firstReplies,
			"avg_first_reply": avgFirstReply,
			"note":            "computed from real tickets only; empty queue reports zeros",
		},
	})
}

func (s *Server) handleCSQueue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tickets, err := s.support.Queue(r.Context(), q.Get("status"), q.Get("assignee"), q.Get("escalated_to"), 200)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": emptyTickets(tickets)})
}

// handleCSCreateTicket opens a case on a customer's behalf (recorded
// created_by; CS still cannot act financially for the customer).
func (s *Server) handleCSCreateTicket(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	if _, err := s.auth.Store.AccountByUID(r.Context(), identity.RealmCustomer, req.OwnerUID); err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	ac := authFrom(r)
	t, err := s.support.CreateTicket(r.Context(), req.OwnerUID, ac.Account.UID,
		req.Subject, req.Category, req.Priority, req.LinkedKind, req.LinkedID, req.Body)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.ticket.create", t.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"ticket": t})
}

func (s *Server) handleCSTicket(w http.ResponseWriter, r *http.Request) {
	t, msgs, err := s.support.StaffTicket(r.Context(), r.PathValue("id"))
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket": t, "messages": emptyMessages(msgs),
		"owner_uid_masked": s.maskedCustomerUID(r.Context(), t.OwnerUID),
	})
}

func (s *Server) csReply(w http.ResponseWriter, r *http.Request, visibility string) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	t, err := s.support.StaffReply(r.Context(), ac.Account.UID, "cs",
		r.PathValue("id"), req.Body, visibility)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	action := "cs.ticket.reply"
	if visibility == support.VisibilityInternal {
		action = "cs.ticket.note"
	}
	s.auditStaff(r, action, t.ID)
	if visibility == support.VisibilityCustomer {
		// Notice only; ticket body is never copied into email.
		s.emailNotice(r.Context(), t.OwnerUID, email.KindTicketReply,
			"ticket "+t.ID, "email:ticket:"+t.ID+":"+t.UpdatedAt.Format("20060102150405.000000000"))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": t})
}

func (s *Server) handleCSLinkTicket(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TicketID string `json:"ticket_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.TicketID) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "ticket_id required")
		return
	}
	t, err := s.support.LinkTicket(r.Context(), r.PathValue("id"), req.TicketID)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.ticket.link", t.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ticket": t})
}

func (s *Server) handleCSTicketReply(w http.ResponseWriter, r *http.Request) {
	s.csReply(w, r, support.VisibilityCustomer)
}
func (s *Server) handleCSTicketNote(w http.ResponseWriter, r *http.Request) {
	s.csReply(w, r, support.VisibilityInternal)
}

func (s *Server) handleCSTicketAssign(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	assignee := req.Assignee
	if assignee == "me" {
		assignee = authFrom(r).Account.UID
	}
	if assignee != "" {
		if _, err := s.auth.Store.AccountByUID(r.Context(), identity.RealmStaff, assignee); err != nil {
			writeError(w, idFrom(r), http.StatusNotFound, "not_found", "assignee not found")
			return
		}
	}
	t, err := s.support.Assign(r.Context(), r.PathValue("id"), assignee)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.ticket.assign", t.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ticket": t})
}

func (s *Server) handleCSTicketStatus(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	t, err := s.support.SetStatus(r.Context(), r.PathValue("id"), req.Status)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.ticket.status_"+req.Status, t.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ticket": t})
}

func (s *Server) handleCSTicketEscalate(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	t, err := s.support.Escalate(r.Context(), ac.Account.UID, r.PathValue("id"), req.Target, req.Note)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.ticket.escalate_"+req.Target, t.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ticket": t})
}

// handleCSFreezeRequest: CS can only request an emergency freeze via
// escalation; security/admin independently decide (no direct freeze).
func (s *Server) handleCSFreezeRequest(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Note) == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "freeze request reason required")
		return
	}
	ac := authFrom(r)
	t, err := s.support.Escalate(r.Context(), ac.Account.UID, r.PathValue("id"),
		support.EscalateSecurity, "freeze requested: "+req.Note)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.ticket.freeze_request", t.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket": t, "status": "freeze_requested_pending_security_decision",
	})
}

func (s *Server) handleCSEscalations(w http.ResponseWriter, r *http.Request) {
	var out []support.Ticket
	for _, target := range []string{support.EscalateAdmin, support.EscalateFinance, support.EscalateSecurity} {
		if q := r.URL.Query().Get("target"); q != "" && q != target {
			continue
		}
		tickets, err := s.support.Queue(r.Context(), "", "", target, 200)
		if err != nil {
			s.supportError(w, r, err)
			return
		}
		out = append(out, tickets...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"tickets": emptyTickets(out)})
}

func (s *Server) handleCSMacros(w http.ResponseWriter, r *http.Request) {
	macros, err := s.support.Macros(r.Context())
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	if macros == nil {
		macros = []support.Macro{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"macros": macros})
}

func (s *Server) handleCSCreateMacro(w http.ResponseWriter, r *http.Request) {
	var req ticketBody
	if !decodeJSON(w, r, &req) {
		return
	}
	ac := authFrom(r)
	m, err := s.support.CreateMacro(r.Context(), ac.Account.UID, req.Title, req.Body, req.Locale)
	if err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.macro.create", m.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"macro": m})
}

func (s *Server) handleCSDeleteMacro(w http.ResponseWriter, r *http.Request) {
	if err := s.support.DeleteMacro(r.Context(), r.PathValue("id")); err != nil {
		s.supportError(w, r, err)
		return
	}
	s.auditStaff(r, "cs.macro.delete", r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return maskMiddle(email)
	}
	local, domain := email[:at], email[at+1:]
	if len(local) > 2 {
		local = local[:1] + "***" + local[len(local)-1:]
	} else {
		local = "***"
	}
	return local + "@" + domain
}

func redactedCustomer(acc auth.Account) map[string]any {
	return map[string]any{
		"uid": identity.MaskPublicUID(acc.PublicUID), "email_masked": maskEmail(acc.Email),
		"status": acc.Status, "locale": acc.Locale,
		"email_verified": acc.EmailVerifiedAt != nil,
		"mfa_enabled":    acc.TOTPEnabled, "created_at": acc.CreatedAt,
	}
}

// handleCSLookup resolves an exact UID, email, deposit/withdrawal/order
// or ticket id to a redacted summary. No secrets, no full contact data.
func (s *Server) handleCSLookup(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	ref := strings.TrimSpace(r.URL.Query().Get("reference"))
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	network := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("network")))
	value := ref
	if value == "" {
		value = q
	}
	if value == "" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "q or reference required")
		return
	}
	switch kind {
	case "", "customer", "ticket", "deposit", "withdrawal", "order":
	default:
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "unknown lookup type")
		return
	}
	if network != "" && kind != "" && kind != "deposit" && kind != "withdrawal" {
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", "network only applies to deposit/withdrawal lookups")
		return
	}
	ctx := r.Context()
	want := func(k string) bool { return kind == "" || kind == k }
	if want("customer") {
		if acc, err := s.resolveCustomerUID(ctx, value); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"kind": "customer", "customer": redactedCustomer(acc)})
			return
		}
		if acc, err := s.auth.Store.AccountByEmail(ctx, identity.RealmCustomer, strings.ToLower(value)); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"kind": "customer", "customer": redactedCustomer(acc)})
			return
		}
	}
	if want("ticket") {
		if t, err := s.support.Store.TicketByID(ctx, value); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"kind": "ticket", "ticket": t})
			return
		}
	}
	if want("deposit") {
		if d, err := s.deposits.GetDepositStaff(ctx, value); err == nil {
			if network == "" || d.Network == network {
				writeJSON(w, http.StatusOK, map[string]any{"kind": "deposit", "deposit": map[string]any{
					"id": d.ID, "owner_uid_masked": s.maskedCustomerUID(ctx, d.OwnerUID), "network": d.Network,
					"asset_id": d.AssetID, "status": d.Status, "tx_hash_masked": maskMiddle(d.TxHash),
					"canonical_amount_atomic": d.CanonicalAmountAtomic, "created_at": d.CreatedAt,
				}})
				return
			}
		}
	}
	if want("withdrawal") {
		if wd, err := s.withdrawals.StaffGet(ctx, value); err == nil {
			if network == "" || wd.Network == network {
				writeJSON(w, http.StatusOK, map[string]any{"kind": "withdrawal", "withdrawal": map[string]any{
					"id": wd.ID, "owner_uid_masked": s.maskedCustomerUID(ctx, wd.OwnerUID), "network": wd.Network,
					"asset_id": wd.AssetID, "status": wd.Status,
					"destination_masked": maskMiddle(wd.DestinationAddress),
					"gross_atomic":       wd.GrossAtomic, "created_at": wd.CreatedAt,
				}})
				return
			}
		}
	}
	if want("order") {
		for _, m := range s.trading.Markets() {
			if o, err := s.trading.OrderByID(ctx, m.Symbol, "", value); err == nil {
				writeJSON(w, http.StatusOK, map[string]any{"kind": "order", "order": redactedOrder(o)})
				return
			}
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "no match for lookup")
}

func (s *Server) handleCSCustomer(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	acc, err := s.resolveCustomerUID(r.Context(), uid)
	if err != nil {
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "customer not found")
		return
	}
	uid = acc.UID
	deps, _ := s.deposits.ListDeposits(r.Context(), uid)
	wds, _ := s.withdrawals.ListOwn(r.Context(), uid)
	tickets, _ := s.support.CustomerTickets(r.Context(), uid, 50)
	writeJSON(w, http.StatusOK, map[string]any{
		"customer":    redactedCustomer(acc),
		"deposits":    len(deps),
		"withdrawals": len(wds),
		"tickets":     emptyTickets(tickets),
		"note":        "redacted read-only; CS cannot edit balances, approve withdrawals or unlock accounts",
	})
}

func redactedOrder(o *trading.Order) map[string]any {
	return map[string]any{
		"id": o.ID, "symbol": o.Symbol, "side": o.Side, "type": o.Type,
		"status": o.Status, "owner_uid_masked": "***",
		"price_ticks": o.PriceTicks, "qty_lots": o.QtyLots,
		"filled_lots": o.FilledLots, "created_at": o.CreatedAt,
	}
}

func (s *Server) handleCSOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, m := range s.trading.Markets() {
		o, err := s.trading.OrderByID(r.Context(), m.Symbol, "", id)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"order": map[string]any{
				"id": o.ID, "symbol": o.Symbol, "side": o.Side, "type": o.Type,
				"status": o.Status, "owner_uid_masked": "***",
				"price_ticks": o.PriceTicks, "qty_lots": o.QtyLots,
				"filled_lots": o.FilledLots, "created_at": o.CreatedAt,
			}})
			return
		}
	}
	writeError(w, idFrom(r), http.StatusNotFound, "not_found", "order not found")
}
