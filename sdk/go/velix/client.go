// Package velix is the in-repo Go SDK for the Velix sandbox API.
//
// Sandbox/testnet only: markets, deposits, withdrawals and strategies are
// disabled by default and trade_ready is false. API keys carry read/trade
// scopes only — never withdrawal, key management or security actions.
// Reference prices (Ourbit) are external_reference and never execute.
package velix

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string // optional; read/trade scoped
	HTTP    *http.Client
}

func New(baseURL, apiKey string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey,
		HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// APIError is the Velix error envelope.
type APIError struct {
	Status    int    `json:"-"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("velix: %d %s: %s (request %s)", e.Status, e.Code, e.Message, e.RequestID)
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.APIKey != "" {
		req.Header.Set("X-Velix-Api-Key", c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := &APIError{Status: resp.StatusCode}
		_ = json.Unmarshal(raw, apiErr)
		if apiErr.Code == "" {
			apiErr.Code = "http_error"
			apiErr.Message = strings.TrimSpace(string(raw))
		}
		return apiErr
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Status returns public component states (honest disabled defaults).
func (c *Client) Status(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/public/status", nil, &out)
	return out, err
}

func (c *Client) Markets(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/public/markets", nil, &out)
	return out, err
}

func (c *Client) Ticker(ctx context.Context, symbol string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/public/markets/"+symbol+"/ticker", nil, &out)
	return out, err
}

func (c *Client) Depth(ctx context.Context, symbol string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/public/markets/"+symbol+"/depth", nil, &out)
	return out, err
}

func (c *Client) Trades(ctx context.Context, symbol string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/public/markets/"+symbol+"/trades", nil, &out)
	return out, err
}

// PlaceOrderRequest mirrors POST /api/v1/orders including Phase 8
// advanced fields. Prices/quantities are exact decimal strings.
type PlaceOrderRequest struct {
	Symbol          string `json:"symbol"`
	Side            string `json:"side"`
	Type            string `json:"type"`
	TimeInForce     string `json:"time_in_force,omitempty"`
	Price           string `json:"price,omitempty"`
	Quantity        string `json:"quantity,omitempty"`
	QuoteBudget     string `json:"quote_budget,omitempty"`
	ClientOrderID   string `json:"client_order_id"`
	TriggerPrice    string `json:"trigger_price,omitempty"`
	TrailingBps     int64  `json:"trailing_bps,omitempty"`
	OCOGroup        string `json:"oco_group,omitempty"`
	DisplayQuantity string `json:"display_quantity,omitempty"`
	ExpiresAt       string `json:"expires_at,omitempty"`
}

func (c *Client) PlaceOrder(ctx context.Context, req PlaceOrderRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/orders", req, &out)
	return out, err
}

func (c *Client) Orders(ctx context.Context, symbol string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/orders?symbol="+symbol, nil, &out)
	return out, err
}

func (c *Client) CancelOrder(ctx context.Context, symbol, orderID string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/orders/"+orderID+"/cancel",
		map[string]string{"symbol": symbol}, &out)
	return out, err
}

// CopyLeaders lists approved leaders with actual-fill stats only.
func (c *Client) CopyLeaders(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/public/copy/leaders", nil, &out)
	return out, err
}

// ReferralDashboard returns the caller's referral code/link, masked
// referrals and real commission accrued/paid (read scope).
func (c *Client) ReferralDashboard(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/referral/dashboard", nil, &out)
	return out, err
}

// VerifyReferral reports whether uid (the customer 10-digit public
// UID) is the caller's referral. The
// response is uniform for non-referrals and nonexistent UIDs.
func (c *Client) VerifyReferral(ctx context.Context, uid string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodGet, "/api/v1/referral/verify?uid="+uid, nil, &out)
	return out, err
}

// Staff admin reads/actions below require a staff session (cookie +
// CSRF + step-up where noted), not an API key; they are included so the
// SDK surface matches OpenAPI. CS is denied by RBAC.

// ListAdjustments lists maker-checker adjustments (finance.read),
// optionally filtered by status proposed|approved|rejected.
func (c *Client) ListAdjustments(ctx context.Context, status string) (map[string]any, error) {
	path := "/staff/v1/admin/finance/adjustments"
	if status != "" {
		path += "?status=" + status
	}
	var out map[string]any
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// ListGateEvidence lists launch-gate evidence (launchgate.read),
// optionally filtered by gate_id and status pending|approved|rejected.
func (c *Client) ListGateEvidence(ctx context.Context, gateID, status string) (map[string]any, error) {
	path := "/staff/v1/admin/launch-gates/evidence?gate_id=" + gateID + "&status=" + status
	var out map[string]any
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// RetryWebhookEvent reprocesses one failed/pending custody event via
// canonical re-fetch (admin.webhooks.manage + step-up).
func (c *Client) RetryWebhookEvent(ctx context.Context, eventID string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/staff/v1/admin/webhooks/"+eventID+"/retry", map[string]any{}, &out)
	return out, err
}

// ReleaseQuarantine discards one quarantined altered duplicate with a
// reason (admin.webhooks.manage + step-up); it is never processed.
func (c *Client) ReleaseQuarantine(ctx context.Context, provider, eventID, bodyHash, reason string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/staff/v1/admin/webhooks/quarantine/release",
		map[string]any{"provider": provider, "event_id": eventID, "body_hash": bodyHash, "reason": reason}, &out)
	return out, err
}
