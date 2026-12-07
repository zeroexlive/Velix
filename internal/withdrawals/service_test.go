package withdrawals_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/custody/contractdouble"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

const (
	uid      = "vx_customer1"
	dest     = "0x1111111111111111111111111111111111111111"
	payoutID = "wal_treasury_eth"
)

type fixture struct {
	svc    *withdrawals.Service
	led    *ledger.Service
	double *contractdouble.Double
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	double := contractdouble.New("key_test", "sandbox-secret-0123456789", "whsec_sandbox_0123456789")
	srv := httptest.NewServer(double.Handler())
	t.Cleanup(srv.Close)
	double.SetAssets([]custody.AssetInfo{{
		ID: "asset-eth-sepolia", Network: "ethereum-sepolia", Symbol: "ETH",
		Decimals: 18, WithdrawalEnabled: true, DepositEnabled: true,
	}})
	client := custody.NewClient(srv.URL, "key_test", "sandbox-secret-0123456789", "sandbox")
	depStore := deposits.NewMemoryStore()
	svc := withdrawals.NewService(withdrawals.NewMemoryStore(), led, client, depStore,
		[]string{"ethereum:ETH"}, map[string]string{"ethereum": payoutID},
		"whsec_sandbox_0123456789", "sandbox")
	f := &fixture{svc: svc, led: led, double: double, now: time.Now().UTC()}
	// Approved network-fee policy (maker-checker): flat 0.001 ETH.
	pol, err := svc.ProposeFeePolicy(context.Background(),
		staff("staff_op", rbac.RoleFinanceOperator), withdrawals.FeePolicyInput{
			Network: "ethereum", AssetID: "ETH", Flat: "0.001", Reason: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DecideFeePolicy(context.Background(),
		staff("staff_ap", rbac.RoleFinanceApprover), pol.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	svc.Now = func() time.Time { return f.now }
	double.Now = func() time.Time { return f.now }
	client.Now = func() time.Time { return f.now }
	led.Now = func() time.Time { return f.now }
	// Fund the customer with 5 ETH via the gated sandbox credit.
	amt, _ := ledger.ParseAtomic("5000000000000000000")
	worker := identity.Principal{ID: "velix-test", Realm: identity.RealmService}
	if _, _, err := led.SandboxCreditJournal(context.Background(), worker, uid, "ETH", amt, "fund-00000001"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) allowlist(t *testing.T) {
	t.Helper()
	if _, err := f.svc.AddAddressBookEntry(context.Background(), uid, "ethereum", "ETH", dest, "", "main"); err != nil {
		t.Fatal(err)
	}
	// Move past the 24h cooling period.
	f.now = f.now.Add(25 * time.Hour)
}

func (f *fixture) balances(t *testing.T) (avail, hold string) {
	t.Helper()
	bals, err := f.led.UserBalances(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bals {
		if b.AssetID == "ETH" {
			return b.Available.String(), b.Hold.String()
		}
	}
	return "0", "0"
}

func staff(id string, roles ...string) identity.Principal {
	return identity.Principal{ID: id, Realm: identity.RealmStaff, Roles: roles}
}

func TestDisabledByDefaultAndAllowlistCooling(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Not allowlisted yet.
	_, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-00000001",
	})
	if !errors.Is(err, withdrawals.ErrAllowlist) {
		t.Fatalf("allowlist: %v", err)
	}
	// Added but still cooling.
	if _, err := f.svc.AddAddressBookEntry(ctx, uid, "ethereum", "ETH", dest, "", ""); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-00000002",
	})
	if !errors.Is(err, withdrawals.ErrAllowlist) {
		t.Fatalf("cooling: %v", err)
	}
	// Disabled variant (bsc) refuses even with everything else valid.
	_, _, err = f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "bsc", AssetID: "BNB", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-00000003",
	})
	if !errors.Is(err, withdrawals.ErrDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	// Bad address format.
	f.now = f.now.Add(25 * time.Hour)
	_, _, err = f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: "not-an-address",
		GrossDecimal: "0.5", IdempotencyKey: "req-00000004",
	})
	if !errors.Is(err, withdrawals.ErrValidation) {
		t.Fatalf("address: %v", err)
	}
}

