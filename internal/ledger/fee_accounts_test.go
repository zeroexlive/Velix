package ledger

// V34 per-symbol fee accounts (sandbox only): settlement fees post
// to fee_income:velix:<SYMBOL>:<asset>, legacy shared account keeps
// non-symbol fees and its pre-V34 balance, totals aggregate by
// kind, referral payout allocates across fee accounts.

import (
	"context"
	"errors"
	"testing"
)

func feeBalance(t *testing.T, s *Service, accountID string) Amount {
	t.Helper()
	all, err := s.Store.ListAccountBalances(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, ab := range all {
		if ab.Account.ID == accountID {
			return ab.Balance
		}
	}
	return Zero()
}

func feeTotal(t *testing.T, s *Service, asset string) Amount {
	t.Helper()
	rows, err := s.Reconciliation(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.AssetID == asset {
			return r.FeeIncome
		}
	}
	return Zero()
}

// settleOne funds buyer/seller, places holds, settles one fill.
func settleOne(t *testing.T, s *Service, symbol, base string, quoteFee, baseFee int64, key string) Journal {
	t.Helper()
	ctx := context.Background()
	mustCredit(t, s, uidA, "USDT", 1_000_000, key+"-credit-buyer")
	mustCredit(t, s, uidB, base, 1_000_000, key+"-credit-seller")
	buyerHold, _, err := s.PlaceHold(ctx, svcActor, uidA, "USDT", FromInt(100_000), "order", key+"-hold-buyer")
	if err != nil {
		t.Fatal(err)
	}
	sellerHold, _, err := s.PlaceHold(ctx, svcActor, uidB, base, FromInt(50_000), "order", key+"-hold-seller")
	if err != nil {
		t.Fatal(err)
	}
	journal, replayed, err := s.SettleTrade(ctx, svcActor, TradeSettlement{
		Symbol: symbol, BuyerUID: uidA, SellerUID: uidB,
		BaseAsset: base, QuoteAsset: "USDT",
		BaseAmount: FromInt(50_000), QuoteAmount: FromInt(100_000),
		BuyerHoldID: buyerHold.ID, SellerHoldID: sellerHold.ID,
		BuyerHoldDebit: FromInt(100_000), SellerHoldDebit: FromInt(50_000),
		BaseFee: FromInt(baseFee), QuoteFee: FromInt(quoteFee),
	}, key+"-settle")
	if err != nil {
		t.Fatal(err)
	}
	if replayed {
		t.Fatalf("first settle replayed")
	}
	return journal
}

func TestV34PerSymbolFeeAccounts(t *testing.T) {
	ctx := context.Background()
	s := testService()

	// Pre-V34 legacy balance: internal transfer fee (non-symbol)
	// still lands in the legacy shared account.
	mustCredit(t, s, uidA, "USDT", 10_000, "v34-legacy-credit")
	if _, _, err := s.Transfer(ctx, svcActor, uidA, uidB, "USDT", FromInt(1_000), FromInt(70), "v34-legacy-transfer"); err != nil {
		t.Fatal(err)
	}
	if got := feeBalance(t, s, "fee_income:velix:USDT"); got.Cmp(FromInt(70)) != 0 {
		t.Fatalf("legacy fee balance = %s, want 70", got)
	}

	// Same trade sequence on two symbols: quote fees separate.
	ethJournal := settleOne(t, s, "ETHUSDT", "ETH", 100, 25, "v34-eth")
	settleOne(t, s, "SOLUSDT", "SOL", 40, 10, "v34-sol")

	if got := feeBalance(t, s, "fee_income:velix:ETHUSDT:USDT"); got.Cmp(FromInt(100)) != 0 {
		t.Fatalf("ETHUSDT USDT fee = %s, want 100", got)
	}
	if got := feeBalance(t, s, "fee_income:velix:SOLUSDT:USDT"); got.Cmp(FromInt(40)) != 0 {
		t.Fatalf("SOLUSDT USDT fee = %s, want 40", got)
	}
	if got := feeBalance(t, s, "fee_income:velix:ETHUSDT:ETH"); got.Cmp(FromInt(25)) != 0 {
		t.Fatalf("ETHUSDT ETH fee = %s, want 25", got)
	}
	// Legacy untouched by settlement; totals = legacy + per-symbol,
	// identical to what the shared account would have held.
	if got := feeBalance(t, s, "fee_income:velix:USDT"); got.Cmp(FromInt(70)) != 0 {
		t.Fatalf("legacy after settlement = %s, want 70", got)
	}
	if got := feeTotal(t, s, "USDT"); got.Cmp(FromInt(210)) != 0 {
		t.Fatalf("USDT fee total = %s, want 210 (70+100+40)", got)
	}
	if got := feeTotal(t, s, "ETH"); got.Cmp(FromInt(25)) != 0 {
		t.Fatalf("ETH fee total = %s, want 25", got)
	}
	// Journal lines carry the per-symbol account (referral accrual
	// verification is kind-based and still matches).
	found := false
	for _, l := range ethJournal.Lines {
		if l.Account.Kind == KindFeeIncome && l.Side == Credit && l.Account.AssetID == "USDT" {
			found = true
			if l.Account.ID != "fee_income:velix:ETHUSDT:USDT" {
				t.Fatalf("settlement fee line account = %s", l.Account.ID)
			}
		}
	}
	if !found {
		t.Fatalf("no fee-income credit line in settlement journal")
	}
	assertConservation(t, s)

	// Idempotent replay of the same settlement: original journal,
	// no double fee.
	_, replayed, err := s.SettleTrade(ctx, svcActor, TradeSettlement{
		Symbol: "ETHUSDT", BuyerUID: uidA, SellerUID: uidB,
		BaseAsset: "ETH", QuoteAsset: "USDT",
		BaseAmount: FromInt(50_000), QuoteAmount: FromInt(100_000),
		BuyerHoldID: "any", SellerHoldID: "any",
		BuyerHoldDebit: FromInt(100_000), SellerHoldDebit: FromInt(50_000),
		BaseFee: FromInt(25), QuoteFee: FromInt(100),
	}, "v34-eth-settle")
	// Hold IDs are part of the hash, so this is a payload clash,
	// not a replay — either way fees must not double.
	if err == nil && !replayed {
		t.Fatalf("second settle applied twice")
	}
	if got := feeTotal(t, s, "USDT"); got.Cmp(FromInt(210)) != 0 {
		t.Fatalf("USDT fee total after replay attempt = %s, want 210", got)
	}

	// Empty symbol is refused, never a silent legacy fallback.
	_, _, err = s.SettleTrade(ctx, svcActor, TradeSettlement{
		BuyerUID: uidA, SellerUID: uidB, BaseAsset: "ETH", QuoteAsset: "USDT",
		BaseAmount: FromInt(1), QuoteAmount: FromInt(1),
		BuyerHoldDebit: FromInt(1), SellerHoldDebit: FromInt(1),
	}, "v34-nosymbol")
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("empty symbol: %v", err)
	}
}

