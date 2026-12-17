package trading

// V28 correctness proof for bounded command-journal growth
// (docs/engine-persistence.md V28): pruning at compaction keeps a
// bounded retained window behind the snapshot tip, never removes
// anything recovery replays, keeps AppendCommand seq continuity
// exact via the journal floor (even at retention 0), and a stale
// writer cannot prune.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Service level: with a small retention window the journal stays
// bounded across many compactions and restart recovery (snapshot +
// retained tail) is byte-identical, balances included.
func TestV28JournalPruningRecovery(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	store.journalRetention = 100
	led := fundedLedger(t)
	svc := fundedOn(t, store, led)

	const orders = 3*snapshotEvery + 44 // several compactions
	for i := 0; i < orders; i++ {
		if _, _, err := svc.PlaceOrder(ctx, customer(uidA),
			limitSell(fmt.Sprintf("v28-prune-%d", i), 300000+int64(i), 10)); err != nil {
			t.Fatal(err)
		}
	}
	store.mu.Lock()
	retained := len(store.commands["ETHUSDT"])
	floor := store.journalFloor["ETHUSDT"]
	var minSeq int64
	if retained > 0 {
		minSeq = store.commands["ETHUSDT"][0].Seq
	}
	store.mu.Unlock()
	// Bound: retention window + at most one compaction interval of
	// uncompacted tail.
	if retained > 100+snapshotEvery {
		t.Fatalf("journal retained %d commands, want <= %d", retained, 100+snapshotEvery)
	}
	if floor <= 0 {
		t.Fatal("journal floor did not advance; nothing was pruned")
	}
	if minSeq != floor+1 {
		t.Fatalf("retained journal starts at seq %d, want floor+1=%d", minSeq, floor+1)
	}

	before := stateJSON(t, svc, "ETHUSDT")
	balA := balance(t, led, uidA, "ETH")
	restarted := fundedOn(t, store, led)
	if got := stateJSON(t, restarted, "ETHUSDT"); got != before {
		t.Fatal("recovered state differs after journal pruning")
	}
	if got := balance(t, led, uidA, "ETH"); got != balA {
		t.Fatalf("balance changed across pruned recovery %+v -> %+v", balA, got)
	}
	// Trading continues after recovery on the pruned journal.
	if _, _, err := restarted.PlaceOrder(ctx, customer(uidA),
		limitSell("v28-prune-after", 400000, 10)); err != nil {
		t.Fatalf("place after pruned recovery: %v", err)
	}
	assertBooks(t, led)
}

// Store level, retention 0 (prune everything the snapshot covers):
// the floor alone must keep seq continuity exact — the next append
// is accepted at tip+1 and a gap is still refused. A stale-epoch
// SaveState must not prune.
func TestV28JournalFloorContinuity(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	store.journalRetention = 0
	epoch, err := store.ClaimWriter(ctx, "ETHUSDT", "tok")
	if err != nil {
		t.Fatal(err)
	}
	st := newEngineState("ETHUSDT")
	appendAndSave := func(seq int64) {
		t.Helper()
		cmd := Command{Symbol: "ETHUSDT", Seq: seq, Kind: "halt", CreatedAt: svcNow()}
		if err := store.AppendCommand(ctx, cmd, epoch); err != nil {
			t.Fatalf("append seq %d: %v", seq, err)
		}
		st.Seq = seq
		if err := store.SaveState(ctx, "ETHUSDT", epoch, st, svcNow()); err != nil {
			t.Fatalf("save seq %d: %v", seq, err)
		}
	}
	// First save compacts (first base) and prunes seq 1 entirely.
	appendAndSave(1)
	store.mu.Lock()
	retained, floor := len(store.commands["ETHUSDT"]), store.journalFloor["ETHUSDT"]
	store.mu.Unlock()
	if retained != 0 || floor != 1 {
		t.Fatalf("after prune-all: retained=%d floor=%d, want 0/1", retained, floor)
	}
	// Continuity from the floor: seq 2 accepted, seq 4 (gap) refused.
	appendAndSave(2)
	gap := Command{Symbol: "ETHUSDT", Seq: 4, Kind: "halt", CreatedAt: svcNow()}
	if err := store.AppendCommand(ctx, gap, epoch); !errors.Is(err, ErrSequenceGap) {
		t.Fatalf("gap append after pruning: %v, want ErrSequenceGap", err)
	}
	// Advance to the next compaction (seq 257): journal pruned to 0.
	for seq := int64(3); seq <= 257; seq++ {
		appendAndSave(seq)
	}
	store.mu.Lock()
	retained, floor = len(store.commands["ETHUSDT"]), store.journalFloor["ETHUSDT"]
	store.mu.Unlock()
	if retained != 0 || floor != 257 {
		t.Fatalf("after second prune-all: retained=%d floor=%d, want 0/257", retained, floor)
	}
	// Recovery needs only commands after the tip: none retained,
	// snapshot tip is current.
	loaded, ok, err := store.LoadState(ctx, "ETHUSDT")
	if err != nil || !ok || loaded.Seq != 257 {
		t.Fatalf("LoadState after prune-all: ok=%v seq=%v err=%v", ok, loaded, err)
	}
	// Stale writer cannot prune: append one command, then a
	// stale-epoch compaction attempt must leave it retained.
	cmd := Command{Symbol: "ETHUSDT", Seq: 258, Kind: "halt", CreatedAt: svcNow()}
	if err := store.AppendCommand(ctx, cmd, epoch); err != nil {
		t.Fatal(err)
	}
	st.Seq = 258
	if err := store.SaveState(ctx, "ETHUSDT", epoch+99, st, svcNow()); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale epoch save: %v, want ErrFenced", err)
	}
	store.mu.Lock()
	retained, floor = len(store.commands["ETHUSDT"]), store.journalFloor["ETHUSDT"]
	store.mu.Unlock()
	if retained != 1 || floor != 257 {
		t.Fatalf("stale writer pruned: retained=%d floor=%d, want 1/257", retained, floor)
	}
}

