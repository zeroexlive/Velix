// Package custody is the Custodium adapter port and HTTP client (Phase 3).
//
// Custodium is the sole custody/signing provider; Velix never sees private
// keys or MPC shares and never silently switches provider. Only sandbox /
// contract-double use is wired: configuration refuses production, live
// funds, mainnet and production signing, and no address, deposit or payout
// success is ever fabricated. Phase 5 adds withdrawal/sweep/balance calls
// against the same sandbox contract; dispatch ambiguity surfaces as an
// error for the caller to record as unknown, never as success.
package custody

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrNotConfigured = errors.New("custody: Custodium not configured (sandbox credentials required)")
	ErrProvisioning  = errors.New("custody: wallet not provisioned yet (409)")
	ErrAmbiguous     = errors.New("custody: dispatch outcome ambiguous (timeout/transport); reconcile, never blind-retry with a new key")
	ErrUpstream      = errors.New("custody: upstream error")
	ErrValidation    = errors.New("custody: validation failed")
)

// UpstreamError carries the HTTP status and a sanitized upstream message.
// It never contains credentials or signatures.
type UpstreamError struct {
	Status  int
	Message string
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("%s: status %d: %s", ErrUpstream, e.Status, e.Message)
}
func (e *UpstreamError) Is(target error) bool {
	if target == ErrUpstream {
		return true
	}
	return target == ErrProvisioning && e.Status == 409
}

