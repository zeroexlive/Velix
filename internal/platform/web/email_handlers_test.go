package web

import (
	"testing"

	"github.com/zeroexlive/Velix/internal/rbac"
)

func TestEmailHealthDenyMatrixAndMasking(t *testing.T) {
	h, svc, mailer := authTestServer(t)
	seedStaff(t, svc, mailer, "cs2@example.com", []string{rbac.RoleCSAgent})
	seedStaff(t, svc, mailer, "owner2@example.com", []string{rbac.RolePlatformOwner})

	anon := &client{t: t, h: h}
	if code, _, _ := anon.do("GET", "/staff/v1/admin/email/health", nil, false); code != 401 {
		t.Fatalf("anon %d", code)
	}
	cs := enrolStaffMFA(t, h, svc, "cs2@example.com")
	if code, _, _ := cs.do("GET", "/staff/v1/admin/email/health", nil, false); code != 403 {
		t.Fatalf("cs must be denied email health: %d", code)
	}
	owner := enrolStaffMFA(t, h, svc, "owner2@example.com")
	code, body, _ := owner.do("GET", "/staff/v1/admin/email/health", nil, false)
	if code != 200 || body["state"] != "unavailable" || body["configured"] != false {
		t.Fatalf("owner health %d %v", code, body)
	}
	// readyz honestly unavailable when unconfigured.
	code, body, _ = anon.do("GET", "/readyz", nil, false)
	comps, _ := body["components"].(map[string]any)
	if code != 200 || comps["email_delivery"] != "unavailable" {
		t.Fatalf("readyz %d %v", code, comps)
	}
}
