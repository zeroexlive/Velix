package ledger

// V30: memory-store history archival. With tiny hot windows,
// journals/holds/idempotency/outbox evict to the archive file and
// every query path must return identical results.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestMemoryArchiveBoundedWindowsIdenticalQueries(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	store.journalWindow = 8
	store.holdWindow = 8
	store.outboxWindow = 8
	svc := NewService(store, true)
	uid := "vx_archive0000000000000000000001"
	amount, err := ParseAtomic("100000000000")
	if err != nil {
		t.Fatal(err)
	}
	var firstJournal string
	for i := 0; i < 40; i++ {
		j, _, err := svc.SandboxCreditJournal(ctx, svcActor,
			uid, "USDT", amount, fmt.Sprintf("arch-credit-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstJournal = j.ID
		}
	}
	// Eviction is batched at WithTx start; one more credit forces it.
	if _, _, err := svc.SandboxCreditJournal(ctx, svcActor,
		uid, "USDT", amount, "arch-credit-final"); err != nil {
		t.Fatal(err)
	}
	if store.archive.failed {
		t.Fatal("archive fallback taken; file archive must work in tests")
	}
	if len(store.state.journals) > 16 {
		t.Fatalf("hot journals = %d, want bounded near window 8", len(store.state.journals))
	}
	if len(store.archive.journals) == 0 {
		t.Fatal("no journals archived")
	}
	// Archived journal lookup identical.
	j, err := store.JournalByID(ctx, firstJournal)
	if err != nil {
		t.Fatal(err)
	}
	if j.IdempotencyKey != "arch-credit-0" || len(j.Lines) != 2 {
		t.Fatalf("archived journal = %+v", j)
	}
	// Idempotent replay of an archived key returns the original.
	replay, replayed, err := svc.SandboxCreditJournal(ctx, svcActor,
		uid, "USDT", amount, "arch-credit-0")
	if err != nil {
		t.Fatal(err)
	}
	if !replayed || replay.ID != firstJournal {
		t.Fatalf("archived idempotency replay = %s replayed=%v, want %s/true",
			replay.ID, replayed, firstJournal)
	}
	// List merges archive + hot completely.
	all, err := store.ListAllJournals(ctx, "sandbox_credit", 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 41 {
		t.Fatalf("ListAllJournals = %d, want 41", len(all))
	}
	owned, err := store.ListJournals(ctx, uid, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 41 {
		t.Fatalf("ListJournals = %d, want 41", len(owned))
	}
	// Outbox: pending merges archived (oldest) + hot in sequence
	// order; marking an archived event published removes it.
	pending, err := store.OutboxPending(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 41 {
		t.Fatalf("OutboxPending = %d, want 41", len(pending))
	}
	for i := 1; i < len(pending); i++ {
		if pending[i].Sequence <= pending[i-1].Sequence {
			t.Fatalf("outbox sequence order broken at %d", i)
		}
	}
	if err := store.MarkOutboxPublished(ctx, pending[0].ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkOutboxPublished(ctx, pending[0].ID, time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("re-mark = %v, want ErrNotFound (matches PostgreSQL)", err)
	}
	pending, err = store.OutboxPending(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 40 {
		t.Fatalf("OutboxPending after mark = %d, want 40", len(pending))
	}
}

func TestMemoryArchiveHoldsAndRollback(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	store.journalWindow = 4
	store.holdWindow = 4
	store.outboxWindow = 4
	svc := NewService(store, true)
	uid := "vx_archive0000000000000000000002"
	amount, _ := ParseAtomic("100000000000")
	if _, _, err := svc.SandboxCreditJournal(ctx, svcActor,
		uid, "USDT", amount, "arch-hold-fund"); err != nil {
		t.Fatal(err)
	}
	holdAmt, _ := ParseAtomic("1000")
	var firstHold Hold
	for i := 0; i < 20; i++ {
		h, _, err := svc.PlaceHold(ctx, svcActor, uid, "USDT",
			holdAmt, "test", fmt.Sprintf("arch-hold-%d", i))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstHold = h
		}
		if _, _, err := svc.ReleaseHold(ctx, svcActor, h.ID, holdAmt,
			fmt.Sprintf("arch-release-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	// Archived terminal hold still readable and still terminal:
	// releasing again must fail with the state error, not not-found.
	var got Hold
	err := store.WithTx(ctx, func(tx Tx) error {
		var err error
		got, err = tx.HoldByID(ctx, firstHold.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != HoldReleased {
		t.Fatalf("archived hold status = %s, want released", got.Status)
	}
	if _, _, err := svc.ReleaseHold(ctx, svcActor, firstHold.ID, holdAmt,
		"arch-release-again"); err == nil {
		t.Fatal("re-release of archived hold succeeded")
	}
	// Rollback never archives: a failed tx's journal is absent
	// everywhere, including the archive index.
	boom := errors.New("boom")
	err = store.WithTx(ctx, func(tx Tx) error {
		j := Journal{ID: "jrn_rollback_probe", Operation: "probe",
			IdempotencyKey: "arch-rollback", CreatedAt: time.Now()}
		if err := tx.InsertJournal(ctx, j); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("rollback tx err = %v", err)
	}
	if _, err := store.JournalByID(ctx, "jrn_rollback_probe"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back journal lookup = %v, want ErrNotFound", err)
	}
	if _, ok := store.archive.journals["jrn_rollback_probe"]; ok {
		t.Fatal("rolled-back journal entered archive index")
	}
	// Balances intact after archival churn: 20 holds placed and
	// released, available back to the funded amount.
	bals, err := svc.UserBalances(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if len(bals) != 1 || bals[0].Available.String() != amount.String() ||
		bals[0].Hold.String() != "0" {
		t.Fatalf("balances = %+v, want available %s hold 0", bals, amount)
	}
}
