// Package custody is the Custodium adapter port and HTTP client (Phase 3).
//
// Custodium is the sole custody/signing provider; Velix never sees private
// keys or MPC shares and never silently switches provider. Only sandbox /
// contract-double use is wired: configuration refuses production, live
// funds, mainnet and production signing, and no address or deposit success
// is ever fabricated. Withdrawal/sweep execution is Phase 5 and refuses.
package custody

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrNotConfigured = errors.New("custody: Custodium not configured (sandbox credentials required)")
	ErrProvisioning  = errors.New("custody: wallet not provisioned yet (409)")
	ErrPhase5        = errors.New("custody: withdrawal/sweep execution is Phase 5, not implemented")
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
	// Phase 5 refusals: typed so callers cannot mistake them for success.
	CreateWithdrawal(ctx context.Context) error
	CreateSweep(ctx context.Context) error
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
func (Unavailable) Health(context.Context) error           { return ErrNotConfigured }
func (Unavailable) CreateWithdrawal(context.Context) error { return ErrPhase5 }
func (Unavailable) CreateSweep(context.Context) error      { return ErrPhase5 }

// WithdrawalStatus is the Phase 5 withdrawal state model (types only; no
// execution exists in Phase 3). See docs/treasury-design.md.
type WithdrawalStatus string

const (
	WithdrawalRequested  WithdrawalStatus = "requested"
	WithdrawalHeld       WithdrawalStatus = "held"
	WithdrawalApproved   WithdrawalStatus = "approved"
	WithdrawalSubmitted  WithdrawalStatus = "submitted"
	WithdrawalSigning    WithdrawalStatus = "signing"
	WithdrawalBroadcast  WithdrawalStatus = "broadcast"
	WithdrawalConfirming WithdrawalStatus = "confirming"
	WithdrawalCompleted  WithdrawalStatus = "completed"
	WithdrawalFailed     WithdrawalStatus = "failed"
	WithdrawalUnknown    WithdrawalStatus = "unknown" // timeout: hold stays
	WithdrawalRejected   WithdrawalStatus = "rejected"
	WithdrawalCancelled  WithdrawalStatus = "cancelled"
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
