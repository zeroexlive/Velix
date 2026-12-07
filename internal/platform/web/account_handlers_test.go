package web

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/auth"
	"github.com/zeroexlive/Velix/internal/config"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/trading"
)

func accountTestServer(t *testing.T) (*Server, *captureMailer, *ledger.Service) {
	t.Helper()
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
	return NewWithTrading(cfg, log, svc, "memory_dev_only", led, dep, trd, nil), mailer, led
}

func registerVerified(t *testing.T, h http.Handler, mailer *captureMailer, email string) (*client, string) {
	t.Helper()
	c := &client{t: t, h: h}
	c.do("POST", "/api/v1/auth/register", map[string]any{"email": email, "password": pw}, false)
	c.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|"+email]}, false)
	c.do("POST", "/api/v1/auth/login", map[string]any{"email": email, "password": pw}, false)
	_, me, _ := c.do("GET", "/api/v1/auth/me", nil, false)
	return c, me["account"].(map[string]any)["uid"].(string)
}

func TestAccountHTTPFlowAPIKeysAndReports(t *testing.T) {
	srv, mailer, led := accountTestServer(t)
	h := srv.Handler()
	anon := &client{t: t, h: h}
	if code, _, _ := anon.do("GET", "/api/v1/account/overview", nil, false); code != 401 {
		t.Fatalf("anon overview %d", code)
	}
	if code, _, _ := anon.do("GET", "/api/v1/account/notifications", nil, false); code != 401 {
		t.Fatalf("anon notifications %d", code)
	}
	alice, alicePublicUID := registerVerified(t, h, mailer, "alice@example.com")
	if !identity.ValidPublicUID(alicePublicUID) {
		t.Fatalf("account uid must be 10-digit, got %q", alicePublicUID)
	}
	aliceAcc, _ := srv.auth.Store.AccountByPublicUID(context.Background(), alicePublicUID)
	aliceUID := aliceAcc.UID
	bob, _ := registerVerified(t, h, mailer, "bob@example.com")

	// Fund alice (sandbox credit, test only) -> statement + notification.
	ctx := context.Background()
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	amt, _ := ledger.ParseAtomic("5000000000000000000")
	if _, _, err := led.SandboxCreditJournal(ctx, actor, aliceUID, "ETH", amt, "acct-credit"); err != nil {
		t.Fatal(err)
	}
	code, body, _ := alice.do("GET", "/api/v1/account/overview", nil, false)
	if code != 200 || len(body["balances"].([]any)) != 1 {
		t.Fatalf("overview %d %v", code, body)
	}
	code, body, _ = alice.do("GET", "/api/v1/account/statement", nil, false)
	if code != 200 || len(body["entries"].([]any)) == 0 {
		t.Fatalf("statement %d %v", code, body)
	}
	// Bob sees none of alice's statement/notifications.
	_, body, _ = bob.do("GET", "/api/v1/account/statement", nil, false)
	if len(body["entries"].([]any)) != 0 {
		t.Fatalf("statement leaked %v", body)
	}
	_, body, _ = alice.do("GET", "/api/v1/account/notifications", nil, false)
	if body["unread"].(float64) < 1 {
		t.Fatalf("expected balance notification %v", body)
	}
	if body["email_delivery"] != "unavailable" {
		t.Fatalf("email delivery honesty %v", body)
	}
	// CSV export.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/account/statement.csv", nil)
	for _, ck := range alice.cookies {
		req.AddCookie(ck)
	}
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "sandbox_credit") {
		t.Fatalf("csv %d %s", rec.Code, rec.Body.String())
	}
	// PnL empty positions, method disclosed.
	_, body, _ = alice.do("GET", "/api/v1/account/reports/pnl", nil, false)
	if body["method"] != "average_cost_fees_included" {
		t.Fatalf("pnl %v", body)
	}
	// History pagination shape.
	_, body, _ = alice.do("GET", "/api/v1/account/history/orders?limit=1", nil, false)
	if _, ok := body["next_cursor"]; !ok {
		t.Fatalf("history cursor %v", body)
	}
	// Login history recorded.
	_, body, _ = alice.do("GET", "/api/v1/account/login-history", nil, false)
	if len(body["login_events"].([]any)) == 0 {
		t.Fatalf("login history empty %v", body)
	}
	// API key creation requires step-up.
	if code, _, _ := alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "bot", "scopes": []string{"read"}}, true); code != 403 {
		t.Fatalf("api key without step-up %d", code)
	}
	alice.do("POST", "/api/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, body, _ = alice.do("POST", "/api/v1/account/api-keys",
		map[string]any{"name": "bot", "scopes": []string{"read"}}, true)
	if code != 201 {
		t.Fatalf("create key %d %v", code, body)
	}
	secret := body["secret"].(string)
	// Read key can read balances, cannot place orders or read account mgmt.
	req = httptest.NewRequest("GET", "/api/v1/wallet/balances", nil)
	req.Header.Set("X-Velix-Api-Key", secret)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("api key balances %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("POST", "/api/v1/orders",
		strings.NewReader(`{"symbol":"ETHUSDT","side":"sell","type":"limit","time_in_force":"GTC","price":"3000","quantity":"1","client_order_id":"k1"}`))
	req.Header.Set("X-Velix-Api-Key", secret)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("read key order want 403 got %d", rec.Code)
	}
	req = httptest.NewRequest("GET", "/api/v1/account/api-keys", nil)
	req.Header.Set("X-Velix-Api-Key", secret)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("api key on mgmt want 401 got %d", rec.Code)
	}
	// Listed keys never contain the secret.
	_, body, _ = alice.do("GET", "/api/v1/account/api-keys", nil, false)
	raw, _ := json.Marshal(body)
	if strings.Contains(string(raw), secret) {
		t.Fatal("secret leaked in list")
	}
	// Password change revokes other sessions.
	alice2 := &client{t: t, h: h}
	alice2.do("POST", "/api/v1/auth/login", map[string]any{"email": "alice@example.com", "password": pw}, false)
	alice.do("POST", "/api/v1/auth/step-up", map[string]any{"password": pw}, true)
	code, _, _ = alice.do("POST", "/api/v1/auth/password/change", map[string]any{
		"current_password": pw, "new_password": "new correct horse battery"}, true)
	if code != 200 {
		t.Fatalf("password change %d", code)
	}
	if code, _, _ := alice2.do("GET", "/api/v1/auth/me", nil, false); code != 401 {
		t.Fatalf("other session not revoked %d", code)
	}
	if code, _, _ := alice.do("GET", "/api/v1/auth/me", nil, false); code != 200 {
		t.Fatalf("current session revoked %d", code)
	}
	// Profile locale update + validation.
	code, body, _ = alice.do("PATCH", "/api/v1/account/profile",
		map[string]any{"locale": "fa"}, true)
	if code != 200 || body["account"].(map[string]any)["locale"] != "fa" {
		t.Fatalf("profile %d %v", code, body)
	}
	if code, _, _ := alice.do("PATCH", "/api/v1/account/profile",
		map[string]any{"locale": "xx"}, true); code != 400 {
		t.Fatalf("bad locale %d", code)
	}
	// Nickname + preset avatar; invalid avatar/nickname refused.
	code, body, _ = alice.do("PATCH", "/api/v1/account/profile",
		map[string]any{"nickname": "Lucas Trader", "avatar_id": "avatar-03"}, true)
	accView := body["account"].(map[string]any)
	if code != 200 || accView["nickname"] != "Lucas Trader" || accView["avatar_id"] != "avatar-03" {
		t.Fatalf("profile nickname/avatar %d %v", code, body)
	}
	for _, bad := range []map[string]any{
		{"avatar_id": "custom-upload"},
		{"avatar_id": "avatar-99"},
		{"nickname": "Velix Support"},
		{"nickname": "x"},
	} {
		if code, _, _ := alice.do("PATCH", "/api/v1/account/profile", bad, true); code != 400 {
			t.Fatalf("bad profile %v: %d", bad, code)
		}
	}
}

