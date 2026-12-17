package trading

// V27 delta snapshot segments: reconstruction from base + delta
// chain must equal the full snapshot byte-for-byte, V26-format
// bases (no deltas) must keep loading, torn/corrupt segments must
// be rejected, and the chain must rebase at maxDeltaChain.

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func liveSeq(svc *Service, symbol string) int64 {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	return svc.states[symbol].Seq
}

// fillToCompaction places resting sells until the state seq is a
// compaction tip (1 + k*snapshotEvery), so LoadSnapshot must
// reconstruct exactly the live state.
func fillToCompaction(t *testing.T, svc *Service, prefix string) {
	t.Helper()
	ctx := context.Background()
	for i := 0; ; i++ {
		seq := liveSeq(svc, "ETHUSDT")
		if seq > snapshotEvery && (seq-1)%snapshotEvery == 0 {
			return
		}
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("%s-%d", prefix, i), 400000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestV27DeltaReconstructionEqualsFull(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }

	place := func(uid string, req PlaceRequest) *Order {
		o, _, err := svc.PlaceOrder(ctx, customer(uid), req)
		if err != nil {
			t.Fatalf("place %+v: %v", req, err)
		}
		return o
	}
	// Resting + partial cross + cancel.
	resting := place(uidA, limitSell("v27-rest-1", 300000, 10))
	place(uidA, limitSell("v27-rest-2", 301000, 10))
	place(uidB, limitBuy("v27-cross-1", 300000, 4))
	if _, err := svc.CancelOrder(ctx, customer(uidA), "ETHUSDT", resting.ID); err != nil {
		t.Fatal(err)
	}
	// Iceberg refresh (display remaining + priority seq mutation).
	place(uidA, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: PostOnly,
		PriceTicks: 302000, QtyLots: 100, ClientOrderID: "v27-ice", DisplayLots: 10})
	place(uidB, limitBuy("v27-ice-buy", 302000, 25))
	// OCO pair: filling the limit leg cancels the stop sibling.
	place(uidC, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 303000, QtyLots: 10, ClientOrderID: "v27-oco-limit", OCOGroup: "v27-oco"})
	place(uidC, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 290000, QtyLots: 10, ClientOrderID: "v27-oco-stop", OCOGroup: "v27-oco",
		TriggerTicks: 295000})
	place(uidB, limitBuy("v27-oco-buy", 303000, 10))
	// Stop pending, then triggered by a lower print.
	place(uidC, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 285000, QtyLots: 5, ClientOrderID: "v27-stop", TriggerTicks: 290000})
	place(uidA, limitSell("v27-low-ask", 288000, 5))
	place(uidB, limitBuy("v27-low-buy", 288000, 5))
	// Trailing stop pending (peak mutation on later prints).
	place(uidC, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 280000, QtyLots: 5, ClientOrderID: "v27-trail", TrailingBps: 500})
	// Rejected post-only (would cross the 301000 ask... book may have
	// moved; use an aggressive price that certainly crosses).
	rej := place(uidB, PlaceRequest{Symbol: "ETHUSDT", Side: Buy, Type: Limit, TIF: PostOnly,
		PriceTicks: 399000, QtyLots: 10, ClientOrderID: "v27-rejected"})
	if rej.Status != OrderRejected {
		t.Fatalf("post-only status %s, want rejected", rej.Status)
	}
	// Expiry: advance command time past ExpiresAt.
	expires := now.Add(time.Hour)
	place(uidA, PlaceRequest{Symbol: "ETHUSDT", Side: Sell, Type: Limit, TIF: GTC,
		PriceTicks: 310000, QtyLots: 5, ClientOrderID: "v27-exp", ExpiresAt: &expires})
	now = now.Add(2 * time.Hour)
	place(uidA, limitSell("v27-after-exp", 311000, 10))
	// Halt/resume + cancel-all for uidC.
	if _, err := svc.SetHalted(ctx, "ETHUSDT", true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetHalted(ctx, "ETHUSDT", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CancelAllForOwner(ctx, "ETHUSDT", uidC); err != nil {
		t.Fatal(err)
	}

	// Fill well past two compactions, landing exactly on a tip.
	for i := 0; i < 900; i++ {
		place(uidA, limitSell(fmt.Sprintf("v27-fill-%d", i), 400000+int64(i), 10))
	}
	fillToCompaction(t, svc, "v27-tip")

	store.mu.Lock()
	deltas := append([]storedDelta(nil), store.deltas["ETHUSDT"]...)
	base := store.snapshots["ETHUSDT"]
	store.mu.Unlock()
	if len(deltas) < 2 {
		t.Fatalf("deltas %d, want >= 2 (base seq %d)", len(deltas), base.Seq)
	}
	live := stateJSON(t, svc, "ETHUSDT")
	snap, ok, err := store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok {
		t.Fatalf("load snapshot ok=%v err=%v", ok, err)
	}
	if snap.State != live {
		t.Fatal("base+delta reconstruction differs from full live state")
	}
	if snap.Seq != liveSeq(svc, "ETHUSDT") {
		t.Fatalf("snapshot tip %d, live seq %d", snap.Seq, liveSeq(svc, "ETHUSDT"))
	}
	// Delta segments are far smaller than the full state they avoid
	// re-marshalling.
	last := deltas[len(deltas)-1]
	if len(last.Payload)*3 > len(live) {
		t.Fatalf("last delta %d bytes vs full state %d: not incremental", len(last.Payload), len(live))
	}
	// Restart recovery from base+chain+journal is identical.
	restarted := fundedOn(t, store, led)
	restarted.Now = svc.Now
	if got := stateJSON(t, restarted, "ETHUSDT"); got != live {
		t.Fatal("restarted state differs")
	}
	assertBooks(t, led)
}

func TestV27OldFormatBaseStillLoads(t *testing.T) {
	ctx := context.Background()
	led := fundedLedger(t)
	old := NewMemoryStore()
	svc := fundedOn(t, old, led)
	for i := 0; i < 20; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v27-old-%d", i), 300000+int64(i), 5)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := svc.PlaceOrder(ctx, customer(uidB), limitBuy("v27-old-buy", 300000, 5)); err != nil {
		t.Fatal(err)
	}
	// Simulate a V26 store: full base snapshot only, journal intact,
	// no delta table content.
	live := stateJSON(t, svc, "ETHUSDT")
	seq := liveSeq(svc, "ETHUSDT")
	store := NewMemoryStore()
	old.mu.Lock()
	store.commands["ETHUSDT"] = append([]Command(nil), old.commands["ETHUSDT"]...)
	old.mu.Unlock()
	store.snapshots["ETHUSDT"] = Snapshot{Symbol: "ETHUSDT", Seq: seq, State: live,
		Checksum: checksum(live), UpdatedAt: svc.Now()}

	snap, ok, err := store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok || snap.State != live || snap.Seq != seq {
		t.Fatalf("old-format load ok=%v seq=%d err=%v", ok, snap.Seq, err)
	}
	// New writer recovers from the old base and compacts deltas on it.
	svc2 := fundedOn(t, store, led)
	if got := stateJSON(t, svc2, "ETHUSDT"); got != live {
		t.Fatal("recovery from old-format base differs")
	}
	for i := 0; i < 300; i++ {
		if _, _, err := svc2.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v27-new-%d", i), 400000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	// Old base tip is seq, so compactions land at seq+256, seq+512...
	for i := 0; liveSeq(svc2, "ETHUSDT") < seq+2*snapshotEvery; i++ {
		if _, _, err := svc2.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v27-new-tip-%d", i), 500000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	store.mu.Lock()
	nDeltas := len(store.deltas["ETHUSDT"])
	baseSeq := store.snapshots["ETHUSDT"].Seq
	store.mu.Unlock()
	if nDeltas == 0 || baseSeq != seq {
		t.Fatalf("deltas %d on base seq %d, want deltas on old base %d", nDeltas, baseSeq, seq)
	}
	snap, ok, err = store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok {
		t.Fatalf("load after delta ok=%v err=%v", ok, err)
	}
	if snap.State != stateJSON(t, svc2, "ETHUSDT") {
		t.Fatal("old base + new delta reconstruction differs")
	}
	assertBooks(t, led)
}

func TestV27TornOrCorruptDeltaRejected(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)
	for i := 0; i < 300; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v27-torn-%d", i), 300000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	store.mu.Lock()
	if len(store.deltas["ETHUSDT"]) == 0 {
		store.mu.Unlock()
		t.Fatal("expected a delta segment")
	}
	orig := store.deltas["ETHUSDT"][0]
	store.mu.Unlock()

	mutate := func(fn func(*storedDelta)) {
		store.mu.Lock()
		sd := orig
		fn(&sd)
		store.deltas["ETHUSDT"][0] = sd
		store.mu.Unlock()
	}
	restore := func() {
		store.mu.Lock()
		store.deltas["ETHUSDT"][0] = orig
		store.mu.Unlock()
	}
	// Tampered payload (checksum now wrong).
	mutate(func(sd *storedDelta) { sd.Payload = `{"v":1,"symbol":"ETHUSDT","seq":257,"prev_seq":1}` })
	if _, _, err := store.LoadSnapshot(ctx, "ETHUSDT"); err == nil {
		t.Fatal("tampered delta accepted")
	}
	// Torn write: truncated payload, original checksum.
	mutate(func(sd *storedDelta) { sd.Payload = sd.Payload[:len(sd.Payload)/2] })
	if _, _, err := store.LoadSnapshot(ctx, "ETHUSDT"); err == nil {
		t.Fatal("torn delta accepted")
	}
	// Chain gap with a valid checksum (prev_seq rewritten).
	mutate(func(sd *storedDelta) {
		var d snapshotDelta
		if err := json.Unmarshal([]byte(sd.Payload), &d); err != nil {
			t.Fatal(err)
		}
		d.PrevSeq = 999
		raw, err := d.marshal()
		if err != nil {
			t.Fatal(err)
		}
		sd.Payload, sd.PrevSeq, sd.Checksum = raw, 999, checksum(raw)
	})
	if _, _, err := store.LoadSnapshot(ctx, "ETHUSDT"); err == nil {
		t.Fatal("delta chain gap accepted")
	}
	// Unknown version with a valid checksum.
	mutate(func(sd *storedDelta) {
		var d snapshotDelta
		if err := json.Unmarshal([]byte(sd.Payload), &d); err != nil {
			t.Fatal(err)
		}
		d.Version = 99
		raw, err := d.marshal()
		if err != nil {
			t.Fatal(err)
		}
		sd.Payload, sd.Checksum = raw, checksum(raw)
	})
	if _, _, err := store.LoadSnapshot(ctx, "ETHUSDT"); err == nil {
		t.Fatal("unknown delta version accepted")
	}
	restore()
	if _, ok, err := store.LoadSnapshot(ctx, "ETHUSDT"); err != nil || !ok {
		t.Fatalf("restored delta load ok=%v err=%v", ok, err)
	}
	// Recovery still works from the intact chain + journal.
	restarted := fundedOn(t, store, led)
	if got := stateJSON(t, restarted, "ETHUSDT"); got != stateJSON(t, svc, "ETHUSDT") {
		t.Fatal("recovery after corrupt-delta probes differs")
	}
}

func TestV27ChainRebasesAtCap(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)
	for i := 0; i < 300; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v27-rebase-%d", i), 300000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	// Pretend the chain is at the cap; next compaction must rebase.
	store.mu.Lock()
	cache := store.caches["ETHUSDT"]
	cache.chain = maxDeltaChain
	store.caches["ETHUSDT"] = cache
	store.mu.Unlock()
	fillToCompaction(t, svc, "v27-rebase-tip")
	store.mu.Lock()
	nDeltas := len(store.deltas["ETHUSDT"])
	baseSeq := store.snapshots["ETHUSDT"].Seq
	store.mu.Unlock()
	if nDeltas != 0 {
		t.Fatalf("deltas %d after rebase, want 0", nDeltas)
	}
	if baseSeq != liveSeq(svc, "ETHUSDT") {
		t.Fatalf("base seq %d, live %d", baseSeq, liveSeq(svc, "ETHUSDT"))
	}
	snap, ok, err := store.LoadSnapshot(ctx, "ETHUSDT")
	if err != nil || !ok || snap.State != stateJSON(t, svc, "ETHUSDT") {
		t.Fatalf("rebase load ok=%v err=%v equal=%v", ok, err, snap.State == stateJSON(t, svc, "ETHUSDT"))
	}
}
