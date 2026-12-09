package withdrawals

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// AssetPolicy is the sandbox withdrawal policy for one canonical asset.
// Amounts are decimal strings in whole asset units, converted exactly.
type AssetPolicy struct {
	Fee            string
	Min            string
	Max            string
	ReviewAbove    string
	DailyLimit     string
	MaxPerDayCount int
}

// DefaultPolicies are conservative sandbox defaults (policy version 1).
// They are not a production fee/limit schedule.
func DefaultPolicies() map[string]AssetPolicy {
	return map[string]AssetPolicy{
		"ETH":  {Fee: "0.001", Min: "0.01", Max: "10", ReviewAbove: "1", DailyLimit: "20", MaxPerDayCount: 10},
		"BNB":  {Fee: "0.001", Min: "0.01", Max: "50", ReviewAbove: "5", DailyLimit: "100", MaxPerDayCount: 10},
		"TRX":  {Fee: "1", Min: "10", Max: "100000", ReviewAbove: "10000", DailyLimit: "200000", MaxPerDayCount: 10},
		"SOL":  {Fee: "0.01", Min: "0.1", Max: "500", ReviewAbove: "50", DailyLimit: "1000", MaxPerDayCount: 10},
		"TON":  {Fee: "0.05", Min: "0.5", Max: "5000", ReviewAbove: "500", DailyLimit: "10000", MaxPerDayCount: 10},
		"USDT": {Fee: "1", Min: "10", Max: "50000", ReviewAbove: "5000", DailyLimit: "100000", MaxPerDayCount: 10},
	}
}

type Service struct {
	Store   Store
	Ledger  *ledger.Service
	Custody custody.Port
	// Deposits is read-only, for reconciliation record sums and the
	// deposit-wallet list. May be nil (reconciliation then reports the
	// deposit leg as zero/unknown detail).
	Deposits deposits.Store
	// Enabled is operator policy "network:ASSET"; empty disables all.
	Enabled map[string]bool
	// PayoutWallets maps network -> Custodium treasury payout wallet id.
	PayoutWallets map[string]string
	Policies      map[string]AssetPolicy
	// CoolingPeriod is the address-book allowlist cooling period.
	CoolingPeriod time.Duration
	// RequireAllowlist enforces allowlisted+cooled destinations.
	RequireAllowlist bool
	WebhookSecret    string
	Environment      string
	Now              func() time.Time

	mu sync.Mutex // serializes state transitions in-process; ledger keys are the durable guard
}

func NewService(store Store, led *ledger.Service, port custody.Port, dep deposits.Store,
	enabled []string, payoutWallets map[string]string, webhookSecret, env string) *Service {
	m := map[string]bool{}
	for _, e := range enabled {
		m[e] = true
	}
	if port == nil {
		port = custody.Unavailable{}
	}
	if payoutWallets == nil {
		payoutWallets = map[string]string{}
	}
	return &Service{
		Store: store, Ledger: led, Custody: port, Deposits: dep,
		Enabled: m, PayoutWallets: payoutWallets, Policies: DefaultPolicies(),
		CoolingPeriod: 24 * time.Hour, RequireAllowlist: true,
		WebhookSecret: webhookSecret, Environment: env,
		Now: func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

func payloadHash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

func workerPrincipal() identity.Principal {
	return identity.Principal{ID: "velix-withdrawal-worker", Realm: identity.RealmService}
}

func (s *Service) audit(ctx context.Context, actorID, action, targetID, reason string) {
	_ = s.Store.AppendAudit(ctx, AuditEvent{
		ID: newID("aud_"), ActorID: actorID, Action: action,
		TargetID: targetID, Reason: reason, CreatedAt: s.now(),
	})
}

// EnabledVariant reports whether network:asset may withdraw at all.
func (s *Service) EnabledVariant(network, assetID string) bool {
	if !s.Enabled[network+":"+assetID] {
		return false
	}
	v, ok := assets.LookupVariant(network, assetID)
	return ok && assets.EnableCheck(v) == nil && s.PayoutWallets[network] != ""
}

func (s *Service) variant(network, assetID string) (assets.NetworkAsset, error) {
	v, ok := assets.LookupVariant(network, assetID)
	if !ok {
		return v, fmt.Errorf("%w: %s:%s", ErrUnsupported, network, assetID)
	}
	if !s.Enabled[network+":"+assetID] {
		return v, fmt.Errorf("%w: %s:%s", ErrDisabled, network, assetID)
	}
	if err := assets.EnableCheck(v); err != nil {
		return v, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if s.PayoutWallets[network] == "" {
		return v, fmt.Errorf("%w: no treasury payout wallet configured for %s", ErrDisabled, network)
	}
	return v, nil
}

// ValidateAddress checks destination checksum/format per network
// (EIP-55, Tron base58check, Solana 32-byte base58, TON CRC16/raw).
func ValidateAddress(network, address string) error {
	_, err := assets.NormalizeAddress(network, address)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrValidation, err)
	}
	return nil
}

// NormalizeDestination returns canonical destination + memo or refuses.
func NormalizeDestination(network, address, memo string) (string, string, error) {
	canonical, err := assets.NormalizeAddress(network, address)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrValidation, err)
	}
	memo, err = assets.ValidateMemo(network, memo)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrValidation, err)
	}
	return canonical, memo, nil
}

