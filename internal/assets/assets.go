// Package assets is the canonical asset/network registry (Phase 2).
//
// Identity is never symbol alone: a network asset is identified by
// (network, contract/mint/master, decimals) mapped to a canonical exchange
// asset. The pack supplies no contract addresses, so every USDT variant is
// modelled with an empty, unverified contract identity and stays DISABLED:
// it cannot be enabled until the contract is verified against Custodium's
// pinned registry (Phase 3). Native assets are likewise disabled for
// external deposit/withdrawal flows until funded testnet + listing controls
// exist. Ledger-internal movements use the canonical asset only.
//
// Canonical precision must exactly represent every network variant:
// USDT canonical decimals are 18 so the BSC 18-decimal variant is exact and
// 6-decimal variants convert losslessly upward; converting back rejects
// nonrepresentable amounts. Nothing is ever silently rounded.
package assets

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

var (
	ErrUnknownAsset     = errors.New("assets: unknown canonical asset")
	ErrUnknownVariant   = errors.New("assets: unknown network variant")
	ErrNotRepresentable = errors.New("assets: amount not exactly representable at target precision")
	ErrInvalidAmount    = errors.New("assets: invalid amount")
	ErrEnableRefused    = errors.New("assets: enable refused")
)

// MaxAtomicDigits bounds atomic units to NUMERIC(78,0).
const MaxAtomicDigits = 78

type Asset struct {
	ID       string `json:"id"` // canonical exchange asset id, e.g. "USDT"
	Symbol   string `json:"symbol"`
	Decimals int    `json:"decimals"` // canonical atomic precision
}

type VariantStatus string

const (
	StatusDisabled VariantStatus = "disabled"
	StatusEnabled  VariantStatus = "enabled"
)

// NetworkAsset is one (network, contract, decimals) identity for a
// canonical asset. Contract is empty for native assets and, in this phase,
// for unverified token variants (IdentityVerified=false).
type NetworkAsset struct {
	AssetID          string        `json:"asset_id"`
	Network          string        `json:"network"`
	Kind             string        `json:"kind"` // native | token
	Contract         string        `json:"contract,omitempty"`
	Decimals         int           `json:"decimals"`
	Status           VariantStatus `json:"status"`
	IdentityVerified bool          `json:"identity_verified"`
	Disclosure       string        `json:"disclosure,omitempty"`
}

// ID is the variant identity; symbol alone never identifies a variant.
func (v NetworkAsset) ID() string {
	contract := v.Contract
	if contract == "" {
		contract = "-"
	}
	return fmt.Sprintf("%s:%s:%s:%d", v.Network, v.AssetID, contract, v.Decimals)
}

var canonical = []Asset{
	{ID: "ETH", Symbol: "ETH", Decimals: 18},
	{ID: "BNB", Symbol: "BNB", Decimals: 18},
	{ID: "TRX", Symbol: "TRX", Decimals: 6},
	{ID: "SOL", Symbol: "SOL", Decimals: 9},
	{ID: "TON", Symbol: "TON", Decimals: 9},
	// 18 so BSC USDT (18) is exact; 6-decimal variants scale up losslessly.
	{ID: "USDT", Symbol: "USDT", Decimals: 18},
}

var variants = []NetworkAsset{
	{AssetID: "ETH", Network: "ethereum", Kind: "native", Decimals: 18, Status: StatusDisabled, IdentityVerified: true},
	{AssetID: "BNB", Network: "bsc", Kind: "native", Decimals: 18, Status: StatusDisabled, IdentityVerified: true},
	{AssetID: "TRX", Network: "tron", Kind: "native", Decimals: 6, Status: StatusDisabled, IdentityVerified: true},
	{AssetID: "SOL", Network: "solana", Kind: "native", Decimals: 9, Status: StatusDisabled, IdentityVerified: true},
	{AssetID: "TON", Network: "ton", Kind: "native", Decimals: 9, Status: StatusDisabled, IdentityVerified: true},
	// USDT variants: contract identity unverified (not supplied by pack,
	// must be pinned from Custodium in Phase 3); disabled, cannot enable.
	{AssetID: "USDT", Network: "ethereum", Kind: "token", Decimals: 6, Status: StatusDisabled},
	{AssetID: "USDT", Network: "bsc", Kind: "token", Decimals: 18, Status: StatusDisabled,
		Disclosure: "BSC USDT is Binance-Peg USDT with 18 decimals, not Tether-native; separate risk decision required before enabling."},
	{AssetID: "USDT", Network: "tron", Kind: "token", Decimals: 6, Status: StatusDisabled},
	{AssetID: "USDT", Network: "solana", Kind: "token", Decimals: 6, Status: StatusDisabled},
	{AssetID: "USDT", Network: "ton", Kind: "token", Decimals: 6, Status: StatusDisabled},
}

