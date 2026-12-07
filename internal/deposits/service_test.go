package deposits_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/custody/contractdouble"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
)

const (
	uid       = "vx_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	apiSecret = "sandbox-secret-0123456789"
	whSecret  = "whsec_sandbox_0123456789"
)

type fixture struct {
	svc    *deposits.Service
	double *contractdouble.Double
	led    *ledger.Service
	addr   deposits.AddressRecord
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	double := contractdouble.New("key_test", apiSecret, whSecret)
	srv := httptest.NewServer(double.Handler())
	t.Cleanup(srv.Close)
	client := custody.NewClient(srv.URL, "key_test", apiSecret, "sandbox")
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	svc := deposits.NewService(deposits.NewMemoryStore(), led, client,
		[]string{"ethereum:ETH"}, whSecret, "sandbox")
	return &fixture{svc: svc, double: double, led: led}
}

func (f *fixture) provision(t *testing.T) deposits.AddressRecord {
	t.Helper()
	ctx := context.Background()
	// 409 first: provisioning record, no address.
	rec, err := f.svc.RequestAddress(ctx, uid, "ethereum", "ETH")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != deposits.AddressProvisioning || rec.Address != "" {
		t.Fatalf("want provisioning without address, got %+v", rec)
	}
	f.double.SetProvisioned(uid, true)
	// Worker retry after backoff: force due by rewinding clock via new
	// request path (attempts again immediately).
	rec, err = f.svc.RequestAddress(ctx, uid, "ethereum", "ETH")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != deposits.AddressActive || rec.Address == "" || rec.WalletID == "" {
		t.Fatalf("want active address, got %+v", rec)
	}
	f.addr = rec
	return rec
}

