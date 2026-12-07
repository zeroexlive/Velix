package web

import (
	"errors"
	"net/http"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/launchgate"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// Phase 9 launch-gate HTTP surface. Reads show every external gate
// BLOCKED until approved external evidence exists; evidence submission
// and review are maker-checker with step-up. CS has no launch-gate
// permission at all. Nothing here can enable production: config refuses
// it in code regardless of evidence records.
func (s *Server) registerLaunchGateRoutes() {
	staff := func(perm rbac.Permission, h http.HandlerFunc) http.HandlerFunc {
		return s.authed(identity.RealmStaff, s.requirePerm(perm, h))
	}
	s.mux.HandleFunc("GET /staff/v1/admin/launch-gates",
		staff(rbac.PermLaunchGateRead, s.handleLaunchGates))
	s.mux.HandleFunc("GET /staff/v1/admin/launch-gates/evidence",
		staff(rbac.PermLaunchGateRead, s.handleListGateEvidence))
	s.mux.HandleFunc("POST /staff/v1/admin/launch-gates/evidence",
		staff(rbac.PermLaunchGatePropose, s.requireStepUp(s.handleSubmitGateEvidence)))
	s.mux.HandleFunc("POST /staff/v1/admin/launch-gates/evidence/{id}/review",
		staff(rbac.PermLaunchGateApprove, s.requireStepUp(s.handleReviewGateEvidence)))
}

func (s *Server) launchGateError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, launchgate.ErrValidation):
		writeError(w, idFrom(r), http.StatusBadRequest, "validation_failed", err.Error())
	case errors.Is(err, launchgate.ErrForbidden):
		writeError(w, idFrom(r), http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, launchgate.ErrNotFound):
		writeError(w, idFrom(r), http.StatusNotFound, "not_found", "evidence not found")
	case errors.Is(err, launchgate.ErrState):
		writeError(w, idFrom(r), http.StatusConflict, "state_conflict", err.Error())
	default:
		writeError(w, idFrom(r), http.StatusInternalServerError, "internal", "internal error")
	}
}

func (s *Server) handleLaunchGates(w http.ResponseWriter, r *http.Request) {
	ev, err := s.launchgate.Evaluate(r.Context())
	if err != nil {
		s.launchGateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

type submitEvidenceBody struct {
	GateID       string `json:"gate_id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Reference    string `json:"reference"`
	ApproverName string `json:"approver_name"`
	ApproverOrg  string `json:"approver_org"`
	EvidenceDate string `json:"evidence_date"`
}

func (s *Server) handleSubmitGateEvidence(w http.ResponseWriter, r *http.Request) {
	var body submitEvidenceBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	e, err := s.launchgate.Submit(r.Context(), ac.Account.UID, launchgate.Evidence{
		GateID: body.GateID, Kind: body.Kind, Title: body.Title,
		Reference: body.Reference, ApproverName: body.ApproverName,
		ApproverOrg: body.ApproverOrg, EvidenceDate: body.EvidenceDate,
	})
	if err != nil {
		s.launchGateError(w, r, err)
		return
	}
	s.auditStaff(r, "launchgate.evidence.submit", e.GateID+"/"+e.ID)
	writeJSON(w, http.StatusCreated, e)
}

type reviewEvidenceBody struct {
	Approve bool   `json:"approve"`
	Note    string `json:"note"`
}

func (s *Server) handleReviewGateEvidence(w http.ResponseWriter, r *http.Request) {
	var body reviewEvidenceBody
	if !decodeJSON(w, r, &body) {
		return
	}
	ac := authFrom(r)
	e, err := s.launchgate.Review(r.Context(), ac.Account.UID,
		r.PathValue("id"), body.Approve, body.Note)
	if err != nil {
		s.launchGateError(w, r, err)
		return
	}
	s.auditStaff(r, "launchgate.evidence.review", e.GateID+"/"+e.ID)
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleListGateEvidence(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.launchgate.ListEvidence(r.Context(), q.Get("gate_id"), q.Get("status"))
	if err != nil {
		s.launchGateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"evidence": list})
}