func TestHoldDispatchCompleteExactAndIdempotent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.allowlist(t)
	wd, replayed, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-complete-1",
	})
	if err != nil || replayed || wd.Status != withdrawals.StatusHeld {
		t.Fatalf("request %+v %v %v", wd, replayed, err)
	}
	// Gross 0.5, fee 0.001, net 0.499 held exactly.
	avail, hold := f.balances(t)
	if avail != "4500000000000000000" || hold != "500000000000000000" {
		t.Fatalf("balances avail=%s hold=%s", avail, hold)
	}
	// Duplicate request replays; different payload conflicts.
	dup, replayed, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-complete-1",
	})
	if err != nil || !replayed || dup.ID != wd.ID {
		t.Fatalf("dup %+v %v %v", dup, replayed, err)
	}
	if _, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.6", IdempotencyKey: "req-complete-1",
	}); !errors.Is(err, withdrawals.ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	// Dispatch -> upstream approved -> dispatched; complete upstream; poll settles.
	wd, err = f.svc.Dispatch(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusDispatched || wd.CustodyID == "" {
		t.Fatalf("dispatch %+v %v", wd, err)
	}
	f.double.SetWithdrawalStatus(wd.CustodyID, "completed", "0xtxhash")
	wd, err = f.svc.PollWithdrawal(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusCompleted || wd.JournalID == "" {
		t.Fatalf("complete %+v %v", wd, err)
	}
	avail, hold = f.balances(t)
	if avail != "4500000000000000000" || hold != "0" {
		t.Fatalf("after settle avail=%s hold=%s", avail, hold)
	}
	// Trial balance balanced; fee income = 0.001 ETH.
	tb, err := f.led.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range tb {
		if !row.Balanced {
			t.Fatalf("unbalanced %+v", row)
		}
	}
	rows, err := f.svc.Reconcile(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("recon %+v %v", rows, err)
	}
	// Custody control = 5 - 0.499 = 4.501 ETH; no custody totals set on
	// the double wallet yet -> unknown fail-closed... but payout wallet
	// balances default empty, so reported=0 and diff != 0 => break.
	// Set reported to match and re-check ok.
	if rows[0].LedgerCustodyAtomic != "4501000000000000000" {
		t.Fatalf("custody control %s", rows[0].LedgerCustodyAtomic)
	}
	f.double.SetWalletBalances(payoutID, []custody.WalletBalance{{
		AssetID: "asset-eth-sepolia", Symbol: "ETH", Network: "ethereum-sepolia",
		Decimals: 18, Accounts: map[string]string{"customer_available": "4501000000000000000"},
		AvailableAtomic: "4501000000000000000",
	}})
	rows, err = f.svc.Reconcile(ctx)
	if err != nil || rows[0].Status != "ok" || rows[0].WithdrawalsCompletedAtomic != "499000000000000000" {
		t.Fatalf("recon ok %+v %v", rows, err)
	}
	// Poll again: terminal no-op, no double settle.
	wd2, err := f.svc.PollWithdrawal(ctx, wd.ID)
	if err != nil || wd2.Status != withdrawals.StatusCompleted {
		t.Fatalf("repoll %+v %v", wd2, err)
	}
	if _, hold := f.balances(t); hold != "0" {
		t.Fatalf("hold after repoll %s", hold)
	}
}

func TestMakerCheckerReviewApproveReject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.allowlist(t)
	// 2 ETH > review threshold 1 ETH.
	wd, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "2", IdempotencyKey: "req-review-1",
	})
	if err != nil || wd.Status != withdrawals.StatusUnderReview {
		t.Fatalf("request %+v %v", wd, err)
	}
	operator := staff("staff_op", rbac.RoleFinanceOperator)
	approver := staff("staff_ap", rbac.RoleFinanceApprover)
	cs := staff("staff_cs", rbac.RoleCSAgent)
	// Approve before review refused; CS denied everything.
	if _, err := f.svc.Approve(ctx, approver, wd.ID); !errors.Is(err, withdrawals.ErrState) {
		t.Fatalf("approve before review: %v", err)
	}
	if _, err := f.svc.Review(ctx, cs, wd.ID, ""); !errors.Is(err, withdrawals.ErrForbidden) {
		t.Fatalf("cs review: %v", err)
	}
	if _, err := f.svc.Reject(ctx, cs, wd.ID, "no"); !errors.Is(err, withdrawals.ErrForbidden) {
		t.Fatalf("cs reject: %v", err)
	}
	if _, err := f.svc.Review(ctx, operator, wd.ID, "checked"); err != nil {
		t.Fatal(err)
	}
	// Maker cannot approve own review even with approver role added.
	makerApprover := staff("staff_op", rbac.RoleFinanceOperator, rbac.RoleFinanceApprover)
	if _, err := f.svc.Approve(ctx, makerApprover, wd.ID); !errors.Is(err, withdrawals.ErrForbidden) {
		t.Fatalf("maker approve: %v", err)
	}
	wd, err = f.svc.Approve(ctx, approver, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusApproved {
		t.Fatalf("approve %+v %v", wd, err)
	}
	// Reject after approval releases hold exactly once.
	wd, err = f.svc.Reject(ctx, approver, wd.ID, "risk")
	if err != nil || wd.Status != withdrawals.StatusRejected {
		t.Fatalf("reject %+v %v", wd, err)
	}
	avail, hold := f.balances(t)
	if avail != "5000000000000000000" || hold != "0" {
		t.Fatalf("after reject avail=%s hold=%s", avail, hold)
	}
}

