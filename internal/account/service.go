package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"time"
)

type Service struct {
	Store Store
	Now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{Store: store, Now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func hashSecret(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

const maxAPIKeys = 10

// CreateAPIKey mints a key; the secret is returned exactly once and only
// its SHA-256 hash is stored.
func (s *Service) CreateAPIKey(ctx context.Context, uid, name string, scopes, ipAllowlist []string) (APIKey, string, error) {
	return s.CreateAPIKeyWithExpiry(ctx, uid, name, scopes, ipAllowlist, nil)
}

// CreateAPIKeyWithExpiry is CreateAPIKey with an optional expiry; an expiry
// must be in the future.
func (s *Service) CreateAPIKeyWithExpiry(ctx context.Context, uid, name string, scopes, ipAllowlist []string, expiresAt *time.Time) (APIKey, string, error) {
	name = strings.TrimSpace(name)
	if uid == "" || name == "" || len(name) > 64 {
		return APIKey{}, "", fmt.Errorf("%w: name required (max 64 chars)", ErrValidation)
	}
	if len(scopes) == 0 {
		scopes = []string{ScopeRead}
	}
	seen := map[string]bool{}
	for _, sc := range scopes {
		if sc != ScopeRead && sc != ScopeTrade {
			return APIKey{}, "", fmt.Errorf("%w: unknown scope %q", ErrValidation, sc)
		}
		seen[sc] = true
	}
	scopes = scopes[:0]
	for _, sc := range []string{ScopeRead, ScopeTrade} {
		if seen[sc] {
			scopes = append(scopes, sc)
		}
	}
	for _, entry := range ipAllowlist {
		entry = strings.TrimSpace(entry)
		if net.ParseIP(entry) == nil {
			if _, _, err := net.ParseCIDR(entry); err != nil {
				return APIKey{}, "", fmt.Errorf("%w: invalid ip allowlist entry %q", ErrValidation, entry)
			}
		}
	}
	// V21: never store a nil slice — the Postgres api_keys columns are NOT
	// NULL, and a create with no ip_allowlist (or an empty scope list that
	// survived filtering) previously failed with a 500 null-value error.
	if scopes == nil {
		scopes = []string{}
	}
	if ipAllowlist == nil {
		ipAllowlist = []string{}
	}
	existing, err := s.Store.ListAPIKeys(ctx, uid)
	if err != nil {
		return APIKey{}, "", err
	}
	active := 0
	for _, k := range existing {
		if k.RevokedAt == nil {
			active++
		}
	}
	if active >= maxAPIKeys {
		return APIKey{}, "", fmt.Errorf("%w: too many active api keys (max %d)", ErrValidation, maxAPIKeys)
	}
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return APIKey{}, "", err
	}
	secret := "vxk_" + hex.EncodeToString(raw[:])
	if expiresAt != nil && !expiresAt.After(s.now()) {
		return APIKey{}, "", fmt.Errorf("%w: expires_at must be in the future", ErrValidation)
	}
	key := APIKey{
		ID: newID("key_"), OwnerUID: uid, Name: name,
		Prefix: secret[:12], SecretHash: hashSecret(secret),
		Scopes: scopes, IPAllowlist: ipAllowlist, CreatedAt: s.now(),
		ExpiresAt: expiresAt,
	}
	if err := s.Store.CreateAPIKey(ctx, key); err != nil {
		return APIKey{}, "", err
	}
	return key, secret, nil
}

func (s *Service) ListAPIKeys(ctx context.Context, uid string) ([]APIKey, error) {
	keys, err := s.Store.ListAPIKeys(ctx, uid)
	if err != nil {
		return nil, err
	}
	for i := range keys {
		keys[i].SecretHash = nil
		if keys[i].IPAllowlist == nil {
			keys[i].IPAllowlist = []string{}
		}
	}
	return keys, nil
}

func (s *Service) RevokeAPIKey(ctx context.Context, uid, id string) error {
	return s.Store.RevokeAPIKey(ctx, uid, id, s.now())
}

// RotateAPIKey revokes the old key and mints a replacement with the same
// scopes and IP allowlist; the new secret is returned exactly once. An
// optional new expiry replaces the old one; nil clears it.
func (s *Service) RotateAPIKey(ctx context.Context, uid, id string, expiresAt *time.Time) (APIKey, string, error) {
	keys, err := s.Store.ListAPIKeys(ctx, uid)
	if err != nil {
		return APIKey{}, "", err
	}
	var old *APIKey
	for i := range keys {
		if keys[i].ID == id {
			old = &keys[i]
			break
		}
	}
	if old == nil {
		return APIKey{}, "", ErrNotFound
	}
	if old.RevokedAt != nil {
		return APIKey{}, "", fmt.Errorf("%w: key already revoked", ErrValidation)
	}
	if expiresAt != nil && !expiresAt.After(s.now()) {
		return APIKey{}, "", fmt.Errorf("%w: expires_at must be in the future", ErrValidation)
	}
	if err := s.Store.RevokeAPIKey(ctx, uid, id, s.now()); err != nil {
		return APIKey{}, "", err
	}
	return s.CreateAPIKeyWithExpiry(ctx, uid, old.Name, old.Scopes, old.IPAllowlist, expiresAt)
}

// AuthenticateAPIKey resolves a presented secret to its key, enforcing
// revocation and the optional IP allowlist. Scope checks are the caller's.
func (s *Service) AuthenticateAPIKey(ctx context.Context, secret, clientIP string) (APIKey, error) {
	secret = strings.TrimSpace(secret)
	if !strings.HasPrefix(secret, "vxk_") || len(secret) < 20 {
		return APIKey{}, ErrForbidden
	}
	key, err := s.Store.APIKeyByHash(ctx, hashSecret(secret))
	if err != nil {
		return APIKey{}, ErrForbidden
	}
	if key.RevokedAt != nil {
		return APIKey{}, ErrForbidden
	}
	if key.ExpiresAt != nil && !s.now().Before(*key.ExpiresAt) {
		return APIKey{}, ErrForbidden
	}
	if len(key.IPAllowlist) > 0 {
		ip := net.ParseIP(strings.TrimSpace(clientIP))
		allowed := false
		if ip != nil {
			for _, entry := range key.IPAllowlist {
				if strings.Contains(entry, "/") {
					if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(ip) {
						allowed = true
					}
				} else if entry == ip.String() {
					allowed = true
				}
			}
		}
		if !allowed {
			return APIKey{}, ErrForbidden
		}
	}
	_ = s.Store.TouchAPIKey(ctx, key.ID, s.now())
	key.SecretHash = nil
	return key, nil
}

// Notify records an in-app notification from a real event. DedupKey makes
// replays (outbox redelivery, duplicate webhooks) safe. Preferences gate
// categories; security notifications always record (account safety).
func (s *Service) Notify(ctx context.Context, uid, kind, resourceID, detail, dedupKey string) (bool, error) {
	if uid == "" || kind == "" || dedupKey == "" {
		return false, fmt.Errorf("%w: uid, kind and dedup key required", ErrValidation)
	}
	if kind != KindSecurity {
		prefs, err := s.Preferences(ctx, uid)
		if err != nil {
			return false, err
		}
		if !prefs.Allows(kind) {
			return false, nil
		}
	}
	if len(detail) > 256 {
		detail = detail[:256]
	}
	return s.Store.InsertNotification(ctx, Notification{
		ID: newID("ntf_"), OwnerUID: uid, Kind: kind,
		ResourceID: resourceID, Detail: detail, DedupKey: dedupKey,
		CreatedAt: s.now(),
	})
}

func (s *Service) Notifications(ctx context.Context, uid string, unreadOnly bool, limit int) ([]Notification, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	list, err := s.Store.ListNotifications(ctx, uid, unreadOnly, limit)
	if err != nil {
		return nil, 0, err
	}
	unread, err := s.Store.CountUnread(ctx, uid)
	return list, unread, err
}

func (s *Service) MarkRead(ctx context.Context, uid, id string) error {
	return s.Store.MarkNotificationRead(ctx, uid, id, s.now())
}

func (s *Service) MarkAllRead(ctx context.Context, uid string) error {
	return s.Store.MarkAllNotificationsRead(ctx, uid, s.now())
}

func (s *Service) Preferences(ctx context.Context, uid string) (Preferences, error) {
	p, found, err := s.Store.GetPreferences(ctx, uid)
	if err != nil {
		return Preferences{}, err
	}
	if !found {
		return DefaultPreferences(uid), nil
	}
	return p, nil
}

func (s *Service) PutPreferences(ctx context.Context, p Preferences) (Preferences, error) {
	if p.OwnerUID == "" {
		return Preferences{}, ErrValidation
	}
	if err := s.Store.PutPreferences(ctx, p); err != nil {
		return Preferences{}, err
	}
	return p, nil
}

// RecordLoginEvent stores an own-account sign-in record. Unknown-account
// attempts (uid empty) are not stored against anyone.
func (s *Service) RecordLoginEvent(ctx context.Context, uid, realm string, success bool, reason, ip, userAgent string) {
	if uid == "" {
		return
	}
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	_ = s.Store.InsertLoginEvent(ctx, LoginEvent{
		ID: newID("lge_"), OwnerUID: uid, Realm: realm, Success: success,
		Reason: reason, IP: ip, UserAgent: userAgent, CreatedAt: s.now(),
	})
}

func (s *Service) LoginEvents(ctx context.Context, uid string, limit int) ([]LoginEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.Store.ListLoginEvents(ctx, uid, limit)
}
