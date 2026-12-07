// Package launchgate is Velix Phase 9: the launch-gate registry,
// evidence records and fail-closed evaluator for the DR/security/legal/
// pilot decision.
//
// Honesty rules (binding): every gate in registry v1 is an EXTERNAL
// gate. It can only be satisfied by approved evidence of kind
// "external" naming a real approver, organisation, date and reference.
// Synthetic, tabletop and internal evidence is recorded and labelled,
// and can NEVER satisfy an external gate. With zero external evidence
// every gate is BLOCKED, the pilot decision is NO-GO, and production
// configuration stays refused in internal/config regardless of records
// stored here — this package is machinery and an evidence ledger, not
// a launch switch.
package launchgate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrValidation = errors.New("launchgate: validation failed")
	ErrNotFound   = errors.New("launchgate: not found")
	ErrForbidden  = errors.New("launchgate: forbidden")
	ErrState      = errors.New("launchgate: evidence state does not allow this operation")
)

// RegistryVersion versions the gate catalogue. Changing gates requires
// a new version; evidence recorded against v1 never silently carries
// over to a different gate definition.
const RegistryVersion = "v1"

// Gate is one mandatory launch control.
type Gate struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	External    bool   `json:"external"` // only external evidence can satisfy
	Mandatory   bool   `json:"mandatory"`
	Owner       string `json:"owner"` // accountable internal role (not approver)
}

// Registry is the v1 gate catalogue. All gates are external and
// mandatory; there is deliberately no internal-only gate that could be
// self-certified into a launch.
func Registry() []Gate {
	return []Gate{
		{"independent_security_review", "Independent security review",
			"Independent cryptographic/application security review of Velix and its Custodium integration, with critical/high findings resolved.", true, true, "security_admin"},
		{"penetration_test", "Penetration test",
			"Independent penetration test (ASVS-aligned) with no unresolved critical/high findings.", true, true, "security_admin"},
		{"custody_reconciliation_evidence", "Custody reconciliation evidence",
			"Reconciliation evidence against the deployed Custodium revision: pooled funding, deposit/withdrawal/sweep totals matching the ledger over a qualification window.", true, true, "finance_approver"},
		{"legal_compliance_approval", "Legal/compliance approval",
			"Written legal/compliance approval for the operating jurisdictions, incl. KYC/AML decision and final (non-draft) terms/privacy/risk documents.", true, true, "platform_owner"},
		{"funded_testnet_qualification", "Funded testnet qualification",
			"End-to-end funded testnet qualification: deposit, trade, withdraw, chain verification and reconciliation with real testnet assets.", true, true, "admin_operations"},
		{"dr_drill_real_infra", "DR drill on real infrastructure",
			"Backup/restore and failover drill on production-like infrastructure meeting RPO/RTO targets with full restore reconciliation. Synthetic/local drills do not satisfy this gate.", true, true, "admin_operations"},
		{"key_ceremony_ops_readiness", "Key ceremony / ops readiness",
			"Key ceremony, signer/ops readiness, pager wiring and incident staffing evidenced by the operators who will run production.", true, true, "security_admin"},
		{"written_launch_signoff", "Written launch sign-off",
			"Explicit written production launch decision naming scope, limits and accountable signatories, after every other gate passes.", true, true, "platform_owner"},
	}
}

func gateByID(id string) (Gate, bool) {
	for _, g := range Registry() {
		if g.ID == id {
			return g, true
		}
	}
	return Gate{}, false
}

// Evidence kinds. Only KindExternal can satisfy an external gate.
const (
	KindExternal  = "external"
	KindSynthetic = "synthetic" // local/simulated drill; labelled, never satisfies
	KindTabletop  = "tabletop"  // discussion exercise; labelled, never satisfies
	KindInternal  = "internal"  // internal work product; never satisfies external gates
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
)

