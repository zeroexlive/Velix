package launchgate

import (
	"context"
	"errors"
	"testing"
)

func validEvidence(gate, kind string) Evidence {
	return Evidence{
		GateID: gate, Kind: kind, Title: "Report", Reference: "REF-1",
		ApproverName: "A. Reviewer", ApproverOrg: "Example Org",
		EvidenceDate: "2026-12-07",
	}
}

// Zero external evidence: every gate BLOCKED, decision NO_GO.
func TestEvaluateAllBlockedByDefault(t *testing.T) {
	svc := NewService(NewMemoryStore())
	ev, err := svc.Evaluate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ev.Decision != "NO_GO" || ev.ProductionAllowed {
		t.Fatalf("decision=%q production=%v", ev.Decision, ev.ProductionAllowed)
	}
	if len(ev.Gates) != 8 || ev.BlockedCount != 8 {
		t.Fatalf("gates=%d blocked=%d", len(ev.Gates), ev.BlockedCount)
	}
	for _, g := range ev.Gates {
		if g.Status != "BLOCKED" || !g.Gate.External || !g.Gate.Mandatory {
			t.Fatalf("gate %+v not blocked/external/mandatory", g)
		}
	}
}

// Synthetic/tabletop/internal evidence, even approved, can never
// satisfy an external gate.
func TestSyntheticEvidenceCannotPassGate(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{KindSynthetic, KindTabletop, KindInternal} {
		svc := NewService(NewMemoryStore())
		e, err := svc.Submit(ctx, "staff_maker", validEvidence("dr_drill_real_infra", kind))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Review(ctx, "staff_checker", e.ID, true, "reviewed"); err != nil {
			t.Fatal(err)
		}
		ev, err := svc.Evaluate(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Decision != "NO_GO" || ev.BlockedCount != 8 {
			t.Fatalf("kind %s: decision=%q blocked=%d", kind, ev.Decision, ev.BlockedCount)
		}
		for _, g := range ev.Gates {
			if g.Gate.ID == "dr_drill_real_infra" && g.Status != "BLOCKED" {
				t.Fatalf("kind %s passed DR gate", kind)
			}
		}
	}
}

// Approved external evidence passes only its own gate; the rest stay
// blocked and production stays disallowed in this build.
func TestExternalEvidencePassesOneGateOnly(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	e, err := svc.Submit(ctx, "staff_maker", validEvidence("penetration_test", KindExternal))
	if err != nil {
		t.Fatal(err)
	}
	// Pending evidence does not pass anything.
	ev, _ := svc.Evaluate(ctx)
	if ev.BlockedCount != 8 {
		t.Fatalf("pending evidence unblocked a gate: %d", ev.BlockedCount)
	}
	// Maker cannot review own evidence.
	if _, err := svc.Review(ctx, "staff_maker", e.ID, true, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("maker review err=%v", err)
	}
	got, err := svc.Review(ctx, "staff_checker", e.ID, true, "verified reference")
	if err != nil {
		t.Fatal(err)
	}
	if !got.SatisfiesGate {
		t.Fatal("approved external evidence should satisfy its gate")
	}
	ev, _ = svc.Evaluate(ctx)
	if ev.BlockedCount != 7 || ev.Decision != "NO_GO" || ev.ProductionAllowed {
		t.Fatalf("blocked=%d decision=%q production=%v", ev.BlockedCount, ev.Decision, ev.ProductionAllowed)
	}
	// Double review is a state error.
	if _, err := svc.Review(ctx, "staff_other", e.ID, true, ""); !errors.Is(err, ErrState) {
		t.Fatalf("double review err=%v", err)
	}
}

func TestSubmitValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	bad := []Evidence{
		validEvidence("nope", KindExternal),
		validEvidence("penetration_test", "self_certified"),
		{GateID: "penetration_test", Kind: KindExternal, Title: "x"},
	}
	badDate := validEvidence("penetration_test", KindExternal)
	badDate.EvidenceDate = "07/12/2026"
	bad = append(bad, badDate)
	for i, in := range bad {
		if _, err := svc.Submit(ctx, "staff_maker", in); !errors.Is(err, ErrValidation) {
			t.Fatalf("case %d err=%v", i, err)
		}
	}
}

func TestListEvidencePicker(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	e1, err := svc.Submit(ctx, "maker", validEvidence("penetration_test", KindSynthetic))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Submit(ctx, "maker", validEvidence("penetration_test", KindExternal)); err != nil {
		t.Fatal(err)
	}
	pending, err := svc.ListEvidence(ctx, "", StatusPending)
	if err != nil || len(pending) != 2 {
		t.Fatalf("pending %+v %v", pending, err)
	}
	if _, err := svc.Review(ctx, "checker", e1.ID, true, "ok"); err != nil {
		t.Fatal(err)
	}
	pending, err = svc.ListEvidence(ctx, "penetration_test", StatusPending)
	if err != nil || len(pending) != 1 || pending[0].ID == e1.ID {
		t.Fatalf("pending after review %+v %v", pending, err)
	}
	if _, err := svc.ListEvidence(ctx, "nope", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad gate %v", err)
	}
	if _, err := svc.ListEvidence(ctx, "", "bogus"); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad status %v", err)
	}
}
