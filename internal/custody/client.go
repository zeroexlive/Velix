package custody

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client is the Custodium HTTP adapter. It signs every machine request,
// retries only safe GETs with bounded backoff (fresh nonce per attempt),
// trips a simple circuit breaker on repeated upstream failures, and never
// logs credentials, signatures or bodies.
type Client struct {
	BaseURL  string // e.g. https://custodium.example (no trailing slash)
	APIKeyID string
	Secret   string
	Env      string // sandbox | testnet
	HTTP     *http.Client
	Now      func() time.Time
	// MaxRetries bounds GET retries (default 2). POSTs are never retried
	// blindly; deposit-address creation is find-or-create upstream but a
	// timeout is surfaced for reconciliation by the provisioning job.
	MaxRetries int

	mu          sync.Mutex
	failures    int
	breakerTill time.Time
}

func NewClient(baseURL, apiKeyID, secret, env string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), APIKeyID: apiKeyID,
		Secret: secret, Env: env, MaxRetries: 2,
		HTTP: &http.Client{Timeout: 10 * time.Second},
		Now:  func() time.Time { return time.Now().UTC() },
	}
}

func nonce() (string, error) {
	var b [16]byte // 128-bit CSPRNG nonce
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func correlationID(ctx context.Context) string {
	if v, ok := ctx.Value(correlationKey{}).(string); ok && v != "" {
		return v
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "corr_unknown"
	}
	return "corr_" + hex.EncodeToString(b[:])
}

type correlationKey struct{}

// WithCorrelationID attaches a correlation id sent as X-Correlation-Id and
// recorded by callers; it is not part of the HMAC canonical string.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, correlationKey{}, id)
}

func (c *Client) breakerOpen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Now().Before(c.breakerTill)
}

func (c *Client) recordResult(ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.failures = 0
		return
	}
	c.failures++
	if c.failures >= 5 {
		c.breakerTill = c.Now().Add(30 * time.Second)
		c.failures = 0
	}
}

// do performs one signed request. pathWithQuery must be the exact escaped
// path+query the server receives (Django get_full_path equivalent).
func (c *Client) do(ctx context.Context, method, pathWithQuery string, body []byte) (int, []byte, error) {
	if c.BaseURL == "" || c.APIKeyID == "" || c.Secret == "" {
		return 0, nil, ErrNotConfigured
	}
	if c.breakerOpen() {
		return 0, nil, fmt.Errorf("%w: circuit breaker open", ErrUpstream)
	}
	attempts := 1
	if method == http.MethodGet && c.MaxRetries > 0 {
		attempts += c.MaxRetries
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
			}
		}
		status, data, err := c.doOnce(ctx, method, pathWithQuery, body)
		if err == nil {
			if method == http.MethodGet && status >= 500 && attempt+1 < attempts {
				continue // bounded retry of safe GET on upstream 5xx
			}
			c.recordResult(status < 500)
			return status, data, nil
		}
		lastErr = err
	}
	c.recordResult(false)
	return 0, nil, lastErr
}

func (c *Client) doOnce(ctx context.Context, method, pathWithQuery string, body []byte) (int, []byte, error) {
	n, err := nonce()
	if err != nil {
		return 0, nil, err
	}
	ts := fmt.Sprint(c.Now().Unix())
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+pathWithQuery, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	// Sign the exact request URI as sent.
	signedPath := req.URL.RequestURI()
	req.Header.Set("X-Api-Key-Id", c.APIKeyID)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", n)
	req.Header.Set("X-Signature", SignRequest(c.Secret, method, signedPath, ts, n, body))
	req.Header.Set("X-Correlation-Id", correlationID(ctx))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: transport: %v", ErrUpstream, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("%w: read body", ErrUpstream)
	}
	return resp.StatusCode, data, nil
}

