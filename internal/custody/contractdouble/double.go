// Package contractdouble is an in-process fake Custodium server for tests
// and sandbox contract verification ONLY. It implements the pinned
// routes/HMAC/webhook signing shapes; it is never imported by cmd/api and
// must not be shipped as a production custody path. Addresses and deposits
// here are synthetic fixtures.
package contractdouble

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/custody"
)

type Double struct {
	APIKeyID      string
	APISecret     string
	WebhookSecret string
	Now           func() time.Time

	mu           sync.Mutex
	provisioned  map[string]bool // uid -> provisioned
	wallets      map[string]custody.Wallet
	byUID        map[string]string
	addresses    map[string]custody.Address // uid|slug
	deposits     map[string][]custody.Deposit
	assets       []custody.AssetInfo
	healthDown   bool
	failNextGETs int
	Requests     []string // method + path, for assertions (no secrets)
}

func New(apiKeyID, apiSecret, webhookSecret string) *Double {
	return &Double{
		APIKeyID: apiKeyID, APISecret: apiSecret, WebhookSecret: webhookSecret,
		Now:         func() time.Time { return time.Now().UTC() },
		provisioned: map[string]bool{}, wallets: map[string]custody.Wallet{},
		byUID: map[string]string{}, addresses: map[string]custody.Address{},
		deposits: map[string][]custody.Deposit{},
	}
}

// SetProvisioned controls the 409 provisioning behaviour per UID.
func (d *Double) SetProvisioned(uid string, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.provisioned[uid] = ok
}

func (d *Double) SetHealthDown(down bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.healthDown = down
}

func (d *Double) FailNextGETs(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failNextGETs = n
}

func (d *Double) SetAssets(assets []custody.AssetInfo) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.assets = assets
}

// AddDeposit inserts/replaces a canonical deposit for a wallet (test
// fixture; status transitions simulate confirmations and reorgs).
func (d *Double) AddDeposit(dep custody.Deposit) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := d.deposits[dep.WalletID]
	for i := range list {
		if list[i].ID == dep.ID {
			list[i] = dep
			d.deposits[dep.WalletID] = list
			return
		}
	}
	d.deposits[dep.WalletID] = append(list, dep)
}

// WalletIDFor returns the synthetic wallet id for a UID once created.
func (d *Double) WalletIDFor(uid string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.byUID[uid]
}

// Webhook builds a signed deposit.credited delivery (headers + body) the
// way Custodium emits it: compact JSON {id,type,created_at,data}.
func (d *Double) Webhook(eventID, eventType string, data map[string]any) (http.Header, []byte) {
	body, _ := json.Marshal(map[string]any{
		"id": eventID, "type": eventType,
		"created_at": d.Now().Format(time.RFC3339), "data": data,
	})
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("X-WaaS-Event-Id", eventID)
	h.Set("X-WaaS-Event-Type", eventType)
	h.Set("WaaS-Signature", custody.SignWebhook(d.WebhookSecret, d.Now().Unix(), body))
	return h, body
}

func (d *Double) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		down := d.healthDown
		d.mu.Unlock()
		if down {
			writeJSON(w, 503, map[string]any{"detail": "down"})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/deposit-addresses", d.auth(d.createDepositAddress))
	mux.HandleFunc("GET /api/v1/wallets/{id}", d.auth(d.getWallet))
	mux.HandleFunc("GET /api/v1/wallets/{id}/deposits", d.auth(d.listDeposits))
	mux.HandleFunc("GET /api/v1/transactions/lookup", d.auth(d.lookup))
	mux.HandleFunc("GET /api/v1/assets", d.auth(d.listAssets))
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// auth verifies the machine HMAC exactly like Custodium: key id, timestamp
// window (300s), signature over method/path+query/timestamp/nonce/body.
func (d *Double) auth(next func(http.ResponseWriter, *http.Request, []byte)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		d.mu.Lock()
		d.Requests = append(d.Requests, r.Method+" "+r.URL.RequestURI())
		fail := r.Method == http.MethodGet && d.failNextGETs > 0
		if fail {
			d.failNextGETs--
		}
		d.mu.Unlock()
		if fail {
			// Transport-style failure: hijack-close is complex; a 503 with
			// no retry semantics still exercises client error handling.
			writeJSON(w, 503, map[string]any{"detail": "temporarily unavailable"})
			return
		}
		if r.Header.Get("X-Api-Key-Id") != d.APIKeyID {
			writeJSON(w, 401, map[string]any{"detail": "unknown api key"})
			return
		}
		ts := r.Header.Get("X-Timestamp")
		var tsNum int64
		if _, err := fmt.Sscan(ts, &tsNum); err != nil {
			writeJSON(w, 401, map[string]any{"detail": "bad timestamp"})
			return
		}
		skew := d.Now().Unix() - tsNum
		if skew < 0 {
			skew = -skew
		}
		if skew > 300 {
			writeJSON(w, 401, map[string]any{"detail": "timestamp outside window"})
			return
		}
		if !custody.VerifyRequestSignature(d.APISecret, r.Header.Get("X-Signature"),
			r.Method, r.URL.RequestURI(), ts, r.Header.Get("X-Nonce"), body) {
			writeJSON(w, 401, map[string]any{"detail": "bad signature"})
			return
		}
		next(w, r, body)
	}
}

