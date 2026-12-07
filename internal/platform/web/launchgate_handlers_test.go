package web

import (
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

// Phase 9 deny matrix: gates BLOCKED by default, CS has no access,
// evidence is maker-checker with step-up, synthetic evidence approved
// through the API still leaves its gate BLOCKED.
func TestLaunchGatePhase9DenyMatrix(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cs9@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "ops9@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "sec9@example.com", []string{rbac.RoleSecurityAdmin})
	seedStaff(t, svc, mailer, "aud9@example.com", []string{rbac.RoleAuditor})

	base := &client{t: t, h: h}
	if code, _, _ := base.do("GET", "/staff/v1/admin/launch-gates", nil, false); code != 401 {
		t.Fatalf("anon launch gates %d", code)
	}
	// Readiness stays honest: gates blocked, pilot no-go, not trade-ready.
	code, body, _ := base.do("GET", "/readyz", nil, false)
	comp := body["components"].(map[string]any)
	if code != 200 || body["trade_ready"] != false ||
		comp["launch_gates"] != "blocked" || comp["pilot_decision"] != "no_go" {
		t.Fatalf("readyz %d %v", code, body)
	}

	cs := enrolStaffMFA(t, h, svc, "cs9@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/launch-gates", nil, false); code != 403 {
		t.Fatalf("cs launch gates read %d", code)
	}
	evidence := map[string]any{
		"gate_id": "dr_drill_real_infra", "kind": "synthetic",
		"title": "Local synthetic restore drill", "reference": "DRILL-LOCAL-1",
		"approver_name": "Ops Team", "approver_org": "Velix (internal)",
		"evidence_date": "2026-12-07",
	}
	if code, _, _ := cs.do("POST", "/staff/v1/admin/launch-gates/evidence", evidence, true); code != 403 {
		t.Fatalf("cs submit evidence %d", code)
	}

	ops := enrolStaffMFA(t, h, svc, "ops9@example.com")
	code, body, _ = ops.do("GET", "/staff/v1/admin/launch-gates", nil, false)
	if code != 200 || body["decision"] != "NO_GO" ||
		body["production_allowed"] != false || body["blocked_count"].(float64) != 8 {
		t.Fatalf("ops gates %d %v", code, body)
	}
	// Submission requires step-up.
	if code, _, _ := ops.do("POST", "/staff/v1/admin/launch-gates/evidence", evidence, true); code != 403 {
		t.Fatalf("submit without step-up %d", code)
	}
	stepUp(t, ops)
	code, body, _ = ops.do("POST", "/staff/v1/admin/launch-gates/evidence", evidence, true)
	if code != 201 || body["status"] != "pending" || body["kind"] != "synthetic" {
		t.Fatalf("submit synthetic %d %v", code, body)
	}
	evID := body["id"].(string)
	// Ops can propose but not approve (no launchgate.evidence.approve).
	if code, _, _ := ops.do("POST", "/staff/v1/admin/launch-gates/evidence/"+evID+"/review",
		map[string]any{"approve": true}, true); code != 403 {
		t.Fatalf("ops review %d", code)
	}

	sec := enrolStaffMFA(t, h, svc, "sec9@example.com")
	stepUp(t, sec)
	code, body, _ = sec.do("POST", "/staff/v1/admin/launch-gates/evidence/"+evID+"/review",
		map[string]any{"approve": true, "note": "synthetic drill reviewed"}, true)
	if code != 200 || body["status"] != "approved" || body["satisfies_gate"] != false {
		t.Fatalf("sec review synthetic %d %v", code, body)
	}
	// Approved synthetic evidence leaves every gate BLOCKED.
	code, body, _ = sec.do("GET", "/staff/v1/admin/launch-gates", nil, false)
	if code != 200 || body["decision"] != "NO_GO" || body["blocked_count"].(float64) != 8 {
		t.Fatalf("gates after synthetic approval %d %v", code, body)
	}

	aud := enrolStaffMFA(t, h, svc, "aud9@example.com")
	if code, _, _ := aud.do("GET", "/staff/v1/admin/launch-gates", nil, false); code != 200 {
		t.Fatalf("auditor read %d", code)
	}
	stepUp(t, aud)
	if code, _, _ := aud.do("POST", "/staff/v1/admin/launch-gates/evidence", evidence, true); code != 403 {
		t.Fatalf("auditor submit %d", code)
	}
}