func (s *Service) policyAmounts(assetID string) (min, max, review, daily *big.Int, count int, err error) {
	p, ok := s.Policies[assetID]
	if !ok {
		return nil, nil, nil, nil, 0, fmt.Errorf("%w: no withdrawal policy for %s", ErrUnsupported, assetID)
	}
	a, _ := assets.Lookup(assetID)
	parse := func(v string) *big.Int {
		n, e := assets.ParseDecimal(v, a.Decimals)
		if e != nil {
			err = e
		}
		return n
	}
	min, max, review, daily = parse(p.Min), parse(p.Max), parse(p.ReviewAbove), parse(p.DailyLimit)
	return min, max, review, daily, p.MaxPerDayCount, err
}

// Quote previews fee/net for a gross decimal amount without creating
// anything. Disabled variants refuse honestly; without an approved
// network-fee policy the quote reports fee_estimate_status=unavailable
// with no invented fee/net.
func (s *Service) Quote(ctx context.Context, network, assetID, grossDecimal string) (map[string]string, error) {
	if _, err := s.variant(network, assetID); err != nil {
		return nil, err
	}
	a, _ := assets.Lookup(assetID)
	gross, err := assets.ParseDecimal(grossDecimal, a.Decimals)
	if err != nil {
		return nil, fmt.Errorf("%w: amount", ErrValidation)
	}
	min, max, _, _, _, err := s.policyAmounts(assetID)
	if err != nil {
		return nil, err
	}
	if gross.Cmp(min) < 0 || gross.Cmp(max) > 0 {
		return nil, fmt.Errorf("%w: amount outside min/max", ErrLimit)
	}
	est, err := s.EstimateFee(ctx, network, assetID, grossDecimal)
	if err != nil {
		return nil, err
	}
	out := map[string]string{
		"network": network, "asset_id": assetID,
		"gross":               assets.FormatDecimal(gross, a.Decimals),
		"fee_estimate_status": est.Status,
	}
	if est.Status == "available" {
		out["fee"], out["net"] = est.Fee, est.Net
		out["fee_policy_id"] = est.PolicyID
		out["fee_policy_version"] = fmt.Sprint(est.PolicyVersion)
	} else {
		out["fee_estimate_reason"] = est.Reason
	}
	return out, nil
}

// --- Address book ---

func (s *Service) AddAddressBookEntry(ctx context.Context, uid, network, assetID, address, memo, label string) (AddressBookEntry, error) {
	if _, ok := assets.LookupVariant(network, assetID); !ok {
		return AddressBookEntry{}, fmt.Errorf("%w: %s:%s", ErrUnsupported, network, assetID)
	}
	canonical, memo, err := NormalizeDestination(network, address, memo)
	if err != nil {
		return AddressBookEntry{}, err
	}
	if existing, err := s.Store.AddressBookLookup(ctx, uid, network, assetID, canonical, memo); err == nil {
		return existing, nil // re-adding never resets the cooling clock
	}
	now := s.now()
	entry := AddressBookEntry{
		ID: newID("addrbk_"), OwnerUID: uid, Network: network, AssetID: assetID,
		Address: canonical, Memo: memo, Label: strings.TrimSpace(label),
		UsableAt: now.Add(s.CoolingPeriod), CreatedAt: now,
	}
	if err := s.Store.CreateAddressBookEntry(ctx, entry); err != nil {
		return AddressBookEntry{}, err
	}
	s.audit(ctx, uid, "address_book.add", entry.ID, network+":"+assetID)
	return entry, nil
}

func (s *Service) ListAddressBook(ctx context.Context, uid string) ([]AddressBookEntry, error) {
	return s.Store.ListAddressBook(ctx, uid)
}

func (s *Service) DeleteAddressBookEntry(ctx context.Context, uid, id string) error {
	if err := s.Store.DeleteAddressBookEntry(ctx, uid, id); err != nil {
		return err
	}
	s.audit(ctx, uid, "address_book.delete", id, "")
	return nil
}

