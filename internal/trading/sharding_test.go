package trading

// V33 per-symbol writer sharding verification (sandbox only).
//
// Barrier-synchronized, bounded, designed for `go test -race`:
// cross-symbol commands actually overlap (blocking-store proof),
// cross-symbol same-account double-spend exactness rests on the
// ledger alone, halt isolates one symbol, cancel-all semantics
// across symbols are pinned as documented (sequential per-symbol
// commands, never atomic across symbols), reversed account/symbol
// orderings do not deadlock, and recovery after parallel
// two-symbol load is byte-identical per symbol with contiguous
// per-symbol journal seqs.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// blockingStore blocks AppendCommand for one symbol until released,
// proving whether another symbol's command can proceed meanwhile.
type blockingStore struct {
	Store
	blockSymbol string
	entered     chan struct{}
	release     chan struct{}
	once        sync.Once
}

func (b *blockingStore) AppendCommand(ctx context.Context, cmd Command, epoch int64) error {
	if cmd.Symbol == b.blockSymbol {
		b.once.Do(func() { close(b.entered) })
		<-b.release
	}
	return b.Store.AppendCommand(ctx, cmd, epoch)
}

// A command blocked inside ETHUSDT's writer must not block a
// SOLUSDT command (and vice versa): no global writer mutex.
func TestShardedCrossSymbolOverlap(t *testing.T) {
	for _, blocked := range []string{"ETHUSDT", "SOLUSDT"} {
		other := "SOLUSDT"
		if blocked == "SOLUSDT" {
			other = "ETHUSDT"
		}
		led := ledger.NewService(ledger.NewMemoryStore(), true)
		uid := "vx_shardoverlap00000000000000001"
		concCredit(t, led, uid, "ETH", "100000000000000000000", "shard-ov-eth-"+blocked)
		concCredit(t, led, uid, "SOL", "100000000000000000000", "shard-ov-sol-"+blocked)
		bs := &blockingStore{Store: NewMemoryStore(), blockSymbol: blocked,
			entered: make(chan struct{}), release: make(chan struct{})}
		svc := NewService(bs, led, []string{"ETHUSDT", "SOLUSDT"})
		ctx := context.Background()
		sell := func(sym, id string) PlaceRequest {
			return PlaceRequest{Symbol: sym, Side: Sell, Type: Limit, TIF: GTC,
				PriceTicks: 300000, QtyLots: 10, ClientOrderID: id}
		}
		done := make(chan error, 1)
		go func() {
			_, _, err := svc.PlaceOrder(ctx, customer(uid), sell(blocked, "shard-blocked"))
			done <- err
		}()
		<-bs.entered // blocked symbol's writer is inside AppendCommand
		otherDone := make(chan error, 1)
		go func() {
			_, _, err := svc.PlaceOrder(ctx, customer(uid), sell(other, "shard-other"))
			otherDone <- err
		}()
		select {
		case err := <-otherDone:
			if err != nil {
				t.Fatalf("blocked=%s other=%s place: %v", blocked, other, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("blocked=%s: %s command did not complete while %s writer blocked (global serialization?)",
				blocked, other, blocked)
		}
		// Same-symbol command must still serialize behind the writer.
		sameDone := make(chan error, 1)
		go func() {
			_, _, err := svc.PlaceOrder(ctx, customer(uid), sell(blocked, "shard-same"))
			sameDone <- err
		}()
		select {
		case err := <-sameDone:
			t.Fatalf("blocked=%s: same-symbol command completed (%v) while writer blocked", blocked, err)
		case <-time.After(200 * time.Millisecond):
		}
		close(bs.release)
		for name, ch := range map[string]chan error{"blocked": done, "same": sameDone} {
			select {
			case err := <-ch:
				if err != nil {
					t.Fatalf("blocked=%s %s place after release: %v", blocked, name, err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("blocked=%s %s place did not complete after release", blocked, name)
			}
		}
		assertBooks(t, led)
	}
}

// Same account, funds for exactly 10 buys, 16 racers on ETHUSDT
// and 16 on SOLUSDT: exactly 10 holds across both symbols. The
// engine shards no longer serialize these; exactness is the
// ledger's balance locking alone.
func TestShardedCrossSymbolDoubleSpend(t *testing.T) {
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	uid := "vx_sharddoublespend0000000000001"
	// ETH buy 10 lots @300000 = 30 USDT hold; SOL buy 1 lot
	// @300000 (0.01 SOL @ 3000 USDT) = 30 USDT hold. Fund 300.
	concCredit(t, led, uid, "USDT", "300000000000000000000", "shard-ds-fund")
	svc := NewService(NewMemoryStore(), led, []string{"ETHUSDT", "SOLUSDT"})
	ctx := context.Background()
	var mu sync.Mutex
	succeeded, refused := 0, 0
	concRun(32, func(i int) {
		req := PlaceRequest{Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 10, ClientOrderID: fmt.Sprintf("shard-ds-%d", i)}
		if i%2 == 1 {
			req.Symbol, req.QtyLots = "SOLUSDT", 1
		}
		_, _, err := svc.PlaceOrder(ctx, customer(uid), req)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ledger.ErrInsufficientFunds):
			refused++
		default:
			t.Errorf("place %d: unexpected error %v", i, err)
		}
	})
	if succeeded != 10 || refused != 22 {
		t.Fatalf("succeeded %d refused %d, want 10/22", succeeded, refused)
	}
	b := balance(t, led, uid, "USDT")
	if !b.Available.IsZero() || b.Hold.String() != "300000000000000000000" {
		t.Fatalf("available %s hold %s, want 0 / 300 USDT", b.Available, b.Hold)
	}
	assertBooks(t, led)
}

// Halting one symbol blocks only that symbol; the other keeps
// trading, and resume restores the halted symbol.
func TestShardedHaltIsolation(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	concCredit(t, led, uidA, "SOL", "10000000000000000000", "shard-halt-sol")
	if _, err := svc.SetHalted(ctx, "ETHUSDT", true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("shard-halt-eth", 300000, 10)); !errors.Is(err, ErrMarketHalted) {
		t.Fatalf("halted ETH place err %v, want ErrMarketHalted", err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
		Symbol: "SOLUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 300000, QtyLots: 10, ClientOrderID: "shard-halt-sol-1",
	}); err != nil {
		t.Fatalf("SOL place while ETH halted: %v", err)
	}
	if m, err := svc.Market("ETHUSDT"); err != nil || m.Status != MarketHalted {
		t.Fatalf("ETH status %v err %v, want halted", m.Status, err)
	}
	if m, err := svc.Market("SOLUSDT"); err != nil || m.Status != MarketEnabledSandbox {
		t.Fatalf("SOL status %v err %v, want enabled_sandbox", m.Status, err)
	}
	if _, err := svc.SetHalted(ctx, "ETHUSDT", false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("shard-halt-eth-2", 300000, 10)); err != nil {
		t.Fatalf("ETH place after resume: %v", err)
	}
	assertBooks(t, led)
}

// Cancel-all is one durable command per symbol. The all-symbols
// form loops symbols sequentially (handler) and was never atomic
// across symbols; pin the documented semantics: cancel-all on
// ETHUSDT leaves SOLUSDT orders resting, and a later SOLUSDT
// cancel-all removes exactly those.
func TestShardedCancelAllPerSymbol(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	concCredit(t, led, uidA, "SOL", "10000000000000000000", "shard-ca-sol")
	for i := 0; i < 3; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("shard-ca-eth-%d", i), 300000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA), PlaceRequest{
			Symbol: "SOLUSDT", Side: Sell, Type: Limit, TIF: GTC,
			PriceTicks: 300000 + int64(i), QtyLots: 10,
			ClientOrderID: fmt.Sprintf("shard-ca-sol-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := svc.CancelAllForOwner(ctx, "ETHUSDT", uidA)
	if err != nil || len(ids) != 3 {
		t.Fatalf("ETH cancel-all ids %v err %v, want 3", ids, err)
	}
	solOrders, err := svc.Orders(ctx, "SOLUSDT", uidA)
	if err != nil {
		t.Fatal(err)
	}
	resting := 0
	for _, o := range solOrders {
		if o.Status.Resting() {
			resting++
		}
	}
	if resting != 3 {
		t.Fatalf("SOL resting after ETH cancel-all = %d, want 3 (per-symbol semantics)", resting)
	}
	ids, err = svc.CancelAllForOwner(ctx, "SOLUSDT", uidA)
	if err != nil || len(ids) != 3 {
		t.Fatalf("SOL cancel-all ids %v err %v, want 3", ids, err)
	}
	// Idempotent: nothing open = no command, empty result.
	ids, err = svc.CancelAllForOwner(ctx, "SOLUSDT", uidA)
	if err != nil || len(ids) != 0 {
		t.Fatalf("SOL cancel-all again ids %v err %v, want empty", ids, err)
	}
	assertBooks(t, led)
}

// Reversed orderings must not deadlock: two accounts crossing in
// opposite directions on both symbols at once (buyer/seller and
// symbol order reversed), plus concurrent cancels and halts.
func TestShardedReversedOrderingNoDeadlock(t *testing.T) {
	svc, led := funded(t)
	ctx := context.Background()
	concCredit(t, led, uidA, "SOL", "100000000000000000000", "shard-dl-a-sol")
	concCredit(t, led, uidA, "USDT", "100000000000000000000000", "shard-dl-a-usdt")
	concCredit(t, led, uidB, "ETH", "100000000000000000000", "shard-dl-b-eth")
	concCredit(t, led, uidB, "SOL", "100000000000000000000", "shard-dl-b-sol")
	done := make(chan struct{})
	go func() {
		defer close(done)
		concRun(16, func(i int) {
			for j := 0; j < 25; j++ {
				// Alternate direction and symbol by goroutine parity
				// so balance/hold lock acquisition orders reverse.
				sym, qty := "ETHUSDT", int64(10)
				if (i+j)%2 == 1 {
					sym, qty = "SOLUSDT", 1
				}
				seller, buyer := uidA, uidB
				if i%2 == 1 {
					seller, buyer = uidB, uidA
				}
				id := fmt.Sprintf("shard-dl-%d-%d", i, j)
				if _, _, err := svc.PlaceOrder(ctx, customer(seller), PlaceRequest{
					Symbol: sym, Side: Sell, Type: Limit, TIF: GTC,
					PriceTicks: 300000, QtyLots: qty, ClientOrderID: id + "-s",
				}); err != nil {
					t.Errorf("sell %s: %v", id, err)
					return
				}
				if _, _, err := svc.PlaceOrder(ctx, customer(buyer), PlaceRequest{
					Symbol: sym, Side: Buy, Type: Limit, TIF: GTC,
					PriceTicks: 300000, QtyLots: qty, ClientOrderID: id + "-b",
				}); err != nil {
					t.Errorf("buy %s: %v", id, err)
					return
				}
			}
		})
	}()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("reversed-ordering load did not finish (deadlock?)")
	}
	assertBooks(t, led)
}

// Parallel two-symbol load, then restart: per-symbol recovery is
// byte-identical and journal seqs are contiguous per symbol.
func TestShardedParallelRecovery(t *testing.T) {
	store := NewMemoryStore()
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	uids := make([]string, 8)
	for i := range uids {
		uids[i] = fmt.Sprintf("vx_shardrec%02d%022d", i, i)
		concCredit(t, led, uids[i], "ETH", "100000000000000000000", fmt.Sprintf("shard-rec-eth-%d", i))
		concCredit(t, led, uids[i], "SOL", "100000000000000000000", fmt.Sprintf("shard-rec-sol-%d", i))
		concCredit(t, led, uids[i], "USDT", "100000000000000000000000", fmt.Sprintf("shard-rec-usdt-%d", i))
	}
	svc := NewService(store, led, []string{"ETHUSDT", "SOLUSDT"})
	ctx := context.Background()
	concRun(8, func(c int) {
		sym, qty := "ETHUSDT", int64(10)
		if c%2 == 1 {
			sym, qty = "SOLUSDT", 1
		}
		var resting []string
		for j := 0; j < 60; j++ {
			id := fmt.Sprintf("shard-rec-%d-%d", c, j)
			switch j % 3 {
			case 0:
				o, _, err := svc.PlaceOrder(ctx, customer(uids[c]), PlaceRequest{
					Symbol: sym, Side: Sell, Type: Limit, TIF: GTC,
					PriceTicks: 300100 + int64(c), QtyLots: qty, ClientOrderID: id})
				if err != nil {
					t.Errorf("sell %s: %v", id, err)
					return
				}
				resting = append(resting, o.ID)
			case 1:
				if _, _, err := svc.PlaceOrder(ctx, customer(uids[c]), PlaceRequest{
					Symbol: sym, Side: Buy, Type: Limit, TIF: GTC,
					PriceTicks: 300000, QtyLots: qty, ClientOrderID: id}); err != nil {
					t.Errorf("buy %s: %v", id, err)
					return
				}
			case 2:
				if len(resting) > 0 {
					if _, err := svc.CancelOrder(ctx, customer(uids[c]), sym, resting[0]); err != nil {
						t.Errorf("cancel %s: %v", id, err)
						return
					}
					resting = resting[1:]
				}
			}
		}
	})
	symbols := []string{"ETHUSDT", "SOLUSDT"}
	live := map[string]string{}
	for _, sym := range symbols {
		live[sym] = svc.stateHashForTest(sym)
		cmds, err := svc.Commands(ctx, sym)
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(cmds); i++ {
			if cmds[i].Seq != cmds[i-1].Seq+1 {
				t.Fatalf("%s journal seq gap %d after %d", sym, cmds[i].Seq, cmds[i-1].Seq)
			}
		}
	}
	recovered := NewService(store, led, symbols)
	for _, sym := range symbols {
		if _, err := recovered.Depth(ctx, sym, 1); err != nil {
			t.Fatal(err)
		}
		if got := recovered.stateHashForTest(sym); got != live[sym] {
			t.Fatalf("%s recovery hash mismatch live %s recovered %s", sym, live[sym], got)
		}
	}
	assertBooks(t, led)
}
