package trading

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReferenceBoundaryAndParsing(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		shouldFail := fail
		mu.Unlock()
		if shouldFail {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/api/v3/ticker/price":
			fmt.Fprint(w, `{"symbol":"ETHUSDT","price":"3000.25"}`)
		case "/api/v3/klines":
			fmt.Fprint(w, `[[1700000000000,"3000","3010","2990","3005","12.5",1700000060000,"37500"]]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	client := NewReferenceClient(srv.URL)
	ctx := context.Background()
	price, err := client.ReferencePrice(ctx, "ETHUSDT")
	if err != nil || price.Price != "3000.25" || price.Source != "external_reference" || price.Stale {
		t.Fatalf("price %+v %v", price, err)
	}
	candles, err := client.ReferenceCandles(ctx, "ETHUSDT", "1m", 5)
	if err != nil || len(candles.Candles) != 1 || candles.Candles[0].Close != "3005" {
		t.Fatalf("candles %+v %v", candles, err)
	}
	// Boundary: only the two permitted GET paths were ever requested.
	mu.Lock()
	for _, p := range paths {
		if p != "GET /api/v3/ticker/price" && p != "GET /api/v3/klines" {
			t.Fatalf("boundary violated: %s", p)
		}
	}
	mu.Unlock()
	for _, bad := range []string{"/api/v3/depth", "/api/v3/trades", "/api/v3/ticker/24hr", "/api/v3/exchangeInfo", "/api/v3/order"} {
		if allowedReferencePath(http.MethodGet, bad) {
			t.Fatalf("path %s must be refused", bad)
		}
		if _, err := client.get(ctx, bad, nil); !errors.Is(err, ErrValidation) {
			t.Fatalf("get %s err %v", bad, err)
		}
	}
	if allowedReferencePath(http.MethodPost, "/api/v3/ticker/price") {
		t.Fatal("POST must be refused")
	}
	// Unverified interval + unknown symbol refused.
	if _, err := client.ReferenceCandles(ctx, "ETHUSDT", "5m", 5); !errors.Is(err, ErrValidation) {
		t.Fatalf("interval err %v", err)
	}
	if _, err := client.ReferencePrice(ctx, "BTCUSDT"); !errors.Is(err, ErrUnknownMarket) {
		t.Fatalf("btc err %v", err)
	}
	// Outage after cache expiry returns stale, clearly marked.
	client.TTL = time.Nanosecond
	time.Sleep(2 * time.Millisecond)
	mu.Lock()
	fail = true
	mu.Unlock()
	stale, err := client.ReferencePrice(ctx, "ETHUSDT")
	if err != nil || !stale.Stale || stale.Price != "3000.25" {
		t.Fatalf("stale %+v %v", stale, err)
	}
	if !strings.Contains(stale.Source, "reference") {
		t.Fatal("source label missing")
	}
}

func TestReferenceMalformedPayloads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "klines") {
			fmt.Fprint(w, `[[1700000000000,"3000","3010"]]`)
			return
		}
		fmt.Fprint(w, `{"symbol":"ETHUSDT","price":"not-a-number"}`)
	}))
	defer srv.Close()
	client := NewReferenceClient(srv.URL)
	if _, err := client.ReferencePrice(context.Background(), "ETHUSDT"); err == nil {
		t.Fatal("malformed price accepted")
	}
	if _, err := client.ReferenceCandles(context.Background(), "ETHUSDT", "1m", 5); err == nil {
		t.Fatal("malformed klines accepted")
	}
}
