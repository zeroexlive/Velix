// Package custody defines the Custodium adapter port (Phase 3 implements
// it). Phase 1 ships the interface and a refusing implementation only:
// no address is ever fabricated and no success is faked.
package custody

import (
	"context"
	"errors"
)

var ErrNotImplemented = errors.New("custody: Custodium adapter not implemented (Phase 3)")

// Port is the subset of the pack's Custodium contract Velix will use.
// Custodium is the sole custody/signing provider; Velix never sees private
// keys or MPC shares and never silently switches provider.
type Port interface {
	EnsureDepositAddress(ctx context.Context, uid, network string) (address string, err error)
	Health(ctx context.Context) error
}

// Unavailable refuses every operation until Phase 3 contract tests pass
// against a pinned Custodium revision.
type Unavailable struct{}

func (Unavailable) EnsureDepositAddress(context.Context, string, string) (string, error) {
	return "", ErrNotImplemented
}
func (Unavailable) Health(context.Context) error { return ErrNotImplemented }
