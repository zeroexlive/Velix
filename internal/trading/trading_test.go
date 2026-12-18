package trading

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

const (
	uidA = "vx_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	uidB = "vx_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	uidC = "vx_cccccccccccccccccccccccccccccccc"
)

var svcActor = identity.Principal{ID: "svc_test", Realm: identity.RealmService}

func customer(uid string) identity.Principal {
	return identity.Principal{ID: uid, Realm: identity.RealmCustomer, Roles: []string{rbac.RoleCustomer}}
}

// funded builds a sandbox service: A holds 10 ETH, B holds 100,000 USDT,
// C holds both. Amounts are atomic (18 decimals).
func funded(t *testing.T) (*Service, *ledger.Service) {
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
	credit(uidA, "ETH", "10000000000000000000", "credit-a-eth-1")       // 10 ETH
	credit(uidB, "USDT", "100000000000000000000000", "credit-b-usdt-1") // 100k USDT
	credit(uidC, "ETH", "10000000000000000000", "credit-c-eth-1")
	credit(uidC, "USDT", "100000000000000000000000", "credit-c-usdt-1")
	svc := NewService(NewMemoryStore(), led, []string{"ETHUSDT", "SOLUSDT"})
	return svc, led
}

func balance(t *testing.T, led *ledger.Service, uid, asset string) ledger.UserBalance {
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

func assertBooks(t *testing.T, led *ledger.Service) {
	t.Helper()
	rows, err := led.TrialBalance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if !r.Balanced {
			t.Fatalf("unbalanced trial balance: %+v", r)
		}
	}
	rec, err := led.Reconciliation(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rec {
		if !r.InternalUnexplained.IsZero() {
			t.Fatalf("unexplained reconciliation: %+v", r)
		}
	}
}

func limitSell(client string, priceTicks, qtyLots int64) PlaceRequest {
	return PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: priceTicks, QtyLots: qtyLots, ClientOrderID: client}
}
func limitBuy(client string, priceTicks, qtyLots int64) PlaceRequest {
	return PlaceRequest{Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
		PriceTicks: priceTicks, QtyLots: qtyLots, ClientOrderID: client}
}

// Price 3000.00 USDT = 300000 ticks (0.01 tick). Qty 1 ETH = 1000 lots.
func TestTwoFundedSandboxAccountsFillExact(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	sell, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a-sell-1", 300000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if sell.Status != OrderOpen {
		t.Fatalf("sell status %s", sell.Status)
	}
	// Buyer limit 3100: fills at maker 3000, improvement 100 USDT returned.
	buy, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-buy-1", 310000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if buy.Status != OrderFilled || buy.FilledLots != 1000 {
		t.Fatalf("buy %+v", buy)
	}
	sellAfter, err := svc.OrderByID(ctx, "ETHUSDT", uidA, sell.ID)
	if err != nil || sellAfter.Status != OrderFilled {
		t.Fatalf("sell after %+v %v", sellAfter, err)
	}
	// A: 9 ETH avail, USDT 3000 - 0.2% taker? A is maker: seller fee 10bps
	// of 3000 = 3 USDT. B: ETH 1 - 0.2% taker fee = 0.998, USDT spent 3000.
	if got := balance(t, led, uidA, "ETH"); got.Available.String() != "9000000000000000000" || !got.Hold.IsZero() {
		t.Fatalf("A ETH %+v", got)
	}
	if got := balance(t, led, uidA, "USDT"); got.Available.String() != "2997000000000000000000" {
		t.Fatalf("A USDT %+v", got)
	}
	if got := balance(t, led, uidB, "ETH"); got.Available.String() != "998000000000000000" {
		t.Fatalf("B ETH %+v", got)
	}
	if got := balance(t, led, uidB, "USDT"); got.Available.String() != "97000000000000000000000" || !got.Hold.IsZero() {
		t.Fatalf("B USDT %+v", got)
	}
	trades, seq, err := svc.RecentTrades(ctx, "ETHUSDT", 10)
	if err != nil || len(trades) != 1 || trades[0].JournalID == "" || seq != 2 {
		t.Fatalf("trades %+v seq %d %v", trades, seq, err)
	}
	assertBooks(t, led)
	// Duplicate client id replays; different payload clashes.
	again, replayed, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-buy-1", 310000, 1000))
	if err != nil || !replayed || again.ID != buy.ID {
		t.Fatalf("replay %+v %v %v", again, replayed, err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-buy-1", 320000, 1000)); !errors.Is(err, ErrIdempotencyClash) {
		t.Fatalf("clash err %v", err)
	}
	assertBooks(t, led)
}

