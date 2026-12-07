package web

import "testing"

func TestDemoGuestFlowIsolationAndReset(t *testing.T) {
	h, _, _ := authTestServer(t)
	guestA := &client{t: t, h: h}
	guestB := &client{t: t, h: h}
	base := &client{t: t, h: h}

	// No demo session yet.
	if code, _, _ := base.do("GET", "/api/v1/demo/balances", nil, false); code != 401 {
		t.Fatalf("anon demo balances %d", code)
	}
	// Demo market data labelled demo, empty book.
	code, body, _ := base.do("GET", "/api/v1/demo/markets/ETHUSDT/depth", nil, false)
	if code != 200 || body["demo"] != true ||
		body["depth"].(map[string]any)["source"] != "demo_internal_execution" {
		t.Fatalf("demo depth %d %v", code, body)
	}
	// Reference unavailable honestly when feed off.
	if code, _, _ := base.do("GET", "/api/v1/demo/markets/ETHUSDT/reference", nil, false); code != 503 {
		t.Fatalf("demo reference %d", code)
	}

	code, body, _ = guestA.do("POST", "/api/v1/demo/session", map[string]any{}, false)
	if code != 201 || body["account"].(map[string]any)["guest"] != true {
		t.Fatalf("guest session %d %v", code, body)
	}
	code, body, _ = guestA.do("GET", "/api/v1/demo/balances", nil, false)
	if code != 200 || len(body["balances"].([]any)) != 3 {
		t.Fatalf("guest balances %d %v", code, body)
	}
	// Mutation without CSRF denied.
	orderBody := map[string]any{"symbol": "ETHUSDT", "side": "buy", "type": "limit",
		"time_in_force": "GTC", "price": "2000", "quantity": "1", "client_order_id": "g-buy-1"}
	if code, _, _ := guestA.do("POST", "/api/v1/demo/orders", orderBody, false); code != 403 {
		t.Fatalf("demo order without csrf %d", code)
	}
	code, body, _ = guestA.do("POST", "/api/v1/demo/orders", orderBody, true)
	if code != 201 || body["demo"] != true ||
		body["order"].(map[string]any)["status"] != "open" {
		t.Fatalf("demo buy %d %v", code, body)
	}
	// Real book untouched: real depth empty, real trades empty.
	code, body, _ = base.do("GET", "/api/v1/public/markets/ETHUSDT/depth", nil, false)
	if code != 200 || len(body["depth"].(map[string]any)["bids"].([]any)) != 0 {
		t.Fatalf("real depth polluted %d %v", code, body)
	}
	code, body, _ = base.do("GET", "/api/v1/public/markets/ETHUSDT/trades", nil, false)
	if code != 200 || len(body["trades"].([]any)) != 0 {
		t.Fatalf("real trades polluted %d %v", code, body)
	}
	// Advanced order refused.
	adv := map[string]any{"symbol": "ETHUSDT", "side": "buy", "type": "limit",
		"time_in_force": "GTC", "price": "2000", "quantity": "1",
		"client_order_id": "g-adv-1", "trigger_price": "1900"}
	if code, _, _ := guestA.do("POST", "/api/v1/demo/orders", adv, true); code != 400 {
		t.Fatalf("advanced demo order %d", code)
	}

	// Guest B sells into guest A: demo fill only.
	if code, _, _ := guestB.do("POST", "/api/v1/demo/session", map[string]any{}, false); code != 201 {
		t.Fatalf("guest B session %d", code)
	}
	sell := map[string]any{"symbol": "ETHUSDT", "side": "sell", "type": "limit",
		"time_in_force": "GTC", "price": "2000", "quantity": "1", "client_order_id": "g-sell-1"}
	code, body, _ = guestB.do("POST", "/api/v1/demo/orders", sell, true)
	if code != 201 || body["order"].(map[string]any)["status"] != "filled" {
		t.Fatalf("demo sell %d %v", code, body)
	}
	code, body, _ = guestA.do("GET", "/api/v1/demo/trades?symbol=ETHUSDT", nil, false)
	if code != 200 || len(body["trades"].([]any)) != 1 {
		t.Fatalf("demo own trades %d %v", code, body)
	}
	code, body, _ = base.do("GET", "/api/v1/public/markets/ETHUSDT/trades", nil, false)
	if code != 200 || len(body["trades"].([]any)) != 0 {
		t.Fatalf("real volume polluted by demo fill %d %v", code, body)
	}
	// Demo session does not authenticate real orders/balances.
	if code, _, _ := guestA.do("GET", "/api/v1/orders", nil, false); code != 401 {
		t.Fatalf("demo session reached real orders %d", code)
	}
	if code, _, _ := guestA.do("GET", "/api/v1/wallet/balances", nil, false); code != 401 {
		t.Fatalf("demo session reached real balances %d", code)
	}

	// Reset requires confirm, then restores virtual balance.
	if code, _, _ := guestA.do("POST", "/api/v1/demo/reset", map[string]any{}, true); code != 400 {
		t.Fatalf("reset without confirm %d", code)
	}
	code, body, _ = guestA.do("POST", "/api/v1/demo/reset", map[string]any{"confirm": true}, true)
	if code != 200 || body["account"].(map[string]any)["generation"].(float64) != 2 {
		t.Fatalf("reset %d %v", code, body)
	}
	code, body, _ = guestA.do("GET", "/api/v1/demo/balances", nil, false)
	if code != 200 {
		t.Fatalf("balances after reset %d", code)
	}
	for _, raw := range body["balances"].([]any) {
		b := raw.(map[string]any)
		if b["asset_id"] == "USDT" && b["available"] != "100000" {
			t.Fatalf("reset USDT %v", b)
		}
	}
}

func TestDemoCustomerScoped(t *testing.T) {
	h, _, mailer := authTestServer(t)
	c := &client{t: t, h: h}
	if code, _, _ := c.do("POST", "/api/v1/auth/register",
		map[string]any{"email": "demo@example.com", "password": pw}, false); code != 201 {
		t.Fatalf("register %d", code)
	}
	if code, _, _ := c.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|demo@example.com"]}, false); code != 200 {
		t.Fatalf("verify %d", code)
	}
	if code, _, _ := c.do("POST", "/api/v1/auth/login",
		map[string]any{"email": "demo@example.com", "password": pw}, false); code != 200 {
		t.Fatalf("login %d", code)
	}
	code, body, _ := c.do("POST", "/api/v1/demo/session", map[string]any{}, true)
	if code != 200 || body["account"].(map[string]any)["guest"] != false {
		t.Fatalf("customer demo session %d %v", code, body)
	}
	code, body, _ = c.do("GET", "/api/v1/demo/balances", nil, false)
	if code != 200 || len(body["balances"].([]any)) != 3 {
		t.Fatalf("customer demo balances %d %v", code, body)
	}
	// Real balances remain empty/separate.
	code, body, _ = c.do("GET", "/api/v1/wallet/balances", nil, false)
	if code == 200 {
		if bals, ok := body["balances"].([]any); ok {
			for _, raw := range bals {
				b := raw.(map[string]any)
				if b["available_atomic"] != "0" && b["available_atomic"] != nil {
					t.Fatalf("demo balance leaked into real: %v", b)
				}
			}
		}
	}
}
