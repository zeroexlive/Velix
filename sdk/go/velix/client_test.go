package velix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Contract test against a local server speaking the Velix envelope.
func TestClientContract(t *testing.T) {
	var sawKey, sawTrigger string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawKey = r.Header.Get("X-Velix-Api-Key")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/public/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"trade_ready": false,
				"components":  map[string]string{"matching": "disabled", "strategies": "disabled"}})
		case r.URL.Path == "/api/v1/referral/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"is_referral": true, "uid_masked": "vx_abc***wxyz", "status": "referral"})
		case r.URL.Path == "/api/v1/orders" && r.Method == http.MethodPost:
			var body PlaceOrderRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			sawTrigger = body.TriggerPrice
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"order": map[string]any{
				"id": "ord_1", "status": "pending_trigger"}, "replayed": false})
		default:
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "market_disabled", "message": "market disabled",
				"request_id": "req_1", "details": map[string]any{}})
		}
	}))
	defer srv.Close()

	client := New(srv.URL, "test-key")
	status, err := client.Status(context.Background())
	if err != nil || status["trade_ready"] != false {
		t.Fatalf("status %v %v", status, err)
	}
	order, err := client.PlaceOrder(context.Background(), PlaceOrderRequest{
		Symbol: "ETHUSDT", Side: "sell", Type: "limit", TimeInForce: "GTC",
		Price: "2850", Quantity: "0.5", ClientOrderID: "sdk-1", TriggerPrice: "2900"})
	if err != nil {
		t.Fatal(err)
	}
	if sawKey != "test-key" || sawTrigger != "2900" {
		t.Fatalf("headers/body key=%q trigger=%q", sawKey, sawTrigger)
	}
	if order["order"].(map[string]any)["status"] != "pending_trigger" {
		t.Fatalf("order %v", order)
	}
	verify, err := client.VerifyReferral(context.Background(), "vx_referee1")
	if err != nil || verify["is_referral"] != true {
		t.Fatalf("verify referral %v %v", verify, err)
	}
	_, err = client.Ticker(context.Background(), "ETHUSDT")
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.Code != "market_disabled" || !strings.Contains(err.Error(), "req_1") {
		t.Fatalf("api error %v", err)
	}
}
