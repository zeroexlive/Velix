package web

import (
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

// Backend-gaps tranche: adjustment/evidence list endpoints, webhook
// retry/quarantine-release (CS denied, step-up required), journal
// debit/credit totals, SLA medians.
func TestBackendGapsHTTP(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "bgcs@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "bgfin@example.com", []string{rbac.RoleFinanceOperator})
	seedStaff(t, svc, mailer, "bgops@example.com", []string{rbac.RoleAdminOperations})
	cs := enrolStaffMFA(t, h, svc, "bgcs@example.com")
	fin := enrolStaffMFA(t, h, svc, "bgfin@example.com")
	ops := enrolStaffMFA(t, h, svc, "bgops@example.com")

	// CS denied every new admin/financial surface.
	for _, path := range []string{
		"/staff/v1/admin/finance/adjustments",
		"/staff/v1/admin/launch-gates/evidence",
	} {
		if code, _, _ := cs.do("GET", path, nil, false); code != 403 {
			t.Fatalf("cs GET %s = %d, want 403", path, code)
		}
	}
	cs.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	if code, _, _ := cs.do("POST", "/staff/v1/admin/webhooks/evt-x/retry", map[string]any{}, true); code != 403 {
		t.Fatalf("cs retry = %d, want 403", code)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/admin/webhooks/quarantine/release",
		map[string]any{"provider": "p", "event_id": "e", "body_hash": "h", "reason": "discard it"}, true); code != 403 {
		t.Fatalf("cs quarantine release = %d, want 403", code)
	}

	// Finance: propose then list (picker source), bad status rejected.
	fin.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, body, _ := fin.do("POST", "/staff/v1/admin/finance/adjustments", map[string]any{
		"owner_uid": "vx_eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "asset_id": "USDT",
		"direction": "credit", "amount_atomic": "700", "reason": "bg fix",
		"idempotency_key": "bg-adj-1",
	}, true)
	if code != 201 {
		t.Fatalf("propose %d %v", code, body)
	}
	code, body, _ = fin.do("GET", "/staff/v1/admin/finance/adjustments?status=proposed", nil, false)
	adjs, _ := body["adjustments"].([]any)
	if code != 200 || len(adjs) != 1 {
		t.Fatalf("list adjustments %d %v", code, body)
	}
	if code, _, _ := fin.do("GET", "/staff/v1/admin/finance/adjustments?status=bogus", nil, false); code != 400 {
		t.Fatalf("bad adjustment status = %d, want 400", code)
	}

	// Webhook actions: step-up gate, then honest 404s (no fake success).
	if code, body, _ := fin.do("POST", "/staff/v1/admin/webhooks/evt-none/retry", map[string]any{}, true); code != 404 {
		t.Fatalf("retry missing event = %d %v, want 404", code, body)
	}
	if code, _, _ := fin.do("POST", "/staff/v1/admin/webhooks/quarantine/release",
		map[string]any{"provider": "custodium:sandbox", "event_id": "evt-none", "body_hash": "abc", "reason": "discard altered"}, true); code != 404 {
		t.Fatalf("release missing = %d, want 404", code)
	}

	// Evidence list (ops has launchgate.read + propose).
	ops.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, body, _ = ops.do("POST", "/staff/v1/admin/launch-gates/evidence", map[string]any{
		"gate_id": "penetration_test", "kind": "synthetic", "title": "drill",
		"reference": "REF-BG", "approver_name": "A", "approver_org": "Org",
		"evidence_date": "2026-12-07",
	}, true)
	if code != 201 {
		t.Fatalf("submit evidence %d %v", code, body)
	}
	code, body, _ = ops.do("GET", "/staff/v1/admin/launch-gates/evidence?status=pending", nil, false)
	ev, _ := body["evidence"].([]any)
	if code != 200 || len(ev) != 1 || ev[0].(map[string]any)["satisfies_gate"] != false {
		t.Fatalf("list evidence %d %v", code, body)
	}

	// Journals carry exact debit/credit totals; SLA medians are null
	// (not zero/faked) with no replied/resolved tickets.
	code, body, _ = fin.do("GET", "/staff/v1/admin/finance/journals", nil, false)
	if code != 200 {
		t.Fatalf("journals %d %v", code, body)
	}
	if js, _ := body["journals"].([]any); len(js) > 0 {
		if _, ok := js[0].(map[string]any)["totals"]; !ok {
			t.Fatalf("journal missing totals %v", js[0])
		}
	}
	code, body, _ = cs.do("GET", "/staff/v1/cs/sla", nil, false)
	if code != 200 {
		t.Fatalf("sla %d %v", code, body)
	}
	if body["median_first_response_seconds"] != nil || body["median_resolution_seconds"] != nil {
		t.Fatalf("sla medians must be null without data: %v", body)
	}
}
