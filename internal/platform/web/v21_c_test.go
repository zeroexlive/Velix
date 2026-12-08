package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

// V21 Worker C surface: profile timezone, API-key expiry/rotate,
// address-book label edit, closure reason, blacklist network, KB
// category, CS lookup params, order-history range, link-ticket,
// SLA breaches, OpenAPI serving, referral reward shape.
func TestV21CTimezone(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "tz21@example.com")
	_ = svc
	if code, _, _ := alice.do("PATCH", "/api/v1/account/profile",
		map[string]any{"timezone": "Not/AZone"}, true); code != 400 {
		t.Fatalf("bad timezone %d, want 400", code)
	}
	if code, body, _ := alice.do("PATCH", "/api/v1/account/profile",
		map[string]any{"timezone": "Asia/Tehran"}, true); code != 200 {
		t.Fatalf("set timezone %d %v", code, body)
	} else if body["account"].(map[string]any)["timezone"] != "Asia/Tehran" {
		t.Fatalf("timezone not in response %v", body["account"])
	}
	if code, body, _ := alice.do("GET", "/api/v1/account/profile", nil, false); code != 200 ||
		body["account"].(map[string]any)["timezone"] != "Asia/Tehran" {
		t.Fatalf("get profile %d %v", code, body)
	}
}

func TestV21CAPIKeyExpiryRotate(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "key21@example.com")
	_ = svc
	customerStepUp(t, alice)
	if code, _, _ := alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "past", "expires_at": "2020-01-01T00:00:00Z"}, true); code != 400 {
		t.Fatalf("past expiry %d, want 400", code)
	}
	code, body, _ := alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "future", "expires_at": "2999-01-01T00:00:00Z"}, true)
	if code != 201 {
		t.Fatalf("create expiring key %d %v", code, body)
	}
	key := body["api_key"].(map[string]any)
	if key["expires_at"] == nil {
		t.Fatalf("expires_at missing %v", key)
	}
	id := key["id"].(string)
	secret := body["secret"].(string)
	if !strings.HasPrefix(secret, "vxk_") {
		t.Fatalf("secret prefix %q", secret)
	}
	code, body, _ = alice.do("POST", "/api/v1/account/api-keys/"+id+"/rotate",
		map[string]any{}, true)
	if code != 201 {
		t.Fatalf("rotate %d %v", code, body)
	}
	if body["secret"].(string) == secret {
		t.Fatalf("rotate returned the same secret")
	}
	newID := body["api_key"].(map[string]any)["id"].(string)
	if code, body, _ := alice.do("GET", "/api/v1/account/api-keys", nil, false); code != 200 {
		t.Fatalf("list keys %d", code)
	} else {
		foundOld, foundNew := false, false
		for _, k := range body["api_keys"].([]any) {
			km := k.(map[string]any)
			if km["id"] == id {
				foundOld = true
				if km["revoked_at"] == nil {
					t.Fatalf("old key not revoked %v", km)
				}
			}
			if km["id"] == newID {
				foundNew = true
			}
		}
		if !foundOld || !foundNew {
			t.Fatalf("old/new key missing in list %v", body["api_keys"])
		}
	}
}

func TestV21CAddressBookLabel(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "ab21@example.com")
	bob := makeCustomer(t, base, mailer, "ab21b@example.com")
	_ = svc
	customerStepUp(t, alice)
	code, body, _ := alice.do("POST", "/api/v1/wallet/address-book",
		map[string]any{"network": "ethereum", "asset_id": "ETH",
			"destination_address": "0x0000000000000000000000000000000000000001",
			"label":               "cold"}, true)
	if code != 201 {
		t.Fatalf("add address %d %v", code, body)
	}
	id := body["entry"].(map[string]any)["id"].(string)
	if code, _, _ := alice.do("PATCH", "/api/v1/wallet/address-book/"+id,
		map[string]any{"label": "  "}, true); code != 400 {
		t.Fatalf("empty label %d, want 400", code)
	}
	if code, body, _ := alice.do("PATCH", "/api/v1/wallet/address-book/"+id,
		map[string]any{"label": "hot wallet"}, true); code != 200 {
		t.Fatalf("patch label %d %v", code, body)
	} else if body["address_book_entry"].(map[string]any)["label"] != "hot wallet" {
		t.Fatalf("label not updated %v", body["address_book_entry"])
	}
	customerStepUp(t, bob)
	if code, _, _ := bob.do("PATCH", "/api/v1/wallet/address-book/"+id,
		map[string]any{"label": "stolen"}, true); code != 404 {
		t.Fatalf("foreign label patch %d, want 404", code)
	}
}

