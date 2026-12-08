// Package strategy is Velix Phase 8: market-maker controls, spot copy
// trading and scheduled DCA as gated workstreams (STRATEGY-ENGINE.md).
//
// Boundaries: disabled by default (VELIX_STRATEGIES sandbox only);
// child orders go through the normal local matching gateway with normal
// holds/fees — no bypass, no external execution/liquidity, Ourbit
// reference never executes or prices fills. Allocations live in isolated
// ledger subaccounts (opaque vx_ UIDs); leaders/MM operators can never
// access follower/customer funds. No profit share, no performance claims
// without actual local fills (empty history = unavailable, not invented).
package strategy

import (
	"context"
	"errors"
	"time"

	"github.com/zeroexlive/Velix/internal/ledger"
)

var (
	ErrValidation = errors.New("strategy: validation failed")
	ErrNotFound   = errors.New("strategy: not found")
	ErrForbidden  = errors.New("strategy: forbidden")
	ErrDisabled   = errors.New("strategy: strategies disabled")
	ErrState      = errors.New("strategy: state does not allow this operation")
	ErrHalted     = errors.New("strategy: halted by operator")
)

// Record kinds persisted via Store.
const (
	KindMMProgram        = "mm_program"
	KindCopyLeader       = "copy_leader"
	KindCopySubscription = "copy_subscription"
	KindCopyExecution    = "copy_execution"
	KindDCAPlan          = "dca_plan"
	KindDCARun           = "dca_run"
	KindHalt             = "strategy_halt"
	// KindLeaderEarningsClaim records a leader's claim against accrued
	// earnings for one earnings period. Status stays pending_review:
	// there is no payout path (no profit share is charged or paid in
	// this phase), so a claim is never marked paid and moves no funds.
	KindLeaderEarningsClaim = "leader_earnings_claim"
)

// Store is the persistence port (memory + PostgreSQL, same semantics).
// Records are JSON payloads with indexed kind/owner/status columns;
// financial evidence stays in the ledger/trading tables.
type Store interface {
	Ping(ctx context.Context) error
	PutRecord(ctx context.Context, kind, id, ownerUID, status string, payload []byte) error
	GetRecord(ctx context.Context, kind, id string) ([]byte, error)
	ListRecords(ctx context.Context, kind, ownerUID, status string) ([][]byte, error)
}

