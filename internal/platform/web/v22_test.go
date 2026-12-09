package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

// V22: custom-role lifecycle over HTTP + live allow/deny proof, staff
// ledger views, webhook attempt records, monitoring alerts + ack, and
// CS order fills.
func TestAdminV22CustomRoles(t *testing.T) {
	_, h, svc, mailer := v21TestServer(t)
	seedStaff(t, svc, mailer, "owner22@example.com", []string{rbac.RolePlatformOwner})
	seedStaff(t, svc, mailer, "analyst22@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "cs22@example.com", []string{rbac.RoleCSAgent})
	owner := enrolStaffMFA(t, h, svc, "owner22@example.com")
	analyst := enrolStaffMFA(t, h, svc, "analyst22@example.com")
	cs := enrolStaffMFA(t, h, svc, "cs22@example.com")
	analystAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmStaff, "analyst22@example.com")

	// CS cannot create roles (no staff.provision).
	if code, body, _ := cs.do("POST", "/staff/v1/admin/roles",
		map[string]any{"name": "risk_analyst", "permissions": []string{"admin.monitoring.read"}, "reason": "x"}, true); code != 403 {
		t.Fatalf("cs create role must deny: %d %v", code, body)
	}
	// No step-up: 403.
	roleBody := map[string]any{"name": "risk_analyst",
		"permissions": []string{"admin.monitoring.read"}, "reason": "analyst needs monitoring"}
	if code, body, _ := owner.do("POST", "/staff/v1/admin/roles", roleBody, true); code != 403 || body["code"] != "step_up_required" {
		t.Fatalf("create without step-up %d %v", code, body)
	}
	stepUp(t, owner)
	// Invalid sets: never-granted, staff.provision, unknown, builtin name.
	for _, bad := range []map[string]any{
		{"name": "risk_analyst", "permissions": []string{"balance.direct_update"}, "reason": "x"},
		{"name": "risk_analyst", "permissions": []string{"staff.provision"}, "reason": "x"},
		{"name": "risk_analyst", "permissions": []string{"nope"}, "reason": "x"},
		{"name": "risk_analyst", "permissions": []string{}, "reason": "x"},
		{"name": "auditor", "permissions": []string{"admin.monitoring.read"}, "reason": "x"},
		{"name": "risk_analyst", "permissions": []string{"admin.monitoring.read"}},
	} {
		if code, body, _ := owner.do("POST", "/staff/v1/admin/roles", bad, true); code != 400 {
			t.Fatalf("bad role body must 400: %d %v (body %v)", code, body, bad)
		}
	}
	// Create: 201.
	code, body, _ := owner.do("POST", "/staff/v1/admin/roles", roleBody, true)
	if code != 201 {
		t.Fatalf("create role %d %v", code, body)
	}
	role := body["role"].(map[string]any)
	if role["builtin"] != false || role["role"] != "risk_analyst" {
		t.Fatalf("created role shape %v", role)
	}
	// Duplicate: 409.
	if code, _, _ := owner.do("POST", "/staff/v1/admin/roles", roleBody, true); code != 409 {
		t.Fatalf("duplicate role must 409: %d", code)
	}
	// Roles list carries the custom role with builtin=false.
	if code, body, _ := owner.do("GET", "/staff/v1/admin/roles", nil, false); code != 200 {
		t.Fatalf("roles list %d", code)
	} else {
		found := false
		for _, r := range body["roles"].([]any) {
			row := r.(map[string]any)
			if row["role"] == "risk_analyst" && row["builtin"] == false {
				found = true
			}
			if row["role"] == "auditor" && row["builtin"] != true {
				t.Fatalf("auditor must be builtin: %v", row)
			}
		}
		if !found {
			t.Fatalf("custom role missing from list: %v", body["roles"])
		}
		if _, ok := body["permissions"]; !ok {
			t.Fatal("roles list must carry the permission vocabulary")
		}
	}
	// Allow/deny proof: before assignment the analyst cannot read
	// monitoring; after assignment they can, but still cannot read audit.
	if code, _, _ := analyst.do("GET", "/staff/v1/admin/monitoring", nil, false); code != 403 {
		t.Fatalf("analyst monitoring before assignment must deny: %d", code)
	}
	stepUp(t, owner)
	code, body, _ = owner.do("POST", "/staff/v1/admin/staff/"+analystAcc.UID+"/roles",
		map[string]any{"roles": []string{"risk_analyst"}, "reason": "assign analyst"}, true)
	if code != 200 {
		t.Fatalf("assign custom role %d %v", code, body)
	}
	// Role assignment revokes the target's sessions by design, so the
	// analyst signs in again for the new permissions to take effect.
	analyst = reloginStaff(t, h, svc, "analyst22@example.com")
	if code, _, _ := analyst.do("GET", "/staff/v1/admin/monitoring", nil, false); code != 200 {
		t.Fatalf("analyst monitoring after assignment must allow: %d", code)
	}
	if code, _, _ := analyst.do("GET", "/staff/v1/admin/audit", nil, false); code != 403 {
		t.Fatalf("analyst audit must deny (not granted): %d", code)
	}
	// Built-in behaviour identical: CS still cannot read monitoring,
	// owner still can read audit.
	if code, _, _ := cs.do("GET", "/staff/v1/admin/monitoring", nil, false); code != 403 {
		t.Fatalf("cs monitoring must deny: %d", code)
	}
	if code, _, _ := owner.do("GET", "/staff/v1/admin/audit", nil, false); code != 200 {
		t.Fatalf("owner audit must allow: %d", code)
	}
	// PATCH the permission set: add audit.read; analyst gains audit.
	code, body, _ = owner.do("PATCH", "/staff/v1/admin/roles/risk_analyst",
		map[string]any{"permissions": []string{"admin.monitoring.read", "audit.read"}, "reason": "add audit"}, true)
	if code != 200 {
		t.Fatalf("patch role %d %v", code, body)
	}
	// The PATCH does not touch assignments, so the session stays valid.
	if code, _, _ := analyst.do("GET", "/staff/v1/admin/audit", nil, false); code != 200 {
		t.Fatalf("analyst audit after patch must allow: %d", code)
	}
	// Built-in PATCH/DELETE refuse.
	if code, _, _ := owner.do("PATCH", "/staff/v1/admin/roles/auditor",
		map[string]any{"permissions": []string{"audit.read"}, "reason": "x"}, true); code != 409 {
		t.Fatalf("builtin patch must 409: %d", code)
	}
	if code, _, _ := owner.do("DELETE", "/staff/v1/admin/roles/auditor", nil, true); code != 409 {
		t.Fatalf("builtin delete must 409: %d", code)
	}
	// DELETE blocked while assigned; allowed after unassignment.
	if code, _, _ := owner.do("DELETE", "/staff/v1/admin/roles/risk_analyst", nil, true); code != 409 {
		t.Fatalf("delete while assigned must 409: %d", code)
	}
	code, _, _ = owner.do("POST", "/staff/v1/admin/staff/"+analystAcc.UID+"/roles",
		map[string]any{"roles": []string{}, "reason": "unassign"}, true)
	if code != 200 {
		t.Fatalf("unassign %d", code)
	}
	if code, _, _ := owner.do("DELETE", "/staff/v1/admin/roles/risk_analyst", nil, true); code != 200 {
		t.Fatalf("delete after unassign must 200: %d", code)
	}
	// Unassignment also revokes sessions; re-login for the deny proof.
	analyst = reloginStaff(t, h, svc, "analyst22@example.com")
	if code, _, _ := analyst.do("GET", "/staff/v1/admin/monitoring", nil, false); code != 403 {
		t.Fatalf("analyst monitoring after delete must deny: %d", code)
	}
	// Unknown role delete: 404.
	if code, _, _ := owner.do("DELETE", "/staff/v1/admin/roles/nope", nil, true); code != 404 {
		t.Fatalf("unknown delete must 404: %d", code)
	}
}