func TestV21CClosureBlacklistKB(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "cl21@example.com")
	seedStaff(t, svc, mailer, "ops21c@example.com", []string{rbac.RoleAdminOperations})
	seedStaff(t, svc, mailer, "cs21c@example.com", []string{rbac.RoleCSLead})
	ops := enrolStaffMFA(t, h, svc, "ops21c@example.com")
	cs := enrolStaffMFA(t, h, svc, "cs21c@example.com")
	stepUp(t, ops)
	stepUp(t, cs)

	customerStepUp(t, alice)
	code, body, _ := alice.do("POST", "/api/v1/account/closure",
		map[string]any{"confirm": "CLOSE", "reason": "moving on"}, true)
	if code != 200 && code != 409 {
		t.Fatalf("closure %d %v", code, body)
	}
	if rec, ok := body["request"].(map[string]any); ok {
		if data, ok := rec["data"].(map[string]any); ok && data["reason"] != "moving on" {
			t.Fatalf("closure reason not stored %v", data)
		}
	}

	if code, _, _ := ops.do("POST", "/staff/v1/admin/blacklist",
		map[string]any{"subject_type": "address", "subject": "0xabc", "reason": "x", "network": "bogus"}, true); code != 400 {
		t.Fatalf("bogus network %d, want 400", code)
	}
	code, body, _ = ops.do("POST", "/staff/v1/admin/blacklist",
		map[string]any{"subject_type": "address", "subject": "0xabc", "reason": "x", "network": "Ethereum"}, true)
	if code != 201 {
		t.Fatalf("blacklist %d %v", code, body)
	}
	if body["blacklist"].(map[string]any)["data"].(map[string]any)["network"] != "ethereum" {
		t.Fatalf("network not stored %v", body["blacklist"])
	}

	if code, _, _ := cs.do("POST", "/staff/v1/cs/knowledge",
		map[string]any{"title": "T", "body": "B", "slug": "t-21", "locale": "en", "category": "bogus"}, true); code != 400 {
		t.Fatalf("bogus kb category %d, want 400", code)
	}
	code, body, _ = cs.do("POST", "/staff/v1/cs/knowledge",
		map[string]any{"title": "T", "body": "B", "slug": "t-21", "locale": "en", "category": "maintenance"}, true)
	if code != 201 {
		t.Fatalf("kb create %d %v", code, body)
	}
	if body["article"].(map[string]any)["data"].(map[string]any)["category"] != "maintenance" {
		t.Fatalf("kb category not stored %v", body["article"])
	}
}

func TestV21CLookupLinkSLA(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "lk21@example.com")
	seedStaff(t, svc, mailer, "cs21d@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "cs21d@example.com")

	if code, _, _ := cs.do("GET", "/staff/v1/cs/lookup?type=bogus&q=x", nil, false); code != 400 {
		t.Fatalf("bogus lookup type %d, want 400", code)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/lookup?type=ticket&reference=tkt_missing", nil, false); code != 404 {
		t.Fatalf("missing ticket lookup %d, want 404", code)
	}
	code, body, _ := alice.do("POST", "/api/v1/support/tickets",
		map[string]any{"subject": "Help", "category": "account", "body": "see me"}, true)
	if code != 201 {
		t.Fatalf("ticket %d %v", code, body)
	}
	t1 := body["ticket"].(map[string]any)["id"].(string)
	code, body, _ = alice.do("POST", "/api/v1/support/tickets",
		map[string]any{"subject": "Help 2", "category": "account", "body": "see me 2"}, true)
	if code != 201 {
		t.Fatalf("ticket2 %d %v", code, body)
	}
	t2 := body["ticket"].(map[string]any)["id"].(string)
	if code, body, _ := cs.do("GET", "/staff/v1/cs/lookup?type=ticket&reference="+t1, nil, false); code != 200 ||
		body["kind"] != "ticket" {
		t.Fatalf("ticket lookup %d %v", code, body)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/lookup?type=order&reference="+t1, nil, false); code != 404 {
		t.Fatalf("order lookup of ticket %d, want 404", code)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/cs/tickets/"+t1+"/link",
		map[string]any{"ticket_id": t1}, true); code != 400 {
		t.Fatalf("self link %d, want 400", code)
	}
	if code, _, _ := cs.do("POST", "/staff/v1/cs/tickets/"+t1+"/link",
		map[string]any{"ticket_id": "tkt_missing"}, true); code != 404 {
		t.Fatalf("link missing %d, want 404", code)
	}
	if code, body, _ := cs.do("POST", "/staff/v1/cs/tickets/"+t1+"/link",
		map[string]any{"ticket_id": t2}, true); code != 200 {
		t.Fatalf("link %d %v", code, body)
	} else if body["ticket"].(map[string]any)["linked_kind"] != "ticket" ||
		body["ticket"].(map[string]any)["linked_id"] != t2 {
		t.Fatalf("link fields %v", body["ticket"])
	}
	if code, body, _ := cs.do("GET", "/staff/v1/cs/sla/breaches", nil, false); code != 200 {
		t.Fatalf("sla breaches %d %v", code, body)
	} else if _, ok := body["breaches"].([]any); !ok {
		t.Fatalf("breaches shape %v", body)
	}
}

func TestV21CHistoryRangeAndOpenAPI(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	base := &client{t: t, h: h}
	alice := makeCustomer(t, base, mailer, "hr21@example.com")
	_ = svc
	if code, _, _ := alice.do("GET", "/api/v1/account/history/orders?from=not-a-date", nil, false); code != 400 {
		t.Fatalf("bad from %d, want 400", code)
	}
	if code, body, _ := alice.do("GET", "/api/v1/account/history/orders?from=2026-01-01&to=2026-12-31", nil, false); code != 200 {
		t.Fatalf("history range %d %v", code, body)
	} else if _, ok := body["orders"].([]any); !ok {
		t.Fatalf("orders shape %v", body)
	}
	if code, body, _ := alice.do("GET", "/api/v1/referral/dashboard", nil, false); code != 200 {
		t.Fatalf("referral dashboard %d %v", code, body)
	} else if _, ok := body["commission"]; !ok {
		t.Fatalf("commission missing %v", body)
	}
	// OpenAPI served verbatim, no auth.
	req := base
	_ = req
	if code, _, hdr := base.do("GET", "/openapi.yaml", nil, false); code != 200 {
		t.Fatalf("openapi %d", code)
	} else if ct := hdr.Get("Content-Type"); ct != "application/yaml" {
		t.Fatalf("openapi content-type %q", ct)
	}
	_ = http.StatusOK
}
