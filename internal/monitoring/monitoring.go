// Package monitoring evaluates alert rules against real metrics and
// health data already present in the app. Rules are stated explicitly
// (id, severity, threshold) and every alert reports whether it is
// firing right now; nothing is invented. Acknowledgements are durable
// (memory + PostgreSQL stores) and recorded with actor + time.
package monitoring

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// ErrValidation is an invalid rule id or acknowledgement input.
var ErrValidation = errors.New("monitoring: validation failed")

// SlowRouteThresholdMs is the stated rule threshold for the slow_route
// alert: a route whose recorded mean latency since process start exceeds
// it fires. The latencies themselves are the app's real in-process
// metrics; the threshold is a configured rule, labelled as such.
const SlowRouteThresholdMs = 1000.0

// SlowRoute is one route's recorded latency summary.
type SlowRoute struct {
	Route string  `json:"route"`
	AvgMs float64 `json:"avg_ms"`
	Count int64   `json:"count"`
}

// Snapshot is the real health/metrics input the rules evaluate.
type Snapshot struct {
	DatabaseOK          bool
	ActiveIncidents     int
	FailedWebhookEvents int
	SlowRoutes          []SlowRoute
}

// Alert is one evaluated rule. Firing=false means the rule was evaluated
// against live data and is quiet — the rule list is always returned in
// full so "no alerts" is a measurement, not an absence of monitoring.
type Alert struct {
	RuleID          string     `json:"rule_id"`
	Severity        string     `json:"severity"` // critical | warning
	Title           string     `json:"title"`
	Detail          string     `json:"detail"`
	Firing          bool       `json:"firing"`
	AcknowledgedBy  string     `json:"acknowledged_by,omitempty"`
	AcknowledgedAt  *time.Time `json:"acknowledged_at,omitempty"`
	AcknowledgeNote string     `json:"acknowledge_note,omitempty"`
}

// RuleIDs lists every rule Evaluate can return.
var RuleIDs = []string{"db_unreachable", "active_incidents", "failed_webhooks", "slow_route"}

// ValidRuleID reports whether id is a known alert rule.
func ValidRuleID(id string) bool {
	for _, r := range RuleIDs {
		if r == id {
			return true
		}
	}
	return false
}

// Evaluate runs all rules against the snapshot.
func Evaluate(s Snapshot) []Alert {
	alerts := []Alert{
		{
			RuleID:   "db_unreachable",
			Severity: "critical",
			Title:    "Database unreachable",
			Detail:   "database ping ok",
			Firing:   !s.DatabaseOK,
		},
		{
			RuleID:   "active_incidents",
			Severity: "warning",
			Title:    "Active incidents",
			Detail:   fmt.Sprintf("%d unresolved incident(s)", s.ActiveIncidents),
			Firing:   s.ActiveIncidents > 0,
		},
		{
			RuleID:   "failed_webhooks",
			Severity: "warning",
			Title:    "Failed webhook events",
			Detail:   fmt.Sprintf("%d custody event(s) in failed status", s.FailedWebhookEvents),
			Firing:   s.FailedWebhookEvents > 0,
		},
	}
	if s.DatabaseOK {
		alerts[0].Detail = "database ping ok"
	} else {
		alerts[0].Detail = "database ping failed"
	}
	// Slow-route rule: fires on the worst offender, if any.
	slow := Alert{
		RuleID:   "slow_route",
		Severity: "warning",
		Title:    "Slow route (mean latency over 1000 ms)",
		Detail:   "no route over the 1000 ms mean-latency threshold",
		Firing:   false,
	}
	worst := ""
	worstMs := 0.0
	for _, r := range s.SlowRoutes {
		if r.AvgMs > worstMs {
			worst, worstMs = r.Route, r.AvgMs
		}
	}
	if worstMs > SlowRouteThresholdMs {
		slow.Firing = true
		slow.Detail = fmt.Sprintf("slowest route %s at %.1f ms mean latency (threshold %.0f ms)",
			worst, worstMs, SlowRouteThresholdMs)
	}
	alerts = append(alerts, slow)
	sort.Slice(alerts, func(i, j int) bool { return alerts[i].RuleID < alerts[j].RuleID })
	return alerts
}