type Wallet struct {
	ID                 string `json:"id"`
	ExternalCustomerID string `json:"external_customer_id"`
	Status             string `json:"status"`
	Label              string `json:"label,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
}

type Address struct {
	ID           string `json:"id"`
	WalletID     string `json:"wallet_id"`
	Network      string `json:"network"` // custody slug as returned upstream
	Address      string `json:"address"`
	Memo         string `json:"memo,omitempty"`
	Status       string `json:"status"`
	WalletStatus string `json:"wallet_status,omitempty"`
	Created      bool   `json:"created,omitempty"`
}

// Deposit is one canonical upstream deposit record as returned by
// GET /wallets/{id}/deposits at the pinned revision. Note the upstream
// shape has no occurrence/transfer index, asset id or decimals; identity
// is the authoritative deposit id (see docs/custodium-contract.md).
type Deposit struct {
	ID                    string `json:"id"`
	WalletID              string `json:"wallet_id,omitempty"`
	Network               string `json:"network"`
	TxHash                string `json:"tx_hash"`
	AssetSymbol           string `json:"asset"`
	ContractOrMintAddress string `json:"contract_or_mint_address,omitempty"`
	AmountAtomic          string `json:"amount"` // integer string, network precision
	FromAddress           string `json:"from_address,omitempty"`
	ToAddress             string `json:"to_address"`
	Status                string `json:"status"` // pending | credited | reorged_out
	Held                  bool   `json:"held"`
	BlockNumber           int64  `json:"block_number,omitempty"`
	Confirmations         int64  `json:"confirmations"`
	ConfirmationsRequired int64  `json:"confirmations_required"`
}

type AssetInfo struct {
	ID                    string `json:"id"`
	Network               string `json:"network"`
	Symbol                string `json:"symbol"`
	Decimals              int    `json:"decimals"`
	TokenStandard         string `json:"token_standard,omitempty"`
	ContractOrMintAddress string `json:"contract_or_mint_address,omitempty"`
	TokenProgram          string `json:"token_program,omitempty"`
	VerificationStatus    string `json:"verification_status,omitempty"`
	DepositEnabled        bool   `json:"deposit_enabled"`
	WithdrawalEnabled     bool   `json:"withdrawal_enabled"`
	OperationalStatus     string `json:"operational_status,omitempty"`
}

// TxLookup is the tenant projection of GET /transactions/lookup. It is a
// support/read model only; crediting never uses tx hash alone.
type TxLookup struct {
	BelongsToTenant bool           `json:"belongs_to_tenant"`
	Raw             map[string]any `json:"-"`
}

// Port is the Custodium surface Velix uses in Phase 3. Network arguments
// are Velix variant networks (ethereum, bsc, ...); the adapter maps them
// to custody slugs for the configured environment.
type Port interface {
	EnsureDepositAddress(ctx context.Context, uid, network string) (Address, error)
	GetWallet(ctx context.Context, walletID string) (Wallet, error)
	ListWalletDeposits(ctx context.Context, walletID string) ([]Deposit, error)
	LookupTx(ctx context.Context, network, hash string) (TxLookup, error)
	ListAssets(ctx context.Context, network string) ([]AssetInfo, error)
	Health(ctx context.Context) error
	// Phase 5 payout/treasury surface. CreateWithdrawal must send the
	// caller's stable idempotency key; a transport failure returns
	// ErrAmbiguous. CreateSweep never carries a destination.
	CreateWithdrawal(ctx context.Context, req WithdrawalRequest) (Withdrawal, error)
	GetWithdrawal(ctx context.Context, id string) (Withdrawal, error)
	ListWithdrawals(ctx context.Context) ([]Withdrawal, error)
	CreateSweep(ctx context.Context, req SweepRequest) (Sweep, error)
	GetSweep(ctx context.Context, id string) (Sweep, error)
	WalletBalances(ctx context.Context, walletID string) ([]WalletBalance, error)
}

// WithdrawalRequest is the bound payout intent sent to Custodium
// (POST /api/v1/withdrawals at the observed revision): payout wallet,
// network slug resolved by the adapter, custody asset id (never symbol
// alone), integer base-unit amount string, destination, and the Velix
// withdrawal id as external_reference + Idempotency-Key.
type WithdrawalRequest struct {
	WalletID           string
	Network            string // Velix variant network; adapter maps to slug
	AssetID            string // custody asset id
	AmountAtomic       string // network-precision integer string
	DestinationAddress string
	Memo               string // bound memo/tag, empty when network carries none
	ExternalReference  string
	IdempotencyKey     string
}

// Withdrawal is the canonical upstream withdrawal record. Status values
// observed upstream: pending_policy|approved|signing|broadcast|
// confirming|completed|failed|rejected.
type Withdrawal struct {
	ID                 string `json:"id"`
	WalletID           string `json:"wallet_id"`
	ExternalCustomerID string `json:"external_customer_id,omitempty"`
	Network            string `json:"network"`
	AssetSymbol        string `json:"asset"`
	AssetID            string `json:"asset_id,omitempty"`
	DestinationAddress string `json:"destination_address"`
	Memo               string `json:"memo,omitempty"`
	AmountAtomic       string `json:"amount"`
	Status             string `json:"status"`
	StatusReason       string `json:"status_reason,omitempty"`
	ExternalReference  string `json:"external_reference,omitempty"`
	ServiceFeeAtomic   string `json:"service_fee,omitempty"`
	ActualFeeAtomic    string `json:"actual_fee,omitempty"`
	FeeAssetSymbol     string `json:"fee_asset,omitempty"`
	ChainTxHash        string `json:"chain_tx_hash,omitempty"`
	BoundIntentHash    string `json:"bound_intent_hash,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
}

// SweepRequest names scope only. There is deliberately no destination
// field: Custodium resolves the registered resolver/static destination
// and snapshots it; a caller-supplied destination is rejected upstream
// (422 destination_not_allowed) and impossible in this type.
type SweepRequest struct {
	WalletID          string
	Network           string // Velix variant network
	AssetID           string // custody asset id
	ExternalReference string
	IdempotencyKey    string
}