// Live PostgreSQL: pruning deletes rows and advances the durable
// floor in the compaction transaction; append continuity and
// LoadState recovery hold afterwards. Uses SOLUSDT, cleaned first.
func TestPostgresJournalPruning(t *testing.T) {
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; live PostgreSQL gate runs in CI")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, q := range []string{
		`DELETE FROM engine_snapshot_deltas WHERE symbol='SOLUSDT'`,
		`DELETE FROM engine_snapshots WHERE symbol='SOLUSDT'`,
		`DELETE FROM engine_commands WHERE symbol='SOLUSDT'`,
		`DELETE FROM orders WHERE symbol='SOLUSDT'`,
		`UPDATE engine_writers SET journal_floor=0 WHERE symbol='SOLUSDT'`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	store := NewPostgresStore(pool)
	store.journalRetention = 100
	epoch, err := store.ClaimWriter(ctx, "SOLUSDT", "v28-test-token")
	if err != nil {
		t.Fatal(err)
	}
	st := newEngineState("SOLUSDT")
	const total = 600
	for seq := int64(1); seq <= total; seq++ {
		cmd := Command{Symbol: "SOLUSDT", Seq: seq, Kind: "halt", CreatedAt: svcNow()}
		if err := store.AppendCommand(ctx, cmd, epoch); err != nil {
			t.Fatalf("append seq %d: %v", seq, err)
		}
		st.Seq = seq
		if err := store.SaveState(ctx, "SOLUSDT", epoch, st, svcNow()); err != nil {
			t.Fatalf("save seq %d: %v", seq, err)
		}
	}
	// Compactions at seq 1, 257, 513; last prune through 513-100=413.
	var count int64
	var minSeq, floor int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MIN(seq),0)
		FROM engine_commands WHERE symbol='SOLUSDT'`).Scan(&count, &minSeq); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT journal_floor FROM engine_writers
		WHERE symbol='SOLUSDT'`).Scan(&floor); err != nil {
		t.Fatal(err)
	}
	if floor != 413 || minSeq != 414 || count != total-413 {
		t.Fatalf("pruned journal: floor=%d min=%d count=%d, want 413/414/%d",
			floor, minSeq, count, total-413)
	}
	// Continuity + recovery after pruning.
	cmd := Command{Symbol: "SOLUSDT", Seq: total + 1, Kind: "halt", CreatedAt: svcNow()}
	if err := store.AppendCommand(ctx, cmd, epoch); err != nil {
		t.Fatalf("append after pruning: %v", err)
	}
	gap := Command{Symbol: "SOLUSDT", Seq: total + 3, Kind: "halt", CreatedAt: svcNow()}
	if err := store.AppendCommand(ctx, gap, epoch); !errors.Is(err, ErrSequenceGap) {
		t.Fatalf("gap append after pruning: %v, want ErrSequenceGap", err)
	}
	loaded, ok, err := store.LoadState(ctx, "SOLUSDT")
	if err != nil || !ok || loaded.Seq != 513 {
		t.Fatalf("LoadState after pruning: ok=%v err=%v", ok, err)
	}
	// Stale writer cannot prune on PG either.
	st.Seq = total + 1
	if err := store.SaveState(ctx, "SOLUSDT", epoch+99, st, svcNow()); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale epoch save: %v, want ErrFenced", err)
	}
	if err := pool.QueryRow(ctx, `SELECT journal_floor FROM engine_writers
		WHERE symbol='SOLUSDT'`).Scan(&floor); err != nil {
		t.Fatal(err)
	}
	if floor != 413 {
		t.Fatalf("stale writer advanced floor to %d", floor)
	}
}
