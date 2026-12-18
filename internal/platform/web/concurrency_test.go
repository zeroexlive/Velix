package web

// V32: parallel HTTP clients against the real handler stack
// (auth/session/CSRF + trading). Barrier-synchronized, bounded,
// designed for `go test -race`. Each goroutine gets its own cookie
// jar cloned from the logged-in session, as separate browser tabs /
// API clients of the same account would.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/trading"
)

func TestConcurrentHTTPClients(t *testing.T) {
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

	register := func(email string) (*client, string) {
		c := &client{t: t, h: h}
		c.do("POST", "/api/v1/auth/register", map[string]any{"email": email, "password": pw}, false)
		c.do("POST", "/api/v1/auth/verify-email",
			map[string]any{"token": mailer.tokens["verify_email|"+email]}, false)
		c.do("POST", "/api/v1/auth/login", map[string]any{"email": email, "password": pw}, false)
		_, me, _ := c.do("GET", "/api/v1/auth/me", nil, false)
		acc, _ := svc.Store.AccountByPublicUID(context.Background(), me["account"].(map[string]any)["uid"].(string))
		return c, acc.UID
	}
	seller, sellerUID := register("conc-seller@example.com")
	buyer, buyerUID := register("conc-buyer@example.com")
	ctx := context.Background()
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	amt, _ := ledger.ParseAtomic("100000000000000000000") // 100 ETH
	if _, _, err := led.SandboxCreditJournal(ctx, actor, sellerUID, "ETH", amt, "conc-credit-seller"); err != nil {
		t.Fatal(err)
	}
	amt, _ = ledger.ParseAtomic("1000000000000000000000000") // 1M USDT
	if _, _, err := led.SandboxCreditJournal(ctx, actor, buyerUID, "USDT", amt, "conc-credit-buyer"); err != nil {
		t.Fatal(err)
	}
	// Deep resting ask for buyers to cross.
	if code, body, _ := seller.do("POST", "/api/v1/orders", map[string]any{
		"symbol": "ETHUSDT", "side": "sell", "type": "limit", "time_in_force": "GTC",
		"price": "3000", "quantity": "10", "client_order_id": "conc-ask",
	}, true); code != 201 {
		t.Fatalf("ask %d %v", code, body)
	}

	clone := func(c *client) *client {
		cookies := make([]*http.Cookie, len(c.cookies))
		for i, ck := range c.cookies {
			cp := *ck
			cookies[i] = &cp
		}
		return &client{t: t, h: h, cookies: cookies}
	}

	// 32 parallel clients; only the first 8 place orders so the
	// per-account 60/min order rate limit (correct behaviour) is
	// not the thing under test. The rest hammer reads/history.
	const clients = 32
	const orderClients = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	codes := make([][]int, clients)
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			b := clone(buyer)
			anon := &client{t: t, h: h}
			for j := 0; j < 10; j++ {
				var code int
				op := j % 5
				if i >= orderClients && op <= 2 {
					op = 3 + j%2
				}
				switch op {
				case 0, 1: // crossing buy, unique client id
					code, _, _ = b.do("POST", "/api/v1/orders", map[string]any{
						"symbol": "ETHUSDT", "side": "buy", "type": "limit", "time_in_force": "GTC",
						"price": "3000", "quantity": "0.01",
						"client_order_id": fmt.Sprintf("conc-http-%d-%d", i, j),
					}, true)
				case 2: // same client id raced by every client
					code, _, _ = b.do("POST", "/api/v1/orders", map[string]any{
						"symbol": "ETHUSDT", "side": "buy", "type": "limit", "time_in_force": "GTC",
						"price": "2999", "quantity": "0.01",
						"client_order_id": "conc-http-shared",
					}, true)
				case 3: // public reads
					code, _, _ = anon.do("GET", "/api/v1/public/markets", nil, false)
					if code == 200 {
						code, _, _ = anon.do("GET", "/api/v1/public/markets/ETHUSDT/depth", nil, false)
					}
				case 4: // own history
					code, _, _ = b.do("GET", "/api/v1/orders?symbol=ETHUSDT", nil, false)
				}
				codes[i] = append(codes[i], code)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	for i, cs := range codes {
		for j, code := range cs {
			if code != 200 && code != 201 {
				t.Fatalf("client %d op %d: HTTP %d", i, j, code)
			}
		}
	}
	// The shared client id applied exactly once for the buyer.
	orders, err := trd.Orders(ctx, "ETHUSDT", buyerUID)
	if err != nil {
		t.Fatal(err)
	}
	shared := 0
	for _, o := range orders {
		if o.ClientOrderID == "conc-http-shared" {
			shared++
		}
	}
	if shared != 1 {
		t.Fatalf("shared client id orders %d, want 1", shared)
	}
	rows, err := led.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if !r.Balanced {
			t.Fatalf("unbalanced trial balance %+v", r)
		}
	}
}