func TestDispatchTimeoutUnknownNoDoublePay(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.allowlist(t)
	wd, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-timeout-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.double.TimeoutAfterAcceptNext()
	wd, err = f.svc.Dispatch(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusUnknown {
		t.Fatalf("dispatch timeout %+v %v", wd, err)
	}
	// Hold stays; exactly one upstream withdrawal recorded.
	if _, hold := f.balances(t); hold != "500000000000000000" {
		t.Fatalf("hold must stay, got %s", hold)
	}
	if f.double.WithdrawalCount() != 1 {
		t.Fatalf("upstream count %d", f.double.WithdrawalCount())
	}
	// Cancel refused in unknown state.
	if _, err := f.svc.Cancel(ctx, uid, wd.ID); !errors.Is(err, withdrawals.ErrState) {
		t.Fatalf("cancel unknown: %v", err)
	}
	// Poll reconciles by external_reference; complete + poll settles once.
	wd, err = f.svc.PollWithdrawal(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusDispatched || wd.CustodyID == "" {
		t.Fatalf("poll reconcile %+v %v", wd, err)
	}
	f.double.SetWithdrawalStatus(wd.CustodyID, "completed", "0xtx2")
	// Duplicate webhook deliveries settle exactly once.
	headers, raw := f.double.Webhook("evt_wd_1", "withdrawal.completed",
		map[string]any{"withdrawal_id": wd.CustodyID})
	for i := 0; i < 2; i++ {
		status, err := f.svc.ReceiveWebhook(ctx, headers.Get("X-WaaS-Event-Id"),
			headers.Get("X-WaaS-Event-Type"), headers.Get("WaaS-Signature"), raw)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 && status != "duplicate" {
			t.Fatalf("second delivery status %s", status)
		}
		if _, err := f.svc.ProcessPendingEvents(ctx, 10); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.svc.GetOwn(ctx, uid, wd.ID)
	if err != nil || got.Status != withdrawals.StatusCompleted {
		t.Fatalf("webhook settle %+v %v", got, err)
	}
	if _, hold := f.balances(t); hold != "0" {
		t.Fatalf("hold after webhook settle %s", hold)
	}
	if f.double.WithdrawalCount() != 1 {
		t.Fatalf("double pay: upstream count %d", f.double.WithdrawalCount())
	}
}

func TestDispatchRejectAndVelocityAndFreeze(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.allowlist(t)
	wd, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-reject-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.double.RejectNextWithdrawal()
	wd, err = f.svc.Dispatch(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusFailed {
		t.Fatalf("dispatch reject %+v %v", wd, err)
	}
	avail, hold := f.balances(t)
	if avail != "5000000000000000000" || hold != "0" {
		t.Fatalf("hold released exactly: avail=%s hold=%s", avail, hold)
	}
	// Velocity: daily limit 20 ETH; max single 10. Two 10 ETH requests
	// (second exceeds balance, so use count via smaller policy tweak).
	f.svc.Policies["ETH"] = withdrawals.AssetPolicy{
		Fee: "0.001", Min: "0.01", Max: "10", ReviewAbove: "1",
		DailyLimit: "0.6", MaxPerDayCount: 10,
	}
	if _, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-velocity-1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-velocity-2",
	}); !errors.Is(err, withdrawals.ErrLimit) {
		t.Fatalf("velocity: %v", err)
	}
	// Freeze blocks new requests.
	security := staff("staff_sec", rbac.RoleSecurityAdmin)
	if err := f.svc.SetFreeze(ctx, security, uid, "investigation"); err != nil {
		t.Fatal(err)
	}
	f.svc.Policies["ETH"] = withdrawals.DefaultPolicies()["ETH"]
	if _, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.1", IdempotencyKey: "req-frozen-1",
	}); !errors.Is(err, withdrawals.ErrFrozen) {
		t.Fatalf("frozen: %v", err)
	}
}

