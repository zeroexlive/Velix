package web

import (
	"io"
	"log/slog"
	"testing"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

func TestWithdrawalHTTPDenyMatrixDisabledByDefault(t *testing.T) {
	cfg, err := config.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 3)
	}
	cfg.MFAKey = key
	mailer := &captureMailer{}
	svc := auth.NewService(auth.NewMemoryStore(), mailer, key)
	svc.Params = auth.PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	dep := deposits.NewService(deposits.NewMemoryStore(), led, custody.Unavailable{}, nil, "", "sandbox")
	log := slog.New(RedactingHandler(slog.NewTextHandler(io.Discard, nil)))
	h := NewWithDeposits(cfg, log, svc, "memory_dev_only", led, dep).Handler()

	anon := &client{t: t, h: h}
	if code, _, _ := anon.do("GET", "/api/v1/wallet/withdrawals", nil, false); code != 401 {
		t.Fatalf("anon withdrawals %d", code)
	}
	if code, _, _ := anon.do("GET", "/staff/v1/admin/finance/withdrawals", nil, false); code != 401 {
		t.Fatalf("anon staff withdrawals %d", code)
	}

	cust := &client{t: t, h: h}
	cust.do("POST", "/api/v1/auth/register", map[string]any{"email": "wd@example.com", "password": pw}, false)
	cust.do("POST", "/api/v1/auth/login", map[string]any{"email": "wd@example.com", "password": pw}, false)
	body := map[string]any{
		"network": "ethereum", "asset_id": "ETH",
		"destination_address": "0x1111111111111111111111111111111111111111",
		"amount":              "0.5", "idempotency_key": "http-req-0001",
	}
	// Step-up gate first.
	if code, b, _ := cust.do("POST", "/api/v1/wallet/withdrawals", body, true); code != 403 || b["code"] != "step_up_required" {
		t.Fatalf("step-up gate %d %v", code, b)
	}
	cust.do("POST", "/api/v1/auth/step-up", map[string]any{"password": pw}, true)
	// Unverified gate.
	if code, b, _ := cust.do("POST", "/api/v1/wallet/withdrawals", body, true); code != 403 || b["code"] != "account_not_verified" {
		t.Fatalf("unverified gate %d %v", code, b)
	}
	cust.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|wd@example.com"]}, false)
	// Verified but withdrawals disabled by default: honest 409.
	if code, b, _ := cust.do("POST", "/api/v1/wallet/withdrawals", body, true); code != 409 || b["code"] != "withdrawal_unavailable" {
		t.Fatalf("disabled withdrawal %d %v", code, b)
	}
	if code, _, _ := cust.do("POST", "/api/v1/wallet/withdrawal-quote", body, true); code != 409 {
		t.Fatalf("disabled quote %d", code)
	}
	// Address book works; own list empty.
	if code, b, _ := cust.do("POST", "/api/v1/wallet/address-book", body, true); code != 201 {
		t.Fatalf("address book add %d %v", code, b)
	}
	if code, b, _ := cust.do("GET", "/api/v1/wallet/withdrawals", nil, false); code != 200 || len(b["withdrawals"].([]any)) != 0 {
		t.Fatalf("own withdrawals %d %v", code, b)
	}
	// Address validation: EIP-55 checksum mismatch refused; valid
	// lower-case normalized. Fee estimate unavailable (no policy).
	if code, _, _ := cust.do("POST", "/api/v1/wallet/address-validate", map[string]any{
		"network": "ethereum", "asset_id": "ETH",
		"destination_address": "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAeD",
	}, true); code != 400 {
		t.Fatalf("checksum validate %d", code)
	}
	code, b, _ := cust.do("POST", "/api/v1/wallet/address-validate", map[string]any{
		"network": "ethereum", "asset_id": "ETH",
		"destination_address": "0x5aaeb6053f3e94c9b9a09f33669435e7ef1beaed",
	}, true)
	if code != 200 || b["destination_address"] != "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed" {
		t.Fatalf("validate canonical %d %v", code, b)
	}
	code, b, _ = cust.do("POST", "/api/v1/wallet/fee-estimate", body, true)
	if code != 200 || b["estimate"].(map[string]any)["status"] != "unavailable" {
		t.Fatalf("fee estimate unavailable %d %v", code, b)
	}
	// Customer denied staff finance routes.
	if code, _, _ := cust.do("GET", "/staff/v1/admin/finance/withdrawals", nil, false); code != 401 {
		t.Fatalf("customer on staff route %d", code)
	}
	// Network status: withdrawal unavailable everywhere by default.
	code, b, _ = anon.do("GET", "/api/v1/public/network-status", nil, false)
	if code != 200 {
		t.Fatalf("network status %d", code)
	}
	for _, n := range b["networks"].([]any) {
		if n.(map[string]any)["withdrawal_status"] != "unavailable" {
			t.Fatalf("withdrawal must be unavailable by default: %v", n)
		}
	}
	// Readiness reports withdrawals disabled, trade_ready false.
	code, b, _ = anon.do("GET", "/readyz", nil, false)
	if code != 200 || b["trade_ready"] != false ||
		b["components"].(map[string]any)["withdrawals"] != "disabled" {
		t.Fatalf("readyz %d %v", code, b)
	}

	// CS: denied finance list/approve/sweep; redacted read 404 for unknown.
	seedStaff(t, svc, mailer, "cswd@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "cswd@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/finance/withdrawals", nil, false); code != 403 {
		t.Fatalf("cs finance list %d", code)
	}
	cs.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	if code, _, _ := cs.do("POST", "/staff/v1/admin/finance/withdrawals/wd_x/approve", map[string]any{}, true); code != 403 {
		t.Fatalf("cs approve %d", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/admin/finance/fee-policies", nil, false); code != 403 {
		t.Fatalf("cs fee policies %d", code)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/admin/finance/fee-policies", map[string]any{}, true); code != 403 {
		t.Fatalf("cs propose fee policy %d", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/withdrawals/wd_missing", nil, false); code != 404 {
		t.Fatalf("cs redacted read missing %d", code)
	}

	// Finance operator: reconciliation unknown fail-closed, treasury
	// disabled, sweep destination refused.
	seedStaff(t, svc, mailer, "finwd@example.com", []string{rbac.RoleFinanceOperator})
	fin := enrolStaffMFA(t, h, svc, "finwd@example.com")
	code, b, _ = fin.do("GET", "/staff/v1/admin/finance/reconciliation", nil, false)
	if code != 200 {
		t.Fatalf("reconciliation %d %v", code, b)
	}
	code, b, _ = fin.do("GET", "/staff/v1/admin/treasury", nil, false)
	if code != 200 || b["treasury"].(map[string]any)["status"] != "disabled" {
		t.Fatalf("treasury %d %v", code, b)
	}
	fin.do("POST", "/staff/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, b, _ = fin.do("POST", "/staff/v1/admin/treasury/sweeps", map[string]any{
		"wallet_id": "wal_x", "network": "ethereum", "asset_id": "ETH",
		"destination_address": "0x1111111111111111111111111111111111111111",
	}, true)
	if code != 422 || b["code"] != "destination_not_allowed" {
		t.Fatalf("sweep destination %d %v", code, b)
	}
	// Operator cannot approve (approver permission separate).
	if code, _, _ := fin.do("POST", "/staff/v1/admin/finance/withdrawals/wd_x/approve", map[string]any{}, true); code != 403 {
		t.Fatalf("operator approve %d", code)
	}
}
