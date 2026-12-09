// Package deposits is the Phase 3 deposit workflow: address provisioning
// jobs, Custodium webhook inbox processing with canonical re-fetch,
// polling/reconciliation, and exactly-once ledger credit.
//
// Fail-closed rules: no variant is deposit-enabled by default (operator
// policy must name network:ASSET and Custodium must be configured);
// token variants with unverified contract identity are never credited;
// a deposit is credited only after re-fetching the canonical upstream
// record and matching owner, address, network, asset identity and amount
// precision. Duplicate webhooks/polling dedup on the authoritative
// custody deposit id plus ledger idempotency. CS can read redacted state
// but can never credit by hand (no such operation exists).
package deposits

import (
	"errors"
	"time"
)

var (
	ErrValidation  = errors.New("deposits: validation failed")
	ErrNotFound    = errors.New("deposits: not found")
	ErrState       = errors.New("deposits: state does not allow this operation")
	ErrDisabled    = errors.New("deposits: network/asset not deposit-enabled by operator policy")
	ErrUnsupported = errors.New("deposits: unsupported asset/network identity")
	ErrForbidden   = errors.New("deposits: forbidden")
)

type AddressStatus string

const (
	AddressProvisioning AddressStatus = "provisioning"
	AddressActive       AddressStatus = "active"
	AddressFailed       AddressStatus = "failed"
)

// AddressRecord is Velix's view of a customer's deposit address. Address
// is empty until Custodium returns a verified active address; it is never
// guessed or fabricated.
type AddressRecord struct {
	ID          string        `json:"id"`
	OwnerUID    string        `json:"owner_uid"`
	Network     string        `json:"network"` // Velix variant network
	AssetID     string        `json:"asset_id"`
	WalletID    string        `json:"wallet_id,omitempty"`
	Address     string        `json:"address,omitempty"`
	Memo        string        `json:"memo,omitempty"`
	Status      AddressStatus `json:"status"`
	Attempts    int           `json:"attempts"`
	NextRetryAt *time.Time    `json:"next_retry_at,omitempty"`
	LastError   string        `json:"last_error,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

type DepositStatus string

const (
	DepositDetected    DepositStatus = "detected"
	DepositConfirming  DepositStatus = "confirming"
	DepositHeld        DepositStatus = "held"
	DepositCredited    DepositStatus = "credited"
	DepositReversed    DepositStatus = "reversed"
	DepositUnsupported DepositStatus = "unsupported"
)

// Deposit is Velix's deposit record, keyed by the authoritative custody
// deposit id (stable identity independent of webhook event id).
type Deposit struct {
	ID                    string        `json:"id"`
	CustodyDepositID      string        `json:"custody_deposit_id"`
	OwnerUID              string        `json:"owner_uid"`
	WalletID              string        `json:"wallet_id"`
	Network               string        `json:"network"`
	AssetID               string        `json:"asset_id"`
	Contract              string        `json:"contract,omitempty"`
	TxHash                string        `json:"tx_hash"`
	FromAddress           string        `json:"from_address,omitempty"`
	ToAddress             string        `json:"to_address"`
	AmountAtomic          string        `json:"amount_atomic"`           // network precision
	CanonicalAmountAtomic string        `json:"canonical_amount_atomic"` // canonical precision
	BlockNumber           int64         `json:"block_number,omitempty"`  // custody-reported; 0 = not reported
	Confirmations         int64         `json:"confirmations"`
	ConfirmationsRequired int64         `json:"confirmations_required"`
	Status                DepositStatus `json:"status"`
	Held                  bool          `json:"held"`
	JournalID             string        `json:"journal_id,omitempty"`
	ReversalJournalID     string        `json:"reversal_journal_id,omitempty"`
	FreezeRequired        bool          `json:"freeze_required,omitempty"`
	Reason                string        `json:"reason,omitempty"`
	CreatedAt             time.Time     `json:"created_at"`
	UpdatedAt             time.Time     `json:"updated_at"`
}

// CustodyEvent links a persisted webhook inbox row to its processing
// state (async worker). The inbox row itself is the ledger inbox table.
type CustodyEvent struct {
	EventID   string    `json:"event_id"`
	EventType string    `json:"event_type"`
	Status    string    `json:"status"` // pending | processed | ignored | failed
	Detail    string    `json:"detail,omitempty"`
	Body      []byte    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Attempts counts deliveries + processing passes: 1 when the webhook
	// delivery is first recorded, +1 for every ProcessPendingEvents /
	// RetryEvent pass over the event. LastAttemptAt stamps the latest
	// processing pass (nil until the first pass runs).
	Attempts      int        `json:"attempts"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
}

// NetworkStatus is the public read model. Unknown is never green:
// deposit_status is "healthy" only with operator policy + verified
// identity + custody health ok.
type NetworkStatus struct {
	Network          string `json:"network"`
	AssetID          string `json:"asset_id"`
	DepositStatus    string `json:"deposit_status"`    // healthy | disabled | unknown | maintenance
	WithdrawalStatus string `json:"withdrawal_status"` // unavailable (Phase 5)
	Confirmations    int64  `json:"confirmations_required,omitempty"`
	Disclosure       string `json:"disclosure,omitempty"`
	UpdatedAt        string `json:"updated_at"`
}
