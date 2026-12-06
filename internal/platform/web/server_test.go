package web

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zeroexlive/Velix/internal/config"
)

func testServer(t *testing.T) http.Handler {
	t.Helper()
	cfg, err := config.Load(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))).Handler()
}

func get(t *testing.T, h http.Handler, path string) (int, map[string]any, http.Header) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: invalid JSON %q", path, rec.Body.String())
	}
	return rec.Code, body, rec.Header()
}

func TestHealthReadyLocalesRoutes(t *testing.T) {
	h := testServer(t)
	code, body, hdr := get(t, h, "/healthz")
	if code != 200 || body["status"] != "ok" || hdr.Get("X-Request-Id") == "" {
		t.Fatalf("healthz %d %v", code, body)
	}
	code, body, _ = get(t, h, "/readyz")
	if code != 200 || body["trade_ready"] != false {
		t.Fatalf("readyz must not claim trade readiness: %v", body)
	}
	_, body, _ = get(t, h, "/api/v1/public/locales")
	if locales, ok := body["locales"].([]any); !ok || len(locales) != 9 {
		t.Fatalf("want 9 locales: %v", body)
	}
	_, body, _ = get(t, h, "/api/v1/public/routes")
	if rs, ok := body["routes"].([]any); !ok || len(rs) != 131 {
		t.Fatalf("want 131 routes")
	}
}

func TestErrorEnvelope(t *testing.T) {
	h := testServer(t)
	// Phase 4: /api/v1/orders exists and requires customer auth.
	code, body, _ := get(t, h, "/api/v1/orders")
	if code != http.StatusUnauthorized {
		t.Fatalf("want 401 got %d", code)
	}
	for _, k := range []string{"code", "message", "request_id", "details"} {
		if _, ok := body[k]; !ok {
			t.Errorf("envelope missing %s: %v", k, body)
		}
	}
}
