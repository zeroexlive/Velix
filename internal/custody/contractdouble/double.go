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
	// Phase 5 payout fixtures.
	withdrawals   map[string]custody.Withdrawal // custody id
	wdByIdem      map[string]string             // idempotency key -> custody id
	wdSeq         int
	wdNextStatus  string // status assigned to next created withdrawal
	wdTimeoutNext bool   // accept then drop response (ambiguous dispatch)
	wdRejectNext  bool   // 422 pre-broadcast rejection
	sweeps        map[string]custody.Sweep
	swByIdem      map[string]string
	swSeq         int
	balances      map[string][]custody.WalletBalance // wallet id
	WithdrawCalls int                                // POST /withdrawals count (double-pay assertions)
	Requests      []string                           // method + path, for assertions (no secrets)
}

func New(apiKeyID, apiSecret, webhookSecret string) *Double {
	return &Double{
		APIKeyID: apiKeyID, APISecret: apiSecret, WebhookSecret: webhookSecret,
		Now:         func() time.Time { return time.Now().UTC() },
		provisioned: map[string]bool{}, wallets: map[string]custody.Wallet{},
		byUID: map[string]string{}, addresses: map[string]custody.Address{},
		deposits:    map[string][]custody.Deposit{},
		withdrawals: map[string]custody.Withdrawal{}, wdByIdem: map[string]string{},
		sweeps: map[string]custody.Sweep{}, swByIdem: map[string]string{},
		balances: map[string][]custody.WalletBalance{},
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
	mux.HandleFunc("POST /api/v1/withdrawals", d.auth(d.createWithdrawal))
	mux.HandleFunc("GET /api/v1/withdrawals", d.auth(d.listWithdrawals))
	mux.HandleFunc("GET /api/v1/withdrawals/{id}", d.auth(d.getWithdrawal))
	mux.HandleFunc("POST /api/v1/sweeps", d.auth(d.createSweep))
	mux.HandleFunc("GET /api/v1/sweeps/{id}", d.auth(d.getSweep))
	mux.HandleFunc("GET /api/v1/wallets/{id}/balances", d.auth(d.walletBalances))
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
		Address: sandboxAddress(in.Network),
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

// --- Phase 5 payout fixtures ---

// SetNextWithdrawalStatus sets the status the next created withdrawal
// carries (default "approved", i.e. accepted for signing upstream).
func (d *Double) SetNextWithdrawalStatus(status string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.wdNextStatus = status
}

// TimeoutAfterAcceptNext makes the next withdrawal POST record the
// withdrawal upstream, then drop the connection without a response:
// the classic ambiguous dispatch. The record remains findable by
// external_reference / idempotency replay.
func (d *Double) TimeoutAfterAcceptNext() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.wdTimeoutNext = true
}

// RejectNextWithdrawal makes the next withdrawal POST fail 422
// (authoritative pre-broadcast rejection; nothing recorded).
func (d *Double) RejectNextWithdrawal() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.wdRejectNext = true
}

// SetWithdrawalStatus transitions a recorded withdrawal (polling/webhook
// fixture: signing -> broadcast -> completed/failed).
func (d *Double) SetWithdrawalStatus(id, status, txHash string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if wd, ok := d.withdrawals[id]; ok {
		wd.Status = status
		if txHash != "" {
			wd.ChainTxHash = txHash
		}
		d.withdrawals[id] = wd
	}
}

// WithdrawalCount reports distinct recorded withdrawals.
func (d *Double) WithdrawalCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.withdrawals)
}

// SetWalletBalances sets custody-reported balances for a wallet.
func (d *Double) SetWalletBalances(walletID string, balances []custody.WalletBalance) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.balances[walletID] = balances
}

func (d *Double) createWithdrawal(w http.ResponseWriter, r *http.Request, body []byte) {
	var in struct {
		WalletID           string `json:"wallet_id"`
		Network            string `json:"network"`
		AssetID            string `json:"asset_id"`
		DestinationAddress string `json:"destination_address"`
		Memo               string `json:"memo"`
		Amount             string `json:"amount"`
		ExternalReference  string `json:"external_reference"`
	}
	idem := r.Header.Get("Idempotency-Key")
	if json.Unmarshal(body, &in) != nil || in.WalletID == "" || in.AssetID == "" ||
		in.DestinationAddress == "" || in.Amount == "" || idem == "" {
		writeJSON(w, 422, map[string]any{"detail": "wallet_id, asset_id, destination_address, amount and Idempotency-Key required"})
		return
	}
	d.mu.Lock()
	d.WithdrawCalls++
	if existingID, ok := d.wdByIdem[idem]; ok {
		existing := d.withdrawals[existingID]
		d.mu.Unlock()
		if existing.DestinationAddress != in.DestinationAddress ||
			existing.AmountAtomic != in.Amount || existing.WalletID != in.WalletID || existing.Memo != in.Memo {
			writeJSON(w, 409, map[string]any{"detail": "idempotency_conflict"})
			return
		}
		writeJSON(w, 201, existing) // replay: no duplicate payout
		return
	}
	if d.wdRejectNext {
		d.wdRejectNext = false
		d.mu.Unlock()
		writeJSON(w, 422, map[string]any{"detail": "destination rejected by policy"})
		return
	}
	d.wdSeq++
	status := d.wdNextStatus
	if status == "" {
		status = "approved"
	}
	d.wdNextStatus = ""
	symbol := ""
	for _, a := range d.assets {
		if a.ID == in.AssetID {
			symbol = a.Symbol
		}
	}
	wd := custody.Withdrawal{
		ID: fmt.Sprintf("cwd_%d", d.wdSeq), WalletID: in.WalletID,
		Network: in.Network, AssetSymbol: symbol, AssetID: in.AssetID,
		DestinationAddress: in.DestinationAddress, Memo: in.Memo, AmountAtomic: in.Amount,
		Status: status, ExternalReference: in.ExternalReference,
		CreatedAt: d.Now().Format(time.RFC3339),
	}
	d.withdrawals[wd.ID] = wd
	d.wdByIdem[idem] = wd.ID
	timeout := d.wdTimeoutNext
	d.wdTimeoutNext = false
	d.mu.Unlock()
	if timeout {
		// Accepted upstream, response lost mid-body: write a partial
		// response then close, so the client cannot transparently retry.
		if hj, ok := w.(http.Hijacker); ok {
			if conn, buf, err := hj.Hijack(); err == nil {
				_, _ = buf.WriteString("HTTP/1.1 201 Created\r\nContent-Type: application/json\r\nContent-Length: 200\r\n\r\n{\"id\":\"")
				_ = buf.Flush()
				_ = conn.Close()
				return
			}
		}
		writeJSON(w, 503, map[string]any{"detail": "response lost after accept"})
		return
	}
	writeJSON(w, 201, wd)
}

