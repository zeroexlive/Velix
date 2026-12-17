package ledger

import (
	"context"
	"errors"
	"testing"
)

// V26: memory transactions apply in place with an undo log instead of
// cloning all state. A failed (or panicking) transaction must leave
// every map, slice, sequence and derived index exactly as before.
func TestMemoryTxRollback(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	acc := UserAvailable("vx_u1", "ETH")
	boom := errors.New("boom")

	// Baseline committed state.
	err := store.WithTx(ctx, func(tx Tx) error {
		if err := tx.EnsureAccounts(ctx, []Account{acc}); err != nil {
			return err
		}
		if err := tx.SetBalance(ctx, acc.ID, FromInt(100)); err != nil {
			return err
		}
		if err := tx.InsertJournal(ctx, Journal{ID: "jrn_base"}); err != nil {
			return err
		}
		if err := tx.PutIdempotency(ctx, "key-base", "hash-base", "jrn_base"); err != nil {
			return err
		}
		if err := tx.CreateHold(ctx, Hold{ID: "hold_base", JournalID: "jrn_base"}); err != nil {
			return err
		}
		if err := tx.CreateAdjustment(ctx, Adjustment{ID: "adj_base", IdempotencyKey: "adj-key-base"}); err != nil {
			return err
		}
		if err := tx.InsertOutbox(ctx, OutboxEvent{ID: "evt_base"}); err != nil {
			return err
		}
		return tx.InsertInbox(ctx, "prov", "evt-1", "hash-1", "accepted", nil)
	})
	if err != nil {
		t.Fatal(err)
	}

	// Failing transaction mutating existing keys and adding new ones.
	err = store.WithTx(ctx, func(tx Tx) error {
		if err := tx.SetBalance(ctx, acc.ID, FromInt(999)); err != nil {
			return err
		}
		if err := tx.EnsureAccounts(ctx, []Account{UserAvailable("vx_u2", "ETH")}); err != nil {
			return err
		}
		if err := tx.InsertJournal(ctx, Journal{ID: "jrn_new"}); err != nil {
			return err
		}
		if err := tx.PutIdempotency(ctx, "key-base", "hash-other", "jrn_new"); err != nil {
			return err
		}
		if err := tx.PutIdempotency(ctx, "key-new", "hash-new", "jrn_new"); err != nil {
			return err
		}
		if err := tx.UpdateHold(ctx, Hold{ID: "hold_base", JournalID: "jrn_new"}); err != nil {
			return err
		}
		if err := tx.CreateHold(ctx, Hold{ID: "hold_new", JournalID: "jrn_new2"}); err != nil {
			return err
		}
		if err := tx.UpdateAdjustment(ctx, Adjustment{ID: "adj_base", IdempotencyKey: "adj-key-other"}); err != nil {
			return err
		}
		if err := tx.CreateAdjustment(ctx, Adjustment{ID: "adj_new", IdempotencyKey: "adj-key-new"}); err != nil {
			return err
		}
		if err := tx.InsertOutbox(ctx, OutboxEvent{ID: "evt_new"}); err != nil {
			return err
		}
		if err := tx.RecordInboxDelivery(ctx, "prov", "evt-1"); err != nil {
			return err
		}
		if err := tx.InsertInbox(ctx, "prov", "evt-2", "hash-2", "accepted", nil); err != nil {
			return err
		}
		if err := tx.InsertQuarantine(ctx, "prov", "evt-1", "hash-x", nil); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}

	// Panicking transaction also rolls back.
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		_ = store.WithTx(ctx, func(tx Tx) error {
			_ = tx.SetBalance(ctx, acc.ID, FromInt(555))
			panic(boom)
		})
	}()

	// Everything is exactly the baseline.
	err = store.WithTx(ctx, func(tx Tx) error {
		b, err := tx.BalanceForUpdate(ctx, acc.ID)
		if err != nil || b.Cmp(FromInt(100)) != 0 {
			t.Fatalf("balance %v %v", b, err)
		}
		if _, err := tx.BalanceForUpdate(ctx, UserAvailable("vx_u2", "ETH").ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("u2 balance err %v", err)
		}
		if _, err := tx.JournalByID(ctx, "jrn_new"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("jrn_new err %v", err)
		}
		hash, jid, found, err := tx.Idempotency(ctx, "key-base")
		if err != nil || !found || hash != "hash-base" || jid != "jrn_base" {
			t.Fatalf("idempotency %q %q %v %v", hash, jid, found, err)
		}
		if _, _, found, _ := tx.Idempotency(ctx, "key-new"); found {
			t.Fatal("key-new survived rollback")
		}
		hold, err := tx.HoldByJournal(ctx, "jrn_base")
		if err != nil || hold.ID != "hold_base" {
			t.Fatalf("hold by journal %+v %v", hold, err)
		}
		if _, err := tx.HoldByJournal(ctx, "jrn_new"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("hold jrn_new err %v", err)
		}
		if _, err := tx.HoldByID(ctx, "hold_new"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("hold_new err %v", err)
		}
		adj, err := tx.AdjustmentByKey(ctx, "adj-key-base")
		if err != nil || adj.ID != "adj_base" {
			t.Fatalf("adj by key %+v %v", adj, err)
		}
		if _, err := tx.AdjustmentByKey(ctx, "adj-key-other"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("adj other err %v", err)
		}
		if _, err := tx.AdjustmentByID(ctx, "adj_new"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("adj_new err %v", err)
		}
		if _, _, found, _ := tx.InboxByID(ctx, "prov", "evt-2"); found {
			t.Fatal("evt-2 survived rollback")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := store.OutboxPending(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].ID != "evt_base" || pending[0].Sequence != 1 {
		t.Fatalf("outbox %+v %v", pending, err)
	}
	inbox, err := store.ListInbox(ctx, 10)
	if err != nil || len(inbox) != 1 || inbox[0].Attempts != 1 {
		t.Fatalf("inbox %+v %v", inbox, err)
	}
}