type Sweep struct {
	ID                 string `json:"id"`
	WalletID           string `json:"wallet_id"`
	Network            string `json:"network"`
	AssetSymbol        string `json:"asset"`
	Status             string `json:"status"`
	StatusReason       string `json:"status_reason,omitempty"`
	AmountAtomic       string `json:"amount,omitempty"`
	DestinationAddress string `json:"destination_address,omitempty"` // resolver snapshot, read-only
	ChainTxHash        string `json:"chain_tx_hash,omitempty"`
	ExternalReference  string `json:"external_reference,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
}

// WalletBalance is one custody-reported balance block
// (GET /wallets/{id}/balances): integer base-unit strings by account
// type; available/reserved/pending are convenience projections.
type WalletBalance struct {
	AssetID         string            `json:"asset_id"`
	Symbol          string            `json:"symbol"`
	Network         string            `json:"network"`
	Decimals        int               `json:"decimals"`
	Accounts        map[string]string `json:"accounts"`
	AvailableAtomic string            `json:"available"`
	ReservedAtomic  string            `json:"reserved"`
	PendingAtomic   string            `json:"pending"`
}

// Unavailable refuses every operation when Custodium is not configured.
type Unavailable struct{}

func (Unavailable) EnsureDepositAddress(context.Context, string, string) (Address, error) {
	return Address{}, ErrNotConfigured
}
func (Unavailable) GetWallet(context.Context, string) (Wallet, error) {
	return Wallet{}, ErrNotConfigured
}
func (Unavailable) ListWalletDeposits(context.Context, string) ([]Deposit, error) {
	return nil, ErrNotConfigured
}
func (Unavailable) LookupTx(context.Context, string, string) (TxLookup, error) {
	return TxLookup{}, ErrNotConfigured
}
func (Unavailable) ListAssets(context.Context, string) ([]AssetInfo, error) {
	return nil, ErrNotConfigured
}
func (Unavailable) Health(context.Context) error { return ErrNotConfigured }
func (Unavailable) CreateWithdrawal(context.Context, WithdrawalRequest) (Withdrawal, error) {
	return Withdrawal{}, ErrNotConfigured
}
func (Unavailable) GetWithdrawal(context.Context, string) (Withdrawal, error) {
	return Withdrawal{}, ErrNotConfigured
}
func (Unavailable) ListWithdrawals(context.Context) ([]Withdrawal, error) {
	return nil, ErrNotConfigured
}
func (Unavailable) CreateSweep(context.Context, SweepRequest) (Sweep, error) {
	return Sweep{}, ErrNotConfigured
}
func (Unavailable) GetSweep(context.Context, string) (Sweep, error) {
	return Sweep{}, ErrNotConfigured
}
func (Unavailable) WalletBalances(context.Context, string) ([]WalletBalance, error) {
	return nil, ErrNotConfigured
}

// WithdrawalStatus is the Velix-side withdrawal state model (Phase 5).
// See docs/withdrawals-treasury.md.
type WithdrawalStatus string

const (
	WithdrawalRequested   WithdrawalStatus = "requested"
	WithdrawalHeld        WithdrawalStatus = "held"
	WithdrawalUnderReview WithdrawalStatus = "under_review"
	WithdrawalApproved    WithdrawalStatus = "approved"
	WithdrawalDispatched  WithdrawalStatus = "dispatched"
	WithdrawalCompleted   WithdrawalStatus = "completed"
	WithdrawalFailed      WithdrawalStatus = "failed"
	WithdrawalUnknown     WithdrawalStatus = "unknown" // timeout: hold stays
	WithdrawalRejected    WithdrawalStatus = "rejected"
	WithdrawalCancelled   WithdrawalStatus = "cancelled"
)

// CustodyNetworkSlug maps a Velix variant network to the Custodium slug
// for the environment. Sandbox/testnet use Custodium testnet slugs
// (seed_networks_assets at the pinned revision); there is no mainnet mode.
func CustodyNetworkSlug(env, network string) (string, error) {
	testnet := map[string]string{
		"ethereum": "ethereum-sepolia",
		"bsc":      "bsc-testnet",
		"tron":     "tron-nile",
		"solana":   "solana-devnet",
		"ton":      "ton-testnet",
	}
	slug, ok := testnet[network]
	if !ok {
		return "", fmt.Errorf("%w: unknown network %q", ErrValidation, network)
	}
	if env != "sandbox" && env != "testnet" {
		return "", fmt.Errorf("%w: custody refused outside sandbox/testnet", ErrValidation)
	}
	return slug, nil
}

// VelixNetwork is the inverse of CustodyNetworkSlug; it also accepts the
// bare variant name (contract double may return either in tests).
func VelixNetwork(slug string) (string, bool) {
	switch slug {
	case "ethereum", "ethereum-sepolia":
		return "ethereum", true
	case "bsc", "bsc-testnet":
		return "bsc", true
	case "tron", "tron-nile":
		return "tron", true
	case "solana", "solana-devnet":
		return "solana", true
	case "ton", "ton-testnet":
		return "ton", true
	}
	return "", false
}
