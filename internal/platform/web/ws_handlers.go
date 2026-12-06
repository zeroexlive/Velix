package web

// Phase 6 WebSocket surface (SSE stream from Phase 4 is kept).
//
// Public:  GET /api/v1/ws/public   topics ticker:SYM depth:SYM
//          trades:SYM candles:SYM (local fills only, seq + snapshot,
//          updates on seq change, resync via EventsAfter + snapshot)
// Private: GET /api/v1/ws/private  session-cookie auth, topics orders,
//          fills, balances, deposits, withdrawals, notifications —
//          scoped to the session UID, never cross-user.
//
// Protocol: client sends {"op":"subscribe"|"unsubscribe"|"resync",
// "topic":"...","after_seq":n}; server sends {"topic","type":
// "snapshot"|"update"|"events"|"error"|"subscribed","seq","data"}.
// Limits: 20 subscriptions/connection, 60 inbound msgs/min, bounded
// outbound queue — slow consumers are disconnected, never blocking
// publishers. Heartbeat ping 30s, read deadline 75s.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
)

const (
	wsMaxSubs       = 20
	wsSendBuffer    = 64
	wsPingInterval  = 30 * time.Second
	wsReadTimeout   = 75 * time.Second
	wsPollInterval  = time.Second
	wsMaxMsgsPerMin = 60
)

var wsPrivateTopics = map[string]bool{
	"orders": true, "fills": true, "balances": true,
	"deposits": true, "withdrawals": true, "notifications": true,
}

type wsClient struct {
	srv  *Server
	conn *wsConn
	uid  string // empty on public endpoint
	send chan []byte
	done chan struct{}
	once sync.Once

	mu   sync.Mutex
	subs map[string]string // topic -> last signature/seq sent
}

func (s *Server) registerWSRoutes() {
	s.mux.HandleFunc("GET /api/v1/ws/public", s.handleWSPublic)
	s.mux.HandleFunc("GET /api/v1/ws/private", s.handleWSPrivate)
}

// originOK rejects cross-origin browser upgrades (CSWSH). Non-browser
// clients without an Origin header are allowed.
func originOK(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) handleWSPublic(w http.ResponseWriter, r *http.Request) {
	if !originOK(r) {
		writeError(w, idFrom(r), http.StatusForbidden, "origin_denied", "cross-origin websocket denied")
		return
	}
	s.serveWS(w, r, "")
}

func (s *Server) handleWSPrivate(w http.ResponseWriter, r *http.Request) {
	if !originOK(r) {
		writeError(w, idFrom(r), http.StatusForbidden, "origin_denied", "cross-origin websocket denied")
		return
	}
	cookie, err := r.Cookie(sessionCookieName(identity.RealmCustomer))
	if err != nil {
		writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "sign in required")
		return
	}
	acc, _, err := s.auth.Authenticate(r.Context(), identity.RealmCustomer, cookie.Value)
	if err != nil {
		writeError(w, idFrom(r), http.StatusUnauthorized, "unauthenticated", "session invalid or expired")
		return
	}
	s.serveWS(w, r, acc.UID)
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request, uid string) {
	conn, err := wsUpgrade(w, r)
	if err != nil {
		writeError(w, idFrom(r), http.StatusBadRequest, "websocket_upgrade_failed", err.Error())
		return
	}
	c := &wsClient{srv: s, conn: conn, uid: uid,
		send: make(chan []byte, wsSendBuffer), done: make(chan struct{}),
		subs: map[string]string{}}
	s.wsMu.Lock()
	s.wsClients[c] = true
	s.wsMu.Unlock()
	defer func() {
		s.wsMu.Lock()
		delete(s.wsClients, c)
		s.wsMu.Unlock()
		c.shutdown()
	}()
	go c.writer()
	go c.poller()
	c.reader()
}

func (c *wsClient) shutdown() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}

// enqueue never blocks: a full queue disconnects the slow consumer.
func (c *wsClient) enqueue(payload []byte) {
	select {
	case c.send <- payload:
	case <-c.done:
	default:
		c.conn.CloseWith(1013, "slow consumer")
		c.shutdown()
	}
}

