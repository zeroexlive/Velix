package web

import (
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

// Session device is captured at login (coarse UA families + masked IP
// prefix, never raw UA/full IP/location) and monitoring carries a real
// 14-day activity series from stored timestamps.
func TestSessionDeviceAndMonitoringSeries(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "secobs@example.com", []string{rbac.RoleSecurityAdmin})
	seedStaff(t, svc, mailer, "csobs@example.com", []string{rbac.RoleCSAgent})

	c := &client{t: t, h: h, ua: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36"}
	if code, body, _ := c.do("POST", "/api/v1/auth/register",
		map[string]any{"email": "obs@example.com", "password": pw}, false); code != 201 {
		t.Fatalf("register %d %v", code, body)
	}
	if code, _, _ := c.do("POST", "/api/v1/auth/verify-email",
		map[string]any{"token": mailer.tokens["verify_email|obs@example.com"]}, false); code != 200 {
		t.Fatalf("verify %d", code)
	}
	if code, body, _ := c.do("POST", "/api/v1/auth/login",
		map[string]any{"email": "obs@example.com", "password": pw}, false); code != 200 {
		t.Fatalf("login %d %v", code, body)
	}
	code, body, _ := c.do("GET", "/api/v1/auth/sessions", nil, false)
	if code != 200 {
		t.Fatalf("sessions %d %v", code, body)
	}
	sessions := body["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("sessions %v", sessions)
	}
	sess := sessions[0].(map[string]any)
	if sess["browser"] != "Chrome" || sess["os"] != "Windows" ||
		sess["device_class"] != "desktop" || sess["ip_prefix"] != "127.0.0.0/24" {
		t.Fatalf("session device %v", sess)
	}

	sec := enrolStaffMFA(t, h, svc, "secobs@example.com")
	code, body, _ = sec.do("GET", "/staff/v1/admin/monitoring", nil, false)
	if code != 200 {
		t.Fatalf("monitoring %d %v", code, body)
	}
	series, ok := body["activity_series"].([]any)
	if !ok || len(series) != 14 {
		t.Fatalf("activity_series %v", body["activity_series"])
	}
	last := series[13].(map[string]any)
	for _, k := range []string{"date", "orders", "trades", "tickets", "deposits", "withdrawals"} {
		if _, ok := last[k]; !ok {
			t.Fatalf("series day missing %s: %v", k, last)
		}
	}
	cs := enrolStaffMFA(t, h, svc, "csobs@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/monitoring", nil, false); code != 403 {
		t.Fatalf("CS monitoring = %d want 403", code)
	}
}
