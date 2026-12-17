package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// V21 admin surface: market creation, audit ids, verification-case
// read, per-record strategy reads. Strategies enabled here (unlike
// authTestServer) so copy/DCA records can be created over HTTP.
func v21TestServer(t *testing.T) (*Server, http.Handler, *auth.Service, *captureMailer) {
	t.Helper()
	cfg, err := config.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.StrategiesEnabled = true
	// V24: DCA plan creation now rejects disabled markets, so the
	// strategy fixtures enable ETHUSDT in the sandbox explicitly.
	cfg.SandboxMarkets = []string{"ETHUSDT"}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	cfg.MFAKey = key
	mailer := &captureMailer{}
	svc := auth.NewService(auth.NewMemoryStore(), mailer, key)
	svc.Params = auth.PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	log := slog.New(RedactingHandler(slog.NewTextHandler(io.Discard, nil)))
	srv := NewWithAuth(cfg, log, svc, "memory_dev_only")
	return srv, srv.Handler(), svc, mailer
}

var v21SvcActor = identity.Principal{ID: "svc_test", Realm: identity.RealmService}

func v21Fund(t *testing.T, srv *Server, uid, asset, amount, key string) {
	t.Helper()
	amt, err := ledger.ParseAtomic(amount)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := srv.ledger.SandboxCreditJournal(context.Background(), v21SvcActor, uid, asset, amt, key); err != nil {
		t.Fatalf("fund %s %s: %v", uid, asset, err)
	}
}

func v21MarketBody(symbol, base string) map[string]any {
	return map[string]any{
		"symbol": symbol, "base_asset": base, "quote_asset": "USDT",
		"tick_atomic": "10000000000000000", "lot_atomic": "1000000000000000",
		"min_notional_atomic": "10000000000000000000",
	}
}

func TestAdminV21MarketCreate(t *testing.T) {
	_, h, svc, mailer := v21TestServer(t)
	seedStaff(t, svc, mailer, "list21@example.com", []string{rbac.RoleListingAdmin})
	seedStaff(t, svc, mailer, "ops21@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "cs21@example.com", []string{rbac.RoleCSAgent})
	listing := enrolStaffMFA(t, h, svc, "list21@example.com")
	ops := enrolStaffMFA(t, h, svc, "ops21@example.com")
	cs := enrolStaffMFA(t, h, svc, "cs21@example.com")

	// No step-up: 403 step_up_required.
	if code, body, _ := listing.do("POST", "/staff/v1/admin/markets", v21MarketBody("BNBUSDT", "BNB"), true); code != 403 || body["code"] != "step_up_required" {
		t.Fatalf("create without step-up %d %v", code, body)
	}
	stepUp(t, listing)
	// Create: 201, DISABLED, default fee schedule v1 10/20 bps.
	code, body, _ := listing.do("POST", "/staff/v1/admin/markets", v21MarketBody("BNBUSDT", "BNB"), true)
	if code != 201 {
		t.Fatalf("create BNBUSDT %d %v", code, body)
	}
	market := body["market"].(map[string]any)
	if market["symbol"] != "BNBUSDT" || market["status"] != "disabled" ||
		market["fee_schedule_version"] != "v1" ||
		market["maker_fee_bps"] != float64(10) || market["taker_fee_bps"] != float64(20) {
		t.Fatalf("created market %+v", market)
	}
	// Visible in the admin market list.
	if code, body, _ := listing.do("GET", "/staff/v1/admin/markets", nil, false); code != 200 {
		t.Fatalf("list markets %d", code)
	} else {
		found := false
		for _, m := range body["markets"].([]any) {
			if m.(map[string]any)["symbol"] == "BNBUSDT" {
				found = true
			}
		}
		if !found {
			t.Fatalf("BNBUSDT missing from markets list %v", body["markets"])
		}
	}
	// Duplicate: 409. Duplicate of a modelled market: 409.
	if code, _, _ := listing.do("POST", "/staff/v1/admin/markets", v21MarketBody("BNBUSDT", "BNB"), true); code != 409 {
		t.Fatalf("duplicate BNBUSDT %d, want 409", code)
	}
	if code, _, _ := listing.do("POST", "/staff/v1/admin/markets", v21MarketBody("ETHUSDT", "ETH"), true); code != 409 {
		t.Fatalf("duplicate ETHUSDT %d, want 409", code)
	}
	// Validation: unknown asset (no BTC), base==quote.
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"unknown asset", v21MarketBody("BTCUSDT", "BTC")},
		{"base==quote", v21MarketBody("USDTUSDT", "USDT")},
	} {
		if code, body, _ := listing.do("POST", "/staff/v1/admin/markets", tc.body, true); code != 400 {
			t.Fatalf("%s %d %v, want 400", tc.name, code, body)
		}
	}
	// Lowercase input is normalized to uppercase and created.
	code, body, _ = listing.do("POST", "/staff/v1/admin/markets", v21MarketBody("trxusdt", "TRX"), true)
	if code != 201 || body["market"].(map[string]any)["symbol"] != "TRXUSDT" {
		t.Fatalf("lowercase create %d %v, want 201 TRXUSDT", code, body)
	}
	// Permissions: ops (no market.create) and CS both 403.
	stepUp(t, ops)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/markets", v21MarketBody("TRXUSDT", "TRX"), true); code != 403 {
		t.Fatalf("ops create %d, want 403", code)
	}
	stepUp(t, cs)
	if code, _, _ := cs.do("POST", "/staff/v1/admin/markets", v21MarketBody("TRXUSDT", "TRX"), true); code != 403 {
		t.Fatalf("cs create %d, want 403", code)
	}
}

