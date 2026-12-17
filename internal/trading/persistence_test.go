package trading

// V25 correctness proof for journal-first persistence with periodic
// snapshot compaction (docs/engine-persistence.md): restart recovery
// equivalence, replay idempotence, crash-after-append recovery, and
// corruption rejection. The snapshot may lag the journal by up to
// snapshotEvery-1 commands; recovery must still be identical.

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// fundedOn builds a service on a caller-owned store so a "restarted"
// service can recover from the same journal + snapshot.
func fundedOn(t *testing.T, store Store, led *ledger.Service) *Service {
	t.Helper()
	return NewService(store, led, []string{"ETHUSDT", "SOLUSDT"})
}

func fundedLedger(t *testing.T) *ledger.Service {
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
	credit(uidA, "ETH", "1000000000000000000000", "v25-a-eth")      // 1000 ETH
	credit(uidB, "USDT", "1000000000000000000000000", "v25-b-usdt") // 1M USDT
	credit(uidC, "ETH", "1000000000000000000000", "v25-c-eth")
	credit(uidC, "USDT", "1000000000000000000000000", "v25-c-usdt")
	return led
}

func stateJSON(t *testing.T, svc *Service, symbol string) string {
	t.Helper()
	m, err := svc.Market(symbol)
	if err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	st, err := svc.ensureLoaded(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := st.marshal()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Resting + crossing + cancel + halt/resume, then restart: recovered
// state must marshal byte-identically, and recovering a second time
// (replay idempotence) must change nothing, balances included.
func TestV25RestartRecoveryEquivalence(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)

	place := func(uid string, req PlaceRequest) *Order {
		o, _, err := svc.PlaceOrder(ctx, customer(uid), req)
		if err != nil {
			t.Fatalf("place %+v: %v", req, err)
		}
		return o
	}
	resting := place(uidA, limitSell("v25-rest-1", 300000, 10))
	place(uidA, limitSell("v25-rest-2", 301000, 10))
	buy := place(uidB, PlaceRequest{Symbol: "ETHUSDT", Side: Buy, Type: Limit,
		TIF: GTC, PriceTicks: 300000, QtyLots: 4, ClientOrderID: "v25-cross-1"})
	if buy.FilledLots != 4 {
		t.Fatalf("crossing buy filled %d, want 4", buy.FilledLots)
	}
	if _, err := svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", resting.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetHalted(ctx, "ETHUSDT", true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetHalted(ctx, "ETHUSDT", false); err != nil {
		t.Fatal(err)
	}
	place(uidA, limitSell("v25-rest-3", 302000, 5))

	before := stateJSON(t, svc, "ETHUSDT")
	balA := balance(t, led, uidA, "ETH")
	balB := balance(t, led, uidB, "USDT")

	for restart := 1; restart <= 2; restart++ {
		svc = fundedOn(t, store, led)
		if got := stateJSON(t, svc, "ETHUSDT"); got != before {
			t.Fatalf("restart %d: recovered state differs\nbefore: %s\nafter:  %s", restart, before, got)
		}
		if got := balance(t, led, uidA, "ETH"); got != balA {
			t.Fatalf("restart %d: uidA ETH balance changed %+v -> %+v", restart, balA, got)
		}
		if got := balance(t, led, uidB, "USDT"); got != balB {
			t.Fatalf("restart %d: uidB USDT balance changed %+v -> %+v", restart, balB, got)
		}
	}
	assertBooks(t, led)
}

// Past a compaction boundary the snapshot lags the journal, bounded
// by snapshotEvery; recovery from snapshot + journal tail is still
// identical. Checkpoints with a stale epoch are refused even when no
// compaction is due.
func TestV25SnapshotCompactionLag(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)

	const orders = snapshotEvery + 44
	for i := 0; i < orders; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v25-lag-%d", i), 300000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	snap, ok, err := store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok {
		t.Fatalf("snapshot ok=%v err=%v", ok, err)
	}
	if snap.Seq >= orders {
		t.Fatalf("snapshot seq %d should lag state seq %d (compaction, not per-order write)", snap.Seq, orders)
	}
	if lag := int64(orders) - snap.Seq; lag >= snapshotEvery {
		t.Fatalf("snapshot lag %d exceeds bound %d", lag, snapshotEvery)
	}

	before := stateJSON(t, svc, "ETHUSDT")
	restarted := fundedOn(t, store, led)
	if got := stateJSON(t, restarted, "ETHUSDT"); got != before {
		t.Fatal("recovered state differs after compaction-lagged snapshot")
	}

	// Stale-epoch checkpoint refused even though nothing would write.
	st := newEngineState("ETHUSDT")
	st.Seq = orders
	if err := store.SaveState(ctx, "ETHUSDT", 999999, st, svcNow()); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale epoch checkpoint: %v, want ErrFenced", err)
	}
}

