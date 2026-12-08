package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/zeroexlive/Velix/internal/identity"
)

// V21: audit events carry a unique id. The memory store used to emit
// "aud_mem_"+resource, which collided for every event on one resource.
func TestMemoryAuditIDsUniqueV21(t *testing.T) {
	s := NewMemoryStore()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := s.Audit(ctx, identity.RealmStaff, "vx_actor", "admin.market.create", "BNBUSDT", "req-1"); err != nil {
			t.Fatalf("Audit: %v", err)
		}
	}
	events, err := s.ListAudit(ctx, "", "", "", 10)
	if err != nil {
		t.Fatalf("ListAudit: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("ListAudit = %d events, want 3", len(events))
	}
	seen := map[string]bool{}
	for _, e := range events {
		if e.ID == "" {
			t.Fatal("audit event has empty id")
		}
		if !strings.HasPrefix(e.ID, "aud_") {
			t.Fatalf("audit id %q lacks aud_ prefix", e.ID)
		}
		if seen[e.ID] {
			t.Fatalf("duplicate audit id %q", e.ID)
		}
		seen[e.ID] = true
		if e.Action != "admin.market.create" || e.Resource != "BNBUSDT" {
			t.Fatalf("unexpected event %+v", e)
		}
	}
}
