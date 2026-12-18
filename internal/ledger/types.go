// Package ledger is the Phase 2 exact financial ledger core.
//
// Invariants (MASTER-PROMPT.md §6): integer atomic units only (checked
// big.Int wrappers, NUMERIC(78,0) in PostgreSQL, never float64 for money);
// every journal balances per asset or is rejected atomically; journals and
// lines are append-only (corrections are reversing journals); user
// available/hold balances never go negative; holds reserve/release/consume
// exactly; idempotency keys replay the original result and payload-hash
// conflicts are rejected; outbox rows are written in the same transaction
// as the journal; inbox dedup quarantines altered duplicates.
//
// This package does not move real funds: the only credit path is an
// explicitly gated sandbox/internal journal, clearly not a deposit path.
// Custody deposits/withdrawals are Phase 3/5.
package ledger

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
)

var (
	ErrValidation          = errors.New("ledger: validation failed")
	ErrUnbalanced          = errors.New("ledger: journal does not balance per asset")
	ErrInsufficientFunds   = errors.New("ledger: insufficient funds")
	ErrIdempotencyConflict = errors.New("ledger: idempotency key reused with different payload")
	ErrNotFound            = errors.New("ledger: not found")
	ErrForbidden           = errors.New("ledger: forbidden")
	ErrSandboxOnly         = errors.New("ledger: sandbox credit refused outside sandbox/internal gate")
	ErrHoldState           = errors.New("ledger: hold state does not allow this operation")
	ErrAdjustmentState     = errors.New("ledger: adjustment state does not allow this operation")
	ErrInboxAltered        = errors.New("ledger: inbox event id reused with different body (quarantined)")
)

// Amount is an immutable checked atomic-unit amount.
type Amount struct{ v *big.Int }

func Zero() Amount           { return Amount{big.NewInt(0)} }
func FromInt(n int64) Amount { return Amount{big.NewInt(n)} }

func FromBig(v *big.Int) (Amount, error) {
	if err := assets.CheckAtomic(v); err != nil {
		return Amount{}, err
	}
	return Amount{new(big.Int).Set(v)}, nil
}

// ParseAtomic parses an integer atomic-unit string (may be negative for
// signed balances; operation amounts are validated positive separately).
func ParseAtomic(s string) (Amount, error) {
	s = strings.TrimSpace(s)
	v, ok := new(big.Int).SetString(s, 10)
	if !ok || s == "" {
		return Amount{}, fmt.Errorf("%w: atomic amount %q", ErrValidation, s)
	}
	return FromBig(v)
}

func (a Amount) Big() *big.Int {
	if a.v == nil {
		return big.NewInt(0)
	}
	return new(big.Int).Set(a.v)
}
func (a Amount) String() string   { return a.Big().String() }
func (a Amount) Sign() int        { return a.Big().Sign() }
func (a Amount) IsZero() bool     { return a.Sign() == 0 }
func (a Amount) Cmp(b Amount) int { return a.Big().Cmp(b.Big()) }
func (a Amount) Add(b Amount) Amount {
	return Amount{new(big.Int).Add(a.Big(), b.Big())}
}
func (a Amount) Sub(b Amount) Amount {
	return Amount{new(big.Int).Sub(a.Big(), b.Big())}
}
func (a Amount) Neg() Amount { return Amount{new(big.Int).Neg(a.Big())} }
func (a Amount) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("%q", a.String())), nil
}
func (a *Amount) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	v, err := ParseAtomic(s)
	if err != nil {
		return err
	}
	*a = v
	return nil
}

type Side string

const (
	Debit  Side = "debit"
	Credit Side = "credit"
)

type AccountKind string

const (
	KindUserAvailable      AccountKind = "user_available"
	KindUserHold           AccountKind = "user_hold"
	KindCustodyAsset       AccountKind = "custody_asset"
	KindFeeIncome          AccountKind = "fee_income"
	KindDeficitReceivable  AccountKind = "deficit_receivable"
	KindAdjustmentClearing AccountKind = "adjustment_clearing"
)

// Account is a ledger account. Balance is kept in normal-side terms
// (positive means the account holds value on its normal side).
type Account struct {
	ID            string      `json:"id"`
	OwnerType     string      `json:"owner_type"` // user | system
	OwnerID       string      `json:"owner_id"`   // opaque UID or "velix"
	AssetID       string      `json:"asset_id"`
	Kind          AccountKind `json:"kind"`
	NormalSide    Side        `json:"normal_side"`
	AllowNegative bool        `json:"allow_negative"`
}

func account(ownerType, ownerID, assetID string, kind AccountKind, normal Side, allowNeg bool) Account {
	return Account{
		ID:        fmt.Sprintf("%s:%s:%s", kind, ownerID, assetID),
		OwnerType: ownerType, OwnerID: ownerID, AssetID: assetID,
		Kind: kind, NormalSide: normal, AllowNegative: allowNeg,
	}
}

func UserAvailable(uid, assetID string) Account {
	return account("user", uid, assetID, KindUserAvailable, Credit, false)
}
func UserHold(uid, assetID string) Account {
	return account("user", uid, assetID, KindUserHold, Credit, false)
}
func CustodyAsset(assetID string) Account {
	return account("system", "velix", assetID, KindCustodyAsset, Debit, false)
}

// FeeIncome is the legacy shared fee-income account. Since V34 it
// receives only non-symbol-scoped fees (internal transfer,
// withdrawal); settlement fees post per symbol (below). Its
// pre-V34 balance is never moved: every fee-income total reader
// aggregates by kind, so totals = legacy + per-symbol.
func FeeIncome(assetID string) Account {
	return account("system", "velix", assetID, KindFeeIncome, Credit, false)
}

