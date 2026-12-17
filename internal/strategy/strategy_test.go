package strategy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

const (
	uidLeader   = "vx_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	uidFollower = "vx_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	uidMaker    = "vx_cccccccccccccccccccccccccccccccc"
	uidStaff    = "vx_staff00000000000000000000000001"
)

var svcActor = identity.Principal{ID: "svc_test", Realm: identity.RealmService}

func customer(uid string) identity.Principal {
	return identity.Principal{ID: uid, Realm: identity.RealmCustomer, Roles: []string{rbac.RoleCustomer}}
}
func staff(roles ...string) identity.Principal {
	return identity.Principal{ID: uidStaff, Realm: identity.RealmStaff, Roles: roles}
}

// 1 USDT atomic (18dp) helper strings.
func usdt(n int64) string {
	amt, _ := ledger.ParseAtomic("1000000000000000000")
	out := amt
	for i := int64(1); i < n; i++ {
		out = out.Add(amt)
	}
	if n == 0 {
		return "0"
	}
	return out.String()
}

func setup(t *testing.T, enabled bool) (*Service, *trading.Service, *ledger.Service) {
	t.Helper()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	ctx := context.Background()
	credit := func(uid, asset, amt, key string) {
		amount, err := ledger.ParseAtomic(amt)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, uid, asset, amount, key); err != nil {
			t.Fatal(err)
		}
	}
	credit(uidLeader, "ETH", "10000000000000000000", "c-leader-eth")
	credit(uidLeader, "USDT", usdt(100000), "c-leader-usdt")
	credit(uidFollower, "USDT", usdt(100000), "c-follower-usdt")
	credit(uidMaker, "ETH", "10000000000000000000", "c-maker-eth")
	credit(uidMaker, "USDT", usdt(100000), "c-maker-usdt")
	trd := trading.NewService(trading.NewMemoryStore(), led, []string{"ETHUSDT"})
	return NewService(NewMemoryStore(), trd, led, enabled), trd, led
}

