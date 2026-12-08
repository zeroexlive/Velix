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
	"github.com/zeroexlive/Velix/internal/coverage"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/strategy"
	"github.com/zeroexlive/Velix/internal/trading"
)

// V21 Worker B: cancel-all, copy preview, lead-earnings claim,
// event join, transfer preview, CS per-record strategy reads.
func v21BTestServer(t *testing.T) (http.Handler, *Server, *auth.Service, *captureMailer, *ledger.Service) {
	t.Helper()
	cfg, err := config.Load(func(k string) string {
		switch k {
		case "VELIX_SANDBOX_MARKETS":
			return "ETHUSDT"
		case "VELIX_STRATEGIES":
			return "1"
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
	srv := NewWithTrading(cfg, log, svc, "memory_dev_only", led, dep, trd, nil)
	return srv.Handler(), srv, svc, mailer, led
}

func v21BFund(t *testing.T, led *ledger.Service, uid, asset, atomic, key string) {
	t.Helper()
	amt, err := ledger.ParseAtomic(atomic)
	if err != nil {
		t.Fatal(err)
	}
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	if _, _, err := led.SandboxCreditJournal(context.Background(), actor, uid, asset, amt, key); err != nil {
		t.Fatal(err)
	}
}

func v21Account(t *testing.T, svc *auth.Service, email string) auth.Account {
	t.Helper()
	acc, err := svc.Store.AccountByEmail(context.Background(), identity.RealmCustomer, email)
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

func v21ApproveLeader(t *testing.T, srv *Server, leader auth.Account, handle string) string {
	t.Helper()
	ctx := context.Background()
	l, err := srv.strategy.ApplyLeader(ctx, leader.Principal(), handle, "bio", "v1")
	if err != nil {
		t.Fatalf("apply leader: %v", err)
	}
	staff := identity.Principal{ID: "staff-v21", Realm: identity.RealmStaff, Roles: []string{rbac.RoleAdminOperations}}
	l, err = srv.strategy.ReviewLeader(ctx, staff, l.ID, true)
	if err != nil {
		t.Fatalf("review leader: %v", err)
	}
	if l.Status != "approved" {
		t.Fatalf("leader status %s", l.Status)
	}
	return l.ID
}

func TestV21CancelAllOrders(t *testing.T) {
	h, _, svc, mailer, led := v21BTestServer(t)
	base := &client{t: t, h: h}
	if code, _, _ := base.do("POST", "/api/v1/orders/cancel-all", map[string]any{}, true); code != 401 {
		t.Fatalf("anon cancel-all %d", code)
	}
	seller := makeCustomer(t, base, mailer, "seller21@example.com")
	buyer := makeCustomer(t, base, mailer, "buyer21@example.com")
	sellerAcc := v21Account(t, svc, "seller21@example.com")
	buyerAcc := v21Account(t, svc, "buyer21@example.com")
	v21BFund(t, led, sellerAcc.UID, "ETH", "10000000000000000000", "v21-seller-eth")
	v21BFund(t, led, buyerAcc.UID, "USDT", "100000000000000000000000", "v21-buyer-usdt")

	// No orders yet: empty result, not an error.
	if code, body, _ := seller.do("POST", "/api/v1/orders/cancel-all",
		map[string]any{"symbol": "ETHUSDT"}, true); code != 200 ||
		body["count"].(float64) != 0 || len(body["canceled_order_ids"].([]any)) != 0 {
		t.Fatalf("empty cancel-all %d %v", code, body)
	}
	// Resting orders on both sides at non-crossing prices.
	if code, _, _ := seller.do("POST", "/api/v1/orders", map[string]any{
		"symbol": "ETHUSDT", "side": "sell", "type": "limit", "time_in_force": "GTC",
		"price": "3100", "quantity": "1", "client_order_id": "v21-sell-1"}, true); code != 201 {
		t.Fatalf("seller order %d", code)
	}
	if code, _, _ := buyer.do("POST", "/api/v1/orders", map[string]any{
		"symbol": "ETHUSDT", "side": "buy", "type": "limit", "time_in_force": "GTC",
		"price": "3000", "quantity": "1", "client_order_id": "v21-buy-1"}, true); code != 201 {
		t.Fatalf("buyer order %d", code)
	}
	// Seller cancels only their own order, by symbol.
	code, body, _ := seller.do("POST", "/api/v1/orders/cancel-all",
		map[string]any{"symbol": "ETHUSDT"}, true)
	if code != 200 || body["count"].(float64) != 1 || len(body["canceled_order_ids"].([]any)) != 1 {
		t.Fatalf("seller cancel-all %d %v", code, body)
	}
	// Buyer cancels across all symbols (empty symbol).
	code, body, _ = buyer.do("POST", "/api/v1/orders/cancel-all", map[string]any{}, true)
	if code != 200 || body["count"].(float64) != 1 {
		t.Fatalf("buyer cancel-all %d %v", code, body)
	}
	// Idempotent: nothing left to cancel.
	if code, body, _ := buyer.do("POST", "/api/v1/orders/cancel-all", map[string]any{}, true); code != 200 ||
		body["count"].(float64) != 0 {
		t.Fatalf("second cancel-all %d %v", code, body)
	}
	// Unknown symbol errors instead of cancelling blindly.
	if code, _, _ := seller.do("POST", "/api/v1/orders/cancel-all",
		map[string]any{"symbol": "BTCUSDT"}, true); code != 404 {
		t.Fatalf("unknown symbol cancel-all %d", code)
	}
}

func TestV21CopyPreview(t *testing.T) {
	h, srv, svc, mailer, led := v21BTestServer(t)
	base := &client{t: t, h: h}
	if code, _, _ := base.do("POST", "/api/v1/copy/preview", map[string]any{}, true); code != 401 {
		t.Fatalf("anon preview %d", code)
	}
	leader := makeCustomer(t, base, mailer, "lead21@example.com")
	follower := makeCustomer(t, base, mailer, "follow21@example.com")
	poor := makeCustomer(t, base, mailer, "poor21@example.com")
	leaderAcc := v21Account(t, svc, "lead21@example.com")
	followerAcc := v21Account(t, svc, "follow21@example.com")
	leaderID := v21ApproveLeader(t, srv, leaderAcc, "alpha21")
	v21BFund(t, led, followerAcc.UID, "USDT", "1000000000000000000000", "v21-follower-usdt")

	previewBody := map[string]any{
		"leader_id": "lead_nope", "symbol": "ETHUSDT",
		"allocation_quote_atomic": "100000000000000000000",
		"fixed_quote_atomic":      "10000000000000000000",
		"max_order_quote_atomic":  "50000000000000000000",
		"daily_cap_quote_atomic":  "500000000000000000000",
		"loss_limit_quote_atomic": "10000000000000000000",
		"slippage_bps":            100,
	}
	if code, body, _ := follower.do("POST", "/api/v1/copy/preview", previewBody, true); code != 404 ||
		body["code"] != "not_found" {
		t.Fatalf("unknown leader preview %d %v", code, body)
	}
	previewBody["leader_id"] = leaderID
	// Self-preview is refused like self-subscription.
	if code, _, _ := leader.do("POST", "/api/v1/copy/preview", previewBody, true); code != 400 {
		t.Fatalf("self preview %d", code)
	}
	code, body, _ := follower.do("POST", "/api/v1/copy/preview", previewBody, true)
	if code != 200 {
		t.Fatalf("preview %d %v", code, body)
	}
	pv := body["preview"].(map[string]any)
	if pv["leader_id"] != leaderID || pv["handle"] != "alpha21" ||
		pv["leader_status"] != "approved" || pv["followers"].(float64) != 0 ||
		pv["follower_cap_remaining"].(float64) != 100 ||
		pv["available_quote_atomic"] != "1000000000000000000000" ||
		pv["sufficient_funds"] != true ||
		pv["estimated_order_quote_atomic"] != "10000000000000000000" {
		t.Fatalf("preview mismatch %v", pv)
	}
	// Insufficient funds is reported, not an error.
	if code, body, _ := poor.do("POST", "/api/v1/copy/preview", previewBody, true); code != 200 ||
		body["preview"].(map[string]any)["sufficient_funds"] != false {
		t.Fatalf("poor preview %d %v", code, body)
	}
	// Preview creates no subscription.
	if code, body, _ := follower.do("GET", "/api/v1/copy/subscriptions", nil, false); code != 200 ||
		len(body["subscriptions"].([]any)) != 0 {
		t.Fatalf("preview created a subscription %d %v", code, body)
	}
}

func TestV21LeadEarningsClaim(t *testing.T) {
	h, srv, svc, mailer, _ := v21BTestServer(t)
	base := &client{t: t, h: h}
	leader := makeCustomer(t, base, mailer, "leadc21@example.com")
	follower := makeCustomer(t, base, mailer, "followc21@example.com")
	leaderAcc := v21Account(t, svc, "leadc21@example.com")
	v21ApproveLeader(t, srv, leaderAcc, "alpha21c")

	if code, _, _ := base.do("POST", "/api/v1/lead/earnings/claim",
		map[string]any{"amount_quote_atomic": "1", "idempotency_key": "k1"}, true); code != 401 {
		t.Fatalf("anon claim %d", code)
	}
	// Non-leader has no leader profile to claim against.
	if code, body, _ := follower.do("POST", "/api/v1/lead/earnings/claim",
		map[string]any{"amount_quote_atomic": "1", "idempotency_key": "k1"}, true); code != 404 ||
		body["code"] != "not_found" {
		t.Fatalf("non-leader claim %d %v", code, body)
	}
	// No profit share exists, so accrued earnings are 0: any positive
	// claim exceeds them, and a zero claim is not a claim.
	for _, amount := range []string{"1", "0"} {
		if code, body, _ := leader.do("POST", "/api/v1/lead/earnings/claim",
			map[string]any{"amount_quote_atomic": amount, "idempotency_key": "k-" + amount}, true); code != 400 ||
			body["code"] != "validation_failed" {
			t.Fatalf("claim %s: %d %v", amount, code, body)
		}
	}
	// Missing idempotency key is a validation error, not a claim.
	if code, _, _ := leader.do("POST", "/api/v1/lead/earnings/claim",
		map[string]any{"amount_quote_atomic": "1"}, true); code != 400 {
		t.Fatalf("claim without key %d", code)
	}
	// No claim record was created by the rejected attempts.
	claims, err := srv.strategy.LeaderClaims(context.Background(), leaderAcc.UID)
	if err != nil || len(claims) != 0 {
		t.Fatalf("rejected claims persisted: %v %v", claims, err)
	}
}

func TestV21EventJoin(t *testing.T) {
	h, srv, _, mailer, _ := v21BTestServer(t)
	base := &client{t: t, h: h}
	ctx := context.Background()
	published, err := srv.coverage.Create(ctx, coverage.Record{
		Kind: coverage.KindEvent, Status: "published", Title: "Test campaign"})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := srv.coverage.Create(ctx, coverage.Record{
		Kind: coverage.KindEvent, Status: "proposed", Title: "Draft campaign"})
	if err != nil {
		t.Fatal(err)
	}
	alice := makeCustomer(t, base, mailer, "alice21@example.com")
	bob := makeCustomer(t, base, mailer, "bob21@example.com")

	if code, _, _ := base.do("POST", "/api/v1/public/events/"+published.ID+"/join", nil, true); code != 401 {
		t.Fatalf("anon join %d", code)
	}
	if code, _, _ := alice.do("POST", "/api/v1/public/events/evt_nope/join", nil, true); code != 404 {
		t.Fatalf("unknown event join %d", code)
	}
	if code, _, _ := alice.do("POST", "/api/v1/public/events/"+draft.ID+"/join", nil, true); code != 404 {
		t.Fatalf("draft event join %d", code)
	}
	code, body, _ := alice.do("POST", "/api/v1/public/events/"+published.ID+"/join", nil, true)
	if code != 201 || body["replayed"] != false {
		t.Fatalf("first join %d %v", code, body)
	}
	join := body["join"].(map[string]any)
	if join["status"] != "joined" || join["kind"] != "event_join" {
		t.Fatalf("join record %v", join)
	}
	// Idempotent per user+event: same record, replayed.
	code, body, _ = alice.do("POST", "/api/v1/public/events/"+published.ID+"/join", nil, true)
	if code != 200 || body["replayed"] != true ||
		body["join"].(map[string]any)["id"] != join["id"] {
		t.Fatalf("replay join %d %v", code, body)
	}
	// A second user gets their own join record.
	code, body, _ = bob.do("POST", "/api/v1/public/events/"+published.ID+"/join", nil, true)
	if code != 201 || body["join"].(map[string]any)["id"] == join["id"] {
		t.Fatalf("second user join %d %v", code, body)
	}
}

func TestV21TransferPreview(t *testing.T) {
	h, _, svc, mailer, led := v21BTestServer(t)
	base := &client{t: t, h: h}
	sender := makeCustomer(t, base, mailer, "send21@example.com")
	makeCustomer(t, base, mailer, "recv21@example.com")
	senderAcc := v21Account(t, svc, "send21@example.com")
	recipientAcc := v21Account(t, svc, "recv21@example.com")
	v21BFund(t, led, senderAcc.UID, "USDT", "100000000000000000000", "v21-sender-usdt")

	preview := map[string]any{
		"to_uid": recipientAcc.PublicUID, "asset_id": "USDT",
		"amount": "10", "idempotency_key": "tp-1",
	}
	if code, _, _ := base.do("POST", "/api/v1/transfers/preview", preview, true); code != 401 {
		t.Fatalf("anon preview %d", code)
	}
	code, body, _ := sender.do("POST", "/api/v1/transfers/preview", preview, true)
	if code != 200 {
		t.Fatalf("preview %d %v", code, body)
	}
	pv := body["preview"].(map[string]any)
	if pv["to_uid"] != recipientAcc.PublicUID || pv["asset_id"] != "USDT" ||
		pv["amount_atomic"] != "10000000000000000000" || pv["fee_atomic"] != "0" ||
		pv["net_atomic"] != "10000000000000000000" ||
		pv["available_atomic"] != "100000000000000000000" || pv["sufficient_funds"] != true {
		t.Fatalf("preview mismatch %v", pv)
	}
	// Insufficient funds is reported, not an error.
	preview["amount"] = "1000"
	if code, body, _ := sender.do("POST", "/api/v1/transfers/preview", preview, true); code != 200 ||
		body["preview"].(map[string]any)["sufficient_funds"] != false {
		t.Fatalf("poor preview %d %v", code, body)
	}
	// Self-transfer, unknown asset, unknown recipient all refuse.
	preview["amount"] = "10"
	preview["to_uid"] = senderAcc.PublicUID
	if code, _, _ := sender.do("POST", "/api/v1/transfers/preview", preview, true); code != 400 {
		t.Fatalf("self preview %d", code)
	}
	preview["to_uid"] = recipientAcc.PublicUID
	preview["asset_id"] = "BTC"
	if code, _, _ := sender.do("POST", "/api/v1/transfers/preview", preview, true); code != 400 {
		t.Fatalf("unknown asset preview %d", code)
	}
	preview["asset_id"] = "USDT"
	preview["to_uid"] = "9999999999"
	if code, body, _ := sender.do("POST", "/api/v1/transfers/preview", preview, true); code != 422 ||
		body["code"] != "recipient_not_active" {
		t.Fatalf("unknown recipient preview %d %v", code, body)
	}
	// Preview changes nothing: sender balance untouched.
	balances, err := led.UserBalances(context.Background(), senderAcc.UID)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range balances {
		if b.AssetID == "USDT" && b.Available.String() != "100000000000000000000" {
			t.Fatalf("preview moved funds: %v", b.Available)
		}
	}
}

func TestV21CSPerRecordStrategy(t *testing.T) {
	h, srv, svc, mailer, led := v21BTestServer(t)
	base := &client{t: t, h: h}
	seedStaff(t, svc, mailer, "csv21@example.com", []string{rbac.RoleCSAgent})
	makeCustomer(t, base, mailer, "leadcs21@example.com")
	follower := makeCustomer(t, base, mailer, "followcs21@example.com")
	leaderAcc := v21Account(t, svc, "leadcs21@example.com")
	followerAcc := v21Account(t, svc, "followcs21@example.com")
	leaderID := v21ApproveLeader(t, srv, leaderAcc, "alpha21cs")
	v21BFund(t, led, followerAcc.UID, "USDT", "1000000000000000000000", "v21-cs-follower-usdt")

	ctx := context.Background()
	sub, err := srv.strategy.Subscribe(ctx, followerAcc.Principal(), strategy.SubscribeRequest{
		LeaderID: leaderID, Symbol: "ETHUSDT",
		AllocationQuote: "100000000000000000000", FixedQuote: "10000000000000000000",
		MaxOrderQuote: "50000000000000000000", DailyCapQuote: "500000000000000000000",
		LossLimitQuote: "10000000000000000000", SlippageBps: 100,
		ConsentVersion: "v1", IdempotencyKey: "cs-sub-1"})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	plan, err := srv.strategy.CreateDCAPlan(ctx, followerAcc.Principal(), strategy.DCARequest{
		Symbol: "ETHUSDT", Interval: "daily", AnchorUTC: time.Now().UTC().Add(time.Hour),
		AmountQuote: "10000000000000000000", TotalCapQuote: "100000000000000000000",
		SlippageBps: 100, ConsentVersion: "v1", IdempotencyKey: "cs-dca-1"})
	if err != nil {
		t.Fatalf("create DCA: %v", err)
	}

	cs := enrolStaffMFA(t, h, svc, "csv21@example.com")
	if code, _, _ := base.do("GET", "/staff/v1/cs/strategy/subscriptions/"+sub.ID, nil, false); code != 401 {
		t.Fatalf("anon cs subscription %d", code)
	}
	if code, _, _ := follower.do("GET", "/staff/v1/cs/strategy/subscriptions/"+sub.ID, nil, false); code != 401 {
		t.Fatalf("customer cs subscription %d", code)
	}
	code, body, _ := cs.do("GET", "/staff/v1/cs/strategy/subscriptions/"+sub.ID, nil, false)
	if code != 200 || body["subscription"].(map[string]any)["id"] != sub.ID {
		t.Fatalf("cs subscription %d %v", code, body)
	}
	code, body, _ = cs.do("GET", "/staff/v1/cs/strategy/dca-plans/"+plan.ID, nil, false)
	if code != 200 || body["plan"].(map[string]any)["id"] != plan.ID {
		t.Fatalf("cs dca plan %d %v", code, body)
	}
	if code, body, _ := cs.do("GET", "/staff/v1/cs/strategy/subscriptions/csub_nope", nil, false); code != 404 ||
		body["code"] != "not_found" {
		t.Fatalf("cs unknown subscription %d %v", code, body)
	}
	if code, _, _ := cs.do("GET", "/staff/v1/cs/strategy/dca-plans/dca_nope", nil, false); code != 404 {
		t.Fatalf("cs unknown dca plan %d", code)
	}
}
