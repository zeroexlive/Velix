package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/custody/contractdouble"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

func TestDepositHTTPFlowAndDenyMatrix(t *testing.T) {
	cfg, err := config.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	cfg.MFAKey = key
	cfg.CustodyEnabled = true
	mailer := &captureMailer{}
	svc := auth.NewService(auth.NewMemoryStore(), mailer, key)
	svc.Params = auth.PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	double := contractdouble.New("key_test", "sandbox-secret-0123456789", "whsec_sandbox_0123456789")
	doubleSrv := httptest.NewServer(double.Handler())
	defer doubleSrv.Close()
	custodyClient := custody.NewClient(doubleSrv.URL, "key_test", "sandbox-secret-0123456789", "sandbox")
	dep := deposits.NewService(deposits.NewMemoryStore(), led, custodyClient,
		[]string{"ethereum:ETH"}, "whsec_sandbox_0123456789", "sandbox")
	log := slog.New(RedactingHandler(slog.NewTextHandler(io.Discard, nil)))
	h := NewWithDeposits(cfg, log, svc, "memory_dev_only", led, dep).Handler()

	// Network status: enabled+healthy for ethereum ETH, disabled elsewhere,
	// withdrawals unavailable.
	anon := &client{t: t, h: h}
	code, body, _ := anon.do("GET", "/api/v1/public/network-status", nil, false)
	if code != 200 {
		t.Fatalf("network status %d %v", code, body)
	}
	foundHealthy := false
	for _, n := range body["networks"].([]any) {
		row := n.(map[string]any)
		if row["withdrawal_status"] != "unavailable" {
			t.Fatalf("withdrawal must be unavailable: %v", row)
		}
		if row["network"] == "ethereum" && row["asset_id"] == "ETH" &&
			row["deposit_status"] == "healthy" {
			foundHealthy = true
		}
		if row["asset_id"] == "USDT" && row["deposit_status"] == "healthy" {
			t.Fatalf("USDT must never be healthy unverified: %v", row)
		}
	}
	if !foundHealthy {
		t.Fatal("ethereum ETH should be healthy with double up")
	}

	// Verified customer provisions address (409 pending first).
	cust := &client{t: t, h: h}
	cust.do("POST", "/api/v1/auth/register", map[string]any{"email": "dep@example.com", "password": pw}, false)
	// Unverified cannot request address (login allowed as pending).
	cust.do("POST", "/api/v1/auth/login", map[string]any{"email": "dep@example.com", "password": pw}, false)
	code, body, _ = cust.do("POST", "/api/v1/wallet/deposit-addresses",
		map[string]any{"network": "ethereum", "asset_id": "ETH"}, true)
	if code != 403 {
		t.Fatalf("unverified deposit address %d %v", code, body)
	}
	cust.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|dep@example.com"]}, false)
	_, me, _ := cust.do("GET", "/api/v1/auth/me", nil, false)
	publicUID := me["account"].(map[string]any)["uid"].(string)
	depAcc, _ := svc.Store.AccountByPublicUID(context.Background(), publicUID)
	uid := depAcc.UID

	code, body, _ = cust.do("POST", "/api/v1/wallet/deposit-addresses",
		map[string]any{"network": "ethereum", "asset_id": "ETH"}, true)
	if code != 202 {
		t.Fatalf("provisioning %d %v", code, body)
	}
	rec := body["deposit_address"].(map[string]any)
	if rec["status"] != "provisioning" || rec["address"] != nil {
		t.Fatalf("pending must have no address: %v", rec)
	}
	double.SetProvisioned(uid, true)
	code, body, _ = cust.do("POST", "/api/v1/wallet/deposit-addresses",
		map[string]any{"network": "ethereum", "asset_id": "ETH"}, true)
	if code != 200 {
		t.Fatalf("active address %d %v", code, body)
	}
	rec = body["deposit_address"].(map[string]any)
	address, walletID := rec["address"].(string), rec["wallet_id"].(string)
	if address == "" || walletID == "" {
		t.Fatalf("active record %v", rec)
	}
	// Disabled variant refused.
	if code, _, _ := cust.do("POST", "/api/v1/wallet/deposit-addresses",
		map[string]any{"network": "bsc", "asset_id": "BNB"}, true); code != 409 {
		t.Fatalf("disabled variant %d", code)
	}

	// Webhook credit flow over HTTP intake + async worker.
	double.AddDeposit(custody.Deposit{
		ID: "dep_http_1", WalletID: walletID, Network: "ethereum-sepolia",
		TxHash: "0xhttptx", AssetSymbol: "ETH", AmountAtomic: "2500",
		ToAddress: address, Status: "credited", Confirmations: 12,
		ConfirmationsRequired: 12,
	})
	headers, raw := double.Webhook("evt_http_1", "deposit.credited", map[string]any{
		"deposit_id": "dep_http_1", "wallet_id": walletID,
	})
	req := httptest.NewRequest("POST", "/api/v1/webhooks/custodium", bytes.NewReader(raw))
	for k, vs := range headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	if recorder.Code != 200 {
		t.Fatalf("webhook intake %d %s", recorder.Code, recorder.Body.String())
	}
	if _, err := dep.ProcessPendingEvents(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	code, body, _ = cust.do("GET", "/api/v1/wallet/deposits", nil, false)
	if code != 200 || len(body["deposits"].([]any)) != 1 {
		t.Fatalf("own deposits %d %v", code, body)
	}
	code, body, _ = cust.do("GET", "/api/v1/wallet/balances", nil, false)
	bals := body["balances"].([]any)
	if code != 200 || len(bals) != 1 || bals[0].(map[string]any)["available_atomic"] != "2500" {
		t.Fatalf("balances %d %v", code, body)
	}
	depID := "dep_http_1"
	if code, _, _ := cust.do("GET", "/api/v1/wallet/deposits/"+depID, nil, false); code != 200 {
		t.Fatalf("own deposit detail %d", code)
	}
	// Customer denied CS route; CS reads redacted, cannot credit/provision.
	if code, _, _ := cust.do("GET", "/staff/v1/cs/deposits/"+depID, nil, false); code != 401 {
		t.Fatalf("customer on CS route %d", code)
	}
	seedStaff(t, svc, mailer, "csdep@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "csdep@example.com")
	code, body, _ = cs.do("GET", "/staff/v1/cs/deposits/"+depID, nil, false)
	if code != 200 {
		t.Fatalf("cs deposit read %d %v", code, body)
	}
	rawBody, _ := json.Marshal(body)
	if strings.Contains(string(rawBody), address) || strings.Contains(string(rawBody), uid) {
		t.Fatalf("CS view must be redacted: %s", rawBody)
	}
	if code, _, _ := cs.do("POST", "/api/v1/wallet/deposit-addresses",
		map[string]any{"network": "ethereum", "asset_id": "ETH"}, true); code != 401 {
		t.Fatalf("staff on customer deposit route %d", code)
	}
	// Bad webhook signature rejected.
	req = httptest.NewRequest("POST", "/api/v1/webhooks/custodium", bytes.NewReader(raw))
	req.Header.Set("X-WaaS-Event-Id", "evt_bad")
	req.Header.Set("X-WaaS-Event-Type", "deposit.credited")
	req.Header.Set("WaaS-Signature", "t=1,v1=deadbeef")
	recorder = httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	if recorder.Code != 400 {
		t.Fatalf("bad webhook %d", recorder.Code)
	}
}