func TestAdminV21AuditIDs(t *testing.T) {
	_, h, svc, mailer := v21TestServer(t)
	seedStaff(t, svc, mailer, "list21b@example.com", []string{rbac.RoleListingAdmin})
	seedStaff(t, svc, mailer, "owner21b@example.com", []string{rbac.RolePlatformOwner})
	listing := enrolStaffMFA(t, h, svc, "list21b@example.com")
	stepUp(t, listing)
	if code, _, _ := listing.do("POST", "/staff/v1/admin/markets", v21MarketBody("TRXUSDT", "TRX"), true); code != 201 {
		t.Fatalf("create TRXUSDT for audit %d", code)
	}
	owner := enrolStaffMFA(t, h, svc, "owner21b@example.com")
	code, body, _ := owner.do("GET", "/staff/v1/admin/audit?action=admin.market.create&limit=10", nil, false)
	if code != 200 {
		t.Fatalf("audit read %d %v", code, body)
	}
	events := body["audit_events"].([]any)
	if len(events) == 0 {
		t.Fatal("no audit events for admin.market.create")
	}
	seen := map[string]bool{}
	for _, e := range events {
		ev := e.(map[string]any)
		id, _ := ev["id"].(string)
		if id == "" || !strings.HasPrefix(id, "aud_") {
			t.Fatalf("audit event id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate audit id %q", id)
		}
		seen[id] = true
	}
}

func TestAdminV21VerificationCase(t *testing.T) {
	_, h, svc, mailer := v21TestServer(t)
	seedStaff(t, svc, mailer, "ops21c@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "cs21c@example.com", []string{rbac.RoleCSAgent})
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "alice21c@example.com")
	code, body, _ := alice.do("POST", "/api/v1/account/verification/cases",
		map[string]any{"document_type": "passport", "reference": "ref-21c"}, true)
	if code != 201 {
		t.Fatalf("create verification case %d %v", code, body)
	}
	caseID := body["case"].(map[string]any)["id"].(string)
	ops := enrolStaffMFA(t, h, svc, "ops21c@example.com")
	code, body, _ = ops.do("GET", "/staff/v1/admin/verification-cases/"+caseID, nil, false)
	if code != 200 || body["case"].(map[string]any)["id"] != caseID ||
		body["kyc_decision"] != "undecided" {
		t.Fatalf("get verification case %d %v", code, body)
	}
	if code, _, _ := ops.do("GET", "/staff/v1/admin/verification-cases/case_missing", nil, false); code != 404 {
		t.Fatalf("missing case %d, want 404", code)
	}
	cs := enrolStaffMFA(t, h, svc, "cs21c@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/verification-cases/"+caseID, nil, false); code != 403 {
		t.Fatalf("cs case read %d, want 403", code)
	}
}

