package support

import (
	"context"
	"errors"
	"testing"
)

func TestTicketLifecycleAndInternalNoteIsolation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	tkt, err := svc.CreateTicket(ctx, "vx_alice", "vx_alice", "Deposit missing",
		"deposit", "high", "deposit", "dep_1", "I sent funds yesterday")
	if err != nil {
		t.Fatal(err)
	}
	if tkt.Status != StatusOpen {
		t.Fatalf("status %s", tkt.Status)
	}
	// CS internal note + customer-visible reply.
	if _, err := svc.StaffReply(ctx, "vx_cs1", "cs", tkt.ID,
		"internal: check custody webhook", VisibilityInternal); err != nil {
		t.Fatal(err)
	}
	tkt, err = svc.StaffReply(ctx, "vx_cs1", "cs", tkt.ID,
		"We are checking with custody", VisibilityCustomer)
	if err != nil {
		t.Fatal(err)
	}
	if tkt.Status != StatusWaitingCustomer || tkt.FirstReplyAt == nil {
		t.Fatalf("after staff reply: %+v", tkt)
	}
	// Customer view: no internal note.
	_, msgs, err := svc.CustomerTicket(ctx, "vx_alice", tkt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("customer messages %d, want 2 (internal hidden)", len(msgs))
	}
	for _, m := range msgs {
		if m.Visibility == VisibilityInternal {
			t.Fatal("internal note leaked to customer")
		}
	}
	// Other customer: indistinguishable from missing.
	if _, _, err := svc.CustomerTicket(ctx, "vx_bob", tkt.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-customer read err %v", err)
	}
	if _, err := svc.CustomerReply(ctx, "vx_bob", tkt.ID, "hi"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-customer reply err %v", err)
	}
	// Staff view includes internal note.
	_, staffMsgs, err := svc.StaffTicket(ctx, tkt.ID)
	if err != nil || len(staffMsgs) != 3 {
		t.Fatalf("staff messages %d err %v", len(staffMsgs), err)
	}
	// Assign + escalate + resolve + customer reopen.
	tkt, err = svc.Assign(ctx, tkt.ID, "vx_cs1")
	if err != nil {
		t.Fatal(err)
	}
	tkt, err = svc.Escalate(ctx, "vx_cs1", tkt.ID, EscalateFinance, "needs finance check")
	if err != nil || tkt.EscalatedTo != EscalateFinance || tkt.Status != StatusWaitingInternal {
		t.Fatalf("escalate %+v err %v", tkt, err)
	}
	if _, err := svc.Escalate(ctx, "vx_cs1", tkt.ID, "legal", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad escalation target err %v", err)
	}
	tkt, err = svc.SetStatus(ctx, tkt.ID, StatusResolved)
	if err != nil || tkt.ResolvedAt == nil {
		t.Fatalf("resolve %+v err %v", tkt, err)
	}
	tkt, err = svc.CustomerReply(ctx, "vx_alice", tkt.ID, "still missing")
	if err != nil || tkt.Status != StatusReopened || tkt.ResolvedAt != nil {
		t.Fatalf("reopen %+v err %v", tkt, err)
	}
	// Close then staff customer-visible reply is refused until reopen.
	if _, err := svc.SetStatus(ctx, tkt.ID, StatusClosed); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StaffReply(ctx, "vx_cs1", "cs", tkt.ID, "hello", VisibilityCustomer); !errors.Is(err, ErrState) {
		t.Fatalf("reply on closed err %v", err)
	}
	if _, err := svc.SetStatus(ctx, tkt.ID, StatusResolved); !errors.Is(err, ErrState) {
		t.Fatalf("closed->resolved err %v", err)
	}
	// Queue filters.
	queue, err := svc.Queue(ctx, StatusClosed, "", EscalateFinance, 10)
	if err != nil || len(queue) != 1 {
		t.Fatalf("queue %d err %v", len(queue), err)
	}
}

func TestTicketValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	if _, err := svc.CreateTicket(ctx, "vx_a", "vx_a", "", "other", "", "", "", "body"); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty subject err %v", err)
	}
	if _, err := svc.CreateTicket(ctx, "vx_a", "vx_a", "s", "bogus", "", "", "", "body"); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad category err %v", err)
	}
	if _, err := svc.CreateTicket(ctx, "vx_a", "vx_a", "s", "other", "", "deposit", "", "body"); !errors.Is(err, ErrValidation) {
		t.Fatalf("linked mismatch err %v", err)
	}
}

func TestMacrosAndAnnouncements(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	// Starts empty: no seeded fixtures.
	if macros, _ := svc.Macros(ctx); len(macros) != 0 {
		t.Fatalf("macros seeded: %d", len(macros))
	}
	m, err := svc.CreateMacro(ctx, "vx_lead", "Deposit pending",
		"Your deposit is confirming.", "en")
	if err != nil {
		t.Fatal(err)
	}
	if macros, _ := svc.Macros(ctx); len(macros) != 1 {
		t.Fatalf("macros %d", len(macros))
	}
	if err := svc.DeleteMacro(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteMacro(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double delete err %v", err)
	}

	a, err := svc.CreateAnnouncement(ctx, "vx_admin", "maintenance-window", "maintenance",
		map[string]string{"en": "Maintenance", "fa": "نگهداری"},
		map[string]string{"en": "Sandbox maintenance", "fa": "نگهداری سندباکس"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "draft" {
		t.Fatalf("announcement status %s, want draft", a.Status)
	}
	if a.Category != "maintenance" {
		t.Fatalf("announcement category %q, want maintenance", a.Category)
	}
	if published, _ := svc.Announcements(ctx, "published", 10); len(published) != 0 {
		t.Fatal("draft visible as published")
	}
	if _, err := svc.CreateAnnouncement(ctx, "vx_admin", "Bad Slug", "general",
		map[string]string{"en": "x"}, map[string]string{"en": "y"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad slug err %v", err)
	}
	if _, err := svc.CreateAnnouncement(ctx, "vx_admin", "no-en", "general",
		map[string]string{"fa": "x"}, map[string]string{"fa": "y"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("missing en err %v", err)
	}
	// V19: unknown category rejected; empty category defaults to general.
	if _, err := svc.CreateAnnouncement(ctx, "vx_admin", "bad-category", "urgent",
		map[string]string{"en": "x"}, map[string]string{"en": "y"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad category err %v", err)
	}
	b, err := svc.CreateAnnouncement(ctx, "vx_admin", "no-category", "",
		map[string]string{"en": "General note"}, map[string]string{"en": "No category given."})
	if err != nil || b.Category != "general" {
		t.Fatalf("default category %+v err %v", b, err)
	}
	if _, err := svc.SetAnnouncementCategory(ctx, b.ID, "bogus"); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad category update err %v", err)
	}
	b, err = svc.SetAnnouncementCategory(ctx, b.ID, "policy")
	if err != nil || b.Category != "policy" {
		t.Fatalf("category update %+v err %v", b, err)
	}
	if got, _ := svc.Announcements(ctx, "", 10); len(got) != 2 {
		t.Fatalf("announcements %d, want 2", len(got))
	}
	a, err = svc.SetAnnouncementStatus(ctx, "vx_admin", a.ID, "published")
	if err != nil || a.PublishedAt == nil || a.PublishedBy != "vx_admin" {
		t.Fatalf("publish %+v err %v", a, err)
	}
	if published, _ := svc.Announcements(ctx, "published", 10); len(published) != 1 {
		t.Fatalf("published %d", len(published))
	}
}