func (c *wsClient) sendJSON(v any) {
	raw, err := json.Marshal(v)
	if err == nil {
		c.enqueue(raw)
	}
}

func (c *wsClient) writer() {
	ping := time.NewTicker(wsPingInterval)
	defer ping.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ping.C:
			if err := c.conn.Ping(); err != nil {
				c.shutdown()
				return
			}
		case payload := <-c.send:
			if err := c.conn.WriteText(payload); err != nil {
				c.shutdown()
				return
			}
		}
	}
}

type wsInbound struct {
	Op       string `json:"op"`
	Topic    string `json:"topic"`
	AfterSeq int64  `json:"after_seq"`
}

func (c *wsClient) reader() {
	windowStart := time.Now()
	msgs := 0
	for {
		c.conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		raw, err := c.conn.ReadMessage(func() {
			c.conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		})
		if err != nil {
			return
		}
		if time.Since(windowStart) > time.Minute {
			windowStart = time.Now()
			msgs = 0
		}
		msgs++
		if msgs > wsMaxMsgsPerMin {
			c.conn.CloseWith(1008, "message rate limit")
			return
		}
		var in wsInbound
		if err := json.Unmarshal(raw, &in); err != nil {
			c.sendJSON(map[string]any{"type": "error", "code": "validation_failed",
				"message": "invalid JSON message"})
			continue
		}
		switch in.Op {
		case "subscribe":
			c.subscribe(in.Topic)
		case "unsubscribe":
			c.mu.Lock()
			delete(c.subs, in.Topic)
			c.mu.Unlock()
			c.sendJSON(map[string]any{"type": "unsubscribed", "topic": in.Topic})
		case "resync":
			c.resync(in.Topic, in.AfterSeq)
		default:
			c.sendJSON(map[string]any{"type": "error", "code": "validation_failed",
				"message": "unknown op"})
		}
	}
}

// validTopic checks topic shape and endpoint authorization.
func (c *wsClient) validTopic(topic string) bool {
	if wsPrivateTopics[topic] {
		return c.uid != ""
	}
	parts := strings.Split(topic, ":")
	if len(parts) != 2 {
		return false
	}
	switch parts[0] {
	case "ticker", "depth", "trades", "candles":
		_, err := c.srv.trading.Market(parts[1])
		return err == nil
	}
	return false
}

func (c *wsClient) subscribe(topic string) {
	if !c.validTopic(topic) {
		c.sendJSON(map[string]any{"type": "error", "topic": topic,
			"code": "topic_denied", "message": "unknown or unauthorized topic"})
		return
	}
	c.mu.Lock()
	if _, exists := c.subs[topic]; !exists && len(c.subs) >= wsMaxSubs {
		c.mu.Unlock()
		c.sendJSON(map[string]any{"type": "error", "topic": topic,
			"code": "subscription_limit", "message": "too many subscriptions"})
		return
	}
	c.subs[topic] = ""
	c.mu.Unlock()
	c.push(topic, "snapshot", true)
	c.sendJSON(map[string]any{"type": "subscribed", "topic": topic})
}

func (c *wsClient) resync(topic string, afterSeq int64) {
	if !c.validTopic(topic) {
		c.sendJSON(map[string]any{"type": "error", "topic": topic,
			"code": "topic_denied", "message": "unknown or unauthorized topic"})
		return
	}
	parts := strings.Split(topic, ":")
	if len(parts) == 2 && afterSeq > 0 {
		events, seq, err := c.srv.trading.EventsAfter(context.Background(), parts[1], afterSeq)
		if err == nil {
			c.sendJSON(map[string]any{"topic": topic, "type": "events",
				"seq": seq, "data": events})
		}
	}
	// Always finish resync with a fresh snapshot (gap-proof).
	c.mu.Lock()
	if _, ok := c.subs[topic]; !ok && len(c.subs) < wsMaxSubs {
		c.subs[topic] = ""
	}
	c.mu.Unlock()
	c.push(topic, "snapshot", true)
}