// All returns canonical assets sorted by ID. No BTC: not in scope until
// Custodium supports it.
func All() []Asset {
	out := append([]Asset(nil), canonical...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func Lookup(id string) (Asset, bool) {
	for _, a := range canonical {
		if a.ID == id {
			return a, true
		}
	}
	return Asset{}, false
}

func Variants() []NetworkAsset {
	out := append([]NetworkAsset(nil), variants...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

func LookupVariant(network, assetID string) (NetworkAsset, bool) {
	for _, v := range variants {
		if v.Network == network && v.AssetID == assetID {
			return v, true
		}
	}
	return NetworkAsset{}, false
}

// EnableCheck reports whether a variant may be enabled for external flows.
// Token variants with unverified/empty contract identity are refused;
// enabling is a controlled listing decision, never a config default.
func EnableCheck(v NetworkAsset) error {
	if v.Kind == "token" && (v.Contract == "" || !v.IdentityVerified) {
		return fmt.Errorf("%w: %s contract identity unverified", ErrEnableRefused, v.ID())
	}
	if _, ok := Lookup(v.AssetID); !ok {
		return ErrUnknownAsset
	}
	return nil
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// CheckAtomic bounds an atomic amount to NUMERIC(78,0) magnitude.
func CheckAtomic(v *big.Int) error {
	if v == nil {
		return ErrInvalidAmount
	}
	if len(new(big.Int).Abs(v).String()) > MaxAtomicDigits {
		return fmt.Errorf("%w: exceeds NUMERIC(78,0)", ErrInvalidAmount)
	}
	return nil
}

// ParseDecimal parses a non-negative decimal string into atomic units at
// the given precision, exactly. Exponents, signs, excess precision and
// empty/malformed input are rejected; nothing is rounded.
func ParseDecimal(s string, decimals int) (*big.Int, error) {
	if decimals < 0 || decimals > 36 {
		return nil, ErrInvalidAmount
	}
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		return nil, ErrInvalidAmount
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || !isDigits(whole) {
		return nil, ErrInvalidAmount
	}
	if hasDot && (frac == "" || !isDigits(frac)) {
		return nil, ErrInvalidAmount
	}
	if len(frac) > decimals {
		// Excess precision is only acceptable if the extra digits are all
		// zero (exactly representable); otherwise reject, never round.
		if strings.Trim(frac[decimals:], "0") != "" {
			return nil, ErrNotRepresentable
		}
		frac = frac[:decimals]
	}
	frac = frac + strings.Repeat("0", decimals-len(frac))
	v, ok := new(big.Int).SetString(whole+frac, 10)
	if !ok {
		return nil, ErrInvalidAmount
	}
	if err := CheckAtomic(v); err != nil {
		return nil, err
	}
	return v, nil
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0
}

// FormatDecimal renders atomic units as a decimal string at the given
// precision (trailing fractional zeros trimmed).
func FormatDecimal(v *big.Int, decimals int) string {
	if v == nil {
		return "0"
	}
	neg := v.Sign() < 0
	digits := new(big.Int).Abs(v).String()
	if decimals == 0 {
		if neg {
			return "-" + digits
		}
		return digits
	}
	for len(digits) <= decimals {
		digits = "0" + digits
	}
	whole := digits[:len(digits)-decimals]
	frac := strings.TrimRight(digits[len(digits)-decimals:], "0")
	out := whole
	if frac != "" {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}

// ConvertUnits converts atomic units between precisions losslessly or
// rejects. Scaling up always succeeds; scaling down requires exact
// divisibility.
func ConvertUnits(v *big.Int, fromDecimals, toDecimals int) (*big.Int, error) {
	if v == nil || fromDecimals < 0 || toDecimals < 0 {
		return nil, ErrInvalidAmount
	}
	out := new(big.Int).Set(v)
	switch {
	case toDecimals > fromDecimals:
		out.Mul(out, pow10(toDecimals-fromDecimals))
	case toDecimals < fromDecimals:
		q, r := new(big.Int).QuoRem(out, pow10(fromDecimals-toDecimals), new(big.Int))
		if r.Sign() != 0 {
			return nil, ErrNotRepresentable
		}
		out = q
	}
	if err := CheckAtomic(out); err != nil {
		return nil, err
	}
	return out, nil
}

// NetworkToCanonical converts a network-variant atomic amount to canonical
// atomic units for the asset.
func NetworkToCanonical(v NetworkAsset, amount *big.Int) (*big.Int, error) {
	a, ok := Lookup(v.AssetID)
	if !ok {
		return nil, ErrUnknownAsset
	}
	return ConvertUnits(amount, v.Decimals, a.Decimals)
}

// CanonicalToNetwork converts canonical atomic units to a network variant,
// rejecting amounts the variant cannot represent exactly.
func CanonicalToNetwork(v NetworkAsset, amount *big.Int) (*big.Int, error) {
	a, ok := Lookup(v.AssetID)
	if !ok {
		return nil, ErrUnknownAsset
	}
	return ConvertUnits(amount, a.Decimals, v.Decimals)
}