func (d *Double) createDepositAddress(w http.ResponseWriter, r *http.Request, body []byte) {
	var in struct {
		ExternalCustomerID string `json:"external_customer_id"`
		Network            string `json:"network"`
	}
	if json.Unmarshal(body, &in) != nil || in.ExternalCustomerID == "" || in.Network == "" {
		writeJSON(w, 422, map[string]any{"detail": "external_customer_id and network required"})
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	walletID, ok := d.byUID[in.ExternalCustomerID]
	if !ok {
		walletID = "wal_" + strings.TrimPrefix(in.ExternalCustomerID, "vx_")
		if len(walletID) > 24 {
			walletID = walletID[:24]
		}
		d.byUID[in.ExternalCustomerID] = walletID
		d.wallets[walletID] = custody.Wallet{
			ID: walletID, ExternalCustomerID: in.ExternalCustomerID,
			Status: "provisioning", Label: "Customer " + in.ExternalCustomerID,
		}
	}
	key := in.ExternalCustomerID + "|" + in.Network
	if addr, ok := d.addresses[key]; ok {
		addr.Created = false
		writeJSON(w, 200, addr)
		return
	}
	if !d.provisioned[in.ExternalCustomerID] {
		writeJSON(w, 409, map[string]any{"detail": fmt.Sprintf(
			"wallet %s for this UID is not provisioned yet", walletID)})
		return
	}
	wallet := d.wallets[walletID]
	wallet.Status = "active"
	d.wallets[walletID] = wallet
	addr := custody.Address{
		ID: "addr_" + walletID + "_" + in.Network, WalletID: walletID,
		Network: in.Network, Status: "active", WalletStatus: "active", Created: true,
		Address: "sandbox_" + in.Network + "_" + walletID,
	}
	d.addresses[key] = addr
	writeJSON(w, 201, addr)
}

func (d *Double) getWallet(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	wallet, ok := d.wallets[r.PathValue("id")]
	if !ok {
		writeJSON(w, 404, map[string]any{"detail": "Wallet not found"})
		return
	}
	writeJSON(w, 200, wallet)
}

func (d *Double) listDeposits(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := d.wallets[id]; !ok {
		writeJSON(w, 404, map[string]any{"detail": "Wallet not found"})
		return
	}
	list := append([]custody.Deposit(nil), d.deposits[id]...)
	sort.Slice(list, func(i, j int) bool { return list[i].ID > list[j].ID })
	if list == nil {
		list = []custody.Deposit{}
	}
	writeJSON(w, 200, map[string]any{"deposits": list})
}

func (d *Double) lookup(w http.ResponseWriter, r *http.Request, _ []byte) {
	network, hash := r.URL.Query().Get("network"), r.URL.Query().Get("hash")
	d.mu.Lock()
	defer d.mu.Unlock()
	for walletID, list := range d.deposits {
		for _, dep := range list {
			if dep.Network == network && dep.TxHash == hash {
				writeJSON(w, 200, map[string]any{
					"network": network, "hash": hash,
					"tenant_record": map[string]any{
						"type": "deposit", "transaction_id": dep.ID,
						"wallet_id": walletID, "status": dep.Status, "held": dep.Held,
					},
				})
				return
			}
		}
	}
	writeJSON(w, 404, map[string]any{"detail": "transaction_not_found"})
}

func (d *Double) listAssets(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	network := r.URL.Query().Get("network")
	var items []custody.AssetInfo
	for _, a := range d.assets {
		if network == "" || a.Network == network {
			items = append(items, a)
		}
	}
	if items == nil {
		items = []custody.AssetInfo{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": len(items)})
}