// Evidence is one recorded piece of gate evidence. Approver fields name
// who attests to it; for external evidence they must identify a real
// external approver/organisation and a verifiable reference.
type Evidence struct {
	ID           string     `json:"id"`
	GateID       string     `json:"gate_id"`
	RegistryVer  string     `json:"registry_version"`
	Kind         string     `json:"kind"`
	Title        string     `json:"title"`
	Reference    string     `json:"reference"` // report id / document reference
	ApproverName string     `json:"approver_name"`
	ApproverOrg  string     `json:"approver_org"`
	EvidenceDate string     `json:"evidence_date"` // YYYY-MM-DD
	SubmittedBy  string     `json:"submitted_by"`
	Status       string     `json:"status"`
	ReviewedBy   string     `json:"reviewed_by,omitempty"`
	ReviewNote   string     `json:"review_note,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
	// SatisfiesGate is computed by the evaluator, never stored from
	// client input: true only for approved external evidence.
	SatisfiesGate bool `json:"satisfies_gate"`
}

// GateStatus is the evaluated state of one gate.
type GateStatus struct {
	Gate             Gate       `json:"gate"`
	Status           string     `json:"status"` // BLOCKED | PASSED
	Reason           string     `json:"reason"`
	Evidence         []Evidence `json:"evidence"`
	ExternalApproved int        `json:"external_approved"`
}

// Evaluation is the fail-closed launch decision.
type Evaluation struct {
	RegistryVersion   string       `json:"registry_version"`
	Decision          string       `json:"decision"` // NO_GO | GO (GO unreachable in sandbox build)
	ProductionAllowed bool         `json:"production_allowed"`
	Gates             []GateStatus `json:"gates"`
	BlockedCount      int          `json:"blocked_count"`
	Note              string       `json:"note"`
}

// Store is the persistence port (memory + PostgreSQL, same semantics).
type Store interface {
	Ping(ctx context.Context) error
	CreateEvidence(ctx context.Context, e Evidence) error
	UpdateEvidence(ctx context.Context, e Evidence) error
	EvidenceByID(ctx context.Context, id string) (Evidence, error)
	ListEvidence(ctx context.Context, gateID string) ([]Evidence, error)
}

// Service owns evidence submission/review and evaluation.
type Service struct {
	Store Store
	Now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{Store: store, Now: time.Now}
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "ev_unknown"
	}
	return "ev_" + hex.EncodeToString(b[:])
}

// Submit records evidence as pending. It never marks anything passed;
// review is a separate maker-checker step.
func (s *Service) Submit(ctx context.Context, submittedBy string, in Evidence) (Evidence, error) {
	gate, ok := gateByID(in.GateID)
	if !ok {
		return Evidence{}, fmt.Errorf("%w: unknown gate %q", ErrValidation, in.GateID)
	}
	_ = gate
	switch in.Kind {
	case KindExternal, KindSynthetic, KindTabletop, KindInternal:
	default:
		return Evidence{}, fmt.Errorf("%w: kind must be external|synthetic|tabletop|internal", ErrValidation)
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Reference = strings.TrimSpace(in.Reference)
	in.ApproverName = strings.TrimSpace(in.ApproverName)
	in.ApproverOrg = strings.TrimSpace(in.ApproverOrg)
	if submittedBy == "" || in.Title == "" || in.Reference == "" ||
		in.ApproverName == "" || in.ApproverOrg == "" {
		return Evidence{}, fmt.Errorf("%w: title, reference, approver name and organisation are required", ErrValidation)
	}
	if _, err := time.Parse("2006-01-02", in.EvidenceDate); err != nil {
		return Evidence{}, fmt.Errorf("%w: evidence_date must be YYYY-MM-DD", ErrValidation)
	}
	now := s.Now().UTC()
	e := Evidence{
		ID: newID(), GateID: in.GateID, RegistryVer: RegistryVersion,
		Kind: in.Kind, Title: in.Title, Reference: in.Reference,
		ApproverName: in.ApproverName, ApproverOrg: in.ApproverOrg,
		EvidenceDate: in.EvidenceDate, SubmittedBy: submittedBy,
		Status: StatusPending, CreatedAt: now,
	}
	if err := s.Store.CreateEvidence(ctx, e); err != nil {
		return Evidence{}, err
	}
	return e, nil
}

// Review approves/rejects pending evidence. Maker-checker: the
// submitter can never review their own evidence. Approving synthetic/
// tabletop/internal evidence records it as reviewed work product; the
// evaluator still refuses to let it satisfy an external gate.
func (s *Service) Review(ctx context.Context, reviewer, id string, approve bool, note string) (Evidence, error) {
	e, err := s.Store.EvidenceByID(ctx, id)
	if err != nil {
		return Evidence{}, err
	}
	if e.Status != StatusPending {
		return Evidence{}, ErrState
	}
	if reviewer == "" || reviewer == e.SubmittedBy {
		return Evidence{}, fmt.Errorf("%w: maker cannot review own evidence", ErrForbidden)
	}
	now := s.Now().UTC()
	e.ReviewedBy = reviewer
	e.ReviewNote = strings.TrimSpace(note)
	e.ReviewedAt = &now
	if approve {
		e.Status = StatusApproved
	} else {
		e.Status = StatusRejected
	}
	if err := s.Store.UpdateEvidence(ctx, e); err != nil {
		return Evidence{}, err
	}
	e.SatisfiesGate = satisfies(e)
	return e, nil
}

// satisfies is the single rule for gate satisfaction: approved,
// external, current registry version, named approver + reference.
// Synthetic/tabletop/internal evidence can never satisfy.
func satisfies(e Evidence) bool {
	return e.Status == StatusApproved && e.Kind == KindExternal &&
		e.RegistryVer == RegistryVersion &&
		e.ApproverName != "" && e.ApproverOrg != "" && e.Reference != ""
}

// Evaluate is fail-closed: any mandatory gate without approved external
// evidence is BLOCKED and the decision is NO_GO. ProductionAllowed is
// always false in this build: internal/config refuses production
// outright, and flipping that requires a future code change after a
// real written sign-off, not a database record.
func (s *Service) Evaluate(ctx context.Context) (Evaluation, error) {
	ev := Evaluation{
		RegistryVersion: RegistryVersion,
		Decision:        "NO_GO",
		Note: "Production remains refused in code while any mandatory gate is blocked; " +
			"synthetic/tabletop/internal evidence never satisfies an external gate.",
	}
	for _, gate := range Registry() {
		list, err := s.Store.ListEvidence(ctx, gate.ID)
		if err != nil {
			return Evaluation{}, err
		}
		gs := GateStatus{Gate: gate, Status: "BLOCKED", Evidence: []Evidence{}}
		for _, e := range list {
			e.SatisfiesGate = satisfies(e)
			if e.SatisfiesGate {
				gs.ExternalApproved++
			}
			gs.Evidence = append(gs.Evidence, e)
		}
		if gs.ExternalApproved > 0 {
			gs.Status = "PASSED"
			gs.Reason = "approved external evidence on record"
		} else {
			gs.Reason = "no approved external evidence; gate blocked"
			ev.BlockedCount++
		}
		ev.Gates = append(ev.Gates, gs)
	}
	if ev.BlockedCount == 0 {
		// Even with every gate evidenced, this sandbox build does not
		// enable production; decision records eligibility for a future
		// written sign-off process only.
		ev.Decision = "ELIGIBLE_FOR_SIGNOFF_REVIEW"
		ev.Note = "All gates have approved external evidence on record, but production " +
			"remains refused in this build pending a future code change and written sign-off."
	}
	return ev, nil
}

// ListEvidence returns evidence across gates (or one gate), newest
// first, optionally filtered by status — the GUI picker source for
// pending reviews. SatisfiesGate is computed, never stored.
func (s *Service) ListEvidence(ctx context.Context, gateID, status string) ([]Evidence, error) {
	switch status {
	case "", StatusPending, StatusApproved, StatusRejected:
	default:
		return nil, ErrValidation
	}
	gates := Registry()
	if gateID != "" {
		g, ok := gateByID(gateID)
		if !ok {
			return nil, ErrValidation
		}
		gates = []Gate{g}
	}
	out := []Evidence{}
	for _, g := range gates {
		list, err := s.Store.ListEvidence(ctx, g.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range list {
			if status != "" && e.Status != status {
				continue
			}
			e.SatisfiesGate = satisfies(e)
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		if !out[i].CreatedAt.Equal(out[k].CreatedAt) {
			return out[i].CreatedAt.After(out[k].CreatedAt)
		}
		return out[i].ID > out[k].ID
	})
	return out, nil
}
