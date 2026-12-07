package withdrawals_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/withdrawals"
)

func TestFeeEstimateUnavailableByDefaultAndMakerChecker(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// BSC/BNB has no approved policy: unavailable, no invented numbers.
	est, err := f.svc.EstimateFee(ctx, "bsc", "BNB", "1")
	if err != nil || est.Status != "unavailable" || est.Fee != "" || est.Net != "" {
		t.Fatalf("estimate %+v %v", est, err)
	}
	// USDT identity unverified: unavailable even though variant exists.
	est, err = f.svc.EstimateFee(ctx, "tron", "USDT", "100")
	if err != nil || est.Status != "unavailable" {
		t.Fatalf("usdt estimate %+v %v", est, err)
	}
	operator := staff("staff_op", rbac.RoleFinanceOperator)
	approver := staff("staff_ap", rbac.RoleFinanceApprover)
	cs := staff("staff_cs", rbac.RoleCSAgent)
	// CS cannot propose; operator proposes flat+bps with min/max clamp.
	if _, err := f.svc.ProposeFeePolicy(ctx, cs, withdrawals.FeePolicyInput{
		Network: "bsc", AssetID: "BNB", Flat: "0.001"}); !errors.Is(err, withdrawals.ErrForbidden) {
		t.Fatalf("cs propose: %v", err)
	}
	pol, err := f.svc.ProposeFeePolicy(ctx, operator, withdrawals.FeePolicyInput{
		Network: "bsc", AssetID: "BNB", Flat: "0.001", Bps: 100,
		Min: "0.002", Max: "0.01", Reason: "sandbox"})
	if err != nil || pol.Status != "proposed" || pol.Version != 1 {
		t.Fatalf("propose %+v %v", pol, err)
	}
	// Proposed policy does not affect estimates; maker cannot approve.
	est, _ = f.svc.EstimateFee(ctx, "bsc", "BNB", "1")
	if est.Status != "unavailable" {
		t.Fatalf("proposed leaked into estimate %+v", est)
	}
	makerApprover := staff("staff_op", rbac.RoleFinanceOperator, rbac.RoleFinanceApprover)
	if _, err := f.svc.DecideFeePolicy(ctx, makerApprover, pol.ID, true, ""); !errors.Is(err, withdrawals.ErrForbidden) {
		t.Fatalf("maker approve: %v", err)
	}
	if _, err := f.svc.DecideFeePolicy(ctx, approver, pol.ID, true, "ok"); err != nil {
		t.Fatal(err)
	}
	// gross 1: flat 0.001 + 1% = 0.011 -> clamped to max 0.01.
	est, err = f.svc.EstimateFee(ctx, "bsc", "BNB", "1")
	if err != nil || est.Status != "available" || est.Fee != "0.01" || est.Net != "0.99" || est.PolicyVersion != 1 {
		t.Fatalf("clamped estimate %+v %v", est, err)
	}
	// gross 0.05: flat 0.001 + 0.0005 = 0.0015 -> clamped up to min 0.002.
	est, err = f.svc.EstimateFee(ctx, "bsc", "BNB", "0.05")
	if err != nil || est.Fee != "0.002" {
		t.Fatalf("min estimate %+v %v", est, err)
	}
	// New version supersedes on approval.
	pol2, err := f.svc.ProposeFeePolicy(ctx, operator, withdrawals.FeePolicyInput{
		Network: "bsc", AssetID: "BNB", Flat: "0.003"})
	if err != nil || pol2.Version != 2 {
		t.Fatalf("propose v2 %+v %v", pol2, err)
	}
	if _, err := f.svc.DecideFeePolicy(ctx, approver, pol2.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	est, _ = f.svc.EstimateFee(ctx, "bsc", "BNB", "1")
	if est.Fee != "0.003" || est.PolicyVersion != 2 {
		t.Fatalf("v2 estimate %+v", est)
	}
}

func TestRequestRefusesWithoutFeePolicyAndSnapshotsActualVariance(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.allowlist(t)
	// Remove approved policy effect by using a fresh service on same
	// ledger/double without any policy.
	bare := withdrawals.NewService(withdrawals.NewMemoryStore(), f.led, f.svc.Custody, nil,
		[]string{"ethereum:ETH"}, map[string]string{"ethereum": payoutID},
		"whsec_sandbox_0123456789", "sandbox")
	bare.Now = f.svc.Now
	if _, err := bare.AddAddressBookEntry(ctx, uid, "ethereum", "ETH", dest, "", ""); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(25 * time.Hour)
	if _, _, err := bare.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-nofee-1",
	}); !errors.Is(err, withdrawals.ErrDisabled) {
		t.Fatalf("request without fee policy: %v", err)
	}
	// With policy: snapshot recorded; actual fee variance reconciled.
	wd, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ethereum", AssetID: "ETH", Destination: dest,
		GrossDecimal: "0.5", IdempotencyKey: "req-feevar-1",
	})
	if err != nil || wd.FeePolicyVersion != 1 || wd.EstimatedFeeAtomic != "1000000000000000" ||
		wd.FeeReconStatus != "pending" {
		t.Fatalf("snapshot %+v %v", wd, err)
	}
	wd, err = f.svc.Dispatch(ctx, wd.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.double.SetWithdrawalActualFee(wd.CustodyID, "1200000000000000", "ETH")
	f.double.SetWithdrawalStatus(wd.CustodyID, "completed", "0xtxfee")
	wd, err = f.svc.PollWithdrawal(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusCompleted ||
		wd.ActualFeeAtomic != "1200000000000000" ||
		wd.FeeVarianceAtomic != "200000000000000" || wd.FeeReconStatus != "variance" {
		t.Fatalf("actual fee recon %+v %v", wd, err)
	}
}

func TestMemoBoundToAddressBookAndCustodyIntent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Enable TON sandbox variant + custody asset + funds.
	f.svc.Enabled["ton:TON"] = true
	f.svc.PayoutWallets["ton"] = "wal_treasury_ton"
	f.double.SetAssets([]custody.AssetInfo{
		{ID: "asset-eth-sepolia", Network: "ethereum-sepolia", Symbol: "ETH", Decimals: 18, WithdrawalEnabled: true},
		{ID: "asset-ton-testnet", Network: "ton-testnet", Symbol: "TON", Decimals: 9, WithdrawalEnabled: true},
	})
	worker := identity.Principal{ID: "velix-test", Realm: identity.RealmService}
	amt, _ := ledger.ParseAtomic("100000000000") // 100 TON
	if _, _, err := f.led.SandboxCreditJournal(ctx, worker, uid, "TON", amt, "fund-ton-0001"); err != nil {
		t.Fatal(err)
	}
	operator := staff("staff_op", rbac.RoleFinanceOperator)
	approver := staff("staff_ap", rbac.RoleFinanceApprover)
	pol, err := f.svc.ProposeFeePolicy(ctx, operator, withdrawals.FeePolicyInput{
		Network: "ton", AssetID: "TON", Flat: "0.05"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DecideFeePolicy(ctx, approver, pol.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	tonDest := "EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2N"
	// EVM memo refused at address-book add.
	if _, err := f.svc.AddAddressBookEntry(ctx, uid, "ethereum", "ETH", dest, "tag-1", ""); !errors.Is(err, withdrawals.ErrValidation) {
		t.Fatalf("evm memo: %v", err)
	}
	// Bad TON checksum refused.
	if _, err := f.svc.AddAddressBookEntry(ctx, uid, "ton", "TON",
		"EQCD39VS5jcptHL8vMjEXrzGaRcCVYto7HUn4bpAOg8xqB2M", "", ""); !errors.Is(err, withdrawals.ErrValidation) {
		t.Fatalf("ton checksum: %v", err)
	}
	entry, err := f.svc.AddAddressBookEntry(ctx, uid, "ton", "TON", tonDest, "order-123", "exchange")
	if err != nil || entry.Memo != "order-123" || entry.Address != tonDest {
		t.Fatalf("entry %+v %v", entry, err)
	}
	f.now = f.now.Add(25 * time.Hour)
	// Wrong memo does not match the allowlisted identity.
	if _, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ton", AssetID: "TON", Destination: tonDest, Memo: "order-999",
		GrossDecimal: "10", IdempotencyKey: "req-ton-memo-bad",
	}); !errors.Is(err, withdrawals.ErrAllowlist) {
		t.Fatalf("wrong memo: %v", err)
	}
	wd, _, err := f.svc.Request(ctx, uid, withdrawals.RequestInput{
		Network: "ton", AssetID: "TON", Destination: tonDest, Memo: "order-123",
		GrossDecimal: "10", IdempotencyKey: "req-ton-memo-1",
	})
	if err != nil || wd.Memo != "order-123" {
		t.Fatalf("ton request %+v %v", wd, err)
	}
	wd, err = f.svc.Dispatch(ctx, wd.ID)
	if err != nil || wd.Status != withdrawals.StatusDispatched {
		t.Fatalf("ton dispatch %+v %v", wd, err)
	}
	// Custody record echoes the bound memo (double stores payload memo).
	up, err := f.svc.Custody.GetWithdrawal(ctx, wd.CustodyID)
	if err != nil || up.Memo != "order-123" {
		t.Fatalf("custody memo %+v %v", up, err)
	}
}

func TestAddressBookNormalizationEquivalence(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	lower := "0x5aaeb6053f3e94c9b9a09f33669435e7ef1beaed"
	entry, err := f.svc.AddAddressBookEntry(ctx, uid, "ethereum", "ETH", lower, "", "")
	if err != nil || entry.Address != "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed" {
		t.Fatalf("normalized entry %+v %v", entry, err)
	}
	// Re-adding checksummed form returns same entry, cooling unchanged.
	again, err := f.svc.AddAddressBookEntry(ctx, uid, "ethereum", "ETH",
		"0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed", "", "")
	if err != nil || again.ID != entry.ID || !again.UsableAt.Equal(entry.UsableAt) {
		t.Fatalf("re-add %+v %v", again, err)
	}
}