func TestV34ReferralPayoutAllocatesAcrossFeeAccounts(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "USDT", 10_000, "v34p-legacy-credit")
	if _, _, err := s.Transfer(ctx, svcActor, uidA, uidB, "USDT", FromInt(1_000), FromInt(70), "v34p-legacy-transfer"); err != nil {
		t.Fatal(err)
	}
	settleOne(t, s, "ETHUSDT", "ETH", 100, 0, "v34p-eth")
	settleOne(t, s, "SOLUSDT", "SOL", 40, 0, "v34p-sol")
	// Total USDT fee income 210 across legacy 70 / ETHUSDT 100 /
	// SOLUSDT 40. Payout 150 allocates legacy first, then
	// per-symbol in account-ID order: 70 + 80 from ETHUSDT.
	before := balanceOf(t, s, uidC, "USDT").Available
	journal, replayed, err := s.ReferralPayout(ctx, svcActor, uidC, "USDT", FromInt(150), "v34p-payout")
	if err != nil {
		t.Fatal(err)
	}
	if replayed {
		t.Fatalf("first payout replayed")
	}
	debits := map[string]string{}
	for _, l := range journal.Lines {
		if l.Account.Kind == KindFeeIncome && l.Side == Debit {
			debits[l.Account.ID] = l.Amount.String()
		}
	}
	if debits["fee_income:velix:USDT"] != "70" || debits["fee_income:velix:ETHUSDT:USDT"] != "80" || len(debits) != 2 {
		t.Fatalf("payout allocation = %v, want legacy 70 + ETHUSDT 80", debits)
	}
	if got := balanceOf(t, s, uidC, "USDT").Available; got.Cmp(before.Add(FromInt(150))) != 0 {
		t.Fatalf("referrer balance = %s, want %s", got, before.Add(FromInt(150)))
	}
	if got := feeTotal(t, s, "USDT"); got.Cmp(FromInt(60)) != 0 {
		t.Fatalf("fee total after payout = %s, want 60", got)
	}
	assertConservation(t, s)

	// Replay returns the original journal even though allocation
	// would now differ.
	again, replayed, err := s.ReferralPayout(ctx, svcActor, uidC, "USDT", FromInt(150), "v34p-payout")
	if err != nil || !replayed || again.ID != journal.ID {
		t.Fatalf("payout replay: %v replayed=%v", err, replayed)
	}
	// Payout above total fee income fails nonnegative, as pre-V34.
	if _, _, err := s.ReferralPayout(ctx, svcActor, uidC, "USDT", FromInt(61), "v34p-payout-too-much"); err == nil {
		t.Fatalf("payout above fee income succeeded")
	}
	if got := feeTotal(t, s, "USDT"); got.Cmp(FromInt(60)) != 0 {
		t.Fatalf("fee total after failed payout = %s, want 60", got)
	}
	assertConservation(t, s)
}
