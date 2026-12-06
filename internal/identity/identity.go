// Package identity defines principals and realms. Phase 1 provides the
// types and invariants only; registration, login, MFA and sessions are not
// implemented yet and must not be faked by callers.
package identity

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Realm separates customer, staff and service identities. A principal from
// one realm can never exercise another realm's permissions.
type Realm string

const (
	RealmCustomer Realm = "customer"
	RealmStaff    Realm = "staff"
	RealmService  Realm = "service"
)

func (r Realm) Valid() bool {
	return r == RealmCustomer || r == RealmStaff || r == RealmService
}

// Principal is an authenticated actor. Authentication itself is a later
// Phase 1/2 deliverable; until then no HTTP handler constructs one from
// request input.
type Principal struct {
	ID    string // opaque UID, never email/PII
	Realm Realm
	Roles []string
}

func (p Principal) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("identity: principal ID required")
	}
	if strings.Contains(p.ID, "@") {
		return errors.New("identity: principal ID must be opaque, not an email/PII")
	}
	if !p.Realm.Valid() {
		return fmt.Errorf("identity: invalid realm %q", p.Realm)
	}
	return nil
}

func (p Principal) HasRole(role string) bool {
	for _, r := range p.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// NewUID returns a stable opaque exchange UID suitable as the Custodium
// external_customer_id (never email or other PII).
func NewUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "vx_" + hex.EncodeToString(b[:]), nil
}
