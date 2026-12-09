package monitoring

import (
	"context"
	"testing"
)

// V22: alert rules evaluate against real snapshot data; acknowledgements
// persist in the memory store.
func TestEvaluate(t *testing.T) {
	quiet := Evaluate(Snapshot{DatabaseOK: true})
	if len(quiet) != 4 {
		t.Fatalf("want 4 rules, got %d", len(quiet))
	}
	for _, a := range quiet {
		if a.Firing {
			t.Fatalf("healthy snapshot must not fire %s: %+v", a.RuleID, a)
		}
	}
	firing := Evaluate(Snapshot{DatabaseOK: false, ActiveIncidents: 2,
		FailedWebhookEvents: 1,
		SlowRoutes:          []SlowRoute{{Route: "GET /x", AvgMs: 1500, Count: 10}}})
	byID := map[string]Alert{}
	for _, a := range firing {
		byID[a.RuleID] = a
	}
	for _, id := range RuleIDs {
		if !byID[id].Firing {
			t.Fatalf("rule %s must fire on the bad snapshot", id)
		}
	}
	if !ValidRuleID("db_unreachable") || ValidRuleID("nope") {
		t.Fatal("rule id validation")
	}
	// Slow-route threshold is a stated rule: 1000 ms exactly does not fire.
	edge := Evaluate(Snapshot{DatabaseOK: true,
		SlowRoutes: []SlowRoute{{Route: "GET /x", AvgMs: 1000, Count: 5}}})
	if edge[3].Firing {
		t.Fatal("1000 ms mean must not fire (threshold is over 1000 ms)")
	}
}

func TestMemoryAckStore(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	if err := s.Acknowledge(ctx, "nope", "vx_1", ""); err == nil {
		t.Fatal("unknown rule must refuse acknowledgement")
	}
	if err := s.Acknowledge(ctx, "db_unreachable", "vx_1", "paging dba"); err != nil {
		t.Fatal(err)
	}
	acks, err := s.ListAcks(ctx)
	if err != nil || len(acks) != 1 || acks["db_unreachable"].By != "vx_1" {
		t.Fatalf("acks: %v %v", acks, err)
	}
}
