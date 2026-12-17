package trading

// V30 unit-of-work tests: one atomic commit per trading command on
// PostgreSQL (journal append + ledger + checkpoint), fault
// injection proving all-or-nothing, and state-cache eviction on
// command error (memory store path).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/zeroexlive/Velix/internal/ledger"
)

// faultSaveStore fails SaveState once when armed. It forwards
// UnitOfWork so the command still runs in one ambient transaction.
type faultSaveStore struct {
	Store
	armed bool
}

func (f *faultSaveStore) UnitOfWork(ctx context.Context, fn func(ctx context.Context) error) error {
	if u, ok := f.Store.(unitOfWorkStore); ok {
		return u.UnitOfWork(ctx, fn)
	}
	return fn(ctx)
}

func (f *faultSaveStore) SaveState(ctx context.Context, symbol string, epoch int64, st *engineState, now time.Time) error {
	if f.armed {
		f.armed = false
		return errors.New("injected save failure")
	}
	return f.Store.SaveState(ctx, symbol, epoch, st, now)
}

// countingLedgerStore records WithTx calls and whether each joined
// an ambient unit of work.
type countingLedgerStore struct {
	ledger.Store
	txCalls  int
	txJoined int
}

func (c *countingLedgerStore) WithTx(ctx context.Context, fn func(ledger.Tx) error) error {
	c.txCalls++
	if c.Store.InUnitOfWork(ctx) {
		c.txJoined++
	}
	return c.Store.WithTx(ctx, fn)
}

// countingStore records UnitOfWork invocations.
type countingStore struct {
	Store
	uowCalls int
}

func (c *countingStore) UnitOfWork(ctx context.Context, fn func(ctx context.Context) error) error {
	c.uowCalls++
	if u, ok := c.Store.(unitOfWorkStore); ok {
		return u.UnitOfWork(ctx, fn)
	}
	return fn(ctx)
}

func uowTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("VELIX_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("VELIX_TEST_DATABASE_URL not set; live PostgreSQL gate runs in CI")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func cleanSymbol(t *testing.T, pool *pgxpool.Pool, symbol string) {
	t.Helper()
	ctx := context.Background()
	// Advance seq instead of resetting it: trade ids embed seq and
	// ledger journals are append-only, so a reset would collide
	// settle idempotency keys with earlier runs on a shared
	// database. (Production seq never resets either:
	// journal_floor is durable.)
	var base int64
	err := pool.QueryRow(ctx, `SELECT GREATEST(
		COALESCE((SELECT MAX(seq) FROM engine_commands WHERE symbol=$1),0),
		COALESCE((SELECT seq FROM engine_snapshots WHERE symbol=$1),0),
		COALESCE((SELECT journal_floor FROM engine_writers WHERE symbol=$1),0))`,
		symbol).Scan(&base)
	if err != nil {
		t.Fatal(err)
	}
	base += 1000
	for _, q := range []string{
		`DELETE FROM engine_snapshot_deltas WHERE symbol=$1`,
		`DELETE FROM engine_snapshots WHERE symbol=$1`,
		`DELETE FROM engine_commands WHERE symbol=$1`,
		`DELETE FROM engine_archived_events WHERE symbol=$1`,
		`DELETE FROM market_data_events WHERE symbol=$1`,
		`DELETE FROM trades WHERE symbol=$1`,
		`DELETE FROM orders WHERE symbol=$1`,
	} {
		if _, err := pool.Exec(ctx, q, symbol); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO engine_writers (symbol, epoch, token, journal_floor)
		VALUES ($1, 0, 'clean', $2)
		ON CONFLICT (symbol) DO UPDATE SET journal_floor=$2`, symbol, base); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(pool)
	epoch, err := store.ClaimWriter(ctx, symbol, "clean-token")
	if err != nil {
		t.Fatal(err)
	}
	st := newEngineState(symbol)
	st.Seq = base
	if err := store.SaveState(ctx, symbol, epoch, st, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
}

// Every command type runs in exactly one unit of work and every
// ledger transaction joins it (V29 baseline measured 3.00 commits
// per resting place, 3.50 per crossing command, 5.00 per cancel).
func TestUnitOfWorkOneTransactionPerCommand(t *testing.T) {
	pool := uowTestPool(t)
	cleanSymbol(t, pool, "SOLUSDT")
	ctx := context.Background()
	ledStore := &countingLedgerStore{Store: ledger.NewPostgresStore(pool)}
	led := ledger.NewService(ledStore, true)
	store := &countingStore{Store: NewPostgresStore(pool)}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	seller := "vx_uow_sell_" + suffix
	buyer := "vx_uow_buy_" + suffix
	for _, c := range []struct{ uid, asset, amt string }{
		{seller, "SOL", "100000000000000000000"},
		{buyer, "USDT", "100000000000000000000000"},
	} {
		amount, _ := ledger.ParseAtomic(c.amt)
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, c.uid, c.asset, amount,
			"uow-fund-"+suffix+"-"+c.asset); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(store, led, []string{"SOLUSDT"})
	place := func(uid string, side Side, price int64, id string) *Order {
		o, _, err := svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
			Symbol: "SOLUSDT", Side: side, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 10, ClientOrderID: id})
		if err != nil {
			t.Fatalf("place %s: %v", id, err)
		}
		return o
	}
	check := func(name string, fn func()) {
		u0, c0, j0 := store.uowCalls, ledStore.txCalls, ledStore.txJoined
		fn()
		if got := store.uowCalls - u0; got != 1 {
			t.Fatalf("%s: %d units of work, want 1", name, got)
		}
		if ledStore.txCalls-c0 != ledStore.txJoined-j0 {
			t.Fatalf("%s: %d ledger tx, %d joined ambient; all must join",
				name, ledStore.txCalls-c0, ledStore.txJoined-j0)
		}
	}
	var resting *Order
	check("resting place", func() { resting = place(seller, Sell, 300100, "uow-rest-"+suffix) })
	check("resting sell for cross", func() { place(seller, Sell, 300000, "uow-xs-"+suffix) })
	check("crossing buy", func() { place(buyer, Buy, 300000, "uow-xb-"+suffix) })
	check("cancel", func() {
		if _, err := svc.CancelOrder(ctx, customer(seller), "SOLUSDT", resting.ID); err != nil {
			t.Fatal(err)
		}
	})
	check("cancel-all", func() {
		place(seller, Sell, 300200, "uow-ca-"+suffix)
		// The place above is its own command; reset counters by
		// checking cancel-all in a nested check would double
		// count, so assert directly below instead.
	})
	// Cancel-all alone: exactly one unit of work.
	u0 := store.uowCalls
	if _, err := svc.CancelAllForOwner(ctx, "SOLUSDT", seller); err != nil {
		t.Fatal(err)
	}
	if got := store.uowCalls - u0; got != 1 {
		t.Fatalf("cancel-all: %d units of work, want 1", got)
	}
}

// Fault injection at SaveState (after journal append + hold +
// settlement inside the unit of work): the whole command must roll
// back — no journal entry, no trade, no balance/hold change — and
// the same client order id must retry cleanly.
func TestUnitOfWorkAtomicityFaultInjection(t *testing.T) {
	pool := uowTestPool(t)
	cleanSymbol(t, pool, "SOLUSDT")
	ctx := context.Background()
	led := ledger.NewService(ledger.NewPostgresStore(pool), true)
	store := &faultSaveStore{Store: NewPostgresStore(pool)}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	seller := "vx_atom_sell_" + suffix
	buyer := "vx_atom_buy_" + suffix
	for _, c := range []struct{ uid, asset, amt string }{
		{seller, "SOL", "100000000000000000000"},
		{buyer, "USDT", "100000000000000000000000"},
	} {
		amount, _ := ledger.ParseAtomic(c.amt)
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, c.uid, c.asset, amount,
			"atom-fund-"+suffix+"-"+c.asset); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewService(store, led, []string{"SOLUSDT"})
	place := func(uid string, side Side, price int64, id string) (*Order, error) {
		o, _, err := svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
			Symbol: "SOLUSDT", Side: side, Type: Limit, TIF: GTC,
			PriceTicks: price, QtyLots: 10, ClientOrderID: id})
		return o, err
	}
	if _, err := place(seller, Sell, 300000, "atom-xs-"+suffix); err != nil {
		t.Fatal(err)
	}
	buyerBefore := balance(t, led, buyer, "USDT")
	sellerBefore := balance(t, led, seller, "SOL")
	var seqBefore, tradesBefore, journalsBefore int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(MAX(seq),0) FROM engine_commands WHERE symbol='SOLUSDT'`).Scan(&seqBefore); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM trades WHERE symbol='SOLUSDT'`).Scan(&tradesBefore); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM journals`).Scan(&journalsBefore); err != nil {
		t.Fatal(err)
	}

	store.armed = true
	if _, err := place(buyer, Buy, 300000, "atom-xb-"+suffix); err == nil {
		t.Fatal("injected failure did not surface")
	}
	var seqAfter, tradesAfter, journalsAfter int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(MAX(seq),0) FROM engine_commands WHERE symbol='SOLUSDT'`).Scan(&seqAfter); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM trades WHERE symbol='SOLUSDT'`).Scan(&tradesAfter); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM journals`).Scan(&journalsAfter); err != nil {
		t.Fatal(err)
	}
	if seqAfter != seqBefore || tradesAfter != tradesBefore || journalsAfter != journalsBefore {
		t.Fatalf("rollback incomplete: seq %d->%d trades %d->%d journals %d->%d",
			seqBefore, seqAfter, tradesBefore, tradesAfter, journalsBefore, journalsAfter)
	}
	sameBalance := func(a, b ledger.UserBalance) bool {
		return a.Available.String() == b.Available.String() &&
			a.Hold.String() == b.Hold.String()
	}
	if got := balance(t, led, buyer, "USDT"); !sameBalance(got, buyerBefore) {
		t.Fatalf("buyer balance changed on rollback: %+v -> %+v", buyerBefore, got)
	}
	if got := balance(t, led, seller, "SOL"); !sameBalance(got, sellerBefore) {
		t.Fatalf("seller balance changed on rollback: %+v -> %+v", sellerBefore, got)
	}

	// Retry with the same client order id succeeds and fills once.
	order, err := place(buyer, Buy, 300000, "atom-xb-"+suffix)
	if err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	if order.Status != OrderFilled {
		t.Fatalf("retry order status %s, want filled", order.Status)
	}
	trades, _, err := svc.RecentTrades(ctx, "SOLUSDT", 10)
	if err != nil || len(trades) != 1 {
		t.Fatalf("trades after retry: %d, %v; want exactly 1", len(trades), err)
	}
	// Restart recovery reconstructs identical hot state.
	before := soakStateHash(svc.states["SOLUSDT"])
	svc2 := NewService(NewPostgresStore(pool), led, []string{"SOLUSDT"})
	if _, err := svc2.Depth(ctx, "SOLUSDT", 5); err != nil {
		t.Fatal(err)
	}
	if after := soakStateHash(svc2.states["SOLUSDT"]); after != before {
		t.Fatalf("recovery hash mismatch: %s vs %s", before, after)
	}
	assertBooks(t, led)
}

// Memory store: a failed SaveState evicts cached state; the next
// command reloads from snapshot + journal and the same client
// order id replays exactly once (no double hold/settlement).
func TestCommandErrorEvictsStateMemory(t *testing.T) {
	led := ledger.NewService(ledger.NewMemoryStore(), true)
	ctx := context.Background()
	for _, c := range []struct{ uid, asset, amt, key string }{
		{uidA, "ETH", "10000000000000000000", "evict-a-eth"},
		{uidB, "USDT", "100000000000000000000000", "evict-b-usdt"},
	} {
		amount, _ := ledger.ParseAtomic(c.amt)
		if _, _, err := led.SandboxCreditJournal(ctx, svcActor, c.uid, c.asset, amount, c.key); err != nil {
			t.Fatal(err)
		}
	}
	store := &faultSaveStore{Store: NewMemoryStore()}
	svc := NewService(store, led, []string{"ETHUSDT"})
	place := func(uid string, side Side, id string) (*Order, bool, error) {
		return svc.PlaceOrder(ctx, customer(uid), PlaceRequest{
			Symbol: "ETHUSDT", Side: side, Type: Limit, TIF: GTC,
			PriceTicks: 300000, QtyLots: 10, ClientOrderID: id})
	}
	if _, _, err := place(uidA, Sell, "evict-xs"); err != nil {
		t.Fatal(err)
	}
	store.armed = true
	if _, _, err := place(uidB, Buy, "evict-xb"); err == nil {
		t.Fatal("injected failure did not surface")
	}
	// Same client id: state reloads via replay; the durable
	// command replays the original (filled) order exactly once.
	order, replayed, err := place(uidB, Buy, "evict-xb")
	if err != nil {
		t.Fatalf("retry after eviction: %v", err)
	}
	if !replayed || order.Status != OrderFilled {
		t.Fatalf("retry replayed=%v status=%s, want replayed filled", replayed, order.Status)
	}
	trades, _, err := svc.RecentTrades(ctx, "ETHUSDT", 10)
	if err != nil || len(trades) != 1 {
		t.Fatalf("trades %d, %v; want exactly 1", len(trades), err)
	}
	assertBooks(t, led)
}