func TestMarketsDisabledByDefaultAndHalted(t *testing.T) {
	ctx := context.Background()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	svc := NewService(NewMemoryStore(), led, nil)
	for _, m := range svc.Markets() {
		if m.Status != MarketDisabled {
			t.Fatalf("market %s status %s", m.Symbol, m.Status)
		}
		if m.BaseAsset == "BTC" || m.QuoteAsset == "BTC" {
			t.Fatal("BTC must not be modeled")
		}
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("x1", 300000, 1000)); !errors.Is(err, ErrMarketDisabled) {
		t.Fatalf("disabled err %v", err)
	}
	svc2, _ := funded(t)
	svc2.Halted["ETHUSDT"] = true
	if _, _, err := svc2.PlaceOrder(ctx, customer(uidA), limitSell("x2", 300000, 1000)); !errors.Is(err, ErrMarketHalted) {
		t.Fatalf("halted err %v", err)
	}
	// Staff/CS cannot trade.
	cs := identity.Principal{ID: "vx_cs", Realm: identity.RealmStaff, Roles: []string{rbac.RoleCSAgent}}
	svc3, _ := funded(t)
	if _, _, err := svc3.PlaceOrder(ctx, cs, limitSell("x3", 300000, 1000)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cs err %v", err)
	}
}

func TestFIFOPriceTimeAndPartial(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	// Two asks same price: A first, C second. B buys 1.5 ETH.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidC), limitSell("c1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	buy, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 1500))
	if err != nil {
		t.Fatal(err)
	}
	if buy.Status != OrderFilled {
		t.Fatalf("buy %s", buy.Status)
	}
	trades, _, _ := svc.RecentTrades(ctx, "ETHUSDT", 10)
	if len(trades) != 2 || trades[1].SellerUID != uidA || trades[0].SellerUID != uidC {
		t.Fatalf("FIFO violated: %+v", trades)
	}
	depth, err := svc.Depth(ctx, "ETHUSDT", 10)
	if err != nil || len(depth.Asks) != 1 || depth.Asks[0].QtyLots != 500 || len(depth.Bids) != 0 {
		t.Fatalf("depth %+v %v", depth, err)
	}
	assertBooks(t, led)
}