func (f *fixture) balance(t *testing.T) string {
	t.Helper()
	bals, err := f.led.UserBalances(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bals {
		if b.AssetID == "ETH" {
			return b.Available.String()
		}
	}
	return "0"
}

func (f *fixture) upstreamDeposit(id, status string, amount string) custody.Deposit {
	return custody.Deposit{
		ID: id, WalletID: f.addr.WalletID, Network: "ethereum-sepolia",
		TxHash: "0xtx" + id, AssetSymbol: "ETH", AmountAtomic: amount,
		ToAddress: f.addr.Address, Status: status,
		Confirmations: 12, ConfirmationsRequired: 12,
	}
}

func TestProvisioningDisabledAndUnsupported(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.RequestAddress(ctx, uid, "bsc", "BNB"); !errors.Is(err, deposits.ErrDisabled) {
		t.Fatalf("disabled variant: %v", err)
	}
	// USDT enabled by policy still refused: contract identity unverified.
	f.svc.Enabled["ethereum:USDT"] = true
	if _, err := f.svc.RequestAddress(ctx, uid, "ethereum", "USDT"); !errors.Is(err, deposits.ErrUnsupported) {
		t.Fatalf("unverified USDT: %v", err)
	}
}

func TestWebhookCreditExactlyOnceAndDuplicate(t *testing.T) {
	f := newFixture(t)
	f.provision(t)
	ctx := context.Background()
	f.double.AddDeposit(f.upstreamDeposit("dep1", "credited", "1000"))

	headers, body := f.double.Webhook("evt1", "deposit.credited", map[string]any{
		"deposit_id": "dep1", "wallet_id": f.addr.WalletID,
		"network": "ethereum-sepolia", "asset": "ETH", "amount": "1000",
		"tx_hash": "0xtxdep1",
	})
	status, err := f.svc.ReceiveWebhook(ctx, headers.Get("X-WaaS-Event-Id"),
		headers.Get("X-WaaS-Event-Type"), headers.Get("WaaS-Signature"), body)
	if err != nil || status != "accepted" {
		t.Fatalf("receive %s %v", status, err)
	}
	if f.balance(t) != "0" {
		t.Fatal("no credit before async processing/re-fetch")
	}
	if _, err := f.svc.ProcessPendingEvents(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "1000" {
		t.Fatalf("balance %s", f.balance(t))
	}
	// Duplicate identical delivery: ack duplicate, no double credit.
	status, err = f.svc.ReceiveWebhook(ctx, "evt1", "deposit.credited",
		headers.Get("WaaS-Signature"), body)
	if err != nil || status != "duplicate" {
		t.Fatalf("duplicate %s %v", status, err)
	}
	// Second event id for same deposit + polling: still exactly once.
	h2, b2 := f.double.Webhook("evt2", "deposit.credited", map[string]any{
		"deposit_id": "dep1", "wallet_id": f.addr.WalletID,
	})
	if _, err := f.svc.ReceiveWebhook(ctx, "evt2", "deposit.credited",
		h2.Get("WaaS-Signature"), b2); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessPendingEvents(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PollAll(ctx); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "1000" {
		t.Fatalf("double credit: balance %s", f.balance(t))
	}
	// Altered duplicate (same id, different body, validly signed) quarantines.
	h3, b3 := f.double.Webhook("evt1", "deposit.credited", map[string]any{
		"deposit_id": "dep_evil", "wallet_id": f.addr.WalletID,
	})
	if _, err := f.svc.ReceiveWebhook(ctx, "evt1", "deposit.credited",
		h3.Get("WaaS-Signature"), b3); !errors.Is(err, ledger.ErrInboxAltered) {
		t.Fatalf("altered duplicate: %v", err)
	}
	// Bad signature and stale timestamp rejected.
	if _, err := f.svc.ReceiveWebhook(ctx, "evt9", "deposit.credited",
		"t=1,v1=deadbeef", body); err == nil {
		t.Fatal("bad signature must fail")
	}
	stale := custody.SignWebhook(whSecret, time.Now().Add(-time.Hour).Unix(), body)
	if _, err := f.svc.ReceiveWebhook(ctx, "evt10", "deposit.credited", stale, body); err == nil {
		t.Fatal("stale webhook must fail")
	}
	// Header/body mismatch rejected.
	h4, b4 := f.double.Webhook("evt11", "deposit.credited", map[string]any{})
	if _, err := f.svc.ReceiveWebhook(ctx, "evt_other", "deposit.credited",
		h4.Get("WaaS-Signature"), b4); err == nil {
		t.Fatal("id mismatch must fail")
	}
}

func TestPollingCatchUpHeldConfirmingUnsupported(t *testing.T) {
	f := newFixture(t)
	f.provision(t)
	ctx := context.Background()
	pending := f.upstreamDeposit("dep_p", "pending", "500")
	pending.Confirmations = 3
	f.double.AddDeposit(pending)
	held := f.upstreamDeposit("dep_h", "credited", "700")
	held.Held = true
	f.double.AddDeposit(held)
	wrongDest := f.upstreamDeposit("dep_w", "credited", "900")
	wrongDest.ToAddress = "sandbox_someone_else"
	f.double.AddDeposit(wrongDest)
	usdt := f.upstreamDeposit("dep_u", "credited", "900")
	usdt.AssetSymbol = "USDT"
	usdt.ContractOrMintAddress = "0xwhatever"
	f.double.AddDeposit(usdt)

	if _, err := f.svc.PollAll(ctx); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "0" {
		t.Fatalf("nothing creditable, balance %s", f.balance(t))
	}
	list, err := f.svc.ListDeposits(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]deposits.DepositStatus{}
	for _, d := range list {
		byID[d.CustodyDepositID] = d.Status
	}
	if byID["dep_p"] != deposits.DepositConfirming || byID["dep_h"] != deposits.DepositHeld ||
		byID["dep_w"] != deposits.DepositUnsupported || byID["dep_u"] != deposits.DepositUnsupported {
		t.Fatalf("statuses %v", byID)
	}
	// Confirmations complete upstream; polling credits exactly once.
	pending.Status, pending.Confirmations = "credited", 12
	f.double.AddDeposit(pending)
	if _, err := f.svc.PollAll(ctx); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "500" {
		t.Fatalf("balance %s", f.balance(t))
	}
}

func TestReversalWithDeficitAndFreeze(t *testing.T) {
	f := newFixture(t)
	f.provision(t)
	ctx := context.Background()
	f.double.AddDeposit(f.upstreamDeposit("dep_r", "credited", "1000"))
	if _, err := f.svc.PollAll(ctx); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "1000" {
		t.Fatalf("balance %s", f.balance(t))
	}
	// Spend most of it (transfer to another user via service principal).
	other := "vx_cccccccccccccccccccccccccccccccc"
	if _, _, err := f.led.Transfer(ctx, worker(), uid, other, "ETH",
		ledger.FromInt(800), ledger.Zero(), "spend-key-1"); err != nil {
		t.Fatal(err)
	}
	// Reorg: reversal debits remaining 200 + 800 deficit, freeze flagged.
	f.double.AddDeposit(f.upstreamDeposit("dep_r", "reorged_out", "1000"))
	if _, err := f.svc.PollAll(ctx); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "0" {
		t.Fatalf("balance after reversal %s", f.balance(t))
	}
	d, err := f.svc.GetDeposit(ctx, uid, "dep_r")
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != deposits.DepositReversed || !d.FreezeRequired || d.ReversalJournalID == "" {
		t.Fatalf("reversed deposit %+v", d)
	}
	// Reversal exactly once.
	if _, err := f.svc.PollAll(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := f.led.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if !r.Balanced {
			t.Fatalf("trial balance unbalanced %+v", r)
		}
	}
}

func worker() identity.Principal {
	return identity.Principal{ID: "test-worker", Realm: identity.RealmService}
}

func TestRetryFailedEventExactlyOnce(t *testing.T) {
	f := newFixture(t)
	f.provision(t)
	ctx := context.Background()
	// Event arrives before canonical deposit exists upstream: fails.
	h, b := f.double.Webhook("evt-retry", "deposit.credited", map[string]any{
		"deposit_id": "dep-retry", "wallet_id": f.addr.WalletID,
	})
	if _, err := f.svc.ReceiveWebhook(ctx, "evt-retry", "deposit.credited",
		h.Get("WaaS-Signature"), b); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ProcessPendingEvents(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if f.balance(t) != "0" {
		t.Fatalf("failed event must not credit: %s", f.balance(t))
	}
	// Canonical deposit appears; operator retry credits exactly once.
	f.double.AddDeposit(f.upstreamDeposit("dep-retry", "credited", "500"))
	ev, err := f.svc.RetryEvent(ctx, "evt-retry")
	if err != nil || ev.Status != "processed" || ev.Body != nil {
		t.Fatalf("retry %+v %v", ev, err)
	}
	if f.balance(t) != "500" {
		t.Fatalf("balance after retry %s", f.balance(t))
	}
	if _, err := f.svc.RetryEvent(ctx, "evt-retry"); !errors.Is(err, deposits.ErrState) {
		t.Fatalf("processed retry must conflict: %v", err)
	}
	if _, err := f.svc.RetryEvent(ctx, "evt-missing"); !errors.Is(err, deposits.ErrNotFound) {
		t.Fatalf("missing retry: %v", err)
	}
	if f.balance(t) != "500" {
		t.Fatalf("double credit via retry: %s", f.balance(t))
	}
}