// Crash after journal append but before apply/save: the command is
// durable, so recovery replays it and the order exists exactly once.
func TestV25CrashAfterAppendRecovery(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("v25-crash-0", 300000, 10)); err != nil {
		t.Fatal(err)
	}

	// Simulate the crash window: a place command appended to the
	// journal (as PlaceOrder does before matching) whose apply/save
	// never happened.
	m, err := svc.Market("ETHUSDT")
	if err != nil {
		t.Fatal(err)
	}
	holdAsset, holdAmount := holdFor(m, limitSell("v25-crash-1", 299000, 3))
	now := svc.Now()
	order := &Order{
		ID: orderIDFor(uidA, "v25-crash-1"), ClientOrderID: "v25-crash-1",
		OwnerUID: uidA, Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 299000, QtyLots: 3, FilledQuote: ledger.Zero(),
		Status: OrderOpen, Seq: 2, CreatedAt: now, UpdatedAt: now,
		HoldAsset: holdAsset, HoldAmount: holdAmount, HoldRemaining: holdAmount,
		PrioritySeq: 2, MakerFeeBps: m.MakerFeeBps, TakerFeeBps: m.TakerFeeBps,
		FeeSnapshot: true,
	}
	req := limitSell("v25-crash-1", 299000, 3)
	cmd := Command{Symbol: "ETHUSDT", Seq: 2, Kind: "place", Order: order, CreatedAt: now}
	cmd.Hash = req.hash(uidA)
	svc.mu.Lock()
	epoch := svc.epochs["ETHUSDT"]
	svc.mu.Unlock()
	if err := store.AppendCommand(ctx, cmd, epoch); err != nil {
		t.Fatal(err)
	}

	restarted := fundedOn(t, store, led)
	orders, err := restarted.Orders(ctx, "ETHUSDT", uidA)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, o := range orders {
		if o.ClientOrderID == "v25-crash-1" {
			found++
			if o.Status != OrderOpen || o.RemainingLots() != 3 {
				t.Fatalf("recovered crash order %+v", o)
			}
		}
	}
	if found != 1 {
		t.Fatalf("crash-appended order recovered %d times, want 1", found)
	}
	assertBooks(t, led)
}

// Corruption is rejected, never silently trusted: a tampered snapshot
// fails its checksum; a journal seq gap fails replay; a gap append is
// refused at write time.
func TestV25CorruptionRejected(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)
	if _, _, err := svc.PlaceOrder(ctx, customer(uidA), limitSell("v25-corrupt-0", 300000, 10)); err != nil {
		t.Fatal(err)
	}

	// Gap append refused.
	svc.mu.Lock()
	epoch := svc.epochs["ETHUSDT"]
	svc.mu.Unlock()
	gap := Command{Symbol: "ETHUSDT", Seq: 99, Kind: "halt", CreatedAt: svc.Now()}
	if err := store.AppendCommand(ctx, gap, epoch); !errors.Is(err, ErrSequenceGap) {
		t.Fatalf("gap append: %v, want ErrSequenceGap", err)
	}

	// Tampered snapshot rejected by checksum.
	store.mu.Lock()
	snap := store.snapshots["ETHUSDT"]
	snap.State = `{"symbol":"ETHUSDT","seq":1,"orders":{},"order_ids":[],"trades":[],"events":[],"client_index":{},"client_hash":{}}`
	store.snapshots["ETHUSDT"] = snap
	store.mu.Unlock()
	if _, _, err := store.LoadSnapshot(ctx, "ETHUSDT"); err == nil {
		t.Fatal("tampered snapshot accepted")
	}
	restarted := fundedOn(t, store, led)
	if _, err := restarted.Orders(ctx, "ETHUSDT", uidA); err == nil {
		t.Fatal("recovery from tampered snapshot accepted")
	}
}