func (d *Double) listWithdrawals(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]custody.Withdrawal, 0, len(d.withdrawals))
	for _, wd := range d.withdrawals {
		out = append(out, wd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	writeJSON(w, 200, out)
}

func (d *Double) getWithdrawal(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	wd, ok := d.withdrawals[r.PathValue("id")]
	if !ok {
		writeJSON(w, 404, map[string]any{"detail": "withdrawal not found"})
		return
	}
	writeJSON(w, 200, wd)
}

func (d *Double) createSweep(w http.ResponseWriter, r *http.Request, body []byte) {
	var raw map[string]any
	if json.Unmarshal(body, &raw) != nil {
		writeJSON(w, 422, map[string]any{"detail": "invalid body"})
		return
	}
	// Resolver discipline: any destination field is rejected, exactly
	// like Custodium (422 destination_not_allowed).
	for _, field := range []string{"destination_address", "destination_endpoint_url", "destination"} {
		if _, present := raw[field]; present {
			writeJSON(w, 422, map[string]any{"detail": "destination_not_allowed"})
			return
		}
	}
	walletID, _ := raw["wallet_id"].(string)
	network, _ := raw["network"].(string)
	assetID, _ := raw["asset_id"].(string)
	extRef, _ := raw["external_reference"].(string)
	idem := r.Header.Get("Idempotency-Key")
	if walletID == "" || assetID == "" || idem == "" {
		writeJSON(w, 422, map[string]any{"detail": "wallet_id, asset_id and Idempotency-Key required"})
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if existingID, ok := d.swByIdem[idem]; ok {
		writeJSON(w, 201, d.sweeps[existingID])
		return
	}
	d.swSeq++
	symbol := ""
	for _, a := range d.assets {
		if a.ID == assetID {
			symbol = a.Symbol
		}
	}
	sw := custody.Sweep{
		ID: fmt.Sprintf("csw_%d", d.swSeq), WalletID: walletID, Network: network,
		AssetSymbol: symbol, Status: "pending", ExternalReference: extRef,
		CreatedAt: d.Now().Format(time.RFC3339),
	}
	d.sweeps[sw.ID] = sw
	d.swByIdem[idem] = sw.ID
	writeJSON(w, 201, sw)
}

func (d *Double) getSweep(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	sw, ok := d.sweeps[r.PathValue("id")]
	if !ok {
		writeJSON(w, 404, map[string]any{"detail": "sweep not found"})
		return
	}
	writeJSON(w, 200, sw)
}

func (d *Double) walletBalances(w http.ResponseWriter, r *http.Request, _ []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	items := d.balances[r.PathValue("id")]
	if items == nil {
		items = []custody.WalletBalance{}
	}
	writeJSON(w, 200, map[string]any{"wallet_id": r.PathValue("id"), "items": items, "total": len(items)})
}

// sandboxAddress returns a checksum-valid synthetic address per network
// slug so deposit-address validation exercises the real validators.
func sandboxAddress(slug string) string {
	switch {
	case strings.HasPrefix(slug, "ethereum"), strings.HasPrefix(slug, "bsc"):
		return "0x1111111111111111111111111111111111111111"
	case strings.HasPrefix(slug, "tron"):
		return "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"
	case strings.HasPrefix(slug, "solana"):
		return "11111111111111111111111111111111"
	case strings.HasPrefix(slug, "ton"):
		return "EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2N"
	}
	return "sandbox_" + slug
}

// SetWithdrawalActualFee sets the Custodium-reported actual fee
// (network-precision atomic) + fee asset on a recorded withdrawal.
func (d *Double) SetWithdrawalActualFee(id, actualFeeAtomic, feeAsset string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if wd, ok := d.withdrawals[id]; ok {
		wd.ActualFeeAtomic, wd.FeeAssetSymbol = actualFeeAtomic, feeAsset
		d.withdrawals[id] = wd
	}
}
