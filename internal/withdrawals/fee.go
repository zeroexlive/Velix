package withdrawals

// Versioned maker-checker network-fee policies and fee estimation.
// Default state is no policy: estimates are unavailable and withdrawal
// requests refuse rather than charging an invented fee. The old flat
// sandbox AssetPolicy.Fee is no longer charged; AssetPolicy now carries
// only min/max/review/velocity limits.

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// FeePolicyInput is decimal-string policy parameters for one variant.
type FeePolicyInput struct {
	Network, AssetID, Flat, Min, Max, Reason string
	Bps                                      int
}

func parsePolicyAmount(assetID, v string) (*big.Int, error) {
	a, ok := assets.Lookup(assetID)
	if !ok {
		return nil, ErrUnsupported
	}
	if strings.TrimSpace(v) == "" {
		v = "0"
	}
	n, err := assets.ParseDecimal(v, a.Decimals)
	if err != nil {
		return nil, fmt.Errorf("%w: fee policy amount %q", ErrValidation, v)
	}
	return n, nil
}

// ProposeFeePolicy records a draft policy version (maker:
// finance.payout.review). It has no effect until approved by a
// different finance approver.
func (s *Service) ProposeFeePolicy(ctx context.Context, actor identity.Principal, in FeePolicyInput) (NetworkFeePolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !rbac.Authorize(actor, rbac.PermPayoutReview) {
		return NetworkFeePolicy{}, ErrForbidden
	}
	v, ok := assets.LookupVariant(in.Network, in.AssetID)
	if !ok {
		return NetworkFeePolicy{}, fmt.Errorf("%w: %s:%s", ErrUnsupported, in.Network, in.AssetID)
	}
	if err := assets.EnableCheck(v); err != nil {
		return NetworkFeePolicy{}, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if in.Bps < 0 || in.Bps > 10000 {
		return NetworkFeePolicy{}, fmt.Errorf("%w: bps out of range", ErrValidation)
	}
	flat, err := parsePolicyAmount(in.AssetID, in.Flat)
	if err != nil {
		return NetworkFeePolicy{}, err
	}
	minA, err := parsePolicyAmount(in.AssetID, in.Min)
	if err != nil {
		return NetworkFeePolicy{}, err
	}
	maxA, err := parsePolicyAmount(in.AssetID, in.Max)
	if err != nil {
		return NetworkFeePolicy{}, err
	}
	if maxA.Sign() > 0 && maxA.Cmp(minA) < 0 {
		return NetworkFeePolicy{}, fmt.Errorf("%w: max below min", ErrValidation)
	}
	if flat.Sign() == 0 && in.Bps == 0 && minA.Sign() == 0 {
		return NetworkFeePolicy{}, fmt.Errorf("%w: zero-fee policy must be an explicit min/flat/bps decision", ErrValidation)
	}
	existing, err := s.Store.ListFeePolicies(ctx, in.Network, in.AssetID)
	if err != nil {
		return NetworkFeePolicy{}, err
	}
	version := 1
	for _, p := range existing {
		if p.Version >= version {
			version = p.Version + 1
		}
	}
	p := NetworkFeePolicy{
		ID: newID("feepol_"), Network: in.Network, AssetID: in.AssetID,
		Version: version, FlatAtomic: flat.String(), Bps: in.Bps,
		MinAtomic: minA.String(), MaxAtomic: maxA.String(),
		Status: "proposed", ProposedBy: actor.ID,
		Reason: strings.TrimSpace(in.Reason), CreatedAt: s.now(),
	}
	if err := s.Store.CreateFeePolicy(ctx, p); err != nil {
		return NetworkFeePolicy{}, err
	}
	s.audit(ctx, actor.ID, "fee_policy.propose", p.ID,
		fmt.Sprintf("%s:%s v%d", p.Network, p.AssetID, p.Version))
	return p, nil
}

// DecideFeePolicy approves/rejects a proposed policy (checker:
// finance.payout.approve, maker != approver). Approving supersedes the
// previously approved version for the variant.
func (s *Service) DecideFeePolicy(ctx context.Context, actor identity.Principal, id string, approve bool, reason string) (NetworkFeePolicy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Store.FeePolicyByID(ctx, id)
	if err != nil {
		return NetworkFeePolicy{}, err
	}
	if p.Status != "proposed" {
		return NetworkFeePolicy{}, fmt.Errorf("%w: fee policy not proposed", ErrState)
	}
	if !rbac.CanApprove(p.ProposedBy, actor, rbac.PermPayoutApprove) {
		return NetworkFeePolicy{}, ErrForbidden
	}
	if approve {
		if prev, err := s.Store.ActiveFeePolicy(ctx, p.Network, p.AssetID); err == nil && prev.ID != p.ID {
			prev.Status = "superseded"
			if err := s.Store.UpdateFeePolicy(ctx, prev); err != nil {
				return NetworkFeePolicy{}, err
			}
		}
		p.Status = "approved"
	} else {
		p.Status = "rejected"
	}
	p.ApprovedBy, p.DecidedAt = actor.ID, s.now()
	if strings.TrimSpace(reason) != "" {
		p.Reason = strings.TrimSpace(reason)
	}
	if err := s.Store.UpdateFeePolicy(ctx, p); err != nil {
		return NetworkFeePolicy{}, err
	}
	s.audit(ctx, actor.ID, "fee_policy."+p.Status, p.ID,
		fmt.Sprintf("%s:%s v%d", p.Network, p.AssetID, p.Version))
	return p, nil
}

func (s *Service) ListFeePolicies(ctx context.Context, actor identity.Principal, network, assetID string) ([]NetworkFeePolicy, error) {
	if !rbac.Authorize(actor, rbac.PermFinanceRead) {
		return nil, ErrForbidden
	}
	return s.Store.ListFeePolicies(ctx, network, assetID)
}

// computeFee: clamp(flat + ceil(gross*bps/10000), min, max-if-set).
func computeFee(p NetworkFeePolicy, gross *big.Int) *big.Int {
	flat, _ := new(big.Int).SetString(p.FlatAtomic, 10)
	minA, _ := new(big.Int).SetString(p.MinAtomic, 10)
	maxA, _ := new(big.Int).SetString(p.MaxAtomic, 10)
	fee := new(big.Int).Set(flat)
	if p.Bps > 0 {
		bpsPart := new(big.Int).Mul(gross, big.NewInt(int64(p.Bps)))
		bpsPart.Add(bpsPart, big.NewInt(9999))
		bpsPart.Quo(bpsPart, big.NewInt(10000))
		fee.Add(fee, bpsPart)
	}
	if fee.Cmp(minA) < 0 {
		fee.Set(minA)
	}
	if maxA.Sign() > 0 && fee.Cmp(maxA) > 0 {
		fee.Set(maxA)
	}
	return fee
}

// EstimateFee previews the fee for a gross decimal amount. It never
// invents numbers: without an approved policy (or with unverified token
// identity) the estimate is unavailable with a reason.
func (s *Service) EstimateFee(ctx context.Context, network, assetID, grossDecimal string) (FeeEstimate, error) {
	est := FeeEstimate{Status: "unavailable", Network: network, AssetID: assetID}
	v, ok := assets.LookupVariant(network, assetID)
	if !ok {
		return est, fmt.Errorf("%w: %s:%s", ErrUnsupported, network, assetID)
	}
	if err := assets.EnableCheck(v); err != nil {
		est.Reason = "asset identity unverified; fee estimate unavailable"
		return est, nil
	}
	a, _ := assets.Lookup(assetID)
	gross, err := assets.ParseDecimal(grossDecimal, a.Decimals)
	if err != nil || gross.Sign() <= 0 {
		return est, fmt.Errorf("%w: amount must be a positive exact decimal", ErrValidation)
	}
	p, err := s.Store.ActiveFeePolicy(ctx, network, assetID)
	if errors.Is(err, ErrNotFound) {
		est.Reason = "no approved network-fee policy; estimate unavailable"
		return est, nil
	}
	if err != nil {
		return est, err
	}
	fee := computeFee(p, gross)
	if gross.Cmp(fee) <= 0 {
		return est, fmt.Errorf("%w: amount does not cover estimated fee", ErrLimit)
	}
	est.Status = "available"
	est.Gross = assets.FormatDecimal(gross, a.Decimals)
	est.Fee = assets.FormatDecimal(fee, a.Decimals)
	est.Net = assets.FormatDecimal(new(big.Int).Sub(gross, fee), a.Decimals)
	est.PolicyID, est.PolicyVersion = p.ID, p.Version
	return est, nil
}

// recordActualFee folds Custodium-reported actual/service fee (network
// precision) into canonical units and reconciles vs the estimate
// snapshot. Absent/mismatched-asset fees stay unavailable, never zero.
func recordActualFee(w *Withdrawal, v assets.NetworkAsset, up custody.Withdrawal) {
	raw := up.ActualFeeAtomic
	if raw == "" {
		raw = up.ServiceFeeAtomic
	}
	if raw == "" || (up.FeeAssetSymbol != "" && up.FeeAssetSymbol != w.AssetID) {
		if w.FeeReconStatus == "" || w.FeeReconStatus == "pending" {
			w.FeeReconStatus = "unavailable"
		}
		return
	}
	networkFee, ok := new(big.Int).SetString(raw, 10)
	if !ok || networkFee.Sign() < 0 {
		w.FeeReconStatus = "unavailable"
		return
	}
	canonical, err := assets.NetworkToCanonical(v, networkFee)
	if err != nil {
		w.FeeReconStatus = "unavailable"
		return
	}
	w.ActualFeeAtomic = canonical.String()
	estimated, ok := new(big.Int).SetString(w.EstimatedFeeAtomic, 10)
	if !ok {
		estimated, _ = new(big.Int).SetString(w.FeeAtomic, 10)
	}
	variance := new(big.Int).Sub(canonical, estimated)
	w.FeeVarianceAtomic = variance.String()
	if variance.Sign() == 0 {
		w.FeeReconStatus = "matched"
	} else {
		w.FeeReconStatus = "variance"
	}
}