// MMProgram is one market-maker programme enrolment for an ordinary
// funded sandbox account. No house liquidity or guaranteed fills; the
// account trades through the same book/priority as any user, with a
// published versioned fee tier and a kill switch.
type MMProgram struct {
	ID                 string    `json:"id"`
	OwnerUID           string    `json:"owner_uid"`
	Symbol             string    `json:"symbol"`
	Status             string    `json:"status"` // active|paused|killed
	FeeScheduleVersion string    `json:"fee_schedule_version"`
	MakerFeeBps        int64     `json:"maker_fee_bps"`
	TakerFeeBps        int64     `json:"taker_fee_bps"`
	MaxOpenOrders      int       `json:"max_open_orders"`
	MaxOrderNotional   string    `json:"max_order_notional_atomic"`
	MinQuoteLots       int64     `json:"min_quote_lots"` // obligation monitoring only
	MaxSpreadTicks     int64     `json:"max_spread_ticks"`
	RateLimitPerMin    int       `json:"rate_limit_per_min"`
	Version            int64     `json:"version"`
	UpdatedBy          string    `json:"updated_by"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// QuoteReport is obligation monitoring from the real local book.
type QuoteReport struct {
	ProgramID   string `json:"program_id"`
	Symbol      string `json:"symbol"`
	BidLots     int64  `json:"bid_lots"`
	AskLots     int64  `json:"ask_lots"`
	SpreadTicks *int64 `json:"spread_ticks,omitempty"`
	MeetsQuote  bool   `json:"meets_quote_obligation"`
	Source      string `json:"source"` // internal_execution
	Note        string `json:"note"`
}

type CopyLeader struct {
	ID               string    `json:"id"`
	OwnerUID         string    `json:"owner_uid"`
	Handle           string    `json:"handle"`
	Bio              string    `json:"bio,omitempty"`
	Status           string    `json:"status"` // pending|approved|paused|rejected
	AgreementVersion string    `json:"agreement_version"`
	ReviewedBy       string    `json:"reviewed_by,omitempty"`
	MaxFollowers     int       `json:"max_followers"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// LeaderStats derives only from actual local fills; performance is
// honestly unavailable (no return/rank claims in this phase).
type LeaderStats struct {
	LeaderID       string `json:"leader_id"`
	Handle         string `json:"handle"`
	Status         string `json:"status"`
	Followers      int    `json:"followers"`
	LocalFills     int    `json:"local_fills"`
	VolumeQuote    string `json:"volume_quote_atomic"`
	Performance    string `json:"performance"`     // unavailable_no_verified_track_record
	Earnings       string `json:"earnings_atomic"` // no profit share by default
	RiskDisclosure string `json:"risk_disclosure"`
}

type CopySubscription struct {
	ID              string    `json:"id"`
	FollowerUID     string    `json:"follower_uid"`
	LeaderID        string    `json:"leader_id"`
	AccountUID      string    `json:"account_uid"` // isolated subaccount
	Symbol          string    `json:"symbol"`
	State           string    `json:"state"` // active|paused|stopped
	AllocationQuote string    `json:"allocation_quote_atomic"`
	FixedQuote      string    `json:"fixed_quote_atomic,omitempty"`
	RatioBps        int64     `json:"ratio_bps,omitempty"`
	MaxOrderQuote   string    `json:"max_order_quote_atomic"`
	DailyCapQuote   string    `json:"daily_cap_quote_atomic"`
	LossLimitQuote  string    `json:"loss_limit_quote_atomic"`
	SlippageBps     int64     `json:"slippage_bps"`
	ConsentVersion  string    `json:"consent_version"`
	PauseReason     string    `json:"pause_reason,omitempty"`
	Version         int64     `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// CopyValuation values an isolated copy subaccount from local data only:
// quote available+hold plus base available+hold at the LOCAL last trade
// (floor). No local last trade with base held = unavailable, never a
// reference-price estimate. Loss = allocation - value.
type CopyValuation struct {
	SubscriptionID  string `json:"subscription_id"`
	Method          string `json:"method"` // local_last_trade_floor | unavailable_no_local_last_trade
	AllocationQuote string `json:"allocation_quote_atomic"`
	ValueQuote      string `json:"value_quote_atomic,omitempty"`
	LossQuote       string `json:"loss_quote_atomic,omitempty"`
	LossLimitQuote  string `json:"loss_limit_quote_atomic"`
	LastTradeTicks  int64  `json:"last_trade_ticks,omitempty"`
	Breached        bool   `json:"loss_limit_breached"`
}

// LeaderEarningsClaim is one leader's claim against accrued earnings
// for a UTC month period. AmountQuote is the amount claimed (validated
// <= accrued earnings at claim time, snapshotted in AccruedQuote);
// Status is pending_review only — claims are recorded for review,
// never paid, and move no funds.
type LeaderEarningsClaim struct {
	ID             string    `json:"id"`
	LeaderID       string    `json:"leader_id"`
	OwnerUID       string    `json:"owner_uid"`
	Period         string    `json:"period"` // YYYY-MM (UTC)
	AmountQuote    string    `json:"amount_quote_atomic"`
	AccruedQuote   string    `json:"accrued_quote_atomic"`
	Status         string    `json:"status"` // pending_review
	IdempotencyKey string    `json:"idempotency_key"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CopyPreview is the read-only copy-setup preview: the same validation
// as Subscribe (leader, symbol, caps) plus the caller's real available
// quote balance and follower-cap headroom. It creates no subscription
// and moves no funds. EstimatedOrderQuote is the fixed per-order quote
// when set; ratio-based sizing depends on the leader's order size, so
// it is empty for ratio subscriptions.
type CopyPreview struct {
	LeaderID             string `json:"leader_id"`
	Handle               string `json:"handle"`
	LeaderStatus         string `json:"leader_status"`
	Symbol               string `json:"symbol"`
	AllocationQuote      string `json:"allocation_quote_atomic"`
	FixedQuote           string `json:"fixed_quote_atomic,omitempty"`
	RatioBps             int64  `json:"ratio_bps,omitempty"`
	EstimatedOrderQuote  string `json:"estimated_order_quote_atomic,omitempty"`
	MaxOrderQuote        string `json:"max_order_quote_atomic"`
	DailyCapQuote        string `json:"daily_cap_quote_atomic"`
	LossLimitQuote       string `json:"loss_limit_quote_atomic"`
	SlippageBps          int64  `json:"slippage_bps"`
	Followers            int    `json:"followers"`
	FollowerCapRemaining int    `json:"follower_cap_remaining"` // -1 when uncapped
	AvailableQuote       string `json:"available_quote_atomic"`
	SufficientFunds      bool   `json:"sufficient_funds"`
}

type CopyExecution struct {
	ID             string    `json:"id"`
	SubscriptionID string    `json:"subscription_id"`
	SignalID       string    `json:"signal_id"` // leader trade id
	Symbol         string    `json:"symbol"`
	Side           string    `json:"side"`
	State          string    `json:"state"` // executed|skipped
	Reason         string    `json:"reason,omitempty"`
	ChildOrderID   string    `json:"child_order_id,omitempty"`
	QuoteAtomic    string    `json:"quote_atomic,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type DCAPlan struct {
	ID             string     `json:"id"`
	OwnerUID       string     `json:"owner_uid"`
	AccountUID     string     `json:"account_uid"`
	Symbol         string     `json:"symbol"`
	Interval       string     `json:"interval"` // daily|weekly|monthly
	AnchorUTC      time.Time  `json:"anchor_utc"`
	NextSlotUTC    time.Time  `json:"next_slot_utc"`
	EndAt          *time.Time `json:"end_at,omitempty"`
	AmountQuote    string     `json:"amount_quote_atomic"`
	TotalCapQuote  string     `json:"total_cap_quote_atomic"`
	SpentQuote     string     `json:"spent_quote_atomic"`
	SlippageBps    int64      `json:"slippage_bps"`
	State          string     `json:"state"` // active|paused|stopped|completed
	ConsentVersion string     `json:"consent_version"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type DCARun struct {
	ID             string    `json:"id"`
	PlanID         string    `json:"plan_id"`
	ScheduledAt    time.Time `json:"scheduled_at_utc"`
	State          string    `json:"state"` // executed|skipped
	Reason         string    `json:"reason,omitempty"`
	ChildOrderID   string    `json:"child_order_id,omitempty"`
	RequestedQuote string    `json:"requested_quote_atomic"`
	ActualQuote    string    `json:"actual_quote_atomic,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Halt struct {
	Scope     string    `json:"scope"` // global|copy|dca
	Active    bool      `json:"active"`
	Reason    string    `json:"reason,omitempty"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func amountOf(s string) ledger.Amount {
	amt, _ := ledger.ParseAtomic(s)
	return amt
}
