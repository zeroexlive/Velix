package ledger

import (
	"context"
	"errors"
	"testing"
)

func TestListAdjustmentsAndQuarantineRelease(t *testing.T) {
	ctx := context.Background()
	s := testService()
	mustCredit(t, s, uidA, "TRX", 100, "credit-bg-a")
	adj, _, err := s.ProposeAdjustment(ctx, maker, uidA, "TRX", "credit", FromInt(5), "fix", "adj-bg-1")
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListAdjustments(ctx, "proposed", 10)
	if err != nil || len(list) != 1 || list[0].ID != adj.ID {
		t.Fatalf("list proposed %+v %v", list, err)
	}
	if list, err = s.ListAdjustments(ctx, "approved", 10); err != nil || len(list) != 0 {
		t.Fatalf("list approved %+v %v", list, err)
	}
	if _, err = s.ListAdjustments(ctx, "bogus", 10); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad status %v", err)
	}

	if _, err := s.ReceiveInbox(ctx, "custodium:sandbox", "evt-bg", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReceiveInbox(ctx, "custodium:sandbox", "evt-bg", []byte(`{"a":2}`)); !errors.Is(err, ErrInboxAltered) {
		t.Fatalf("altered %v", err)
	}
	inbox, err := s.ListInbox(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	var hash string
	for _, rec := range inbox {
		if rec.Status == "quarantined" {
			hash = rec.BodyHash
		}
	}
	if hash == "" {
		t.Fatalf("no quarantined record %+v", inbox)
	}
	if _, err := s.ReleaseQuarantine(ctx, "custodium:sandbox", "evt-bg", hash, "staff1", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("reason required %v", err)
	}
	rec, err := s.ReleaseQuarantine(ctx, "custodium:sandbox", "evt-bg", hash, "staff1", "altered duplicate discarded")
	if err != nil || rec.Status != "quarantine_released" || rec.ReleasedBy != "staff1" || rec.ReleasedAt == nil {
		t.Fatalf("release %+v %v", rec, err)
	}
	if _, err := s.ReleaseQuarantine(ctx, "custodium:sandbox", "evt-bg", hash, "staff1", "again please"); !errors.Is(err, ErrAdjustmentState) {
		t.Fatalf("double release %v", err)
	}
	if _, err := s.ReleaseQuarantine(ctx, "custodium:sandbox", "evt-none", hash, "staff1", "no such event"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing release %v", err)
	}
	// Original accepted event untouched: identical redelivery still duplicate.
	status, err := s.ReceiveInbox(ctx, "custodium:sandbox", "evt-bg", []byte(`{"a":1}`))
	if err != nil || status != "duplicate" {
		t.Fatalf("original after release %s %v", status, err)
	}
}