func TestReconUnknownAndBreakAndSweep(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// No payout wallet balances reported and custody totals exist (empty
	// wallet) -> reported 0 vs control 5 ETH = break high.
	rows, err := f.svc.Reconcile(ctx)
	if err != nil || len(rows) != 1 || rows[0].Status != "break" || rows[0].Severity != "high" {
		t.Fatalf("break %+v %v", rows, err)
	}
	// Snapshot stores the day.
	snap, err := f.svc.SnapshotDaily(ctx)
	if err != nil || snap.Day == "" || len(snap.Rows) != 1 {
		t.Fatalf("snapshot %+v %v", snap, err)
	}
	// Unknown when custody unreachable: point at unavailable port.
	f.svc.Custody = custody.Unavailable{}
	rows, err = f.svc.Reconcile(ctx)
	if err != nil || rows[0].Status != "unknown" {
		t.Fatalf("unknown %+v %v", rows, err)
	}
	// Treasury disabled read model when nothing enabled.
	disabled := withdrawals.NewService(withdrawals.NewMemoryStore(), f.led,
		custody.Unavailable{}, nil, nil, nil, "", "sandbox")
	if st := disabled.TreasuryStatus(ctx); st["status"] != "disabled" {
		t.Fatalf("treasury disabled %+v", st)
	}
	// Sweep job: no destination, dispatched via double.
	f2 := newFixture(t)
	operator := staff("staff_op", rbac.RoleFinanceOperator)
	job, err := f2.svc.CreateSweepJob(ctx, operator, "wal_deposit_1", "ethereum", "ETH")
	if err != nil || job.Status != "dispatched" || job.CustodyID == "" {
		t.Fatalf("sweep %+v %v", job, err)
	}
	if strings.Contains(job.Reason, "destination") {
		t.Fatalf("sweep reason %s", job.Reason)
	}
	// CS cannot create sweeps.
	if _, err := f2.svc.CreateSweepJob(ctx, staff("cs", rbac.RoleCSAgent),
		"wal_deposit_1", "ethereum", "ETH"); !errors.Is(err, withdrawals.ErrForbidden) {
		t.Fatalf("cs sweep: %v", err)
	}
}