// topicData returns (seq, signature, data) for a topic. Signature
// changes exactly when the visible data changes.
func (c *wsClient) topicData(topic string) (int64, string, any, error) {
	ctx := context.Background()
	s := c.srv
	if wsPrivateTopics[topic] {
		var data any
		var err error
		switch topic {
		case "orders":
			var orders any
			orders, err = s.ownOrdersAll(ctx, c.uid)
			data = map[string]any{"orders": orEmptyOrders(orders)}
		case "fills":
			var trades any
			trades, err = s.ownTradesAll(ctx, c.uid)
			data = map[string]any{"trades": trades}
		case "balances":
			var balances any
			balances, err = s.ledger.UserBalances(ctx, c.uid)
			data = map[string]any{"balances": balances}
		case "deposits":
			var list any
			list, err = s.deposits.ListDeposits(ctx, c.uid)
			data = map[string]any{"deposits": list}
		case "withdrawals":
			var list any
			list, err = s.withdrawals.ListOwn(ctx, c.uid)
			data = map[string]any{"withdrawals": list}
		case "notifications":
			_, _ = s.consumeOutbox(ctx)
			list, unread, nerr := s.account.Notifications(ctx, c.uid, false, 50)
			err = nerr
			data = map[string]any{"notifications": list, "unread": unread}
		}
		if err != nil {
			return 0, "", nil, err
		}
		raw, _ := json.Marshal(data)
		sum := sha256.Sum256(raw)
		return 0, hex.EncodeToString(sum[:]), data, nil
	}
	parts := strings.Split(topic, ":")
	symbol := parts[1]
	switch parts[0] {
	case "ticker":
		t, err := s.trading.Ticker(ctx, symbol)
		return t.Seq, strconvSeq(t.Seq), t, err
	case "depth":
		d, err := s.trading.Depth(ctx, symbol, 50)
		return d.Seq, strconvSeq(d.Seq), d, err
	case "trades":
		trades, seq, err := s.trading.RecentTrades(ctx, symbol, 50)
		return seq, strconvSeq(seq), map[string]any{
			"symbol": symbol, "source": "internal_execution", "trades": trades}, err
	case "candles":
		candles, seq, err := s.trading.Candles(ctx, symbol, "1m", 100)
		return seq, strconvSeq(seq), map[string]any{
			"symbol": symbol, "source": "internal_execution",
			"interval": "1m", "candles": candles}, err
	}
	return 0, "", nil, errWSClosed
}

func orEmptyOrders(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}

func strconvSeq(seq int64) string { return strconv.FormatInt(seq, 10) }

// push sends topic data when forced or when its signature changed.
func (c *wsClient) push(topic, typ string, force bool) {
	seq, sig, data, err := c.topicData(topic)
	if err != nil {
		c.sendJSON(map[string]any{"type": "error", "topic": topic,
			"code": "unavailable", "message": "topic data unavailable"})
		return
	}
	c.mu.Lock()
	changed := c.subs[topic] != sig
	if changed || force {
		c.subs[topic] = sig
	}
	c.mu.Unlock()
	if force || changed {
		if typ == "snapshot" && !force {
			typ = "update"
		}
		c.sendJSON(map[string]any{"topic": topic, "type": typ,
			"seq": seq, "data": data})
	}
}

func (c *wsClient) poller() {
	ticker := time.NewTicker(wsPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			c.mu.Lock()
			topics := make([]string, 0, len(c.subs))
			for t := range c.subs {
				topics = append(topics, t)
			}
			c.mu.Unlock()
			for _, t := range topics {
				c.push(t, "update", false)
			}
		}
	}
}

// publishUser nudges a user's private clients to re-check a topic
// immediately (poll remains the fallback). No data is sent here, so
// cross-user leakage is impossible by construction.
func (s *Server) publishUser(uid, topic string) {
	s.wsMu.Lock()
	clients := make([]*wsClient, 0)
	for c := range s.wsClients {
		if c.uid == uid {
			clients = append(clients, c)
		}
	}
	s.wsMu.Unlock()
	for _, c := range clients {
		c.mu.Lock()
		_, subscribed := c.subs[topic]
		c.mu.Unlock()
		if subscribed {
			go c.push(topic, "update", false)
		}
	}
}
