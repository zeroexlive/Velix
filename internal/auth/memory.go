package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
)

// MemoryStore is the test/dev Store. It is not durable and must never be
// presented as production persistence; readiness reports it as such.
type MemoryStore struct {
	mu       sync.Mutex
	accounts map[string]*Account // realm|uid
	byEmail  map[string]string   // realm|email -> realm|uid
	sessions map[string]*Session
	tokens   map[string]*memToken // purpose|hash -> token
	recovery map[string][][]byte  // realm|uid -> hashes (consumed = nil entry)
	outbox   []OutboxIntent
	audit    []AuditEvent
}

type memToken struct {
	realm   identity.Realm
	uid     string
	expires time.Time
	used    bool
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		accounts: map[string]*Account{}, byEmail: map[string]string{},
		sessions: map[string]*Session{}, tokens: map[string]*memToken{},
		recovery: map[string][][]byte{},
	}
}

func key(realm identity.Realm, id string) string { return string(realm) + "|" + id }

func (s *MemoryStore) Ping(context.Context) error { return nil }

func (s *MemoryStore) CreateAccount(_ context.Context, a Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.byEmail[key(a.Realm, a.Email)]; dup {
		return ErrEmailTaken
	}
	if a.PublicUID != "" {
		for _, other := range s.accounts {
			if other.PublicUID == a.PublicUID {
				return ErrUIDTaken
			}
		}
	}
	cp := a
	s.accounts[key(a.Realm, a.UID)] = &cp
	s.byEmail[key(a.Realm, a.Email)] = key(a.Realm, a.UID)
	return nil
}

func (s *MemoryStore) AccountByEmail(_ context.Context, realm identity.Realm, email string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.byEmail[key(realm, email)]
	if !ok {
		return Account{}, ErrNotFound
	}
	return *s.accounts[k], nil
}

func (s *MemoryStore) AccountByUID(_ context.Context, realm identity.Realm, uid string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if realm == identity.RealmCustomer && identity.ValidPublicUID(uid) {
		for _, a := range s.accounts {
			if a.Realm == realm && a.PublicUID == uid {
				return *a, nil
			}
		}
		return Account{}, ErrNotFound
	}
	a, ok := s.accounts[key(realm, uid)]
	if !ok {
		return Account{}, ErrNotFound
	}
	return *a, nil
}

func (s *MemoryStore) AccountByPublicUID(_ context.Context, publicUID string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !identity.ValidPublicUID(publicUID) {
		return Account{}, ErrNotFound
	}
	for _, a := range s.accounts {
		if a.Realm == identity.RealmCustomer && a.PublicUID == publicUID {
			return *a, nil
		}
	}
	return Account{}, ErrNotFound
}