// FeeIncomeForSymbol is the per-symbol settlement fee-income
// account (V34): fee_income:velix:<SYMBOL>:<asset>. Splitting the
// shared quote-asset fee row removes the last cross-symbol
// settlement serialization point on PostgreSQL (V33). Same kind,
// normal side, and nonnegative rule as the legacy account, so
// reconciliation/trial-balance aggregation by kind is unchanged.
func FeeIncomeForSymbol(symbol, assetID string) Account {
	return account("system", "velix:"+symbol, assetID, KindFeeIncome, Credit, false)
}
func DeficitReceivable(uid, assetID string) Account {
	return account("user", uid, assetID, KindDeficitReceivable, Debit, true)
}
func AdjustmentClearing(assetID string) Account {
	return account("system", "velix", assetID, KindAdjustmentClearing, Debit, true)
}

type Line struct {
	Account Account `json:"account"`
	Side    Side    `json:"side"`
	Amount  Amount  `json:"amount_atomic"`
}

type Journal struct {
	ID             string    `json:"id"`
	Operation      string    `json:"operation"`
	IdempotencyKey string    `json:"idempotency_key"`
	ActorID        string    `json:"actor_id"`
	Reason         string    `json:"reason,omitempty"`
	ReversalOf     string    `json:"reversal_of,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Lines          []Line    `json:"lines,omitempty"`
}

type HoldStatus string

const (
	HoldActive   HoldStatus = "active"
	HoldReleased HoldStatus = "released"
	HoldConsumed HoldStatus = "consumed"
	HoldPartial  HoldStatus = "partially_settled"
)

type Hold struct {
	ID        string     `json:"id"`
	OwnerUID  string     `json:"owner_uid"`
	AssetID   string     `json:"asset_id"`
	Amount    Amount     `json:"amount_atomic"`
	Remaining Amount     `json:"remaining_atomic"`
	Purpose   string     `json:"purpose"`
	Status    HoldStatus `json:"status"`
	JournalID string     `json:"journal_id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type AdjustmentStatus string

const (
	AdjustmentProposed AdjustmentStatus = "proposed"
	AdjustmentApproved AdjustmentStatus = "approved"
	AdjustmentRejected AdjustmentStatus = "rejected"
)

// Adjustment is a maker/checker manual journal proposal. CS can never
// propose or approve; the maker can never approve their own adjustment.
type Adjustment struct {
	ID             string           `json:"id"`
	IdempotencyKey string           `json:"idempotency_key"`
	PayloadHash    string           `json:"-"`
	MakerID        string           `json:"maker_id"`
	ApproverID     string           `json:"approver_id,omitempty"`
	OwnerUID       string           `json:"owner_uid"`
	AssetID        string           `json:"asset_id"`
	Direction      string           `json:"direction"` // credit | debit (user available)
	Amount         Amount           `json:"amount_atomic"`
	Reason         string           `json:"reason"`
	Status         AdjustmentStatus `json:"status"`
	JournalID      string           `json:"journal_id,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

type OutboxEvent struct {
	ID          string     `json:"id"`
	Sequence    int64      `json:"sequence"`
	Topic       string     `json:"topic"`
	AggregateID string     `json:"aggregate_id"`
	Payload     string     `json:"payload"`
	CreatedAt   time.Time  `json:"created_at"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

type AccountBalance struct {
	Account Account `json:"account"`
	Balance Amount  `json:"balance_atomic"`
}

type UserBalance struct {
	AssetID   string `json:"asset_id"`
	Available Amount `json:"available_atomic"`
	Hold      Amount `json:"hold_atomic"`
	Decimals  int    `json:"decimals"`
}

type TrialBalanceRow struct {
	AssetID      string `json:"asset_id"`
	DebitTotal   Amount `json:"debit_total_atomic"`
	CreditTotal  Amount `json:"credit_total_atomic"`
	Balanced     bool   `json:"balanced"`
	AccountCount int    `json:"account_count"`
}

type ReconciliationRow struct {
	AssetID            string `json:"asset_id"`
	UserLiabilities    Amount `json:"user_liabilities_atomic"`
	CustodyControl     Amount `json:"custody_control_atomic"`
	FeeIncome          Amount `json:"fee_income_atomic"`
	Deficit            Amount `json:"deficit_atomic"`
	AdjustmentClearing Amount `json:"adjustment_clearing_atomic"`
	// InternalUnexplained must be zero if books balance.
	InternalUnexplained Amount  `json:"internal_unexplained_atomic"`
	ExternalCustody     *Amount `json:"external_custody_atomic,omitempty"`
	ExternalDiff        *Amount `json:"external_diff_atomic,omitempty"`
	Status              string  `json:"status"` // ok | mismatch | unknown (fail-closed)
}

// InboxRecord is the admin webhook-inbox read model (body never exposed).
// A quarantined altered duplicate can be released by an operator, which
// only discards/acknowledges it (status quarantine_released); the altered
// body is never processed and the original accepted event is untouched.
type InboxRecord struct {
	Provider      string     `json:"provider"`
	EventID       string     `json:"event_id"`
	BodyHash      string     `json:"body_hash"`
	Status        string     `json:"status"` // accepted | quarantined | quarantine_released
	CreatedAt     time.Time  `json:"created_at,omitempty"`
	ReleasedBy    string     `json:"released_by,omitempty"`
	ReleaseReason string     `json:"release_reason,omitempty"`
	ReleasedAt    *time.Time `json:"released_at,omitempty"`
	// Attempts counts ReceiveInbox deliveries for this event id: 1 on
	// first acceptance, +1 per duplicate (identical or altered) delivery.
	// Quarantine rows count altered deliveries for the same event id.
	Attempts int `json:"attempts"`
}