func TestAdminV21StrategyRecords(t *testing.T) {
	srv, h, svc, mailer := v21TestServer(t)
	seedStaff(t, svc, mailer, "ops21d@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "cs21d@example.com", []string{rbac.RoleCSAgent})
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "alice21d@example.com")
	bob := makeCustomer(t, base, mailer, "bob21d@example.com")
	bobAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "bob21d@example.com")
	v21Fund(t, srv, bobAcc.UID, "USDT", "100000000000000000000000", "v21-fund-bob") // 100k USDT

	// Leader application + approval, then a subscription.
	code, body, _ := alice.do("POST", "/api/v1/copy/leader-applications",
		map[string]any{"handle": "alpha21", "agreement_version": "v1"}, true)
	if code != 201 {
		t.Fatalf("apply leader %d %v", code, body)
	}
	leaderID := body["leader"].(map[string]any)["id"].(string)
	ops := enrolStaffMFA(t, h, svc, "ops21d@example.com")
	stepUp(t, ops)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/copy/leaders/"+leaderID+"/review",
		map[string]any{"approve": true}, true); code != 200 {
		t.Fatalf("review leader %d", code)
	}
	code, body, _ = bob.do("POST", "/api/v1/copy/subscriptions", map[string]any{
		"leader_id": leaderID, "symbol": "ETHUSDT",
		"allocation_quote_atomic": "10000000000000000000",
		"fixed_quote_atomic":      "1000000000000000000",
		"max_order_quote_atomic":  "10000000000000000000",
		"daily_cap_quote_atomic":  "10000000000000000000",
		"loss_limit_quote_atomic": "10000000000000000000",
		"slippage_bps":            100, "consent_version": "v1", "idempotency_key": "v21-sub-1",
	}, true)
	if code != 201 {
		t.Fatalf("subscribe %d %v", code, body)
	}
	subID := body["subscription"].(map[string]any)["id"].(string)
	code, body, _ = ops.do("GET", "/staff/v1/admin/copy/subscriptions/"+subID, nil, false)
	if code != 200 || body["subscription"].(map[string]any)["id"] != subID {
		t.Fatalf("get subscription %d %v", code, body)
	}
	if code, _, _ := ops.do("GET", "/staff/v1/admin/copy/subscriptions/csub_missing", nil, false); code != 404 {
		t.Fatalf("missing subscription %d, want 404", code)
	}

	// DCA plan, then force its slot due and process it into a run.
	anchor := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	code, body, _ = bob.do("POST", "/api/v1/dca/plans", map[string]any{
		"symbol": "ETHUSDT", "interval": "daily", "anchor_utc": anchor,
		"amount_quote_atomic":    "1000000000000000000",
		"total_cap_quote_atomic": "10000000000000000000",
		"slippage_bps":           100, "consent_version": "v1", "idempotency_key": "v21-dca-1",
	}, true)
	if code != 201 {
		t.Fatalf("create dca plan %d %v", code, body)
	}
	planID := body["plan"].(map[string]any)["id"].(string)
	code, body, _ = ops.do("GET", "/staff/v1/admin/dca/plans/"+planID, nil, false)
	if code != 200 || body["plan"].(map[string]any)["id"] != planID {
		t.Fatalf("get dca plan %d %v", code, body)
	}
	if code, _, _ := ops.do("GET", "/staff/v1/admin/dca/plans/dca_missing", nil, false); code != 404 {
		t.Fatalf("missing plan %d, want 404", code)
	}
	realNow := srv.strategy.Now
	srv.strategy.Now = func() time.Time { return time.Now().UTC().Add(25 * time.Hour) }
	code, body, _ = ops.do("POST", "/staff/v1/admin/strategies/process", map[string]any{}, true)
	srv.strategy.Now = realNow
	if code != 200 {
		t.Fatalf("process strategies %d %v", code, body)
	}
	if body["dca_runs_created"] != float64(1) {
		t.Fatalf("dca_runs_created %v, want 1", body["dca_runs_created"])
	}
	code, body, _ = ops.do("GET", "/staff/v1/admin/dca/runs", nil, false)
	if code != 200 || len(body["runs"].([]any)) != 1 {
		t.Fatalf("dca runs %d %v", code, body)
	}
	runID := body["runs"].([]any)[0].(map[string]any)["id"].(string)
	code, body, _ = ops.do("GET", "/staff/v1/admin/strategy-runs/"+runID, nil, false)
	if code != 200 || body["kind"] != "dca_run" ||
		body["run"].(map[string]any)["id"] != runID {
		t.Fatalf("get strategy run %d %v", code, body)
	}
	if code, _, _ := ops.do("GET", "/staff/v1/admin/strategy-runs/run_missing", nil, false); code != 404 {
		t.Fatalf("missing run %d, want 404", code)
	}
	// CS is denied all three per-record reads.
	cs := enrolStaffMFA(t, h, svc, "cs21d@example.com")
	for _, p := range []string{
		"/staff/v1/admin/copy/subscriptions/" + subID,
		"/staff/v1/admin/dca/plans/" + planID,
		"/staff/v1/admin/strategy-runs/" + runID,
	} {
		if code, _, _ := cs.do("GET", p, nil, false); code != 403 {
			t.Fatalf("cs %s %d, want 403", p, code)
		}
	}
}