// UpdateAddressBookLabel renames an entry's label only; network, asset,
// address and memo are allowlist identity and never change.
func (s *Service) UpdateAddressBookLabel(ctx context.Context, uid, id, label string) (AddressBookEntry, error) {
	label = strings.TrimSpace(label)
	if label == "" || len(label) > 64 {
		return AddressBookEntry{}, fmt.Errorf("%w: label required (max 64 chars)", ErrValidation)
	}
	if err := s.Store.UpdateAddressBookLabel(ctx, uid, id, label); err != nil {
		return AddressBookEntry{}, err
	}
	s.audit(ctx, uid, "address_book.label", id, "")
	list, err := s.Store.ListAddressBook(ctx, uid)
	if err != nil {
		return AddressBookEntry{}, err
	}
	for _, e := range list {
		if e.ID == id {
			return e, nil
		}
	}
	return AddressBookEntry{}, ErrNotFound
}

// --- Freeze ---

func (s *Service) SetFreeze(ctx context.Context, actor identity.Principal, uid, reason string) error {
	if !rbac.Authorize(actor, rbac.PermUserRestrictApprove) {
		return ErrForbidden
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: freeze reason required", ErrValidation)
	}
	if err := s.Store.SetFreeze(ctx, Freeze{OwnerUID: uid, Reason: reason, SetBy: actor.ID, CreatedAt: s.now()}); err != nil {
		return err
	}
	s.audit(ctx, actor.ID, "withdrawal.freeze", uid, reason)
	return nil
}

func (s *Service) ClearFreeze(ctx context.Context, actor identity.Principal, uid string) error {
	if !rbac.Authorize(actor, rbac.PermUserRestrictApprove) {
		return ErrForbidden
	}
	if err := s.Store.ClearFreeze(ctx, uid); err != nil {
		return err
	}
	s.audit(ctx, actor.ID, "withdrawal.unfreeze", uid, "")
	return nil
}

func (s *Service) frozen(ctx context.Context, uid string) bool {
	_, err := s.Store.FreezeFor(ctx, uid)
	return err == nil
}

// --- Request lifecycle ---

type RequestInput struct {
	Network, AssetID, Destination, Memo, GrossDecimal, IdempotencyKey string
}

