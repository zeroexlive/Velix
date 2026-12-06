package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

var (
	svcActor = identity.Principal{ID: "svc_ledger", Realm: identity.RealmService}
	maker    = identity.Principal{ID: "vx_maker", Realm: identity.RealmStaff, Roles: []string{rbac.RoleFinanceOperator}}
	checker  = identity.Principal{ID: "vx_checker", Realm: identity.RealmStaff, Roles: []string{rbac.RoleFinanceApprover}}
	csAgent  = identity.Principal{ID: "vx_cs", Realm: identity.RealmStaff, Roles: []string{rbac.RoleCSAgent}}
)

const (
	uidA = "vx_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	uidB = "vx_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	uidC = "vx_cccccccccccccccccccccccccccccccc"
)

func testService() *Service { return NewService(NewMemoryStore(), true) }

func mustCredit(t *testing.T, s *Service, uid, asset string, amt int64, key string) {
	t.Helper()
	if _, _, err := s.SandboxCreditJournal(context.Background(), svcActor, uid, asset, FromInt(amt), key); err != nil {
		t.Fatal(err)
	}
}

func balanceOf(t *testing.T, s *Service, uid, asset string) UserBalance {
	t.Helper()
	bs, err := s.UserBalances(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		if b.AssetID == asset {
			return b
		}
	}
	return UserBalance{AssetID: asset, Available: Zero(), Hold: Zero()}
}

func assertConservation(t *testing.T, s *Service) {
	t.Helper()
	rows, err := s.TrialBalance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if !r.Balanced {
			t.Fatalf("trial balance unbalanced: %+v", r)
		}
	}
	rec, err := s.Reconciliation(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rec {
		if !r.InternalUnexplained.IsZero() {
			t.Fatalf("reconciliation unexplained: %+v", r)
		}
		if r.Status != "unknown" {
			t.Fatalf("missing external custody must be unknown, got %+v", r)
		}
	}
}

func TestSandboxCreditGateAndIdempotency(t *testing.T) {
	ctx := context.Background()
	off := NewService(NewMemoryStore(), false)
	if _, _, err := off.SandboxCreditJournal(ctx, svcActor, uidA, "USDT", FromInt(100), "credit-key-1"); !errors.Is(err, ErrSandboxOnly) {
		t.Fatalf("gate: %v", err)
	}
	s := testService()
	customer := identity.Principal{ID: uidA, Realm: identity.RealmCustomer, Roles: []string{rbac.RoleCustomer}}
	if _, _, err := s.SandboxCreditJournal(ctx, customer, uidA, "USDT", FromInt(100), "credit-key-1"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("customer actor: %v", err)
	}
	j1, replayed, err := s.SandboxCreditJournal(ctx, svcActor, uidA, "USDT", FromInt(100), "credit-key-1")
	if err != nil || replayed {
		t.Fatalf("credit %v replayed=%v", err, replayed)
	}
	j2, replayed, err := s.SandboxCreditJournal(ctx, svcActor, uidA, "USDT", FromInt(100), "credit-key-1")
	if err != nil || !replayed || j2.ID != j1.ID {
		t.Fatalf("replay %v %v %s vs %s", err, replayed, j2.ID, j1.ID)
	}
	if _, _, err := s.SandboxCreditJournal(ctx, svcActor, uidA, "USDT", FromInt(101), "credit-key-1"); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("payload conflict: %v", err)
	}
	if got := balanceOf(t, s, uidA, "USDT").Available.String(); got != "100" {
		t.Fatalf("balance %s", got)
	}
	assertConservation(t, s)
}

func TestTransferFeeAndInsufficient(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "ETH", 1000, "credit-eth-a")
	if _, _, err := s.Transfer(ctx, svcActor, uidA, uidB, "ETH", FromInt(400), FromInt(10), "transfer-1"); err != nil {
		t.Fatal(err)
	}
	if got := balanceOf(t, s, uidA, "ETH").Available.String(); got != "600" {
		t.Fatalf("sender %s", got)
	}
	if got := balanceOf(t, s, uidB, "ETH").Available.String(); got != "390" {
		t.Fatalf("recipient %s", got)
	}
	if _, _, err := s.Transfer(ctx, svcActor, uidA, uidB, "ETH", FromInt(601), Zero(), "transfer-2"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("insufficient: %v", err)
	}
	if got := balanceOf(t, s, uidA, "ETH").Available.String(); got != "600" {
		t.Fatalf("failed transfer must not move funds: %s", got)
	}
	assertConservation(t, s)
}