func upstreamErr(status int, data []byte) error {
	msg := strings.TrimSpace(string(data))
	var parsed struct {
		Detail string `json:"detail"`
	}
	if json.Unmarshal(data, &parsed) == nil && parsed.Detail != "" {
		msg = parsed.Detail
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &UpstreamError{Status: status, Message: msg}
}

func decodeOK(status int, data []byte, out any) error {
	if status < 200 || status >= 300 {
		return upstreamErr(status, data)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: decode response", ErrUpstream)
	}
	return nil
}

func validateUID(uid string) error {
	if !strings.HasPrefix(uid, "vx_") || strings.Contains(uid, "@") || len(uid) < 8 || len(uid) > 128 {
		return fmt.Errorf("%w: external_customer_id must be opaque vx_ UID", ErrValidation)
	}
	return nil
}

// EnsureDepositAddress find-or-creates the UID wallet address upstream.
// 409 (unprovisioned wallet) surfaces as ErrProvisioning; no address is
// fabricated. Scope required upstream: addresses:write.
func (c *Client) EnsureDepositAddress(ctx context.Context, uid, network string) (Address, error) {
	if err := validateUID(uid); err != nil {
		return Address{}, err
	}
	slug, err := CustodyNetworkSlug(c.Env, network)
	if err != nil {
		return Address{}, err
	}
	body, _ := json.Marshal(map[string]string{
		"external_customer_id": uid, "network": slug,
	})
	status, data, err := c.do(ctx, http.MethodPost, "/api/v1/deposit-addresses", body)
	if err != nil {
		return Address{}, err
	}
	var addr Address
	if err := decodeOK(status, data, &addr); err != nil {
		return Address{}, err
	}
	if addr.Address == "" || addr.WalletID == "" {
		return Address{}, fmt.Errorf("%w: deposit address response missing address/wallet", ErrUpstream)
	}
	return addr, nil
}

func (c *Client) GetWallet(ctx context.Context, walletID string) (Wallet, error) {
	if strings.TrimSpace(walletID) == "" {
		return Wallet{}, fmt.Errorf("%w: wallet id required", ErrValidation)
	}
	status, data, err := c.do(ctx, http.MethodGet, "/api/v1/wallets/"+url.PathEscape(walletID), nil)
	if err != nil {
		return Wallet{}, err
	}
	var w Wallet
	if err := decodeOK(status, data, &w); err != nil {
		return Wallet{}, err
	}
	return w, nil
}

func (c *Client) ListWalletDeposits(ctx context.Context, walletID string) ([]Deposit, error) {
	if strings.TrimSpace(walletID) == "" {
		return nil, fmt.Errorf("%w: wallet id required", ErrValidation)
	}
	status, data, err := c.do(ctx, http.MethodGet,
		"/api/v1/wallets/"+url.PathEscape(walletID)+"/deposits", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Deposits []Deposit `json:"deposits"`
	}
	if err := decodeOK(status, data, &payload); err != nil {
		return nil, err
	}
	for i := range payload.Deposits {
		payload.Deposits[i].WalletID = walletID
	}
	return payload.Deposits, nil
}

// LookupTx uses duplicate-key-safe query encoding (url.Values preserves
// every key; signing covers the exact encoded query).
func (c *Client) LookupTx(ctx context.Context, network, hash string) (TxLookup, error) {
	slug, err := CustodyNetworkSlug(c.Env, network)
	if err != nil {
		return TxLookup{}, err
	}
	q := url.Values{}
	q.Set("network", slug)
	q.Set("hash", hash)
	status, data, err := c.do(ctx, http.MethodGet, "/api/v1/transactions/lookup?"+q.Encode(), nil)
	if err != nil {
		return TxLookup{}, err
	}
	var raw map[string]any
	if err := decodeOK(status, data, &raw); err != nil {
		return TxLookup{}, err
	}
	lookup := TxLookup{Raw: raw}
	if tenant, ok := raw["tenant_record"].(map[string]any); ok && tenant != nil {
		lookup.BelongsToTenant = true
	}
	return lookup, nil
}

func (c *Client) ListAssets(ctx context.Context, network string) ([]AssetInfo, error) {
	path := "/api/v1/assets"
	if network != "" {
		slug, err := CustodyNetworkSlug(c.Env, network)
		if err != nil {
			return nil, err
		}
		q := url.Values{}
		q.Set("network", slug)
		path += "?" + q.Encode()
	}
	status, data, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []AssetInfo `json:"items"`
		Total int         `json:"total"`
	}
	if err := decodeOK(status, data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

// Health hits Custodium's unauthenticated /healthz (outside /api/v1 at
// the pinned revision). It proves reachability only, not signing rights.
func (c *Client) Health(ctx context.Context) error {
	status, data, err := c.do(ctx, http.MethodGet, "/healthz", nil)
	if err != nil {
		return err
	}
	return decodeOK(status, data, nil)
}

func (c *Client) CreateWithdrawal(context.Context) error { return ErrPhase5 }
func (c *Client) CreateSweep(context.Context) error      { return ErrPhase5 }