// Request creates a withdrawal intent and holds the gross amount.
// Idempotent per (owner, key): replay returns the original; a different
// payload with the same key conflicts.
func (s *Service) Request(ctx context.Context, uid string, in RequestInput) (Withdrawal, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(strings.TrimSpace(in.IdempotencyKey)) < 8 || len(in.IdempotencyKey) > 200 {
		return Withdrawal{}, false, fmt.Errorf("%w: idempotency key required (8-200 chars)", ErrValidation)
	}
	canonicalDest, canonicalMemo, normErr := NormalizeDestination(in.Network, in.Destination, in.Memo)
	if normErr != nil {
		// Still check idempotency first for exact replays of accepted
		// requests; a malformed new request refuses below via variant/
		// validation ordering. Use raw values for the hash lookup only.
		canonicalDest, canonicalMemo = strings.TrimSpace(in.Destination), in.Memo
	}
	hash := payloadHash("withdrawal", uid, in.Network, in.AssetID,
		canonicalDest, canonicalMemo, in.GrossDecimal)
	if existing, err := s.Store.WithdrawalByIdempotencyKey(ctx, uid, in.IdempotencyKey); err == nil {
		if existing.PayloadHash != hash {
			return Withdrawal{}, false, ErrConflict
		}
		return existing, true, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Withdrawal{}, false, err
	}
	if _, err := s.variant(in.Network, in.AssetID); err != nil {
		return Withdrawal{}, false, err
	}
	if s.frozen(ctx, uid) {
		return Withdrawal{}, false, ErrFrozen
	}
	if normErr != nil {
		return Withdrawal{}, false, normErr
	}
	in.Destination, in.Memo = canonicalDest, canonicalMemo
	if s.RequireAllowlist {
		entry, err := s.Store.AddressBookLookup(ctx, uid, in.Network, in.AssetID, in.Destination, in.Memo)
		if err != nil {
			return Withdrawal{}, false, fmt.Errorf("%w: destination+memo is not in the address book", ErrAllowlist)
		}
		if s.now().Before(entry.UsableAt) {
			return Withdrawal{}, false, fmt.Errorf("%w: destination cooling until %s", ErrAllowlist, entry.UsableAt.Format(time.RFC3339))
		}
	}
	a, _ := assets.Lookup(in.AssetID)
	gross, err := assets.ParseDecimal(in.GrossDecimal, a.Decimals)
	if err != nil || gross.Sign() <= 0 {
		return Withdrawal{}, false, fmt.Errorf("%w: amount must be a positive exact decimal", ErrValidation)
	}
	min, max, reviewAbove, daily, maxCount, err := s.policyAmounts(in.AssetID)
	if err != nil {
		return Withdrawal{}, false, err
	}
	if gross.Cmp(min) < 0 || gross.Cmp(max) > 0 {
		return Withdrawal{}, false, fmt.Errorf("%w: amount outside min/max", ErrLimit)
	}
	feePolicy, err := s.Store.ActiveFeePolicy(ctx, in.Network, in.AssetID)
	if errors.Is(err, ErrNotFound) {
		return Withdrawal{}, false, fmt.Errorf("%w: no approved network-fee policy for %s:%s; fee estimate unavailable", ErrDisabled, in.Network, in.AssetID)
	}
	if err != nil {
		return Withdrawal{}, false, err
	}
	fee := computeFee(feePolicy, gross)
	if gross.Cmp(fee) <= 0 {
		return Withdrawal{}, false, fmt.Errorf("%w: amount does not cover fee", ErrLimit)
	}
	// Velocity: gross sum + count over the trailing 24h (non-cancelled).
	recent, err := s.Store.ListWithdrawalsByUID(ctx, uid)
	if err != nil {
		return Withdrawal{}, false, err
	}
	since := s.now().Add(-24 * time.Hour)
	sum := big.NewInt(0)
	count := 0
	for _, w := range recent {
		if w.AssetID != in.AssetID || w.CreatedAt.Before(since) ||
			w.Status == StatusCancelled || w.Status == StatusRejected || w.Status == StatusFailed {
			continue
		}
		if n, ok := new(big.Int).SetString(w.GrossAtomic, 10); ok {
			sum.Add(sum, n)
		}
		count++
	}
	if new(big.Int).Add(sum, gross).Cmp(daily) > 0 {
		return Withdrawal{}, false, fmt.Errorf("%w: daily velocity limit", ErrLimit)
	}
	if maxCount > 0 && count >= maxCount {
		return Withdrawal{}, false, fmt.Errorf("%w: daily count limit", ErrLimit)
	}
	net := new(big.Int).Sub(gross, fee)
	now := s.now()
	w := Withdrawal{
		ID: newID("wd_"), OwnerUID: uid, Network: in.Network, AssetID: in.AssetID,
		DestinationAddress: in.Destination, Memo: in.Memo,
		GrossAtomic: gross.String(), FeeAtomic: fee.String(), NetAtomic: net.String(),
		Status: StatusRequested, IdempotencyKey: in.IdempotencyKey, PayloadHash: hash,
		FeePolicyID: feePolicy.ID, FeePolicyVersion: feePolicy.Version,
		EstimatedFeeAtomic: fee.String(), FeeReconStatus: "pending",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.Store.CreateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, false, err
	}
	grossAmt, err := ledger.FromBig(gross)
	if err != nil {
		return Withdrawal{}, false, err
	}
	hold, _, err := s.Ledger.PlaceHold(ctx, workerPrincipal(), uid, in.AssetID,
		grossAmt, "withdrawal:"+w.ID, "wd:"+w.ID+":hold")
	if err != nil {
		w.Status, w.Reason, w.UpdatedAt = StatusRejected, "hold failed: "+err.Error(), s.now()
		_ = s.Store.UpdateWithdrawal(ctx, w)
		s.audit(ctx, uid, "withdrawal.request_rejected", w.ID, w.Reason)
		return w, false, err
	}
	w.HoldID = hold.ID
	if gross.Cmp(reviewAbove) > 0 {
		w.Status = StatusUnderReview
	} else {
		w.Status = StatusHeld
	}
	w.UpdatedAt = s.now()
	if err := s.Store.UpdateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, false, err
	}
	s.audit(ctx, uid, "withdrawal.request", w.ID, string(w.Status))
	return w, false, nil
}

func (s *Service) GetOwn(ctx context.Context, uid, id string) (Withdrawal, error) {
	w, err := s.Store.WithdrawalByID(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	if w.OwnerUID != uid {
		return Withdrawal{}, ErrNotFound
	}
	return w, nil
}

func (s *Service) ListOwn(ctx context.Context, uid string) ([]Withdrawal, error) {
	return s.Store.ListWithdrawalsByUID(ctx, uid)
}

// releaseHold returns the gross hold to available exactly once (ledger
// idempotency key) and records the journal on the withdrawal.
func (s *Service) releaseHold(ctx context.Context, w *Withdrawal) error {
	if w.HoldID == "" {
		return nil
	}
	gross, err := ledger.ParseAtomic(w.GrossAtomic)
	if err != nil {
		return err
	}
	_, _, err = s.Ledger.ReleaseHold(ctx, workerPrincipal(), w.HoldID, gross, "wd:"+w.ID+":release")
	return err
}

// Cancel is owner-only and only before dispatch. Dispatched/unknown
// withdrawals can never be cancelled (funds may have left).
func (s *Service) Cancel(ctx context.Context, uid, id string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.GetOwn(ctx, uid, id)
	if err != nil {
		return Withdrawal{}, err
	}
	switch w.Status {
	case StatusHeld, StatusUnderReview, StatusApproved:
	default:
		return Withdrawal{}, fmt.Errorf("%w: cannot cancel in state %s", ErrState, w.Status)
	}
	if err := s.releaseHold(ctx, &w); err != nil {
		return Withdrawal{}, err
	}
	w.Status, w.UpdatedAt = StatusCancelled, s.now()
	if err := s.Store.UpdateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, err
	}
	s.audit(ctx, uid, "withdrawal.cancel", w.ID, "")
	return w, nil
}