func TestHoldPlaceReleaseConsumeExact(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "SOL", 500, "credit-sol-a")
	hold, _, err := s.PlaceHold(ctx, svcActor, uidA, "SOL", FromInt(200), "order", "hold-place-1")
	if err != nil {
		t.Fatal(err)
	}
	// Replay returns same hold.
	again, replayed, err := s.PlaceHold(ctx, svcActor, uidA, "SOL", FromInt(200), "order", "hold-place-1")
	if err != nil || !replayed || again.ID != hold.ID {
		t.Fatalf("hold replay %v %v", err, replayed)
	}
	b := balanceOf(t, s, uidA, "SOL")
	if b.Available.String() != "300" || b.Hold.String() != "200" {
		t.Fatalf("after hold %+v", b)
	}
	hold, _, err = s.ReleaseHold(ctx, svcActor, hold.ID, FromInt(50), "hold-release-1")
	if err != nil || hold.Remaining.String() != "150" || hold.Status != HoldPartial {
		t.Fatalf("partial release %+v %v", hold, err)
	}
	if _, _, err := s.ReleaseHold(ctx, svcActor, hold.ID, FromInt(151), "hold-release-2"); err == nil {
		t.Fatal("over-release must fail")
	}
	hold, _, err = s.ConsumeHold(ctx, svcActor, hold.ID, FromInt(150), FeeIncome("SOL"), "hold-consume-1")
	if err != nil || hold.Remaining.String() != "0" || hold.Status != HoldConsumed {
		t.Fatalf("consume %+v %v", hold, err)
	}
	b = balanceOf(t, s, uidA, "SOL")
	if b.Available.String() != "350" || b.Hold.String() != "0" {
		t.Fatalf("final %+v", b)
	}
	assertConservation(t, s)
}

func TestAdjustmentMakerCheckerAndCSDenied(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "TRX", 100, "credit-trx-a")
	if _, _, err := s.ProposeAdjustment(ctx, csAgent, uidA, "TRX", "credit", FromInt(10), "fix", "adj-cs-key-1"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CS propose: %v", err)
	}
	adj, _, err := s.ProposeAdjustment(ctx, maker, uidA, "TRX", "credit", FromInt(25), "correction", "adj-key-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := balanceOf(t, s, uidA, "TRX").Available.String(); got != "100" {
		t.Fatalf("proposal must not move funds: %s", got)
	}
	// Maker cannot approve own (also lacks approve permission).
	if _, _, err := s.ApproveAdjustment(ctx, maker, adj.ID, "adj-approve-1"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("maker approve: %v", err)
	}
	// Approver with same ID as maker denied even with checker role.
	sameID := identity.Principal{ID: maker.ID, Realm: identity.RealmStaff, Roles: []string{rbac.RoleFinanceApprover}}
	if _, _, err := s.ApproveAdjustment(ctx, sameID, adj.ID, "adj-approve-1"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("same-id approve: %v", err)
	}
	if _, _, err := s.ApproveAdjustment(ctx, csAgent, adj.ID, "adj-approve-1"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CS approve: %v", err)
	}
	adj, _, err = s.ApproveAdjustment(ctx, checker, adj.ID, "adj-approve-1")
	if err != nil || adj.Status != AdjustmentApproved || adj.JournalID == "" {
		t.Fatalf("approve %+v %v", adj, err)
	}
	if got := balanceOf(t, s, uidA, "TRX").Available.String(); got != "125" {
		t.Fatalf("after adjustment %s", got)
	}
	assertConservation(t, s)
}

func TestReversalAndDeficitPath(t *testing.T) {
	ctx := context.Background()
	s := testService()
	j, _, err := s.SandboxCreditJournal(ctx, svcActor, uidA, "TON", FromInt(100), "credit-ton-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Transfer(ctx, svcActor, uidA, uidB, "TON", FromInt(80), Zero(), "transfer-ton"); err != nil {
		t.Fatal(err)
	}
	// Without deficit allowance, reversal would drive uidA negative.
	if _, _, err := s.ReverseJournal(ctx, checker, j.ID, "reorg", false, "reversal-ton-1"); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("reversal without deficit: %v", err)
	}
	rev, _, err := s.ReverseJournal(ctx, checker, j.ID, "reorg", true, "reversal-ton-2")
	if err != nil {
		t.Fatal(err)
	}
	if rev.ReversalOf != j.ID {
		t.Fatalf("reversal_of %q", rev.ReversalOf)
	}
	if got := balanceOf(t, s, uidA, "TON").Available.String(); got != "0" {
		t.Fatalf("uidA available %s", got)
	}
	assertConservation(t, s)
}