// --- WebSocket test client (masked frames) ---

type wsTestClient struct {
	conn net.Conn
	br   *bufio.Reader
}

func wsDial(t *testing.T, url, path string, cookies []*http.Cookie, origin string) (*wsTestClient, int) {
	t.Helper()
	host := strings.TrimPrefix(url, "http://")
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n", path, host)
	if origin != "" {
		fmt.Fprintf(&b, "Origin: %s\r\n", origin)
	}
	for _, ck := range cookies {
		fmt.Fprintf(&b, "Cookie: %s=%s\r\n", ck.Name, ck.Value)
	}
	b.WriteString("\r\n")
	if _, err := conn.Write([]byte(b.String())); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var code int
	fmt.Sscanf(status, "HTTP/1.1 %d", &code)
	// Drain headers.
	for {
		line, err := br.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
	}
	return &wsTestClient{conn: conn, br: br}, code
}

func (c *wsTestClient) send(t *testing.T, payload string) {
	t.Helper()
	data := []byte(payload)
	mask := [4]byte{1, 2, 3, 4}
	var hdr []byte
	hdr = append(hdr, 0x81)
	if len(data) < 126 {
		hdr = append(hdr, 0x80|byte(len(data)))
	} else {
		hdr = append(hdr, 0x80|126, byte(len(data)>>8), byte(len(data)))
	}
	hdr = append(hdr, mask[:]...)
	for i := range data {
		data[i] ^= mask[i%4]
	}
	if _, err := c.conn.Write(append(hdr, data...)); err != nil {
		t.Fatal(err)
	}
}

