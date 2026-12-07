package referral

import (
	"context"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
)

const (
	alice = "vx_alice0001"
	bob   = "vx_bob000001"
	carol = "vx_carol001"
	dave  = "vx_dave00001"
)

func testService() (*Service, *ledger.Service) {
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	return NewService(NewMemoryStore(), led), led
}

// feeJournal posts a real fee-income credit via a transfer with fee:
// alice -> bob gross 10000 fee 1000 USDT, so fee income holds 1000.
func feeJournal(t *testing.T, led *ledger.Service, payer, counterparty string) ledger.Journal {
	t.Helper()
	ctx := context.Background()
	actor := identity.Principal{ID: "svc_test", Realm: identity.RealmService}
	if _, _, err := led.SandboxCreditJournal(ctx, actor, payer, "USDT",
		ledger.FromInt(100000), "credit:"+payer); err != nil {
		t.Fatal(err)
	}
	j, _, err := led.Transfer(ctx, actor, payer, counterparty, "USDT",
		ledger.FromInt(10000), ledger.FromInt(1000), "fee-transfer:"+payer+counterparty)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func enablePolicy(t *testing.T, s *Service, rateBps int64) Policy {
	t.Helper()
	ctx := context.Background()
	p, err := s.ProposePolicy(ctx, "vx_staffmaker", Policy{Enabled: true, RateBps: rateBps})
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.ReviewPolicy(ctx, p.ID, "vx_staffchecker", true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAttributionImmutableSelfCycleAbuse(t *testing.T) {
	s, _ := testService()
	ctx := context.Background()
	aliceCode, err := s.EnsureCode(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s.EnsureCode(ctx, alice)
	if again.Code != aliceCode.Code {
		t.Fatal("code must be stable")
	}
	if _, err := s.Attribute(ctx, bob, aliceCode.Code, true); err != nil {
		t.Fatal(err)
	}
	// Immutable: second attribution refused.
	carolCode, _ := s.EnsureCode(ctx, carol)
	if _, err := s.Attribute(ctx, bob, carolCode.Code, true); err == nil {
		t.Fatal("duplicate attribution must fail")
	}
	// Self-referral refused.
	if _, err := s.Attribute(ctx, alice, aliceCode.Code, true); err == nil {
		t.Fatal("self referral must fail")
	}
	// Cycle: bob referred by alice; alice cannot be referred by bob.
	bobCode, _ := s.EnsureCode(ctx, bob)
	if _, err := s.Attribute(ctx, alice, bobCode.Code, true); err == nil {
		t.Fatal("cycle must fail")
	}
	// Invalid code + ineligible referrer refused.
	if _, err := s.Attribute(ctx, dave, "VXNOPE1234", true); err == nil {
		t.Fatal("invalid code must fail")
	}
	if _, err := s.Attribute(ctx, dave, aliceCode.Code, false); err == nil {
		t.Fatal("ineligible referrer must fail")
	}
	abuse, _ := s.AbuseEvents(ctx, 0)
	kinds := map[string]bool{}
	for _, ev := range abuse {
		kinds[ev.Kind] = true
	}
	for _, want := range []string{"duplicate_attribution", "self_referral", "cycle", "invalid_code", "referrer_ineligible"} {
		if !kinds[want] {
			t.Errorf("abuse kind %s not logged: %v", want, kinds)
		}
	}
	if _, ok := s.Verify(ctx, alice, bob); !ok {
		t.Fatal("verify alice->bob")
	}
	if _, ok := s.Verify(ctx, carol, bob); ok {
		t.Fatal("verify carol->bob must be false")
	}
}

func TestAffiliateCustomCodeMakerChecker(t *testing.T) {
	s, _ := testService()
	ctx := context.Background()
	if _, err := s.EnsureCode(ctx, alice); err != nil {
		t.Fatal(err)
	}
	app, err := s.ApplyAffiliate(ctx, alice, "alice-trades", "channel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyAffiliate(ctx, alice, "", ""); err == nil {
		t.Fatal("second pending application must fail")
	}
	if _, err := s.ReviewAffiliate(ctx, app.ID, alice, true); err == nil {
		t.Fatal("applicant cannot review own application")
	}
	app, err = s.ReviewAffiliate(ctx, app.ID, "vx_staffreviewer", true)
	if err != nil || app.Status != "approved" {
		t.Fatalf("review %+v %v", app, err)
	}
	code, err := s.LookupCode(ctx, "alice-trades")
	if err != nil || code.Tier != "affiliate" || !code.Custom || code.UID != alice {
		t.Fatalf("custom code %+v %v", code, err)
	}
	// Taken/reserved codes refused.
	if _, err := s.ApplyAffiliate(ctx, bob, "ALICE-TRADES", ""); err == nil {
		t.Fatal("taken code must fail")
	}
	if _, err := s.ApplyAffiliate(ctx, bob, "ADMIN", ""); err == nil {
		t.Fatal("reserved code must fail")
	}
}

func TestPolicyDefaultDisabledMakerChecker(t *testing.T) {
	s, led := testService()
	ctx := context.Background()
	policy, err := s.EffectivePolicy(ctx)
	if err != nil || policy.Enabled || policy.RateBps != 0 || policy.Version != 0 {
		t.Fatalf("default policy %+v %v", policy, err)
	}
	aliceCode, _ := s.EnsureCode(ctx, alice)
	if _, err := s.Attribute(ctx, bob, aliceCode.Code, true); err != nil {
		t.Fatal(err)
	}
	j := feeJournal(t, led, bob, carol)
	res, err := s.AccrueFee(ctx, FeeEvent{TradeID: "t1", JournalID: j.ID,
		PayerUID: bob, CounterpartyUID: carol, AssetID: "USDT", FeeAtomic: "1000"})
	if err != nil || res.Skip != "policy_disabled" {
		t.Fatalf("disabled accrual %+v %v", res, err)
	}
	p, err := s.ProposePolicy(ctx, "vx_staffmaker", Policy{Enabled: true, RateBps: 2000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReviewPolicy(ctx, p.ID, "vx_staffmaker", true); err == nil {
		t.Fatal("maker cannot approve own policy")
	}
	if _, err := s.ReviewPolicy(ctx, p.ID, "vx_staffchecker", true); err != nil {
		t.Fatal(err)
	}
	// 20% of the actual 1000 fee = 200, idempotent per fee entry.
	res, err = s.AccrueFee(ctx, FeeEvent{TradeID: "t1", JournalID: j.ID,
		PayerUID: bob, CounterpartyUID: carol, AssetID: "USDT", FeeAtomic: "1000"})
	if err != nil || res.Skip != "" || res.Commission.AmountAtomic != "200" ||
		res.Commission.ReferrerUID != alice {
		t.Fatalf("accrual %+v %v", res, err)
	}
	res, err = s.AccrueFee(ctx, FeeEvent{TradeID: "t1", JournalID: j.ID,
		PayerUID: bob, CounterpartyUID: carol, AssetID: "USDT", FeeAtomic: "1000"})
	if err != nil || res.Skip != "duplicate" {
		t.Fatalf("duplicate accrual %+v %v", res, err)
	}
	// Fee not in journal / self-trade / referrer-counterparty excluded.
	res, _ = s.AccrueFee(ctx, FeeEvent{JournalID: j.ID, PayerUID: bob,
		CounterpartyUID: carol, AssetID: "USDT", FeeAtomic: "999"})
	if res.Skip != "fee_not_in_journal" && res.Skip != "duplicate" {
		t.Fatalf("unverified fee %+v", res)
	}
	res, _ = s.AccrueFee(ctx, FeeEvent{JournalID: j.ID, PayerUID: bob,
		CounterpartyUID: bob, AssetID: "USDT", FeeAtomic: "1000"})
	if res.Skip != "self_trade" {
		t.Fatalf("self trade %+v", res)
	}
	res, _ = s.AccrueFee(ctx, FeeEvent{JournalID: "jrn_other", PayerUID: bob,
		CounterpartyUID: alice, AssetID: "USDT", FeeAtomic: "1000"})
	if res.Skip != "referrer_counterparty" {
		t.Fatalf("wash exclusion %+v", res)
	}
}

func TestPayoutMakerCheckerLedgerAndReversal(t *testing.T) {
	s, led := testService()
	ctx := context.Background()
	aliceCode, _ := s.EnsureCode(ctx, alice)
	if _, err := s.Attribute(ctx, bob, aliceCode.Code, true); err != nil {
		t.Fatal(err)
	}
	enablePolicy(t, s, 2000)
	j := feeJournal(t, led, bob, carol)
	if _, err := s.AccrueFee(ctx, FeeEvent{TradeID: "t1", JournalID: j.ID,
		PayerUID: bob, CounterpartyUID: carol, AssetID: "USDT", FeeAtomic: "1000"}); err != nil {
		t.Fatal(err)
	}
	// Over-accrued payout refused; maker cannot approve.
	if _, err := s.ProposePayout(ctx, "vx_finmaker", alice, "USDT", "201"); err == nil {
		t.Fatal("payout above accrued must fail")
	}
	payout, err := s.ProposePayout(ctx, "vx_finmaker", alice, "USDT", "150")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReviewPayout(ctx, payout.ID, "vx_finmaker", true); err == nil {
		t.Fatal("maker cannot approve own payout")
	}
	payout, err = s.ReviewPayout(ctx, payout.ID, "vx_finchecker", true)
	if err != nil || payout.Status != "paid" || payout.JournalID == "" {
		t.Fatalf("payout %+v %v", payout, err)
	}
	balances, err := led.UserBalances(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range balances {
		if b.AssetID == "USDT" && b.Available.String() == "150" {
			found = true
		}
	}
	if !found {
		t.Fatalf("alice balance after payout: %+v", balances)
	}
	// Remaining accrued is 50 (split), trial balance still balanced.
	commissions, _ := s.CommissionsOf(ctx, alice)
	if accruedTotal(commissions, "USDT").String() != "50" {
		t.Fatalf("remaining accrued %+v", commissions)
	}
	rows, err := led.TrialBalance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.AssetID == "USDT" && !row.Balanced {
			t.Fatalf("trial balance unbalanced: %+v", row)
		}
	}
	// Reversal of the fee journal: accrued part reverses, paid part is due.
	n, err := s.ReverseCommissionsForJournal(ctx, j.ID)
	if err != nil || n != 2 {
		t.Fatalf("reversal n=%d err=%v", n, err)
	}
	stats, err := s.Stats(ctx)
	if err != nil || stats.Attributions != 1 || stats.PayoutsPaid != 1 {
		t.Fatalf("stats %+v %v", stats, err)
	}
}