func TestAdminV22UserLedger(t *testing.T) {
	srv, mailer, led := accountTestServer(t)
	h := srv.Handler()
	_, aliceUID := registerVerified(t, h, mailer, "alice22@example.com")
	_, bobUID := registerVerified(t, h, mailer, "bob22@example.com")
	ctx := context.Background()
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	amt, _ := ledger.ParseAtomic("10000000000000000000")
	aliceAcc, _ := srv.auth.Store.AccountByPublicUID(ctx, aliceUID)
	bobAcc, _ := srv.auth.Store.AccountByPublicUID(ctx, bobUID)
	if _, _, err := led.SandboxCreditJournal(ctx, actor, aliceAcc.UID, "USDT", amt, "v22-credit-alice"); err != nil {
		t.Fatal(err)
	}
	// Transfer alice -> bob (real ledger transfer journal).
	gross, _ := ledger.ParseAtomic("1000000000000000000")
	fee, _ := ledger.ParseAtomic("0")
	if _, _, err := led.Transfer(ctx, actor, aliceAcc.UID, bobAcc.UID, "USDT", gross, fee, "v22-transfer-1"); err != nil {
		t.Fatal(err)
	}
	seedStaff(t, srv.auth, mailer, "owner22b@example.com", []string{rbac.RolePlatformOwner})
	seedStaff(t, srv.auth, mailer, "cs22b@example.com", []string{rbac.RoleCSAgent})
	owner := enrolStaffMFA(t, h, srv.auth, "owner22b@example.com")
	cs := enrolStaffMFA(t, h, srv.auth, "cs22b@example.com")

	// Admin ledger view: journals + the transfer split out.
	code, body, _ := owner.do("GET", "/staff/v1/admin/users/"+aliceUID+"/ledger", nil, false)
	if code != 200 {
		t.Fatalf("admin ledger %d %v", code, body)
	}
	if len(body["journals"].([]any)) < 2 {
		t.Fatalf("want >=2 journals (credit + transfer): %v", body["journals"])
	}
	if len(body["transfers"].([]any)) != 1 {
		t.Fatalf("want exactly 1 transfer journal: %v", body["transfers"])
	}
	// Unknown customer: 404. CS denied the admin route.
	if code, _, _ := owner.do("GET", "/staff/v1/admin/users/1000000000/ledger", nil, false); code != 404 {
		t.Fatalf("unknown ledger must 404: %d", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/admin/users/"+aliceUID+"/ledger", nil, false); code != 403 {
		t.Fatalf("cs admin ledger must deny: %d", code)
	}
	// CS ledger view: same journals, owner ids masked.
	code, body, _ = cs.do("GET", "/staff/v1/cs/customers/"+aliceUID+"/ledger", nil, false)
	if code != 200 {
		t.Fatalf("cs ledger %d %v", code, body)
	}
	if len(body["journals"].([]any)) < 2 || len(body["transfers"].([]any)) != 1 {
		t.Fatalf("cs ledger shape: %v", body)
	}
	j0 := body["journals"].([]any)[0].(map[string]any)
	if j0["actor_id"] != "***" {
		t.Fatalf("cs ledger actor must be masked: %v", j0)
	}
}

func TestAdminV22WebhookAttempts(t *testing.T) {
	srv, h, svc, mailer := v21TestServer(t)
	ctx := context.Background()
	// One custody event that fails processing (bad envelope body), then
	// one manual retry: delivery (1) + worker pass (2) + retry (3).
	if err := srv.deposits.Store.InsertCustodyEvent(ctx, deposits.CustodyEvent{
		EventID: "evt_v22_1", EventType: "deposit.credited", Status: "pending",
		Body: []byte("not-json"), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.deposits.ProcessPendingEvents(ctx, 10); err != nil {
		t.Fatal(err)
	}
	ev, err := srv.deposits.Store.CustodyEventByID(ctx, "evt_v22_1")
	if err != nil || ev.Status != "failed" || ev.Attempts != 2 || ev.LastAttemptAt == nil {
		t.Fatalf("after worker pass: %+v %v", ev, err)
	}
	if _, err := srv.deposits.RetryEvent(ctx, "evt_v22_1"); err != nil {
		t.Fatal(err)
	}
	ev, _ = srv.deposits.Store.CustodyEventByID(ctx, "evt_v22_1")
	if ev.Attempts != 3 {
		t.Fatalf("after retry want attempts 3, got %+v", ev)
	}
	// Ledger inbox: identical re-delivery counts, altered quarantines.
	if _, err := srv.ledger.ReceiveInbox(ctx, "custodium:sandbox", "inbox_v22_1", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ledger.ReceiveInbox(ctx, "custodium:sandbox", "inbox_v22_1", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ledger.ReceiveInbox(ctx, "custodium:sandbox", "inbox_v22_1", []byte(`{"a":2}`)); err == nil {
		t.Fatal("altered duplicate must quarantine")
	}
	inbox, err := srv.ledger.ListInbox(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rec := range inbox {
		if rec.EventID == "inbox_v22_1" && rec.Status == "accepted" {
			found = true
			if rec.Attempts != 3 { // accept + identical dup + altered dup
				t.Fatalf("inbox attempts want 3, got %+v", rec)
			}
		}
	}
	if !found {
		t.Fatalf("inbox record missing: %+v", inbox)
	}
	// Admin webhooks page surfaces the attempts.
	seedStaff(t, svc, mailer, "owner22c@example.com", []string{rbac.RoleAdminOperations})
	owner := enrolStaffMFA(t, h, svc, "owner22c@example.com")
	code, body, _ := owner.do("GET", "/staff/v1/admin/webhooks", nil, false)
	if code != 200 {
		t.Fatalf("webhooks %d %v", code, body)
	}
	events := body["custody_events"].([]any)
	seen := false
	for _, e := range events {
		row := e.(map[string]any)
		if row["event_id"] == "evt_v22_1" {
			seen = true
			if row["attempts"] != float64(3) {
				t.Fatalf("webhooks attempts want 3: %v", row)
			}
		}
	}
	if !seen {
		t.Fatalf("event missing from webhooks: %v", events)
	}
}

func TestAdminV22MonitoringAlerts(t *testing.T) {
	srv, h, svc, mailer := v21TestServer(t)
	ctx := context.Background()
	seedStaff(t, svc, mailer, "owner22d@example.com", []string{rbac.RolePlatformOwner})
	owner := enrolStaffMFA(t, h, svc, "owner22d@example.com")
	// Healthy: all four rules evaluate, none firing.
	code, body, _ := owner.do("GET", "/staff/v1/admin/monitoring", nil, false)
	if code != 200 {
		t.Fatalf("monitoring %d %v", code, body)
	}
	alerts := body["alerts"].([]any)
	if len(alerts) != 4 {
		t.Fatalf("want 4 alert rules: %v", alerts)
	}
	for _, a := range alerts {
		if a.(map[string]any)["firing"] != false {
			t.Fatalf("healthy monitoring must not fire: %v", a)
		}
	}
	// Force a firing rule: a failed webhook event.
	if err := srv.deposits.Store.InsertCustodyEvent(ctx, deposits.CustodyEvent{
		EventID: "evt_v22_2", EventType: "deposit.credited", Status: "pending",
		Body: []byte("not-json"), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.deposits.ProcessPendingEvents(ctx, 10); err != nil {
		t.Fatal(err)
	}
	code, body, _ = owner.do("GET", "/staff/v1/admin/monitoring", nil, false)
	failed := false
	for _, a := range body["alerts"].([]any) {
		row := a.(map[string]any)
		if row["rule_id"] == "failed_webhooks" && row["firing"] == true {
			failed = true
		}
	}
	if !failed {
		t.Fatalf("failed_webhooks must fire: %v", body["alerts"])
	}
	// Acknowledge: real rule needs step-up first; unknown rule 400 after.
	if code, body, _ := owner.do("POST", "/staff/v1/admin/monitoring/alerts/failed_webhooks/acknowledge",
		map[string]any{"note": "investigating"}, true); code != 403 || body["code"] != "step_up_required" {
		t.Fatalf("ack without step-up %d %v", code, body)
	}
	stepUp(t, owner)
	if code, _, _ := owner.do("POST", "/staff/v1/admin/monitoring/alerts/nope/acknowledge",
		map[string]any{"note": "x"}, true); code != 400 {
		t.Fatalf("unknown rule ack must 400: %d", code)
	}
	if code, _, _ := owner.do("POST", "/staff/v1/admin/monitoring/alerts/failed_webhooks/acknowledge",
		map[string]any{"note": "investigating"}, true); code != 200 {
		t.Fatalf("ack %d", code)
	}
	code, body, _ = owner.do("GET", "/staff/v1/admin/monitoring", nil, false)
	acked := false
	for _, a := range body["alerts"].([]any) {
		row := a.(map[string]any)
		if row["rule_id"] == "failed_webhooks" && row["acknowledged_by"] != nil && row["acknowledged_by"] != "" {
			acked = true
		}
	}
	if !acked {
		t.Fatalf("ack must surface on the firing alert: %v", body["alerts"])
	}
	// CS cannot read monitoring at all.
	seedStaff(t, svc, mailer, "cs22d@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "cs22d@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/monitoring", nil, false); code != 403 {
		t.Fatalf("cs monitoring must deny: %d", code)
	}
}

func TestCSV22OrderFills(t *testing.T) {
	// Sandbox market + funded seller/buyer, one filled order (same flow
	// as TestTradingHTTPFlowAndDenyMatrix).
	cfg, err := config.Load(func(k string) string {
		if k == "VELIX_SANDBOX_MARKETS" {
			return "ETHUSDT"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	cfg.MFAKey = key
	mailer := &captureMailer{}
	svc := auth.NewService(auth.NewMemoryStore(), mailer, key)
	svc.Params = auth.PasswordParams{MemoryKiB: 1024, Iterations: 1, Parallel: 1, SaltLen: 16, KeyLen: 32}
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	dep := deposits.NewService(deposits.NewMemoryStore(), led, nil, nil, "", "sandbox")
	trd := trading.NewService(trading.NewMemoryStore(), led, cfg.SandboxMarkets)
	log := slog.New(RedactingHandler(slog.NewTextHandler(io.Discard, nil)))
	h := NewWithTrading(cfg, log, svc, "memory_dev_only", led, dep, trd, nil).Handler()
	ctx := context.Background()
	seller, sellerUID := registerCustomerWithUID(t, h, svc, mailer, "seller22@example.com")
	buyer, buyerUID := registerCustomerWithUID(t, h, svc, mailer, "buyer22@example.com")
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	amt, _ := ledger.ParseAtomic("10000000000000000000")
	if _, _, err := led.SandboxCreditJournal(ctx, actor, sellerUID, "ETH", amt, "v22-sell-fund"); err != nil {
		t.Fatal(err)
	}
	amt, _ = ledger.ParseAtomic("100000000000000000000000")
	if _, _, err := led.SandboxCreditJournal(ctx, actor, buyerUID, "USDT", amt, "v22-buy-fund"); err != nil {
		t.Fatal(err)
	}
	sellBody := map[string]any{"symbol": "ETHUSDT", "side": "sell", "type": "limit",
		"time_in_force": "GTC", "price": "3000", "quantity": "1", "client_order_id": "v22-1"}
	code, body, _ := seller.do("POST", "/api/v1/orders", sellBody, true)
	if code != 201 {
		t.Fatalf("seller order %d %v", code, body)
	}
	orderID := body["order"].(map[string]any)["id"].(string)
	buyBody := map[string]any{"symbol": "ETHUSDT", "side": "buy", "type": "limit",
		"time_in_force": "GTC", "price": "3000", "quantity": "1", "client_order_id": "v22-2"}
	if code, body, _ := buyer.do("POST", "/api/v1/orders", buyBody, true); code != 201 ||
		body["order"].(map[string]any)["status"] != "filled" {
		t.Fatalf("buyer order %d %v", code, body)
	}
	seedStaff(t, svc, mailer, "cs22e@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "cs22e@example.com")
	// CS fills: one fill, counterparty UIDs masked.
	code, body, _ = cs.do("GET", "/staff/v1/cs/orders/"+orderID+"/fills", nil, false)
	if code != 200 {
		t.Fatalf("cs fills %d %v", code, body)
	}
	fills := body["fills"].([]any)
	if len(fills) != 1 {
		t.Fatalf("want 1 fill: %v", fills)
	}
	fill := fills[0].(map[string]any)
	if fill["buyer_uid_masked"] != "***" || fill["seller_uid_masked"] != "***" {
		t.Fatalf("fill UIDs must be masked: %v", fill)
	}
	if fill["maker_order_id"] != orderID && fill["taker_order_id"] != orderID {
		t.Fatalf("fill must reference the order: %v", fill)
	}
	// Unknown order: 404. Customer (non-staff) cannot use the CS route.
	if code, _, _ := cs.do("GET", "/staff/v1/cs/orders/nope/fills", nil, false); code != 404 {
		t.Fatalf("unknown fills must 404: %d", code)
	}
	if code, _, _ := buyer.do("GET", "/staff/v1/cs/orders/"+orderID+"/fills", nil, false); code != 401 && code != 403 {
		t.Fatalf("customer fills must deny: %d", code)
	}
	// Unfilled order: empty fills, 200.
	code, body, _ = seller.do("POST", "/api/v1/orders", map[string]any{"symbol": "ETHUSDT", "side": "sell",
		"type": "limit", "time_in_force": "GTC", "price": "9999", "quantity": "1",
		"client_order_id": "v22-3"}, true)
	if code != 201 {
		t.Fatalf("second sell %d %v", code, body)
	}
	openID := body["order"].(map[string]any)["id"].(string)
	if code, body, _ := cs.do("GET", "/staff/v1/cs/orders/"+openID+"/fills", nil, false); code != 200 ||
		len(body["fills"].([]any)) != 0 {
		t.Fatalf("open order fills must be empty 200: %d %v", code, body)
	}
}

// registerCustomerWithUID registers + verifies a customer and returns the
// client plus the internal UID (ledger key).
func registerCustomerWithUID(t *testing.T, h http.Handler, svc *auth.Service, mailer *captureMailer, email string) (*client, string) {
	t.Helper()
	c := &client{t: t, h: h}
	c.do("POST", "/api/v1/auth/register", map[string]any{"email": email, "password": pw}, false)
	c.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|"+email]}, false)
	c.do("POST", "/api/v1/auth/login", map[string]any{"email": email, "password": pw}, false)
	_, me, _ := c.do("GET", "/api/v1/auth/me", nil, false)
	acc, err := svc.Store.AccountByPublicUID(context.Background(), me["account"].(map[string]any)["uid"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return c, acc.UID
}

// reloginStaff signs a TOTP-enrolled staff member in again (role changes
// revoke sessions by design) and returns a fresh client.
func reloginStaff(t *testing.T, h http.Handler, svc *auth.Service, email string) *client {
	t.Helper()
	acc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmStaff, email)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := auth.DecryptSecret(svc.MFAKey, acc.TOTPSecretEnc)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, h: h}
	code, body, _ := c.do("POST", "/staff/v1/auth/login", map[string]any{
		"email": email, "password": pw, "mfa_code": totpCodeForTest(t, plain)}, false)
	if code != 200 {
		t.Fatalf("staff relogin %d %v", code, body)
	}
	return c
}