func balanceOf(t *testing.T, led *ledger.Service, uid, asset string) ledger.UserBalance {
	t.Helper()
	bs, err := led.UserBalances(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bs {
		if b.AssetID == asset {
			return b
		}
	}
	return ledger.UserBalance{AssetID: asset, Available: ledger.Zero(), Hold: ledger.Zero()}
}

func TestDisabledGate(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := setup(t, false)
	if _, err := svc.ApplyLeader(ctx, customer(uidLeader), "alpha", "", "v1"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("apply disabled err %v", err)
	}
	if _, err := svc.CreateDCAPlan(ctx, customer(uidFollower), DCARequest{
		Symbol: "ETHUSDT", Interval: "daily", AnchorUTC: time.Now().UTC(),
		AmountQuote: usdt(100), TotalCapQuote: usdt(1000), ConsentVersion: "v1",
		IdempotencyKey: "k1"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("dca disabled err %v", err)
	}
	leaders, err := svc.Leaders(ctx, true)
	if err != nil || len(leaders) != 0 {
		t.Fatalf("leaders %v %v", leaders, err)
	}
	if n, err := svc.ProcessCopySignals(ctx); n != 0 || err != nil {
		t.Fatalf("process disabled %d %v", n, err)
	}
}

func approvedLeader(t *testing.T, svc *Service) CopyLeader {
	t.Helper()
	ctx := context.Background()
	leader, err := svc.ApplyLeader(ctx, customer(uidLeader), "alpha", "", "v1")
	if err != nil {
		t.Fatal(err)
	}
	// Self-review and CS review denied.
	if _, err := svc.ReviewLeader(ctx, customer(uidLeader), leader.ID, true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self review err %v", err)
	}
	if _, err := svc.ReviewLeader(ctx, staff(rbac.RoleCSAgent), leader.ID, true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cs review err %v", err)
	}
	leader, err = svc.ReviewLeader(ctx, staff(rbac.RoleAdminOperations), leader.ID, true)
	if err != nil || leader.Status != "approved" {
		t.Fatalf("review %+v %v", leader, err)
	}
	return leader
}

func subscribe(t *testing.T, svc *Service, leaderID string) CopySubscription {
	t.Helper()
	sub, err := svc.Subscribe(context.Background(), customer(uidFollower), SubscribeRequest{
		LeaderID: leaderID, Symbol: "ETHUSDT", AllocationQuote: usdt(10000),
		FixedQuote: usdt(300), MaxOrderQuote: usdt(300), DailyCapQuote: usdt(600),
		LossLimitQuote: usdt(1000), SlippageBps: 100, ConsentVersion: "v1",
		IdempotencyKey: "sub-1"})
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestCopyExecutionCapsAndDedup(t *testing.T) {
	ctx := context.Background()
	svc, trd, led := setup(t, true)
	leader := approvedLeader(t, svc)
	// Self-follow refused.
	if _, err := svc.Subscribe(ctx, customer(uidLeader), SubscribeRequest{
		LeaderID: leader.ID, Symbol: "ETHUSDT", AllocationQuote: usdt(100),
		FixedQuote: usdt(10), MaxOrderQuote: usdt(10), DailyCapQuote: usdt(10),
		LossLimitQuote: usdt(10), ConsentVersion: "v1", IdempotencyKey: "self"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("self follow err %v", err)
	}
	sub := subscribe(t, svc, leader.ID)
	if got := balanceOf(t, led, uidFollower, "USDT"); got.Available.String() != usdt(90000) {
		t.Fatalf("follower after alloc %+v", got)
	}
	if got := balanceOf(t, led, sub.AccountUID, "USDT"); got.Available.String() != usdt(10000) {
		t.Fatalf("subaccount %+v", got)
	}
	// Maker ask 3000 x 2 ETH; leader buys 1 ETH (real local fill).
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 2000, ClientOrderID: "m-ask"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := trd.PlaceOrder(ctx, customer(uidLeader), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Buy, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "l-buy"}); err != nil {
		t.Fatal(err)
	}
	created, err := svc.ProcessCopySignals(ctx)
	if err != nil || created != 1 {
		t.Fatalf("process %d %v", created, err)
	}
	execs, err := svc.Executions(ctx, uidFollower)
	if err != nil || len(execs) != 1 || execs[0].State != "executed" || execs[0].ChildOrderID == "" {
		t.Fatalf("execs %+v %v", execs, err)
	}
	// Fixed 300 USDT at limit 3030 -> lots floored; filled quote <= 300.
	if amountOf(execs[0].QuoteAtomic).Cmp(amountOf(usdt(300))) > 0 {
		t.Fatalf("copy quote over cap %s", execs[0].QuoteAtomic)
	}
	if got := balanceOf(t, led, sub.AccountUID, "ETH"); got.Available.Sign() <= 0 {
		t.Fatalf("subaccount ETH %+v", got)
	}
	// Duplicate processing creates nothing (dedup + no recursion from child).
	created, err = svc.ProcessCopySignals(ctx)
	if err != nil || created != 0 {
		t.Fatalf("reprocess %d %v", created, err)
	}
	// Leader stats from actual fills; performance unavailable.
	stats, err := svc.LeaderStats(ctx, leader.ID)
	if err != nil || stats.LocalFills < 1 || stats.Performance != "unavailable_no_verified_track_record" ||
		stats.Earnings != "0" {
		t.Fatalf("stats %+v %v", stats, err)
	}
	// Stop returns remaining balances to follower.
	if _, err := svc.SetSubscriptionState(ctx, customer(uidFollower), sub.ID, "stopped"); err != nil {
		t.Fatal(err)
	}
	if got := balanceOf(t, led, sub.AccountUID, "USDT"); !got.Available.IsZero() {
		t.Fatalf("subaccount after stop %+v", got)
	}
	// Cross-user access denied.
	if _, err := svc.SetSubscriptionState(ctx, customer(uidMaker), sub.ID, "paused"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user err %v", err)
	}
}

func TestCopySkipNoLiquidityRecorded(t *testing.T) {
	ctx := context.Background()
	svc, trd, _ := setup(t, true)
	leader := approvedLeader(t, svc)
	subscribe(t, svc, leader.ID)
	// Leader buy fills the only ask; copy child finds no liquidity.
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "m-ask"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := trd.PlaceOrder(ctx, customer(uidLeader), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Buy, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "l-buy"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessCopySignals(ctx); err != nil {
		t.Fatal(err)
	}
	execs, _ := svc.Executions(ctx, uidFollower)
	if len(execs) != 1 || execs[0].State != "skipped" || execs[0].Reason != "no_liquidity" {
		t.Fatalf("execs %+v", execs)
	}
}

func TestMMProgramKillSwitchAndObligation(t *testing.T) {
	ctx := context.Background()
	svc, trd, led := setup(t, true)
	// CS cannot manage MM.
	if _, err := svc.UpsertMMProgram(ctx, staff(rbac.RoleCSAgent), MMProgram{
		OwnerUID: uidMaker, Symbol: "ETHUSDT", Status: "active",
		FeeScheduleVersion: "mm-v1", MakerFeeBps: 0, TakerFeeBps: 5,
		MaxOpenOrders: 10, MaxOrderNotional: usdt(50000), MinQuoteLots: 100,
		MaxSpreadTicks: 3000, RateLimitPerMin: 600}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cs mm err %v", err)
	}
	program, err := svc.UpsertMMProgram(ctx, staff(rbac.RoleListingAdmin), MMProgram{
		OwnerUID: uidMaker, Symbol: "ETHUSDT", Status: "active",
		FeeScheduleVersion: "mm-v1", MakerFeeBps: 0, TakerFeeBps: 5,
		MaxOpenOrders: 10, MaxOrderNotional: usdt(50000), MinQuoteLots: 100,
		MaxSpreadTicks: 3000, RateLimitPerMin: 600})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.PostOnly,
		PriceTicks: 301000, QtyLots: 500, ClientOrderID: "mm-ask"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Buy, Type: trading.Limit, TIF: trading.PostOnly,
		PriceTicks: 299000, QtyLots: 500, ClientOrderID: "mm-bid"}); err != nil {
		t.Fatal(err)
	}
	report, err := svc.QuoteObligation(ctx, program.ID)
	if err != nil || !report.MeetsQuote || report.BidLots != 500 || report.AskLots != 500 {
		t.Fatalf("report %+v %v", report, err)
	}
	// Max-notional check.
	if err := svc.CheckMMOrder(ctx, uidMaker, "ETHUSDT", amountOf(usdt(60000))); !errors.Is(err, ErrValidation) {
		t.Fatalf("mm notional err %v", err)
	}
	// Admin kill switch cancels all and clears fee tier.
	updated, canceled, err := svc.KillSwitchMM(ctx, staff(rbac.RoleSecurityAdmin), program.ID)
	if err != nil || updated.Status != "killed" || len(canceled) != 2 {
		t.Fatalf("kill %+v %v %v", updated, canceled, err)
	}
	if got := balanceOf(t, led, uidMaker, "ETH"); !got.Hold.IsZero() {
		t.Fatalf("mm ETH hold %+v", got)
	}
	if _, ok := svc.MMProgramFor(ctx, uidMaker, "ETHUSDT"); ok {
		t.Fatal("killed programme still active")
	}
}

func TestDCASlotsExecutionSkipAndHalt(t *testing.T) {
	// Monthly anchor clamping: Jan 31 -> Feb 28 (2026) -> Mar 31.
	anchor := time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)
	slots := NextSlots(anchor, "monthly", anchor, 3)
	if slots[1].Month() != 2 || slots[1].Day() != 28 || slots[2].Day() != 31 {
		t.Fatalf("monthly slots %v", slots)
	}

	ctx := context.Background()
	svc, trd, led := setup(t, true)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	plan, err := svc.CreateDCAPlan(ctx, customer(uidFollower), DCARequest{
		Symbol: "ETHUSDT", Interval: "daily", AnchorUTC: now,
		AmountQuote: usdt(300), TotalCapQuote: usdt(900), SlippageBps: 100,
		ConsentVersion: "v1", IdempotencyKey: "dca-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.NextSlotUTC.Equal(now) {
		t.Fatalf("next slot %v", plan.NextSlotUTC)
	}
	// No liquidity yet: durable skip, no catch-up duplicates.
	created, err := svc.RunDueDCA(ctx)
	if err != nil || created != 1 {
		t.Fatalf("run due %d %v", created, err)
	}
	runs, _ := svc.DCARuns(ctx, uidFollower)
	if len(runs) != 1 || runs[0].State != "skipped" || runs[0].Reason != "no_liquidity" {
		t.Fatalf("runs %+v", runs)
	}
	if created, _ := svc.RunDueDCA(ctx); created != 0 {
		t.Fatalf("duplicate run %d", created)
	}
	// Next day with liquidity: executes through normal book.
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 2000, ClientOrderID: "m-ask"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	if created, err := svc.RunDueDCA(ctx); err != nil || created != 1 {
		t.Fatalf("run2 %d %v", created, err)
	}
	runs, _ = svc.DCARuns(ctx, uidFollower)
	if len(runs) != 2 || runs[0].State != "executed" || runs[0].ChildOrderID == "" {
		t.Fatalf("runs2 %+v", runs)
	}
	if got := balanceOf(t, led, plan.AccountUID, "ETH"); got.Available.Sign() <= 0 {
		t.Fatalf("dca ETH %+v", got)
	}
	// Halt blocks execution; resume re-enables (admin step-up is HTTP layer).
	if _, err := svc.SetHalt(ctx, staff(rbac.RoleCSAgent), "dca", true, "test"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cs halt err %v", err)
	}
	if _, err := svc.SetHalt(ctx, staff(rbac.RoleSecurityAdmin), "dca", true, "incident"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	if created, _ := svc.RunDueDCA(ctx); created != 0 {
		t.Fatalf("halted run created %d", created)
	}
	if _, err := svc.SetHalt(ctx, staff(rbac.RoleSecurityAdmin), "dca", false, ""); err != nil {
		t.Fatal(err)
	}
	// Stop returns remaining allocation.
	if _, err := svc.SetDCAState(ctx, customer(uidFollower), plan.ID, "stopped"); err != nil {
		t.Fatal(err)
	}
	if got := balanceOf(t, led, plan.AccountUID, "USDT"); !got.Available.IsZero() {
		t.Fatalf("dca subaccount after stop %+v", got)
	}
}

func TestDCAInsufficientFundsSkip(t *testing.T) {
	ctx := context.Background()
	svc, trd, led := setup(t, true)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	plan, err := svc.CreateDCAPlan(ctx, customer(uidFollower), DCARequest{
		Symbol: "ETHUSDT", Interval: "daily", AnchorUTC: now,
		AmountQuote: usdt(300), TotalCapQuote: usdt(300), SlippageBps: 100,
		ConsentVersion: "v1", IdempotencyKey: "dca-ins"})
	if err != nil {
		t.Fatal(err)
	}
	// Drain subaccount allocation back (simulates spent/returned funds).
	if _, _, err := led.Transfer(ctx, svcActor, plan.AccountUID, uidFollower,
		"USDT", amountOf(usdt(300)), ledger.Zero(), "drain-key-1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := trd.PlaceOrder(ctx, customer(uidMaker), trading.PlaceRequest{
		Symbol: "ETHUSDT", Side: trading.Sell, Type: trading.Limit, TIF: trading.GTC,
		PriceTicks: 300000, QtyLots: 1000, ClientOrderID: "m-ask"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunDueDCA(ctx); err != nil {
		t.Fatal(err)
	}
	runs, _ := svc.DCARuns(ctx, uidFollower)
	if len(runs) != 1 || runs[0].Reason != "insufficient_funds" {
		t.Fatalf("runs %+v", runs)
	}
}

// V24: DCA create on a disabled market is rejected by the backend,
// matching the market picker (disabled/halted markets are never
// selectable). setup() enables ETHUSDT only; SOLUSDT stays disabled.
func TestDCAPlanDisabledMarketRejected(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := setup(t, true)
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	if _, err := svc.CreateDCAPlan(ctx, customer(uidFollower), DCARequest{
		Symbol: "SOLUSDT", Interval: "daily", AnchorUTC: now,
		AmountQuote: usdt(100), TotalCapQuote: usdt(1000), ConsentVersion: "v1",
		IdempotencyKey: "dca-disabled-1"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("dca on disabled market err %v, want ErrValidation", err)
	}
	// The enabled market still works.
	if _, err := svc.CreateDCAPlan(ctx, customer(uidFollower), DCARequest{
		Symbol: "ETHUSDT", Interval: "daily", AnchorUTC: now,
		AmountQuote: usdt(100), TotalCapQuote: usdt(1000), ConsentVersion: "v1",
		IdempotencyKey: "dca-enabled-1"}); err != nil {
		t.Fatalf("dca on enabled market err %v", err)
	}
}