func (s *MemoryStore) ListAccounts(_ context.Context, realm identity.Realm, limit int) ([]Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Account
	for _, a := range s.accounts {
		if a.Realm == realm {
			cp := *a
			cp.PasswordHash = ""
			cp.TOTPSecretEnc, cp.TOTPPendingEnc = nil, nil
			out = append(out, cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *MemoryStore) mutate(realm identity.Realm, uid string, fn func(*Account)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[key(realm, uid)]
	if !ok {
		return ErrNotFound
	}
	fn(a)
	a.UpdatedAt = time.Now().UTC()
	return nil
}

func (s *MemoryStore) UpdateLocale(_ context.Context, realm identity.Realm, uid, locale string) error {
	return s.mutate(realm, uid, func(a *Account) { a.Locale = locale })
}
func (s *MemoryStore) UpdateTimezone(_ context.Context, realm identity.Realm, uid, timezone string) error {
	return s.mutate(realm, uid, func(a *Account) { a.Timezone = timezone })
}
func (s *MemoryStore) UpdateProfile(_ context.Context, uid, nickname, avatarID string) error {
	return s.mutate(identity.RealmCustomer, uid, func(a *Account) {
		a.Nickname = nickname
		a.AvatarID = avatarID
	})
}

func (s *MemoryStore) UpdatePassword(_ context.Context, realm identity.Realm, uid, hash string) error {
	return s.mutate(realm, uid, func(a *Account) { a.PasswordHash = hash })
}
func (s *MemoryStore) UpdateStatus(_ context.Context, realm identity.Realm, uid, status string, verifiedAt *time.Time) error {
	return s.mutate(realm, uid, func(a *Account) {
		a.Status = status
		if verifiedAt != nil {
			a.EmailVerifiedAt = verifiedAt
		}
	})
}
func (s *MemoryStore) SetTOTPPending(_ context.Context, realm identity.Realm, uid string, enc []byte) error {
	return s.mutate(realm, uid, func(a *Account) { a.TOTPPendingEnc = enc })
}
func (s *MemoryStore) SetTOTPEnabled(_ context.Context, realm identity.Realm, uid string, enc []byte, enabled bool) error {
	return s.mutate(realm, uid, func(a *Account) {
		a.TOTPSecretEnc = enc
		a.TOTPPendingEnc = nil
		a.TOTPEnabled = enabled
	})
}
func (s *MemoryStore) SetStaffRoles(_ context.Context, uid string, roles []string, _ string) error {
	return s.mutate(identity.RealmStaff, uid, func(a *Account) { a.Roles = append([]string(nil), roles...) })
}

func (s *MemoryStore) CreateSession(_ context.Context, sess Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := sess
	s.sessions[sess.ID] = &cp
	return nil
}
func (s *MemoryStore) SessionByTokenHash(_ context.Context, hash []byte) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if bytes.Equal(sess.TokenHash, hash) {
			return *sess, nil
		}
	}
	return Session{}, ErrNotFound
}
func (s *MemoryStore) ListSessions(_ context.Context, realm identity.Realm, uid string) ([]Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Session
	for _, sess := range s.sessions {
		if sess.Realm == realm && sess.SubjectUID == uid {
			out = append(out, *sess)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
func (s *MemoryStore) RevokeSession(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return ErrNotFound
	}
	if sess.RevokedAt == nil {
		sess.RevokedAt = &now
	}
	return nil
}
func (s *MemoryStore) RevokeSessionsForSubject(_ context.Context, realm identity.Realm, uid, exceptID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if sess.Realm == realm && sess.SubjectUID == uid && sess.ID != exceptID && sess.RevokedAt == nil {
			t := now
			sess.RevokedAt = &t
		}
	}
	return nil
}
func (s *MemoryStore) UpdateSessionStepUp(_ context.Context, id string, until time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return ErrNotFound
	}
	sess.StepUpUntil = &until
	return nil
}
func (s *MemoryStore) TouchSession(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[id]; ok {
		sess.LastSeenAt = now
	}
	return nil
}

func (s *MemoryStore) CreateToken(_ context.Context, realm identity.Realm, uid string, purpose TokenPurpose, hash []byte, expires time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[string(purpose)+"|"+string(hash)] = &memToken{realm, uid, expires, false}
	return nil
}
func (s *MemoryStore) ConsumeToken(_ context.Context, purpose TokenPurpose, hash []byte, now time.Time) (identity.Realm, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[string(purpose)+"|"+string(hash)]
	if !ok || t.used || !now.Before(t.expires) {
		return "", "", ErrTokenInvalid
	}
	t.used = true
	return t.realm, t.uid, nil
}

func (s *MemoryStore) ReplaceRecoveryCodes(_ context.Context, realm identity.Realm, uid string, hashes [][]byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recovery[key(realm, uid)] = hashes
	return nil
}
func (s *MemoryStore) ConsumeRecoveryCode(_ context.Context, realm identity.Realm, uid string, hash []byte, _ time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	codes := s.recovery[key(realm, uid)]
	for i, h := range codes {
		if h != nil && bytes.Equal(h, hash) {
			codes[i] = nil
			return true, nil
		}
	}
	return false, nil
}

func (s *MemoryStore) CreateOutbox(_ context.Context, o OutboxIntent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outbox = append(s.outbox, o)
	return nil
}

// newAuditID returns a unique audit-event id, aud_<24 hex> (12 random
// bytes, same shape as the strategy/support newID helpers). Audit ids
// must be unique per event: the previous "aud_mem_"+resource value
// collided for every event on the same resource.
func newAuditID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "aud_" + hex.EncodeToString(b[:])
}

func (s *MemoryStore) Audit(_ context.Context, realm identity.Realm, actorUID, action, resource, requestID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, AuditEvent{
		ID: newAuditID(), ActorRealm: string(realm), ActorUID: actorUID,
		Action: action, Resource: resource, RequestID: requestID,
		CreatedAt: time.Now().UTC(),
	})
	return nil
}

func (s *MemoryStore) ListAudit(_ context.Context, actorUID, action, query string, limit int) ([]AuditEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []AuditEvent
	for i := len(s.audit) - 1; i >= 0; i-- {
		e := s.audit[i]
		if actorUID != "" && e.ActorUID != actorUID {
			continue
		}
		if action != "" && e.Action != action {
			continue
		}
		if query != "" && !containsFold(e.Action+" "+e.Resource+" "+e.ActorUID, query) {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