// Review records the maker side of maker-checker for under-review
// withdrawals (finance operator). The approver must differ.
func (s *Service) Review(ctx context.Context, actor identity.Principal, id, note string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !rbac.Authorize(actor, rbac.PermPayoutReview) {
		return Withdrawal{}, ErrForbidden
	}
	w, err := s.Store.WithdrawalByID(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	if w.Status != StatusUnderReview {
		return Withdrawal{}, fmt.Errorf("%w: not under review", ErrState)
	}
	w.ReviewedBy, w.UpdatedAt = actor.ID, s.now()
	if err := s.Store.UpdateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, err
	}
	s.audit(ctx, actor.ID, "withdrawal.review", w.ID, note)
	return w, nil
}

// Approve is the checker side: finance approver, different from both the
// reviewer (maker) and the requesting customer. Step-up is enforced by
// the HTTP layer.
func (s *Service) Approve(ctx context.Context, actor identity.Principal, id string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Store.WithdrawalByID(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	if w.Status != StatusUnderReview {
		return Withdrawal{}, fmt.Errorf("%w: not under review", ErrState)
	}
	if w.ReviewedBy == "" {
		return Withdrawal{}, fmt.Errorf("%w: maker review required before approval", ErrState)
	}
	if !rbac.CanApprove(w.ReviewedBy, actor, rbac.PermPayoutApprove) || actor.ID == w.OwnerUID {
		return Withdrawal{}, ErrForbidden
	}
	if s.frozen(ctx, w.OwnerUID) {
		return Withdrawal{}, ErrFrozen
	}
	w.Status, w.ApprovedBy, w.UpdatedAt = StatusApproved, actor.ID, s.now()
	if err := s.Store.UpdateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, err
	}
	s.audit(ctx, actor.ID, "withdrawal.approve", w.ID, "")
	return w, nil
}

// Reject releases the hold exactly once. CS holds no payout permission.
func (s *Service) Reject(ctx context.Context, actor identity.Principal, id, reason string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !rbac.Authorize(actor, rbac.PermPayoutApprove) {
		return Withdrawal{}, ErrForbidden
	}
	if strings.TrimSpace(reason) == "" {
		return Withdrawal{}, fmt.Errorf("%w: rejection reason required", ErrValidation)
	}
	w, err := s.Store.WithdrawalByID(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	switch w.Status {
	case StatusHeld, StatusUnderReview, StatusApproved:
	default:
		return Withdrawal{}, fmt.Errorf("%w: cannot reject in state %s", ErrState, w.Status)
	}
	if actor.ID == w.OwnerUID || (w.ReviewedBy != "" && actor.ID == w.ReviewedBy) {
		return Withdrawal{}, ErrForbidden
	}
	if err := s.releaseHold(ctx, &w); err != nil {
		return Withdrawal{}, err
	}
	w.Status, w.Reason, w.UpdatedAt = StatusRejected, reason, s.now()
	if err := s.Store.UpdateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, err
	}
	s.audit(ctx, actor.ID, "withdrawal.reject", w.ID, reason)
	return w, nil
}

// --- Dispatch / polling ---

func (s *Service) custodyAssetID(ctx context.Context, v assets.NetworkAsset) (string, error) {
	infos, err := s.Custody.ListAssets(ctx, v.Network)
	if err != nil {
		return "", err
	}
	slug, _ := custody.CustodyNetworkSlug(s.Environment, v.Network)
	for _, info := range infos {
		if info.Symbol != v.AssetID || info.Decimals != v.Decimals {
			continue
		}
		if info.Network != slug && info.Network != v.Network {
			continue
		}
		if v.Kind == "token" && !strings.EqualFold(info.ContractOrMintAddress, v.Contract) {
			continue
		}
		if v.Kind == "native" && info.ContractOrMintAddress != "" {
			continue
		}
		if !info.WithdrawalEnabled {
			return "", fmt.Errorf("%w: custody asset %s withdrawal not enabled upstream", ErrDisabled, info.ID)
		}
		return info.ID, nil
	}
	return "", fmt.Errorf("%w: custody asset identity for %s:%s not found", ErrUnsupported, v.Network, v.AssetID)
}

