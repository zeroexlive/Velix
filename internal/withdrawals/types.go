// Package withdrawals is the Phase 5 withdrawal, treasury and
// reconciliation workflow.
//
// Fail-closed rules: withdrawals are disabled by default (operator policy
// must name network:ASSET, Custodium must be configured, a treasury payout
// wallet must be configured, and token identity must be verified);
// destinations must be allowlisted and past their cooling period; funds
// are held at request and released exactly once on rejection/failure/
// cancellation before dispatch; dispatch uses one stable idempotency key
// (the Velix withdrawal id) and an ambiguous outcome becomes "unknown"
// with the hold kept — never a blind retry with a new key and never a
// fabricated broadcast. Completion settles only after canonical upstream
// re-fetch. CS can read redacted state and can never approve, reject or
// dispatch. Treasury sweeps never carry a caller-supplied destination.
// Reconciliation reports unknown (fail-closed) without custody totals and
// never auto-adjusts.
package withdrawals

import (
	"errors"
	"time"
)

var (
	ErrValidation  = errors.New("withdrawals: validation failed")
	ErrNotFound    = errors.New("withdrawals: not found")
	ErrDisabled    = errors.New("withdrawals: network/asset not withdrawal-enabled by operator policy")
	ErrUnsupported = errors.New("withdrawals: unsupported asset/network identity")
	ErrForbidden   = errors.New("withdrawals: forbidden")
	ErrState       = errors.New("withdrawals: state does not allow this operation")
	ErrFrozen      = errors.New("withdrawals: account frozen for withdrawals")
	ErrLimit       = errors.New("withdrawals: velocity/limit check failed")
	ErrAllowlist   = errors.New("withdrawals: destination not allowlisted or still cooling")
	ErrConflict    = errors.New("withdrawals: idempotency key reused with different payload")
)

type Status string

const (
	StatusRequested   Status = "requested"
	StatusHeld        Status = "held"
	StatusUnderReview Status = "under_review"
	StatusApproved    Status = "approved"
	StatusDispatched  Status = "dispatched"
	StatusUnknown     Status = "unknown"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusRejected    Status = "rejected"
	StatusCancelled   Status = "cancelled"
)

