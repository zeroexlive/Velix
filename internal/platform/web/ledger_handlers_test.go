package web

import (
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

func TestLedgerHTTPDenyMatrixAndAdjustmentFlow(t *testing.T) {
	h, svc, mailer := authTestServer(t)

	// Public registry: all variants disabled, no BTC asset.
	c := &client{t: t, h: h}
	code, body, _ := c.do("GET", "/api/v1/public/assets", nil, false)
	if code != 200 {
		t.Fatalf("public assets %d %v", code, body)
	}
	variants, _ := body["variants"].([]any)
	if len(variants) != 10 {
		t.Fatalf("want 10 variants, got %v", body)
	}
	for _, v := range variants {
		if v.(map[string]any)["status"] != "disabled" {
			t.Fatalf("variant must be disabled: %v", v)
		}
	}

	// Customer own balances: empty (no fake balances), session-scoped.
	cust := &client{t: t, h: h}
	cust.do("POST", "/api/v1/auth/register", map[string]any{"email": "bal@example.com", "password": pw}, false)
	cust.do("POST", "/api/v1/auth/verify-email", map[string]any{"token": mailer.tokens["verify_email|bal@example.com"]}, false)
	if code, _, _ := cust.do("POST", "/api/v1/auth/login", map[string]any{"email": "bal@example.com", "password": pw}, false); code != 200 {
		t.Fatalf("customer login %d", code)
	}
	code, body, _ = cust.do("GET", "/api/v1/wallet/balances", nil, false)
	if code != 200 {
		t.Fatalf("balances %d %v", code, body)
	}
	if bs, _ := body["balances"].([]any); len(bs) != 0 {
		t.Fatalf("new customer must have no balances, got %v", bs)
	}
	if code, _, _ := cust.do("GET", "/staff/v1/admin/finance/trial-balance", nil, false); code != 401 {
		t.Fatalf("customer on finance route %d", code)
	}

	// CS denied finance reads and adjustments.
	seedStaff(t, svc, mailer, "cs2@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "cs2@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/finance/trial-balance", nil, false); code != 403 {
		t.Fatalf("cs trial balance must deny: %d", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/admin/finance/reconciliation", nil, false); code != 403 {
		t.Fatalf("cs reconciliation must deny: %d", code)
	}

	// Finance operator proposes; approver approves (maker/checker + step-up).
	seedStaff(t, svc, mailer, "finop@example.com", []string{rbac.RoleFinanceOperator})
	seedStaff(t, svc, mailer, "finap@example.com", []string{rbac.RoleFinanceApprover})
	op := enrolStaffMFA(t, h, svc, "finop@example.com")
	ap := enrolStaffMFA(t, h, svc, "finap@example.com")
	if code, _, _ := op.do("GET", "/staff/v1/admin/finance/trial-balance", nil, false); code != 200 {
		t.Fatalf("finance trial balance %d", code)
	}
	ownerUID := "vx_dddddddddddddddddddddddddddddddd"
	adjBody := map[string]any{
		"owner_uid": ownerUID, "asset_id": "USDT", "direction": "credit",
		"amount_atomic": "500", "reason": "sandbox correction", "idempotency_key": "http-adj-1",
	}
	if code, body, _ := op.do("POST", "/staff/v1/admin/finance/adjustments", adjBody, true); code != 403 || body["code"] != "step_up_required" {
		t.Fatalf("propose step-up gate %d %v", code, body)
	}
	op.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, body, _ = op.do("POST", "/staff/v1/admin/finance/adjustments", adjBody, true)
	if code != 201 {
		t.Fatalf("propose %d %v", code, body)
	}
	adjID := body["adjustment"].(map[string]any)["id"].(string)
	// Operator cannot approve (no approve permission).
	if code, _, _ := op.do("POST", "/staff/v1/admin/finance/adjustments/"+adjID+"/approve",
		map[string]any{"idempotency_key": "http-adj-approve-1"}, true); code != 403 {
		t.Fatalf("operator approve must deny: %d", code)
	}
	ap.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, body, _ = ap.do("POST", "/staff/v1/admin/finance/adjustments/"+adjID+"/approve",
		map[string]any{"idempotency_key": "http-adj-approve-1"}, true)
	if code != 200 || body["adjustment"].(map[string]any)["status"] != "approved" {
		t.Fatalf("approve %d %v", code, body)
	}
	code, body, _ = ap.do("GET", "/staff/v1/admin/finance/trial-balance", nil, false)
	if code != 200 {
		t.Fatalf("trial after %d", code)
	}
	rows, _ := body["trial_balance"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["balanced"] != true {
		t.Fatalf("trial balance rows %v", rows)
	}
	code, body, _ = ap.do("GET", "/staff/v1/admin/finance/reconciliation", nil, false)
	if code != 200 {
		t.Fatalf("reconciliation %d", code)
	}
	rec, _ := body["reconciliation"].([]any)
	if len(rec) != 1 || rec[0].(map[string]any)["status"] != "unknown" {
		t.Fatalf("reconciliation must fail closed unknown: %v", rec)
	}
}