func TestPostOnlyFOKIOCSTPMarketCollar(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	// Post-only crossing rejected, no hold taken.
	req := limitBuy("b-po", 300000, 100)
	req.TIF = PostOnly
	po, _, err := svc.PlaceOrder(ctx, customer(uidB), req)
	if err != nil || po.Status != OrderRejected || po.RejectReason != "post_only_would_cross" {
		t.Fatalf("post-only %+v %v", po, err)
	}
	if got := balance(t, led, uidB, "USDT"); !got.Hold.IsZero() {
		t.Fatalf("post-only hold %+v", got)
	}
	// FOK larger than book rejected.
	req = limitBuy("b-fok", 300000, 2000)
	req.TIF = FOK
	fok, _, err := svc.PlaceOrder(ctx, customer(uidB), req)
	if err != nil || fok.Status != OrderRejected {
		t.Fatalf("fok %+v %v", fok, err)
	}
	// IOC partial: buy 2 ETH, only 1 available -> filled 1, remainder canceled, hold released.
	req = limitBuy("b-ioc", 300000, 2000)
	req.TIF = IOC
	ioc, _, err := svc.PlaceOrder(ctx, customer(uidB), req)
	if err != nil || ioc.Status != OrderCanceled || ioc.FilledLots != 1000 {
		t.Fatalf("ioc %+v %v", ioc, err)
	}
	if got := balance(t, led, uidB, "USDT"); !got.Hold.IsZero() {
		t.Fatalf("ioc residual hold %+v", got)
	}
	// STP: A rests ask, A buys crossing own ask -> canceled, no trade.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a2", 300000, 500)); err != nil {
		t.Fatal(err)
	}
	// A needs USDT to buy; credit via sandbox.
	amt, _ := ledger.ParseAtomic("10000000000000000000000")
	if _, _, err := led.SandboxCreditJournal(ctx, svcActor, uidA, "USDT", amt, "credit-a-usdt-1"); err != nil {
		t.Fatal(err)
	}
	stp, _, err := svc.PlaceOrder(ctx, customer(uidA), limitBuy("a-buy-own", 300000, 500))
	if err != nil || stp.Status != OrderCanceled || stp.RejectReason != "self_trade_prevention" || stp.FilledLots != 0 {
		t.Fatalf("stp %+v %v", stp, err)
	}
	// Market buy with collar below ask: no fill, budget released.
	budget, _ := ledger.ParseAtomic("3000000000000000000000")
	mkt, _, err := svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
		Symbol: "ETHUSDT", Side: Buy, Type: Market_, TIF: IOC,
		PriceTicks: 290000, QuoteBudget: budget, ClientOrderID: "b-mkt-collar"})
	if err != nil || mkt.FilledLots != 0 || mkt.Status != OrderCanceled {
		t.Fatalf("market collar %+v %v", mkt, err)
	}
	// Market buy within collar fills at ask.
	mkt2, _, err := svc.PlaceOrder(ctx, customer(uidB), PlaceRequest{
		Symbol: "ETHUSDT", Side: Buy, Type: Market_, TIF: IOC,
		PriceTicks: 310000, QuoteBudget: budget, ClientOrderID: "b-mkt-1"})
	if err != nil || mkt2.FilledLots != 500 {
		t.Fatalf("market fill %+v %v", mkt2, err)
	}
	assertBooks(t, led)
}

