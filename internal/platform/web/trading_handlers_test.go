package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

func TestTradingHTTPFlowAndDenyMatrix(t *testing.T) {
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

	anon := &client{t: t, h: h}
	code, body, _ := anon.do("GET", "/api/v1/public/markets", nil, false)
	if code != 200 {
		t.Fatalf("markets %d %v", code, body)
	}
	markets := body["markets"].([]any)
	statuses := map[string]string{}
	for _, m := range markets {
		row := m.(map[string]any)
		statuses[row["symbol"].(string)] = row["status"].(string)
	}
	if statuses["ETHUSDT"] != "enabled_sandbox" || statuses["SOLUSDT"] != "disabled" {
		t.Fatalf("statuses %v", statuses)
	}
	// Empty local book/trades; reference unavailable (not enabled).
	_, depth, _ := anon.do("GET", "/api/v1/public/markets/ETHUSDT/depth", nil, false)
	d := depth["depth"].(map[string]any)
	if len(d["bids"].([]any)) != 0 || len(d["asks"].([]any)) != 0 {
		t.Fatalf("depth not empty %v", d)
	}
	if code, _, _ := anon.do("GET", "/api/v1/public/markets/ETHUSDT/reference", nil, false); code != 503 {
		t.Fatalf("reference disabled want 503 got %d", code)
	}
	if code, _, _ := anon.do("GET", "/api/v1/public/markets/BTCUSDT/depth", nil, false); code != 404 {
		t.Fatalf("BTC depth want 404 got %d", code)
	}
	// SSE snapshot once.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/public/markets/ETHUSDT/stream?once=1", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "event: depth") {
		t.Fatalf("stream %d %s", rec.Code, rec.Body.String())
	}
	// Anonymous order denied.
	orderBody := map[string]any{"symbol": "ETHUSDT", "side": "sell", "type": "limit",
		"time_in_force": "GTC", "price": "3000", "quantity": "1", "client_order_id": "http-1"}
	if code, _, _ := anon.do("POST", "/api/v1/orders", orderBody, true); code != 401 {
		t.Fatalf("anon order %d", code)
	}

	register := func(email string) (*client, string) {
		c := &client{t: t, h: h}
		c.do("POST", "/api/v1/auth/register", map[string]any{"email": email, "password": pw}, false)
		c.do("POST", "/api/v1/auth/login", map[string]any{"email": email, "password": pw}, false)
		_, me, _ := c.do("GET", "/api/v1/auth/me", nil, false)
		acc, _ := svc.Store.AccountByPublicUID(context.Background(), me["account"].(map[string]any)["uid"].(string))
		return c, acc.UID
	}
	seller, sellerUID := register("seller@example.com")
	// Unverified cannot place.
	if code, _, _ := seller.do("POST", "/api/v1/orders", orderBody, true); code != 403 {
		t.Fatalf("unverified order %d", code)
	}
	seller.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|seller@example.com"]}, false)
	buyer, buyerUID := register("buyer@example.com")
	buyer.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|buyer@example.com"]}, false)

	// Fund via gated sandbox credit (service principal, test only).
	ctx := context.Background()
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	amt, _ := ledger.ParseAtomic("10000000000000000000")
	if _, _, err := led.SandboxCreditJournal(ctx, actor, sellerUID, "ETH", amt, "http-credit-seller"); err != nil {
		t.Fatal(err)
	}
	amt, _ = ledger.ParseAtomic("100000000000000000000000")
	if _, _, err := led.SandboxCreditJournal(ctx, actor, buyerUID, "USDT", amt, "http-credit-buyer"); err != nil {
		t.Fatal(err)
	}
	code, body, _ = seller.do("POST", "/api/v1/orders", orderBody, true)
	if code != 201 {
		t.Fatalf("seller order %d %v", code, body)
	}
	buyBody := map[string]any{"symbol": "ETHUSDT", "side": "buy", "type": "limit",
		"time_in_force": "GTC", "price": "3000", "quantity": "1", "client_order_id": "http-2"}
	code, body, _ = buyer.do("POST", "/api/v1/orders", buyBody, true)
	if code != 201 || body["order"].(map[string]any)["status"] != "filled" {
		t.Fatalf("buyer order %d %v", code, body)
	}
	_, trades, _ := buyer.do("GET", "/api/v1/trades?symbol=ETHUSDT", nil, false)
	if len(trades["trades"].([]any)) != 1 {
		t.Fatalf("own trades %v", trades)
	}
	// Disabled market order conflicts.
	solBody := map[string]any{"symbol": "SOLUSDT", "side": "buy", "type": "limit",
		"time_in_force": "GTC", "price": "100", "quantity": "1", "client_order_id": "http-3"}
	if code, _, _ := buyer.do("POST", "/api/v1/orders", solBody, true); code != 409 {
		t.Fatalf("disabled market order %d", code)
	}

	// CS staff: denied trading and staff market orders; finance read allowed.
	seedStaff(t, svc, mailer, "cs@example.com", []string{rbac.RoleCSAgent})
	cs := enrolStaffMFA(t, h, svc, "cs@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/markets/ETHUSDT/orders", nil, false); code != 403 {
		t.Fatalf("CS staff orders %d", code)
	}
	if code, _, _ := cs.do("POST", "/api/v1/orders", orderBody, true); code != 401 && code != 403 {
		t.Fatalf("CS trading %d", code)
	}
	seedStaff(t, svc, mailer, "fin@example.com", []string{rbac.RoleFinanceOperator})
	fin := enrolStaffMFA(t, h, svc, "fin@example.com")
	if code, body, _ := fin.do("GET", "/staff/v1/admin/markets/ETHUSDT/orders", nil, false); code != 200 ||
		len(body["orders"].([]any)) != 2 {
		t.Fatalf("finance staff orders %d %v", code, body)
	}
	_ = http.StatusOK
}