// Terminal reports whether no further transition is possible.
func (s Status) Terminal() bool {
	switch s {
	case StatusCompleted, StatusFailed, StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// Withdrawal is one customer payout intent. Amounts are canonical atomic
// units; Gross = Net + Fee exactly. The bound intent fields (network,
// asset, destination, net amount, external reference) are immutable after
// request; dispatch presents exactly these to Custodium.
type Withdrawal struct {
	ID                 string `json:"id"`
	OwnerUID           string `json:"owner_uid"`
	Network            string `json:"network"`
	AssetID            string `json:"asset_id"`
	DestinationAddress string `json:"destination_address"`
	Memo               string `json:"memo,omitempty"`
	GrossAtomic        string `json:"gross_atomic"`
	FeeAtomic          string `json:"fee_atomic"`
	NetAtomic          string `json:"net_atomic"`
	Status             Status `json:"status"`
	HoldID             string `json:"hold_id,omitempty"`
	JournalID          string `json:"journal_id,omitempty"` // settlement or release journal
	CustodyID          string `json:"custody_withdrawal_id,omitempty"`
	CustodyStatus      string `json:"custody_status,omitempty"`
	ChainTxHash        string `json:"chain_tx_hash,omitempty"`
	IdempotencyKey     string `json:"idempotency_key"`
	PayloadHash        string `json:"-"`
	ReviewedBy         string `json:"reviewed_by,omitempty"`
	ApprovedBy         string `json:"approved_by,omitempty"`
	Reason             string `json:"reason,omitempty"`
	DispatchAttempts   int    `json:"dispatch_attempts"`
	// Fee snapshot at request: the approved network-fee policy version
	// and estimated fee actually charged (FeeAtomic). ActualFeeAtomic is
	// Custodium-reported after dispatch (canonical units); variance is
	// actual-estimated. FeeReconStatus: pending|unavailable|matched|variance.
	FeePolicyID        string    `json:"fee_policy_id,omitempty"`
	FeePolicyVersion   int       `json:"fee_policy_version,omitempty"`
	EstimatedFeeAtomic string    `json:"estimated_fee_atomic,omitempty"`
	ActualFeeAtomic    string    `json:"actual_fee_atomic,omitempty"`
	FeeVarianceAtomic  string    `json:"fee_variance_atomic,omitempty"`
	FeeReconStatus     string    `json:"fee_recon_status,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// AddressBookEntry is one allowlisted destination. It becomes usable
// only after UsableAt (cooling period after addition).
type AddressBookEntry struct {
	ID        string    `json:"id"`
	OwnerUID  string    `json:"owner_uid"`
	Network   string    `json:"network"`
	AssetID   string    `json:"asset_id"`
	Address   string    `json:"address"`        // canonical normalized form
	Memo      string    `json:"memo,omitempty"` // bound memo/tag, part of allowlist identity
	Label     string    `json:"label,omitempty"`
	UsableAt  time.Time `json:"usable_at"`
	CreatedAt time.Time `json:"created_at"`
}

// Freeze blocks withdrawal requests/dispatch for one account.
type Freeze struct {
	OwnerUID  string    `json:"owner_uid"`
	Reason    string    `json:"reason"`
	SetBy     string    `json:"set_by"`
	CreatedAt time.Time `json:"created_at"`
}

// AuditEvent is an append-only withdrawal/treasury audit record.
type AuditEvent struct {
	ID        string    `json:"id"`
	ActorID   string    `json:"actor_id"`
	Action    string    `json:"action"`
	TargetID  string    `json:"target_id"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// SweepJob is a treasury consolidation job. It has no destination field:
// Custodium resolves the registered resolver/static destination.
type SweepJob struct {
	ID            string    `json:"id"`
	WalletID      string    `json:"wallet_id"` // source deposit wallet
	Network       string    `json:"network"`
	AssetID       string    `json:"asset_id"`
	Status        string    `json:"status"` // requested|dispatched|unknown|completed|failed
	CustodyID     string    `json:"custody_sweep_id,omitempty"`
	CustodyStatus string    `json:"custody_status,omitempty"`
	AmountAtomic  string    `json:"amount_atomic,omitempty"` // upstream-reported, network precision
	Reason        string    `json:"reason,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// TreasuryPolicy is the hot/cold allocation model. Disabled by default:
// targets are configuration for alerting/design, and no movement happens
// without enabled sandbox config + custody.
type TreasuryPolicy struct {
	Enabled          bool              `json:"enabled"`
	HotTargetBps     int               `json:"hot_target_bps"`           // share of custody assets targeted hot
	RefillBelowBps   int               `json:"refill_below_bps"`         // alert threshold
	SweepAboveBps    int               `json:"sweep_above_bps"`          // consolidation threshold
	PayoutWallets    map[string]string `json:"payout_wallets,omitempty"` // network -> custody wallet id
	GasStationStatus string            `json:"gas_station_status"`       // unknown unless custody reports
	Note             string            `json:"note"`
}

// ReconRow is one asset's three-way reconciliation: ledger custody
// control vs custody-reported total vs deposit/withdrawal record sums.
type ReconRow struct {
	AssetID                    string  `json:"asset_id"`
	LedgerCustodyAtomic        string  `json:"ledger_custody_atomic"`
	UserLiabilitiesAtomic      string  `json:"user_liabilities_atomic"`
	FeeIncomeAtomic            string  `json:"fee_income_atomic"`
	InternalUnexplainedAtomic  string  `json:"internal_unexplained_atomic"`
	CustodyReportedAtomic      *string `json:"custody_reported_atomic,omitempty"`
	CustodyDiffAtomic          *string `json:"custody_diff_atomic,omitempty"`
	DepositsCreditedAtomic     string  `json:"deposits_credited_atomic"`
	WithdrawalsCompletedAtomic string  `json:"withdrawals_completed_atomic"` // net paid out
	WithdrawalsInFlightAtomic  string  `json:"withdrawals_in_flight_atomic"` // gross held/dispatched/unknown
	Status                     string  `json:"status"`                       // ok|break|unknown (fail-closed)
	Severity                   string  `json:"severity"`                     // none|low|high|critical|unknown
	Detail                     string  `json:"detail,omitempty"`
}

// ReconSnapshot is a stored daily reconciliation record.
type ReconSnapshot struct {
	ID        string     `json:"id"`
	Day       string     `json:"day"` // UTC YYYY-MM-DD
	Rows      []ReconRow `json:"rows"`
	CreatedAt time.Time  `json:"created_at"`
}

// NetworkFeePolicy is one versioned, maker-checker network-fee policy
// for a variant. Amounts are canonical atomic units. Fee charged is
// clamp(Flat + ceil(gross*Bps/10000), Min, Max); MaxAtomic "0" means
// uncapped. No approved policy = fee estimate unavailable, never
// invented, and withdrawal requests refuse.
type NetworkFeePolicy struct {
	ID         string    `json:"id"`
	Network    string    `json:"network"`
	AssetID    string    `json:"asset_id"`
	Version    int       `json:"version"`
	FlatAtomic string    `json:"flat_atomic"`
	Bps        int       `json:"bps"`
	MinAtomic  string    `json:"min_atomic"`
	MaxAtomic  string    `json:"max_atomic"`
	Status     string    `json:"status"` // proposed|approved|rejected|superseded
	ProposedBy string    `json:"proposed_by"`
	ApprovedBy string    `json:"approved_by,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	DecidedAt  time.Time `json:"decided_at,omitempty"`
}

// FeeEstimate is the pre-confirmation fee preview. Status unavailable
// (no approved policy / identity unverified) carries no fee numbers.
type FeeEstimate struct {
	Status        string `json:"status"` // available|unavailable
	Reason        string `json:"reason,omitempty"`
	Network       string `json:"network"`
	AssetID       string `json:"asset_id"`
	Gross         string `json:"gross,omitempty"`
	Fee           string `json:"fee,omitempty"`
	Net           string `json:"net,omitempty"`
	PolicyID      string `json:"policy_id,omitempty"`
	PolicyVersion int    `json:"policy_version,omitempty"`
}