func TestInboxOutbox(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "ETH", 10, "credit-outbox")
	done, err := s.DrainOutbox(ctx, 10, func(e OutboxEvent) error {
		if e.Topic != "ledger.journal.posted" || e.Sequence != 1 {
			return fmt.Errorf("bad event %+v", e)
		}
		return nil
	})
	if err != nil || done != 1 {
		t.Fatalf("drain %d %v", done, err)
	}
	done, err = s.DrainOutbox(ctx, 10, func(OutboxEvent) error { return nil })
	if err != nil || done != 0 {
		t.Fatalf("second drain %d %v", done, err)
	}
	status, err := s.ReceiveInbox(ctx, "custodium", "evt-1", []byte(`{"a":1}`))
	if err != nil || status != "accepted" {
		t.Fatalf("inbox %s %v", status, err)
	}
	status, err = s.ReceiveInbox(ctx, "custodium", "evt-1", []byte(`{"a":1}`))
	if err != nil || status != "duplicate" {
		t.Fatalf("inbox duplicate %s %v", status, err)
	}
	status, err = s.ReceiveInbox(ctx, "custodium", "evt-1", []byte(`{"a":2}`))
	if status != "quarantined" || !errors.Is(err, ErrInboxAltered) {
		t.Fatalf("inbox altered %s %v", status, err)
	}
}

func TestPropertyRandomOperationsConserve(t *testing.T) {
	ctx := context.Background()
	s := testService()
	uids := []string{uidA, uidB, uidC}
	assetIDs := []string{"ETH", "USDT", "SOL"}
	rng := rand.New(rand.NewSource(42))
	for i, uid := range uids {
		for _, a := range assetIDs {
			mustCredit(t, s, uid, a, 10000, fmt.Sprintf("prop-credit-%d-%s", i, a))
		}
	}
	var holds []Hold
	for i := 0; i < 300; i++ {
		assetID := assetIDs[rng.Intn(len(assetIDs))]
		from := uids[rng.Intn(len(uids))]
		to := uids[rng.Intn(len(uids))]
		amt := FromInt(int64(rng.Intn(200) + 1))
		key := fmt.Sprintf("prop-op-%d", i)
		switch rng.Intn(4) {
		case 0:
			if from != to {
				_, _, _ = s.Transfer(ctx, svcActor, from, to, assetID, amt, Zero(), key)
			}
		case 1:
			if h, _, err := s.PlaceHold(ctx, svcActor, from, assetID, amt, "prop", key); err == nil {
				holds = append(holds, h)
			}
		case 2:
			if len(holds) > 0 {
				h := holds[rng.Intn(len(holds))]
				_, _, _ = s.ReleaseHold(ctx, svcActor, h.ID, amt, key)
			}
		case 3:
			if len(holds) > 0 {
				h := holds[rng.Intn(len(holds))]
				_, _, _ = s.ConsumeHold(ctx, svcActor, h.ID, amt, FeeIncome(h.AssetID), key)
			}
		}
	}
	assertConservation(t, s)
	for _, uid := range uids {
		for _, a := range assetIDs {
			b := balanceOf(t, s, uid, a)
			if b.Available.Sign() < 0 || b.Hold.Sign() < 0 {
				t.Fatalf("negative balance %s %s %+v", uid, a, b)
			}
		}
	}
}

func TestConcurrentHoldsNeverOverdraw(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "USDT", 1000, "credit-concurrent")
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, _, err := s.PlaceHold(ctx, svcActor, uidA, "USDT", FromInt(100), "race",
				fmt.Sprintf("race-hold-%d", i)); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if success != 10 {
		t.Fatalf("exactly 10 holds of 100 from 1000 must succeed, got %d", success)
	}
	b := balanceOf(t, s, uidA, "USDT")
	if b.Available.String() != "0" || b.Hold.String() != "1000" {
		t.Fatalf("final %+v", b)
	}
	assertConservation(t, s)
}

func TestUnbalancedAndUnknownAssetRejected(t *testing.T) {
	s := testService()
	err := validateLines([]Line{
		{Account: CustodyAsset("ETH"), Side: Debit, Amount: FromInt(10)},
		{Account: UserAvailable(uidA, "ETH"), Side: Credit, Amount: FromInt(9)},
	})
	if !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("unbalanced: %v", err)
	}
	if _, _, err := s.SandboxCreditJournal(context.Background(), svcActor, uidA, "BTC", FromInt(1), "credit-btc-1"); err == nil {
		t.Fatal("BTC must be rejected (not in registry)")
	}
}
