package account

import (
	"context"
	"strings"
	"testing"
)

func TestAPIKeyLifecycleAndScopes(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	key, secret, err := svc.CreateAPIKey(ctx, "vx_user1", "bot", []string{ScopeRead}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "vxk_") || key.Prefix != secret[:12] {
		t.Fatalf("secret/prefix %q %q", secret, key.Prefix)
	}
	// Listed keys never expose hash/secret.
	list, err := svc.ListAPIKeys(ctx, "vx_user1")
	if err != nil || len(list) != 1 || list[0].SecretHash != nil {
		t.Fatalf("list %+v %v", list, err)
	}
	got, err := svc.AuthenticateAPIKey(ctx, secret, "127.0.0.1")
	if err != nil || got.ID != key.ID || !got.HasScope(ScopeRead) || got.HasScope(ScopeTrade) {
		t.Fatalf("auth %+v %v", got, err)
	}
	if got.LastUsedAt == nil {
		// Touch happens in store; re-authenticate returns stored copy.
		got, _ = svc.AuthenticateAPIKey(ctx, secret, "127.0.0.1")
		if got.LastUsedAt == nil {
			t.Fatal("last_used_at not recorded")
		}
	}
	// Other owner cannot revoke; owner can; revoked key refused.
	if err := svc.RevokeAPIKey(ctx, "vx_other", key.ID); err == nil {
		t.Fatal("cross-owner revoke allowed")
	}
	if err := svc.RevokeAPIKey(ctx, "vx_user1", key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, secret, "127.0.0.1"); err == nil {
		t.Fatal("revoked key authenticated")
	}
	// Bad scope / bad IP rejected.
	if _, _, err := svc.CreateAPIKey(ctx, "vx_user1", "x", []string{"withdraw"}, nil); err == nil {
		t.Fatal("withdraw scope accepted")
	}
	if _, _, err := svc.CreateAPIKey(ctx, "vx_user1", "x", nil, []string{"not-an-ip"}); err == nil {
		t.Fatal("bad ip allowlist accepted")
	}
	// IP allowlist enforced (exact + CIDR).
	_, secret2, err := svc.CreateAPIKey(ctx, "vx_user1", "ip", []string{ScopeTrade},
		[]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, secret2, "192.168.1.1"); err == nil {
		t.Fatal("ip-denied key authenticated")
	}
	k2, err := svc.AuthenticateAPIKey(ctx, secret2, "10.1.2.3")
	if err != nil || !k2.HasScope(ScopeRead) || !k2.HasScope(ScopeTrade) {
		t.Fatalf("trade key %+v %v", k2, err)
	}
}

func TestNotificationsDedupPrefsAndRead(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	created, err := svc.Notify(ctx, "vx_u", KindOrderFilled, "jrn_1", "trade_settlement", "journal:jrn_1:vx_u")
	if err != nil || !created {
		t.Fatalf("notify %v %v", created, err)
	}
	// Replay never double-notifies.
	created, err = svc.Notify(ctx, "vx_u", KindOrderFilled, "jrn_1", "trade_settlement", "journal:jrn_1:vx_u")
	if err != nil || created {
		t.Fatalf("dedup %v %v", created, err)
	}
	// Preference off suppresses category; security always records.
	prefs := DefaultPreferences("vx_u")
	prefs.Trades = false
	if _, err := svc.PutPreferences(ctx, prefs); err != nil {
		t.Fatal(err)
	}
	created, _ = svc.Notify(ctx, "vx_u", KindOrderFilled, "jrn_2", "x", "journal:jrn_2:vx_u")
	if created {
		t.Fatal("preference-off notification created")
	}
	created, _ = svc.Notify(ctx, "vx_u", KindSecurity, "", "password changed", "security:vx_u:1")
	if !created {
		t.Fatal("security notification suppressed")
	}
	list, unread, err := svc.Notifications(ctx, "vx_u", false, 50)
	if err != nil || len(list) != 2 || unread != 2 {
		t.Fatalf("list %d unread %d %v", len(list), unread, err)
	}
	// Cross-user mark-read denied.
	if err := svc.MarkRead(ctx, "vx_other", list[0].ID); err == nil {
		t.Fatal("cross-user mark read allowed")
	}
	if err := svc.MarkAllRead(ctx, "vx_u"); err != nil {
		t.Fatal(err)
	}
	_, unread, _ = svc.Notifications(ctx, "vx_u", false, 50)
	if unread != 0 {
		t.Fatalf("unread %d", unread)
	}
}

func TestLoginEventsOwnOnly(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore())
	svc.RecordLoginEvent(ctx, "vx_u", "customer", true, "ok", "127.0.0.1", "ua")
	svc.RecordLoginEvent(ctx, "vx_u", "customer", false, "invalid_credentials", "127.0.0.1", "ua")
	svc.RecordLoginEvent(ctx, "", "customer", false, "invalid_credentials", "127.0.0.1", "ua")
	events, err := svc.LoginEvents(ctx, "vx_u", 50)
	if err != nil || len(events) != 2 || events[0].Success {
		t.Fatalf("events %+v %v", events, err)
	}
	other, _ := svc.LoginEvents(ctx, "vx_other", 50)
	if len(other) != 0 {
		t.Fatal("login events leaked")
	}
}
