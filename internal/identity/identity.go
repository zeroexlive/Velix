// Package identity defines principals and realms. Phase 1 provides the
// types and invariants only; registration, login, MFA and sessions are not
// implemented yet and must not be faked by callers.
package identity

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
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

// NewUID returns a stable opaque internal principal id suitable as the
// Custodium external_customer_id (never email or other PII). It is NOT
// the customer-facing UID: customers see and share the 10-digit public
// UID from NewPublicUID. The internal id keys ledger/custody records
// (append-only) and is never accepted from customer input.
func NewUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "vx_" + hex.EncodeToString(b[:]), nil
}

// NewPublicUID returns a customer-facing UID: exactly 10 digits, first
// digit non-zero, crypto-random (uniform over 1000000000-9999999999).
// Callers must retry on uniqueness collision at insert time.
func NewPublicUID() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(9000000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d", n.Int64()+1000000000), nil
}

// ValidPublicUID reports whether s is a 10-digit customer UID.
func ValidPublicUID(s string) bool {
	if len(s) != 10 || s[0] < '1' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// MaskPublicUID masks a 10-digit UID for display to third parties,
// e.g. "12***89". Non-UID input is fully masked.
func MaskPublicUID(s string) string {
	if !ValidPublicUID(s) {
		return "***"
	}
	return s[:2] + "***" + s[8:]
}
