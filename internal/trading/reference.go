package trading

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
)

// ReferenceClient is the Ourbit reference adapter (v6 boundary): ONLY
// GET /api/v3/ticker/price and GET /api/v3/klines, allowlisted symbols,
// no redirects, bounded responses, exact decimal validation, short cache
// with explicit stale marking. Reference data is labelled
// external_reference and never writes orders/fills/balances/local stats.
type ReferenceClient struct {
	BaseURL string // default https://api.ourbit.com
	HTTP    *http.Client
	TTL     time.Duration
	Now     func() time.Time

	mu    sync.Mutex
	cache map[string]refCacheEntry
}

type refCacheEntry struct {
	price   *ReferencePrice
	candles *ReferenceCandles
	at      time.Time
}

type ReferencePrice struct {
	Symbol     string    `json:"symbol"`
	Price      string    `json:"price"`
	Source     string    `json:"source"` // external_reference
	ReceivedAt time.Time `json:"received_at"`
	Stale      bool      `json:"stale"`
}

type ReferenceCandle struct {
	OpenTimeMs  int64  `json:"open_time_ms"`
	Open        string `json:"open"`
	High        string `json:"high"`
	Low         string `json:"low"`
	Close       string `json:"close"`
	CloseTimeMs int64  `json:"close_time_ms"`
	// Provider volumes are incidental metadata, never local volume; they
	// are validated but not exposed as Velix volume.
}

type ReferenceCandles struct {
	Symbol     string            `json:"symbol"`
	Interval   string            `json:"interval"`
	Source     string            `json:"source"`
	Candles    []ReferenceCandle `json:"candles"`
	ReceivedAt time.Time         `json:"received_at"`
	Stale      bool              `json:"stale"`
}

func NewReferenceClient(baseURL string) *ReferenceClient {
	if baseURL == "" {
		baseURL = "https://api.ourbit.com"
	}
	return &ReferenceClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse // redirects refused by guard below
			},
		},
		TTL:   10 * time.Second,
		Now:   func() time.Time { return time.Now().UTC() },
		cache: map[string]refCacheEntry{},
	}
}

// allowedReferencePath is the outbound boundary: exactly two GET paths.
func allowedReferencePath(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	return path == "/api/v3/ticker/price" || path == "/api/v3/klines"
}

func (c *ReferenceClient) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if !allowedReferencePath(http.MethodGet, path) {
		return nil, fmt.Errorf("%w: reference path %s refused", ErrValidation, path)
	}
	u := c.BaseURL + path + "?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if !allowedReferencePath(req.Method, req.URL.Path) {
		return nil, fmt.Errorf("%w: reference path refused", ErrValidation)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, fmt.Errorf("reference: redirect refused (%d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reference: provider status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func referenceSymbol(marketSymbol string) (string, error) {
	m, ok := lookupMarket(strings.ToUpper(marketSymbol))
	if !ok || m.ReferenceSymbol == "" {
		return "", ErrUnknownMarket
	}
	return m.ReferenceSymbol, nil
}

func validDecimal(s string) bool {
	_, err := assets.ParseDecimal(s, 18)
	return err == nil && s != "0"
}

