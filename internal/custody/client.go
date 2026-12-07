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
	return c.doH(ctx, method, pathWithQuery, body, nil)
}

// doH is do with extra non-signed headers (e.g. Idempotency-Key, which
// Custodium requires on money-creation endpoints; it is not part of the
// HMAC canonical string).
func (c *Client) doH(ctx context.Context, method, pathWithQuery string, body []byte, headers map[string]string) (int, []byte, error) {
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
		status, data, err := c.doOnce(ctx, method, pathWithQuery, body, headers)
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

func (c *Client) doOnce(ctx context.Context, method, pathWithQuery string, body []byte, headers map[string]string) (int, []byte, error) {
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
	for k, v := range headers {
		req.Header.Set(k, v)
	}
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

// CreateWithdrawal dispatches one bound payout intent. The caller's
// stable idempotency key is mandatory: same key + same body replays the
// original upstream record, so an ambiguous outcome is reconciled by
// re-presenting the SAME key or by lookup — never a fresh key. Transport
// failure after the request may have been accepted returns ErrAmbiguous.
func (c *Client) CreateWithdrawal(ctx context.Context, req WithdrawalRequest) (Withdrawal, error) {
	if req.WalletID == "" || req.AssetID == "" || req.DestinationAddress == "" ||
		req.AmountAtomic == "" || req.IdempotencyKey == "" || req.ExternalReference == "" {
		return Withdrawal{}, fmt.Errorf("%w: withdrawal wallet/asset/amount/destination/reference/idempotency-key required", ErrValidation)
	}
	slug, err := CustodyNetworkSlug(c.Env, req.Network)
	if err != nil {
		return Withdrawal{}, err
	}
	payload := map[string]string{
		"wallet_id": req.WalletID, "network": slug, "asset_id": req.AssetID,
		"destination_address": req.DestinationAddress, "amount": req.AmountAtomic,
		"external_reference": req.ExternalReference,
	}
	if req.Memo != "" {
		payload["memo"] = req.Memo
	}
	body, _ := json.Marshal(payload)
	status, data, err := c.doH(ctx, http.MethodPost, "/api/v1/withdrawals", body,
		map[string]string{"Idempotency-Key": req.IdempotencyKey})
	if err != nil {
		return Withdrawal{}, fmt.Errorf("%w: %v", ErrAmbiguous, err)
	}
	var out Withdrawal
	if err := decodeOK(status, data, &out); err != nil {
		return Withdrawal{}, err
	}
	if out.ID == "" {
		return Withdrawal{}, fmt.Errorf("%w: withdrawal response missing id", ErrAmbiguous)
	}
	return out, nil
}

func (c *Client) GetWithdrawal(ctx context.Context, id string) (Withdrawal, error) {
	if strings.TrimSpace(id) == "" {
		return Withdrawal{}, fmt.Errorf("%w: withdrawal id required", ErrValidation)
	}
	status, data, err := c.do(ctx, http.MethodGet, "/api/v1/withdrawals/"+url.PathEscape(id), nil)
	if err != nil {
		return Withdrawal{}, err
	}
	var out Withdrawal
	if err := decodeOK(status, data, &out); err != nil {
		return Withdrawal{}, err
	}
	return out, nil
}

// ListWithdrawals returns the tenant's recent withdrawals (upstream caps
// at 200, newest first). Used to reconcile unknown dispatches by
// external_reference when no upstream id was recorded.
func (c *Client) ListWithdrawals(ctx context.Context) ([]Withdrawal, error) {
	status, data, err := c.do(ctx, http.MethodGet, "/api/v1/withdrawals", nil)
	if err != nil {
		return nil, err
	}
	var out []Withdrawal
	if err := decodeOK(status, data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateSweep requests consolidation to the registered resolver/static
// destination. The request type has no destination field by design.
func (c *Client) CreateSweep(ctx context.Context, req SweepRequest) (Sweep, error) {
	if req.WalletID == "" || req.AssetID == "" || req.IdempotencyKey == "" {
		return Sweep{}, fmt.Errorf("%w: sweep wallet/asset/idempotency-key required", ErrValidation)
	}
	slug, err := CustodyNetworkSlug(c.Env, req.Network)
	if err != nil {
		return Sweep{}, err
	}
	body, _ := json.Marshal(map[string]string{
		"wallet_id": req.WalletID, "network": slug, "asset_id": req.AssetID,
		"external_reference": req.ExternalReference,
	})
	status, data, err := c.doH(ctx, http.MethodPost, "/api/v1/sweeps", body,
		map[string]string{"Idempotency-Key": req.IdempotencyKey})
	if err != nil {
		return Sweep{}, fmt.Errorf("%w: %v", ErrAmbiguous, err)
	}
	var out Sweep
	if err := decodeOK(status, data, &out); err != nil {
		return Sweep{}, err
	}
	if out.ID == "" {
		return Sweep{}, fmt.Errorf("%w: sweep response missing id", ErrAmbiguous)
	}
	return out, nil
}

func (c *Client) GetSweep(ctx context.Context, id string) (Sweep, error) {
	if strings.TrimSpace(id) == "" {
		return Sweep{}, fmt.Errorf("%w: sweep id required", ErrValidation)
	}
	status, data, err := c.do(ctx, http.MethodGet, "/api/v1/sweeps/"+url.PathEscape(id), nil)
	if err != nil {
		return Sweep{}, err
	}
	var out Sweep
	if err := decodeOK(status, data, &out); err != nil {
		return Sweep{}, err
	}
	return out, nil
}

// WalletBalances reads custody-reported balances for one wallet
// (wallets:read scope upstream). Reconciliation input only; never shown
// as a user's spendable exchange balance.
func (c *Client) WalletBalances(ctx context.Context, walletID string) ([]WalletBalance, error) {
	if strings.TrimSpace(walletID) == "" {
		return nil, fmt.Errorf("%w: wallet id required", ErrValidation)
	}
	status, data, err := c.do(ctx, http.MethodGet,
		"/api/v1/wallets/"+url.PathEscape(walletID)+"/balances", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []WalletBalance `json:"items"`
		Total int             `json:"total"`
	}
	if err := decodeOK(status, data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}
