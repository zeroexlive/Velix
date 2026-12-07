package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

func TestReferralDashboardVerifyAndDenyMatrix(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "csref@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "opsref@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "secref@example.com", []string{rbac.RoleSecurityAdmin})
	seedStaff(t, svc, mailer, "finref@example.com", []string{rbac.RoleFinanceOperator})

	base := &client{t: t, h: h}
	if code, _, _ := base.do("GET", "/api/v1/referral/dashboard", nil, false); code != 401 {
		t.Fatalf("anon dashboard %d", code)
	}
	if code, _, _ := base.do("GET", "/api/v1/referral/verify?uid=vx_x", nil, false); code != 401 {
		t.Fatalf("anon verify %d", code)
	}

	alice := makeCustomer(t, base, mailer, "aliceref@example.com")
	code, body, _ := alice.do("GET", "/api/v1/referral/dashboard", nil, false)
	if code != 200 || body["code"] == "" || body["referred_count"].(float64) != 0 {
		t.Fatalf("dashboard %d %v", code, body)
	}
	if body["commission"].(map[string]any)["policy_enabled"] != false {
		t.Fatalf("commission must default disabled: %v", body["commission"])
	}
	refCode := body["code"].(string)
	if !strings.HasPrefix(body["link_path"].(string), "/register?ref=") {
		t.Fatalf("link %v", body["link_path"])
	}

	// Invalid code: registration refused before account creation.
	bad := &client{t: t, h: h}
	if code, body, _ := bad.do("POST", "/api/v1/auth/register", map[string]any{
		"email": "badref@example.com", "password": pw, "referral_code": "VXNOPE1234"}, false); code != 400 ||
		body["code"] != "referral_code_invalid" {
		t.Fatalf("invalid referral code %d %v", code, body)
	}

	// Bob registers with Alice's code: attributed immutably.
	bob := &client{t: t, h: h}
	code, body, _ = bob.do("POST", "/api/v1/auth/register", map[string]any{
		"email": "bobref@example.com", "password": pw, "referral_code": strings.ToLower(refCode)}, false)
	if code != 201 || body["referral_attributed"] != true {
		t.Fatalf("bob register %d %v", code, body)
	}
	bob.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|bobref@example.com"]}, false)
	if code, body, _ := bob.do("POST", "/api/v1/auth/login",
		map[string]any{"email": "bobref@example.com", "password": pw}, false); code != 200 {
		t.Fatalf("bob login %d %v", code, body)
	}
	bobAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "bobref@example.com")
	aliceAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "aliceref@example.com")
	carol := makeCustomer(t, base, mailer, "carolref@example.com")
	carolAcc, _ := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, "carolref@example.com")

	// Dashboard: masked referral, no email/PII anywhere.
	code, body, _ = alice.do("GET", "/api/v1/referral/dashboard", nil, false)
	if code != 200 || body["referred_count"].(float64) != 1 {
		t.Fatalf("dashboard after referral %d %v", code, body)
	}
	refs := body["referrals"].([]any)
	if refs[0].(map[string]any)["uid_masked"] == bobAcc.PublicUID ||
		refs[0].(map[string]any)["uid_masked"] != identity.MaskPublicUID(bobAcc.PublicUID) {
		t.Fatal("referral UID must be masked")
	}
	if strings.Contains(body["link_path"].(string), "@") {
		t.Fatal("link must not contain PII")
	}

	// Verify by UID: own referral true with join date; others uniform.
	code, body, _ = alice.do("GET", "/api/v1/referral/verify?uid="+bobAcc.PublicUID, nil, false)
	if code != 200 || body["is_referral"] != true || body["joined_at"] == nil {
		t.Fatalf("verify bob %d %v", code, body)
	}
	for _, uid := range []string{carolAcc.PublicUID, "vx_doesnotexist", aliceAcc.PublicUID} {
		code, body, _ = alice.do("GET", "/api/v1/referral/verify?uid="+uid, nil, false)
		if code != 200 || body["is_referral"] != false || body["status"] != "not_referral" ||
			body["joined_at"] != nil {
			t.Fatalf("uniform non-referral %s: %d %v", uid, code, body)
		}
	}
	// Internal vx_ id is not accepted as customer UID input.
	if code, body, _ := alice.do("GET", "/api/v1/referral/verify?uid="+bobAcc.UID, nil, false); code != 200 ||
		body["is_referral"] != false {
		t.Fatalf("internal uid verify must be uniform non-referral %d %v", code, body)
	}
	// Carol cannot verify Bob as hers.
	if code, body, _ := carol.do("GET", "/api/v1/referral/verify?uid="+bobAcc.PublicUID, nil, false); code != 200 ||
		body["is_referral"] != false {
		t.Fatalf("carol verify bob %d %v", code, body)
	}

	// Read-scoped API key can verify; trade-only key cannot.
	customerStepUp(t, alice)
	code, body, _ = alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "refbot", "scopes": []string{"read"}}, true)
	if code != 201 {
		t.Fatalf("create read key %d %v", code, body)
	}
	secret := body["secret"].(string)
	req := httptest.NewRequest("GET", "/api/v1/referral/verify?uid="+bobAcc.PublicUID, nil)
	req.Header.Set("X-Velix-Api-Key", secret)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"is_referral":true`) {
		t.Fatalf("api key verify %d %s", rec.Code, rec.Body.String())
	}
	code, body, _ = alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "tradebot", "scopes": []string{"trade"}}, true)
	if code != 201 {
		t.Fatalf("create trade key %d %v", code, body)
	}
	// Trade scope implies read in the account service, so it can verify;
	// an invalid key cannot.
	req = httptest.NewRequest("GET", "/api/v1/referral/verify?uid="+bobAcc.PublicUID, nil)
	req.Header.Set("X-Velix-Api-Key", body["secret"].(string))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("trade key (read implied) verify %d", rec.Code)
	}
	req = httptest.NewRequest("GET", "/api/v1/referral/verify?uid="+bobAcc.PublicUID, nil)
	req.Header.Set("X-Velix-Api-Key", "vxk_invalid")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("invalid key verify want 403 got %d", rec.Code)
	}

	// Affiliate apply -> admin review (maker-checker via staff realm).
	code, body, _ = alice.do("POST", "/api/v1/referral/affiliate/apply",
		map[string]any{"requested_code": "alice-trades", "note": "channel"}, true)
	if code != 201 {
		t.Fatalf("affiliate apply %d %v", code, body)
	}
	appID := body["application"].(map[string]any)["id"].(string)

	cs := enrolStaffMFA(t, h, svc, "csref@example.com")
	stepUp(t, cs)
	if code, body, _ := cs.do("GET", "/staff/v1/cs/referral/counts", nil, false); code != 200 ||
		body["attributions"].(float64) != 1 {
		t.Fatalf("cs counts %d %v", code, body)
	}
	for _, tc := range []struct{ method, path string }{
		{"GET", "/staff/v1/admin/growth"},
		{"GET", "/staff/v1/admin/growth/verify?referrer_uid=" + aliceAcc.PublicUID + "&referee_uid=" + bobAcc.PublicUID},
		{"POST", "/staff/v1/admin/growth/policy"},
		{"POST", "/staff/v1/admin/growth/affiliate/" + appID + "/review"},
		{"POST", "/staff/v1/admin/growth/accrue"},
		{"POST", "/staff/v1/admin/growth/payouts"},
	} {
		if code, _, _ := cs.do(tc.method, tc.path, map[string]any{"approve": true}, true); code != 403 {
			t.Fatalf("CS %s %s want 403 got %d", tc.method, tc.path, code)
		}
	}

	ops := enrolStaffMFA(t, h, svc, "opsref@example.com")
	stepUp(t, ops)
	code, body, _ = ops.do("GET", "/staff/v1/admin/growth", nil, false)
	if code != 200 || body["effective_policy"].(map[string]any)["enabled"] != false {
		t.Fatalf("admin growth %d %v", code, body)
	}
	if code, body, _ := ops.do("GET",
		"/staff/v1/admin/growth/verify?referrer_uid="+aliceAcc.PublicUID+"&referee_uid="+bobAcc.PublicUID,
		nil, false); code != 200 || body["is_referral"] != true {
		t.Fatalf("admin verify %d %v", code, body)
	}
	if code, body, _ := ops.do("POST", "/staff/v1/admin/growth/affiliate/"+appID+"/review",
		map[string]any{"approve": true}, true); code != 200 {
		t.Fatalf("affiliate review %d %v", code, body)
	}
	code, body, _ = alice.do("GET", "/api/v1/referral/dashboard", nil, false)
	if body["code"] != "ALICE-TRADES" || body["tier"] != "affiliate" {
		t.Fatalf("affiliate dashboard %v", body)
	}

	// Policy maker-checker: ops proposes, ops cannot approve (no perm),
	// security approves; accrual with no trades is an honest zero.
	code, body, _ = ops.do("POST", "/staff/v1/admin/growth/policy",
		map[string]any{"enabled": true, "rate_bps": 2000}, true)
	if code != 201 {
		t.Fatalf("propose policy %d %v", code, body)
	}
	policyID := body["policy"].(map[string]any)["id"].(string)
	if code, _, _ := ops.do("POST", "/staff/v1/admin/growth/policy/"+policyID+"/review",
		map[string]any{"approve": true}, true); code != 403 {
		t.Fatalf("ops approve own policy want 403 got %d", code)
	}
	sec := enrolStaffMFA(t, h, svc, "secref@example.com")
	stepUp(t, sec)
	if code, body, _ := sec.do("POST", "/staff/v1/admin/growth/policy/"+policyID+"/review",
		map[string]any{"approve": true}, true); code != 200 {
		t.Fatalf("security approve policy %d %v", code, body)
	}
	fin := enrolStaffMFA(t, h, svc, "finref@example.com")
	stepUp(t, fin)
	if code, body, _ := fin.do("POST", "/staff/v1/admin/growth/accrue",
		map[string]any{}, true); code != 200 || body["accrued"].(float64) != 0 {
		t.Fatalf("accrue no trades %d %v", code, body)
	}
	// Payout above accrued (zero) refused.
	if code, _, _ := fin.do("POST", "/staff/v1/admin/growth/payouts", map[string]any{
		"referrer_uid": aliceAcc.PublicUID, "asset_id": "USDT", "amount_atomic": "1"}, true); code != 409 {
		t.Fatalf("payout above accrued want 409 got %d", code)
	}
}