// ReferencePrice fetches (or returns cached/stale) reference price.
func (c *ReferenceClient) ReferencePrice(ctx context.Context, marketSymbol string) (ReferencePrice, error) {
	symbol, err := referenceSymbol(marketSymbol)
	if err != nil {
		return ReferencePrice{}, err
	}
	key := "price:" + symbol
	c.mu.Lock()
	if entry, ok := c.cache[key]; ok && entry.price != nil && c.Now().Sub(entry.at) < c.TTL {
		out := *entry.price
		c.mu.Unlock()
		return out, nil
	}
	c.mu.Unlock()

	body, err := c.get(ctx, "/api/v3/ticker/price", url.Values{"symbol": {symbol}})
	if err != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if entry, ok := c.cache[key]; ok && entry.price != nil {
			out := *entry.price
			out.Stale = true
			return out, nil
		}
		return ReferencePrice{}, err
	}
	var raw struct {
		Symbol string `json:"symbol"`
		Price  string `json:"price"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return ReferencePrice{}, fmt.Errorf("%w: reference price payload", ErrValidation)
	}
	if raw.Symbol != symbol || !validDecimal(raw.Price) {
		return ReferencePrice{}, fmt.Errorf("%w: reference price symbol/decimal", ErrValidation)
	}
	out := ReferencePrice{Symbol: symbol, Price: raw.Price, Source: "external_reference",
		ReceivedAt: c.Now()}
	c.mu.Lock()
	c.cache[key] = refCacheEntry{price: &out, at: out.ReceivedAt}
	c.mu.Unlock()
	return out, nil
}

// ReferenceCandles fetches reference klines. Only 1m is owner-confirmed;
// other intervals are rejected until smoke-tested per pack contract.
func (c *ReferenceClient) ReferenceCandles(ctx context.Context, marketSymbol, interval string, limit int) (ReferenceCandles, error) {
	symbol, err := referenceSymbol(marketSymbol)
	if err != nil {
		return ReferenceCandles{}, err
	}
	if interval != "1m" {
		return ReferenceCandles{}, fmt.Errorf("%w: reference interval %q not verified (only 1m)", ErrValidation, interval)
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	key := fmt.Sprintf("klines:%s:%s:%d", symbol, interval, limit)
	c.mu.Lock()
	if entry, ok := c.cache[key]; ok && entry.candles != nil && c.Now().Sub(entry.at) < c.TTL {
		out := *entry.candles
		c.mu.Unlock()
		return out, nil
	}
	c.mu.Unlock()

	body, err := c.get(ctx, "/api/v3/klines", url.Values{
		"symbol": {symbol}, "interval": {interval}, "limit": {strconv.Itoa(limit)},
	})
	if err != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if entry, ok := c.cache[key]; ok && entry.candles != nil {
			out := *entry.candles
			out.Stale = true
			return out, nil
		}
		return ReferenceCandles{}, err
	}
	var rows [][]json.RawMessage
	if err := json.Unmarshal(body, &rows); err != nil {
		return ReferenceCandles{}, fmt.Errorf("%w: reference klines payload", ErrValidation)
	}
	out := ReferenceCandles{Symbol: symbol, Interval: interval, Source: "external_reference",
		ReceivedAt: c.Now(), Candles: []ReferenceCandle{}}
	for _, row := range rows {
		if len(row) != 8 {
			return ReferenceCandles{}, fmt.Errorf("%w: reference kline must have 8 fields", ErrValidation)
		}
		var openMs, closeMs int64
		var o, h, l, cl, baseVol, quoteVol string
		parts := []any{&openMs, &o, &h, &l, &cl, &baseVol, &closeMs, &quoteVol}
		for i, p := range parts {
			if err := json.Unmarshal(row[i], p); err != nil {
				return ReferenceCandles{}, fmt.Errorf("%w: reference kline field %d", ErrValidation, i)
			}
		}
		for _, d := range []string{o, h, l, cl} {
			if !validDecimal(d) {
				return ReferenceCandles{}, fmt.Errorf("%w: reference kline decimal", ErrValidation)
			}
		}
		if _, err := assets.ParseDecimal(baseVol, 18); err != nil {
			return ReferenceCandles{}, fmt.Errorf("%w: reference kline volume", ErrValidation)
		}
		if _, err := assets.ParseDecimal(quoteVol, 18); err != nil {
			return ReferenceCandles{}, fmt.Errorf("%w: reference kline volume", ErrValidation)
		}
		if openMs <= 0 || closeMs <= openMs {
			return ReferenceCandles{}, fmt.Errorf("%w: reference kline times", ErrValidation)
		}
		out.Candles = append(out.Candles, ReferenceCandle{
			OpenTimeMs: openMs, Open: o, High: h, Low: l, Close: cl, CloseTimeMs: closeMs,
		})
	}
	c.mu.Lock()
	stored := out
	c.cache[key] = refCacheEntry{candles: &stored, at: out.ReceivedAt}
	c.mu.Unlock()
	return out, nil
}