func TestCancelReplacePriority(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	first, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidC), limitSell("c1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	// Replace A: priority resets behind C.
	replaced, err := svc.ReplaceOrder(ctx, customer(uidA), "ETHUSDT", first.ID, limitSell("a1r", 300000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if replaced.Seq <= first.Seq {
		t.Fatalf("replace seq %d <= %d", replaced.Seq, first.Seq)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	trades, _, _ := svc.RecentTrades(ctx, "ETHUSDT", 10)
	if len(trades) != 1 || trades[0].SellerUID != uidC {
		t.Fatalf("replace priority: %+v", trades)
	}
	// Cancel own resting; other user's order is not found.
	if _, err := svc.CancelOrder(ctx, customer(uidB), "ETHUSDT", replaced.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancel other's err %v", err)
	}
	canceled, err := svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", replaced.ID)
	if err != nil || canceled.Status != OrderCanceled {
		t.Fatalf("cancel %+v %v", canceled, err)
	}
	if got := balance(t, led, uidA, "ETH"); !got.Hold.IsZero() {
		t.Fatalf("hold after cancel %+v", got)
	}
	assertBooks(t, led)
}

func TestDeterministicReplayAndSnapshotRecovery(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	place := func(uid string, req PlaceRequest) {
		t.Helper()
		if _, _, err := svc.PlaceOrder(ctx, customer(uid), req); err != nil {
			t.Fatal(err)
		}
	}
	place(uidA, limitSell("a1", 300000, 1000))
	place(uidC, limitSell("c1", 301000, 1000))
	place(uidB, limitBuy("b1", 301000, 1500))
	place(uidB, limitBuy("b2", 299000, 500)) // rests
	cmds, err := svc.Commands(ctx, "ETHUSDT")
	if err != nil || len(cmds) != 4 {
		t.Fatalf("commands %d %v", len(cmds), err)
	}
	depthA, _ := svc.Depth(ctx, "ETHUSDT", 10)
	tradesA, _, _ := svc.RecentTrades(ctx, "ETHUSDT", 10)

	// Fresh service + fresh funded ledger: replay command log.
	svc2, led2 := funded(t)
	store2 := svc2.store.(*MemoryStore)
	epoch, err := store2.ClaimWriter(ctx, "ETHUSDT", svc2.token)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range cmds {
		if err := store2.AppendCommand(ctx, cmd, epoch); err != nil {
			t.Fatal(err)
		}
	}
	// Loading triggers replay + idempotent settlement.
	depthB, err := svc2.Depth(ctx, "ETHUSDT", 10)
	if err != nil {
		t.Fatal(err)
	}
	tradesB, _, _ := svc2.RecentTrades(ctx, "ETHUSDT", 10)
	if fmt.Sprint(depthA.Bids, depthA.Asks) != fmt.Sprint(depthB.Bids, depthB.Asks) {
		t.Fatalf("replay depth differs:\nA %+v\nB %+v", depthA, depthB)
	}
	if len(tradesA) != len(tradesB) {
		t.Fatalf("replay trades %d vs %d", len(tradesA), len(tradesB))
	}
	for _, uid := range []string{uidA, uidB, uidC} {
		for _, asset := range []string{"ETH", "USDT"} {
			a, b := balance(t, led, uid, asset), balance(t, led2, uid, asset)
			if a.Available.Cmp(b.Available) != 0 || a.Hold.Cmp(b.Hold) != 0 {
				t.Fatalf("replay balance %s %s: %+v vs %+v", uid, asset, a, b)
			}
		}
	}
	assertBooks(t, led2)

	// Snapshot recovery: new service over same store+ledger, no double settle.
	before := balance(t, led, uidB, "ETH")
	svc3 := NewService(svc.store, led, []string{"ETHUSDT"})
	if _, err := svc3.Depth(ctx, "ETHUSDT", 10); err != nil {
		t.Fatal(err)
	}
	after := balance(t, led, uidB, "ETH")
	if before.Available.Cmp(after.Available) != 0 {
		t.Fatalf("snapshot recovery double-settled: %+v -> %+v", before, after)
	}
	// Fencing: svc (old epoch) can no longer append.
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b-fenced", 299000, 100)); !errors.Is(err, ErrFenced) {
		t.Fatalf("fenced err %v", err)
	}
	assertBooks(t, led)
}

func TestCrashAfterCommandAppendRecovery(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	// Simulate crash after command append, before apply/settle: append a
	// buy command directly to the store with its hold reserved.
	store := svc.store.(*MemoryStore)
	epoch := svc.epochOf("ETHUSDT")
	buyReq := limitBuy("b-crash", 300000, 1000)
	order := &Order{
		ID: orderIDFor(uidB, "b-crash"), ClientOrderID: "b-crash", OwnerUID: uidB,
		Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC, PriceTicks: 300000,
		QtyLots: 1000, FilledQuote: ledger.Zero(), Status: OrderOpen, Seq: 2,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	m, _ := svc.Market("ETHUSDT")
	holdAsset, holdAmount := holdFor(m, buyReq)
	hold, _, err := led.PlaceHold(ctx, svc.actor, uidB, holdAsset, holdAmount,
		"order:"+order.ID, holdKey(order.ID))
	if err != nil {
		t.Fatal(err)
	}
	order.HoldID, order.HoldAsset = hold.ID, holdAsset
	order.HoldAmount, order.HoldRemaining = holdAmount, holdAmount
	cmd := Command{Symbol: "ETHUSDT", Seq: 2, Kind: "place", Order: order,
		Hash: buyReq.hash(uidB), CreatedAt: order.CreatedAt}
	if err := store.AppendCommand(ctx, cmd, epoch); err != nil {
		t.Fatal(err)
	}
	// New writer recovers: replay applies + settles exactly once.
	svc2 := NewService(store, led, []string{"ETHUSDT"})
	trades, _, err := svc2.RecentTrades(ctx, "ETHUSDT", 10)
	if err != nil || len(trades) != 1 {
		t.Fatalf("recovery trades %+v %v", trades, err)
	}
	if got := balance(t, led, uidB, "ETH"); got.Available.String() != "998000000000000000" {
		t.Fatalf("recovery balance %+v", got)
	}
	svc3 := NewService(store, led, []string{"ETHUSDT"})
	if _, err := svc3.Depth(ctx, "ETHUSDT", 10); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, led, uidB, "ETH"); got.Available.String() != "998000000000000000" {
		t.Fatalf("second recovery double-settled %+v", got)
	}
	assertBooks(t, led)
}

func TestPropertyRandomOrdersConservationNoCross(t *testing.T) {
	ctx := context.Background()
	svc, led := funded(t)
	rng := rand.New(rand.NewSource(42))
	users := []string{uidA, uidB, uidC}
	// Give everyone both assets for random flow.
	for i, uid := range users {
		for _, asset := range []string{"ETH", "USDT"} {
			amt, _ := ledger.ParseAtomic("100000000000000000000000")
			_, _, _ = led.SandboxCreditJournal(ctx, svcActor, uid, asset, amt,
				fmt.Sprintf("prop-credit-%d-%s", i, asset))
		}
	}
	for i := 0; i < 200; i++ {
		side := Buy
		if rng.Intn(2) == 0 {
			side = Sell
		}
		req := PlaceRequest{Symbol: "ETHUSDT", Side: side, Type: Limit, TIF: GTC,
			PriceTicks: 290000 + int64(rng.Intn(20001)), QtyLots: int64(1 + rng.Intn(500)),
			ClientOrderID: fmt.Sprintf("prop-%d", i)}
		if rng.Intn(4) == 0 {
			req.TIF = IOC
		}
		_, _, err := svc.PlaceOrder(ctx, customer(users[rng.Intn(len(users))]), req)
		if err != nil && !errors.Is(err, ledger.ErrInsufficientFunds) {
			t.Fatalf("order %d: %v", i, err)
		}
		depth, err := svc.Depth(ctx, "ETHUSDT", 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(depth.Bids) > 0 && len(depth.Asks) > 0 &&
			depth.Bids[0].PriceTicks >= depth.Asks[0].PriceTicks {
			t.Fatalf("crossed book at %d: bid %d ask %d", i,
				depth.Bids[0].PriceTicks, depth.Asks[0].PriceTicks)
		}
	}
	assertBooks(t, led)
	for _, uid := range users {
		for _, asset := range []string{"ETH", "USDT"} {
			b := balance(t, led, uid, asset)
			if b.Available.Sign() < 0 || b.Hold.Sign() < 0 {
				t.Fatalf("negative balance %s %s %+v", uid, asset, b)
			}
		}
	}
}

func TestMarketDataEmptyAndCandles(t *testing.T) {
	ctx := context.Background()
	svc, _ := funded(t)
	depth, err := svc.Depth(ctx, "SOLUSDT", 10)
	if err != nil || len(depth.Bids) != 0 || len(depth.Asks) != 0 || depth.Seq != 0 {
		t.Fatalf("empty depth %+v %v", depth, err)
	}
	ticker, err := svc.Ticker(ctx, "SOLUSDT")
	if err != nil || ticker.LastTrade != "" || ticker.Trades24h != 0 || ticker.VolumeBase24h != "0" {
		t.Fatalf("empty ticker %+v %v", ticker, err)
	}
	candles, _, err := svc.Candles(ctx, "ETHUSDT", "1m", 10)
	if err != nil || len(candles) != 0 {
		t.Fatalf("empty candles %+v %v", candles, err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("a1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("b1", 300000, 1000)); err != nil {
		t.Fatal(err)
	}
	candles, _, err = svc.Candles(ctx, "ETHUSDT", "1m", 10)
	if err != nil || len(candles) != 1 || candles[0].Open != "3000" || candles[0].VolumeBase != "1" {
		t.Fatalf("candles %+v %v", candles, err)
	}
	ticker, err = svc.Ticker(ctx, "ETHUSDT")
	if err != nil || ticker.LastTrade != "3000" || ticker.Trades24h != 1 || ticker.VolumeQuote24h != "3000" {
		t.Fatalf("ticker %+v %v", ticker, err)
	}
	events, seq, err := svc.EventsAfter(ctx, "ETHUSDT", 1)
	if err != nil || seq != 2 || len(events) == 0 {
		t.Fatalf("events %+v seq %d %v", events, seq, err)
	}
}