func (c *wsTestClient) recv(t *testing.T) map[string]any {
	t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			t.Fatalf("ws recv header: %v", err)
		}
		op := hdr[0] & 0x0F
		length := uint64(hdr[1] & 0x7F)
		if length == 126 {
			var b [2]byte
			_, _ = io.ReadFull(c.br, b[:])
			length = uint64(binary.BigEndian.Uint16(b[:]))
		} else if length == 127 {
			var b [8]byte
			_, _ = io.ReadFull(c.br, b[:])
			length = binary.BigEndian.Uint64(b[:])
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(c.br, payload); err != nil {
			t.Fatalf("ws recv payload: %v", err)
		}
		if op == wsOpPing {
			continue
		}
		if op == wsOpClose {
			t.Fatalf("ws closed by server: %q", payload)
		}
		var out map[string]any
		if err := json.Unmarshal(payload, &out); err != nil {
			t.Fatalf("ws bad json %q", payload)
		}
		return out
	}
}

func TestWebSocketPublicPrivateAndLeakage(t *testing.T) {
	srv, mailer, _ := accountTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	alice, _ := registerVerified(t, srv.Handler(), mailer, "wsalice@example.com")
	bob, _ := registerVerified(t, srv.Handler(), mailer, "wsbob@example.com")
	_ = bob

	// Public: depth snapshot with seq, private topic denied, bad topic denied.
	pub, code := wsDial(t, ts.URL, "/api/v1/ws/public", nil, "")
	if code != 101 {
		t.Fatalf("public upgrade %d", code)
	}
	defer pub.conn.Close()
	pub.send(t, `{"op":"subscribe","topic":"depth:ETHUSDT"}`)
	msg := pub.recv(t)
	if msg["type"] != "snapshot" || msg["topic"] != "depth:ETHUSDT" {
		t.Fatalf("depth snapshot %v", msg)
	}
	if _, ok := msg["seq"]; !ok {
		t.Fatalf("snapshot missing seq %v", msg)
	}
	if msg = pub.recv(t); msg["type"] != "subscribed" {
		t.Fatalf("subscribed ack %v", msg)
	}
	pub.send(t, `{"op":"subscribe","topic":"orders"}`)
	if msg = pub.recv(t); msg["code"] != "topic_denied" {
		t.Fatalf("private topic on public %v", msg)
	}
	pub.send(t, `{"op":"subscribe","topic":"depth:BTCUSDT"}`)
	if msg = pub.recv(t); msg["code"] != "topic_denied" {
		t.Fatalf("BTC topic %v", msg)
	}
	pub.send(t, `{"op":"resync","topic":"depth:ETHUSDT","after_seq":0}`)
	if msg = pub.recv(t); msg["type"] != "snapshot" {
		t.Fatalf("resync snapshot %v", msg)
	}

	// Cross-origin upgrade denied.
	bad, code := wsDial(t, ts.URL, "/api/v1/ws/public", nil, "https://evil.example")
	bad.conn.Close()
	if code != 403 {
		t.Fatalf("cross-origin want 403 got %d", code)
	}
	// Private without session denied.
	anon, code := wsDial(t, ts.URL, "/api/v1/ws/private", nil, "")
	anon.conn.Close()
	if code != 401 {
		t.Fatalf("anon private want 401 got %d", code)
	}
	// Private with alice session: own notifications topic only.
	priv, code := wsDial(t, ts.URL, "/api/v1/ws/private", alice.cookies, "")
	if code != 101 {
		t.Fatalf("private upgrade %d", code)
	}
	defer priv.conn.Close()
	priv.send(t, `{"op":"subscribe","topic":"notifications"}`)
	msg = priv.recv(t)
	if msg["type"] != "snapshot" || msg["topic"] != "notifications" {
		t.Fatalf("private snapshot %v", msg)
	}
	priv.send(t, `{"op":"subscribe","topic":"balances"}`)
	// Drain subscribed ack for notifications if it arrives first.
	for {
		msg = priv.recv(t)
		if msg["topic"] == "balances" && msg["type"] == "snapshot" {
			break
		}
	}
	data := msg["data"].(map[string]any)
	if _, ok := data["balances"]; !ok {
		t.Fatalf("balances data %v", data)
	}
}