// Dispatch presents the bound intent to Custodium exactly once per
// attempt with the stable idempotency key (the withdrawal id). Ambiguous
// outcomes become unknown with the hold kept; authoritative 4xx
// rejection fails and releases the hold.
func (s *Service) Dispatch(ctx context.Context, id string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Store.WithdrawalByID(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	return s.dispatchLocked(ctx, w)
}

func (s *Service) dispatchLocked(ctx context.Context, w Withdrawal) (Withdrawal, error) {
	if w.Status != StatusHeld && w.Status != StatusApproved {
		return Withdrawal{}, fmt.Errorf("%w: cannot dispatch in state %s", ErrState, w.Status)
	}
	v, err := s.variant(w.Network, w.AssetID)
	if err != nil {
		return Withdrawal{}, err
	}
	if s.frozen(ctx, w.OwnerUID) {
		return Withdrawal{}, ErrFrozen
	}
	assetID, err := s.custodyAssetID(ctx, v)
	if err != nil {
		return Withdrawal{}, err
	}
	net, ok := new(big.Int).SetString(w.NetAtomic, 10)
	if !ok {
		return Withdrawal{}, fmt.Errorf("%w: net amount", ErrValidation)
	}
	netNetwork, err := assets.CanonicalToNetwork(v, net)
	if err != nil {
		return Withdrawal{}, fmt.Errorf("%w: net amount not representable on network", ErrUnsupported)
	}
	w.DispatchAttempts++
	w.UpdatedAt = s.now()
	_ = s.Store.UpdateWithdrawal(ctx, w)
	up, err := s.Custody.CreateWithdrawal(ctx, custody.WithdrawalRequest{
		WalletID:           s.PayoutWallets[w.Network],
		Network:            w.Network,
		AssetID:            assetID,
		AmountAtomic:       netNetwork.String(),
		DestinationAddress: w.DestinationAddress, Memo: w.Memo,
		ExternalReference: w.ID,
		IdempotencyKey:    "velix-wd-" + w.ID,
	})
	if err != nil {
		var upErr *custody.UpstreamError
		if errors.As(err, &upErr) && upErr.Status >= 400 && upErr.Status < 500 && upErr.Status != 409 {
			// Authoritative pre-broadcast rejection: release exactly once.
			if rerr := s.releaseHold(ctx, &w); rerr != nil {
				return Withdrawal{}, rerr
			}
			w.Status, w.Reason, w.UpdatedAt = StatusFailed, "custody rejected: "+upErr.Message, s.now()
			_ = s.Store.UpdateWithdrawal(ctx, w)
			s.audit(ctx, "velix-withdrawal-worker", "withdrawal.failed", w.ID, w.Reason)
			return w, nil
		}
		// Ambiguous (timeout/transport/5xx/409): hold stays, reconcile.
		w.Status, w.Reason, w.UpdatedAt = StatusUnknown, "dispatch outcome unknown: "+err.Error(), s.now()
		_ = s.Store.UpdateWithdrawal(ctx, w)
		s.audit(ctx, "velix-withdrawal-worker", "withdrawal.unknown", w.ID, w.Reason)
		return w, nil
	}
	return s.applyCustodyLocked(ctx, w, up)
}

// applyCustodyLocked folds a canonical upstream record into local state.
// Bound fields must match the intent or the record is refused (unknown).
func (s *Service) applyCustodyLocked(ctx context.Context, w Withdrawal, up custody.Withdrawal) (Withdrawal, error) {
	if w.Status.Terminal() {
		return w, nil // duplicate webhook/poll after settlement: no-op
	}
	v, _ := assets.LookupVariant(w.Network, w.AssetID)
	netNetwork := ""
	if net, ok := new(big.Int).SetString(w.NetAtomic, 10); ok {
		if n, err := assets.CanonicalToNetwork(v, net); err == nil {
			netNetwork = n.String()
		}
	}
	upDest := up.DestinationAddress
	if normalized, err := assets.NormalizeAddress(w.Network, upDest); err == nil {
		upDest = normalized
	}
	if up.ExternalReference != "" && up.ExternalReference != w.ID ||
		upDest != w.DestinationAddress ||
		(up.Memo != "" && up.Memo != w.Memo) ||
		(netNetwork != "" && up.AmountAtomic != netNetwork) {
		w.Status, w.Reason, w.UpdatedAt = StatusUnknown,
			"custody record does not match bound intent", s.now()
		_ = s.Store.UpdateWithdrawal(ctx, w)
		s.audit(ctx, "velix-withdrawal-worker", "withdrawal.unknown", w.ID, w.Reason)
		return w, nil
	}
	w.CustodyID, w.CustodyStatus, w.ChainTxHash = up.ID, up.Status, up.ChainTxHash
	recordActualFee(&w, v, up)
	switch up.Status {
	case "completed":
		gross, _ := ledger.ParseAtomic(w.GrossAtomic)
		fee, _ := ledger.ParseAtomic(w.FeeAtomic)
		journal, _, err := s.Ledger.SettleWithdrawal(ctx, workerPrincipal(), w.HoldID,
			gross, fee, "wd:"+w.ID+":settle")
		if err != nil {
			return Withdrawal{}, err
		}
		w.JournalID, w.Status, w.Reason = journal.ID, StatusCompleted, ""
	case "failed", "rejected":
		if err := s.releaseHold(ctx, &w); err != nil {
			return Withdrawal{}, err
		}
		w.Status, w.Reason = StatusFailed, "custody "+up.Status+": "+up.StatusReason
	case "pending_policy", "approved", "signing", "broadcast", "confirming":
		w.Status, w.Reason = StatusDispatched, ""
	default:
		w.Status, w.Reason = StatusUnknown, "unrecognised custody status "+up.Status
	}
	w.UpdatedAt = s.now()
	if err := s.Store.UpdateWithdrawal(ctx, w); err != nil {
		return Withdrawal{}, err
	}
	s.audit(ctx, "velix-withdrawal-worker", "withdrawal."+string(w.Status), w.ID, w.Reason)
	return w, nil
}

// PollWithdrawal re-fetches canonical upstream state. Unknown dispatches
// without a custody id are reconciled by external_reference lookup; if
// upstream has no record, the state stays unknown (never auto-release).
func (s *Service) PollWithdrawal(ctx context.Context, id string) (Withdrawal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Store.WithdrawalByID(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	if w.Status.Terminal() {
		return w, nil
	}
	if w.CustodyID != "" {
		up, err := s.Custody.GetWithdrawal(ctx, w.CustodyID)
		if err != nil {
			return w, err
		}
		return s.applyCustodyLocked(ctx, w, up)
	}
	list, err := s.Custody.ListWithdrawals(ctx)
	if err != nil {
		return w, err
	}
	for _, up := range list {
		if up.ExternalReference == w.ID {
			return s.applyCustodyLocked(ctx, w, up)
		}
	}
	return w, nil // still unknown; hold stays
}

// ProcessQueues is the worker tick: dispatch held/approved, poll
// dispatched/unknown. Bounded and idempotent.
func (s *Service) ProcessQueues(ctx context.Context, limit int) (int, error) {
	done := 0
	ready, err := s.Store.ListWithdrawalsByStatus(ctx, []Status{StatusHeld, StatusApproved}, limit)
	if err != nil {
		return done, err
	}
	for _, w := range ready {
		if _, err := s.Dispatch(ctx, w.ID); err == nil {
			done++
		}
	}
	open, err := s.Store.ListWithdrawalsByStatus(ctx, []Status{StatusDispatched, StatusUnknown}, limit)
	if err != nil {
		return done, err
	}
	for _, w := range open {
		if _, err := s.PollWithdrawal(ctx, w.ID); err == nil {
			done++
		}
	}
	return done, nil
}

// --- Webhook intake (withdrawal/sweep events) ---

type webhookEnvelope struct {
	ID   string         `json:"id"`
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

// ReceiveWebhook verifies and persists to the ledger inbox before ack,
// exactly like deposit events; processing re-fetches canonical state.
func (s *Service) ReceiveWebhook(ctx context.Context, eventID, eventType, signature string, body []byte) (string, error) {
	if len(body) > 1<<20 {
		return "", fmt.Errorf("%w: webhook body too large", ErrValidation)
	}
	if eventID == "" || eventType == "" {
		return "", fmt.Errorf("%w: event id/type headers required", ErrValidation)
	}
	if err := custody.VerifyWebhook(s.WebhookSecret, signature, body, s.now(), 5*time.Minute); err != nil {
		return "", err
	}
	var env webhookEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return "", fmt.Errorf("%w: webhook body not JSON", ErrValidation)
	}
	if env.ID != eventID || env.Type != eventType {
		return "", fmt.Errorf("%w: webhook header/body id or type mismatch", ErrValidation)
	}
	status, err := s.Ledger.ReceiveInbox(ctx, "custodium:"+s.Environment, eventID, body)
	if err != nil {
		return status, err
	}
	if status == "accepted" {
		if err := s.Store.InsertCustodyEvent(ctx, eventID, eventType, body, s.now()); err != nil {
			return "", err
		}
	}
	return status, nil
}

// ProcessPendingEvents handles withdrawal.*/sweep.* events by canonical
// re-fetch. Duplicate deliveries were already deduped at inbox intake;
// settlement/release ledger keys make reprocessing exactly-once.
func (s *Service) ProcessPendingEvents(ctx context.Context, limit int) (int, error) {
	events, err := s.Store.PendingCustodyEvents(ctx, limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, e := range events {
		// V22: every processing pass counts as an attempt.
		_ = s.Store.RecordCustodyEventAttempt(ctx, e.EventID)
		status, detail := "processed", ""
		switch {
		case strings.HasPrefix(e.EventType, "withdrawal."):
			if err := s.processWithdrawalEvent(ctx, e); err != nil {
				status, detail = "failed", err.Error()
			}
		case strings.HasPrefix(e.EventType, "sweep."):
			if err := s.processSweepEvent(ctx, e); err != nil {
				status, detail = "failed", err.Error()
			}
		default:
			status, detail = "ignored", "event type not handled by withdrawals"
		}
		if err := s.Store.UpdateCustodyEvent(ctx, e.EventID, status, detail); err != nil {
			return done, err
		}
		if status == "processed" || status == "ignored" {
			done++
		}
	}
	return done, nil
}

// RetryEvent reprocesses one failed/pending custody event now via the
// same canonical re-fetch path (settlement/release keys exactly-once).
// Processed/ignored events are refused: never reprocessed.
func (s *Service) RetryEvent(ctx context.Context, eventID string) (CustodyEvent, error) {
	e, err := s.Store.CustodyEventByID(ctx, eventID)
	if err != nil {
		return CustodyEvent{}, err
	}
	if e.Status != "failed" && e.Status != "pending" {
		return CustodyEvent{}, ErrState
	}
	// V22: a manual retry counts as an attempt.
	_ = s.Store.RecordCustodyEventAttempt(ctx, eventID)
	status, detail := "processed", ""
	switch {
	case strings.HasPrefix(e.EventType, "withdrawal."):
		if err := s.processWithdrawalEvent(ctx, e); err != nil {
			status, detail = "failed", err.Error()
		}
	case strings.HasPrefix(e.EventType, "sweep."):
		if err := s.processSweepEvent(ctx, e); err != nil {
			status, detail = "failed", err.Error()
		}
	default:
		status, detail = "ignored", "event type not handled by withdrawals"
	}
	if err := s.Store.UpdateCustodyEvent(ctx, e.EventID, status, detail); err != nil {
		return CustodyEvent{}, err
	}
	e.Status, e.Detail, e.Body = status, detail, nil
	// Re-read so the returned event carries the counted attempt.
	if fresh, err := s.Store.CustodyEventByID(ctx, eventID); err == nil {
		fresh.Body = nil
		return fresh, nil
	}
	return e, nil
}

func (s *Service) processWithdrawalEvent(ctx context.Context, e CustodyEvent) error {
	var env webhookEnvelope
	if err := json.Unmarshal(e.Body, &env); err != nil {
		return err
	}
	custodyID, _ := env.Data["withdrawal_id"].(string)
	if custodyID == "" {
		custodyID, _ = env.Data["id"].(string)
	}
	if custodyID == "" {
		return fmt.Errorf("%w: withdrawal event missing withdrawal_id", ErrValidation)
	}
	// Canonical re-fetch; never settle from the payload alone.
	up, err := s.Custody.GetWithdrawal(ctx, custodyID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Store.WithdrawalByCustodyID(ctx, custodyID)
	if errors.Is(err, ErrNotFound) && up.ExternalReference != "" {
		w, err = s.Store.WithdrawalByExternalRef(ctx, up.ExternalReference)
	}
	if err != nil {
		return err
	}
	_, err = s.applyCustodyLocked(ctx, w, up)
	return err
}

func (s *Service) processSweepEvent(ctx context.Context, e CustodyEvent) error {
	var env webhookEnvelope
	if err := json.Unmarshal(e.Body, &env); err != nil {
		return err
	}
	custodyID, _ := env.Data["sweep_id"].(string)
	if custodyID == "" {
		custodyID, _ = env.Data["id"].(string)
	}
	if custodyID == "" {
		return fmt.Errorf("%w: sweep event missing sweep_id", ErrValidation)
	}
	up, err := s.Custody.GetSweep(ctx, custodyID)
	if err != nil {
		return err
	}
	jobs, err := s.Store.ListSweepJobs(ctx, 500)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if j.CustodyID == custodyID || j.ID == up.ExternalReference {
			j.CustodyID, j.CustodyStatus, j.AmountAtomic = up.ID, up.Status, up.AmountAtomic
			switch up.Status {
			case "completed":
				j.Status = "completed"
			case "failed", "rejected":
				j.Status = "failed"
			default:
				j.Status = "dispatched"
			}
			j.UpdatedAt = s.now()
			return s.Store.UpdateSweepJob(ctx, j)
		}
	}
	return ErrNotFound
}
