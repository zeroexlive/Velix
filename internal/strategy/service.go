package strategy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
	"github.com/zeroexlive/Velix/internal/trading"
)

const riskDisclosure = "Copy trading and DCA can lose money. Past local fills do not predict future results. No profit share; fees apply to every child order."

type Service struct {
	store   Store
	trading *trading.Service
	ledger  *ledger.Service
	actor   identity.Principal
	Enabled bool
	Now     func() time.Time
	mu      sync.Mutex
}

func NewService(store Store, trd *trading.Service, led *ledger.Service, enabled bool) *Service {
	return &Service{store: store, trading: trd, ledger: led, Enabled: enabled,
		actor: identity.Principal{ID: "svc_strategy", Realm: identity.RealmService},
		Now:   func() time.Time { return time.Now().UTC() }}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func subAccountUID(ownerUID, id string) string {
	h := sha256.Sum256([]byte(ownerUID + "|" + id))
	return "vx_strategy_" + hex.EncodeToString(h[:16])
}

func customerPrincipal(uid string) identity.Principal {
	return identity.Principal{ID: uid, Realm: identity.RealmCustomer, Roles: []string{rbac.RoleCustomer}}
}

func (s *Service) put(ctx context.Context, kind, id, owner, status string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.store.PutRecord(ctx, kind, id, owner, status, raw)
}

func get[T any](s *Service, ctx context.Context, kind, id string) (T, error) {
	var out T
	raw, err := s.store.GetRecord(ctx, kind, id)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

func list[T any](s *Service, ctx context.Context, kind, owner, status string) ([]T, error) {
	raws, err := s.store.ListRecords(ctx, kind, owner, status)
	if err != nil {
		return nil, err
	}
	out := []T{}
	for _, raw := range raws {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) requireEnabled() error {
	if !s.Enabled {
		return ErrDisabled
	}
	return nil
}

// --- Halts ---

func (s *Service) SetHalt(ctx context.Context, principal identity.Principal, scope string, active bool, reason string) (Halt, error) {
	if !rbac.Authorize(principal, rbac.PermStrategyHalt) {
		return Halt{}, ErrForbidden
	}
	if scope != "global" && scope != "copy" && scope != "dca" {
		return Halt{}, fmt.Errorf("%w: scope global|copy|dca", ErrValidation)
	}
	if active && strings.TrimSpace(reason) == "" {
		return Halt{}, fmt.Errorf("%w: halt reason required", ErrValidation)
	}
	h := Halt{Scope: scope, Active: active, Reason: reason, UpdatedBy: principal.ID, UpdatedAt: s.now()}
	return h, s.put(ctx, KindHalt, scope, "", fmt.Sprint(active), h)
}

func (s *Service) halted(ctx context.Context, scope string) bool {
	for _, sc := range []string{"global", scope} {
		if h, err := get[Halt](s, ctx, KindHalt, sc); err == nil && h.Active {
			return true
		}
	}
	return false
}

func (s *Service) Halts(ctx context.Context) ([]Halt, error) {
	return list[Halt](s, ctx, KindHalt, "", "")
}

// --- Market-maker controls ---

func (s *Service) UpsertMMProgram(ctx context.Context, principal identity.Principal, p MMProgram) (MMProgram, error) {
	if err := s.requireEnabled(); err != nil {
		return MMProgram{}, err
	}
	if !rbac.Authorize(principal, rbac.PermMarketMakerManage) {
		return MMProgram{}, ErrForbidden
	}
	m, err := s.trading.Market(p.Symbol)
	if err != nil {
		return MMProgram{}, fmt.Errorf("%w: unknown symbol", ErrValidation)
	}
	p.Symbol = m.Symbol
	if !strings.HasPrefix(p.OwnerUID, "vx_") || strings.Contains(p.OwnerUID, "@") {
		return MMProgram{}, fmt.Errorf("%w: owner_uid must be opaque vx_ UID", ErrValidation)
	}
	if p.Status != "active" && p.Status != "paused" {
		return MMProgram{}, fmt.Errorf("%w: status active|paused", ErrValidation)
	}
	if p.MakerFeeBps < 0 || p.TakerFeeBps < 0 || p.MakerFeeBps >= 10000 || p.TakerFeeBps >= 10000 ||
		p.MaxOpenOrders <= 0 || p.RateLimitPerMin <= 0 || p.FeeScheduleVersion == "" {
		return MMProgram{}, fmt.Errorf("%w: fee/limit fields invalid", ErrValidation)
	}
	if amountOf(p.MaxOrderNotional).Sign() <= 0 {
		return MMProgram{}, fmt.Errorf("%w: max_order_notional_atomic must be positive", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.ID == "" {
		p.ID = "mm_" + subAccountUID(p.OwnerUID, p.Symbol)[len("vx_strategy_"):]
		p.CreatedAt = s.now()
	} else if existing, err := get[MMProgram](s, ctx, KindMMProgram, p.ID); err == nil {
		p.CreatedAt = existing.CreatedAt
		p.Version = existing.Version
	}
	p.Version++
	p.UpdatedBy = principal.ID
	p.UpdatedAt = s.now()
	if err := s.put(ctx, KindMMProgram, p.ID, p.OwnerUID, p.Status, p); err != nil {
		return MMProgram{}, err
	}
	s.trading.SetFeeOverride(p.OwnerUID, p.MakerFeeBps, p.TakerFeeBps, p.Status == "active")
	return p, nil
}

func (s *Service) MMPrograms(ctx context.Context) ([]MMProgram, error) {
	return list[MMProgram](s, ctx, KindMMProgram, "", "")
}

// MMProgramFor returns the active programme for an owner/symbol, if any.
func (s *Service) MMProgramFor(ctx context.Context, ownerUID, symbol string) (MMProgram, bool) {
	programs, err := list[MMProgram](s, ctx, KindMMProgram, ownerUID, "active")
	if err != nil {
		return MMProgram{}, false
	}
	for _, p := range programs {
		if p.Symbol == strings.ToUpper(symbol) {
			return p, true
		}
	}
	return MMProgram{}, false
}

// CheckMMOrder enforces programme max-open-orders / max-notional before a
// manual order by an MM account. Non-MM accounts are unaffected.
func (s *Service) CheckMMOrder(ctx context.Context, ownerUID, symbol string, notional ledger.Amount) error {
	p, ok := s.MMProgramFor(ctx, ownerUID, symbol)
	if !ok {
		return nil
	}
	if notional.Sign() > 0 && notional.Cmp(amountOf(p.MaxOrderNotional)) > 0 {
		return fmt.Errorf("%w: exceeds MM max order notional", ErrValidation)
	}
	open, err := s.trading.OpenOrderCount(ctx, symbol, ownerUID)
	if err != nil {
		return err
	}
	if open >= p.MaxOpenOrders {
		return fmt.Errorf("%w: exceeds MM max open orders", ErrValidation)
	}
	return nil
}

// KillSwitchMM cancels all programme orders and kills the programme.
// Callable by the MM account itself (customer) or staff with
// marketmaker.manage / strategy.halt.
func (s *Service) KillSwitchMM(ctx context.Context, principal identity.Principal, programID string) (MMProgram, []string, error) {
	p, err := get[MMProgram](s, ctx, KindMMProgram, programID)
	if err != nil {
		return MMProgram{}, nil, err
	}
	own := principal.Realm == identity.RealmCustomer && principal.ID == p.OwnerUID
	if !own && !rbac.Authorize(principal, rbac.PermMarketMakerManage) &&
		!rbac.Authorize(principal, rbac.PermStrategyHalt) {
		return MMProgram{}, nil, ErrForbidden
	}
	canceled, err := s.trading.CancelAllForOwner(ctx, p.Symbol, p.OwnerUID)
	if err != nil {
		return MMProgram{}, nil, err
	}
	p.Status = "killed"
	p.Version++
	p.UpdatedBy = principal.ID
	p.UpdatedAt = s.now()
	if err := s.put(ctx, KindMMProgram, p.ID, p.OwnerUID, p.Status, p); err != nil {
		return MMProgram{}, nil, err
	}
	s.trading.SetFeeOverride(p.OwnerUID, 0, 0, false)
	return p, canceled, nil
}

// QuoteObligation reports the MM account's real resting quotes vs its
// programme obligation (monitoring only; no fill/liquidity guarantee).
func (s *Service) QuoteObligation(ctx context.Context, programID string) (QuoteReport, error) {
	p, err := get[MMProgram](s, ctx, KindMMProgram, programID)
	if err != nil {
		return QuoteReport{}, err
	}
	orders, err := s.trading.Orders(ctx, p.Symbol, p.OwnerUID)
	if err != nil {
		return QuoteReport{}, err
	}
	rep := QuoteReport{ProgramID: p.ID, Symbol: p.Symbol, Source: "internal_execution",
		Note: "monitoring only; no liquidity, spread or fill guarantee"}
	var bestBid, bestAsk int64
	for _, o := range orders {
		if !o.Status.Resting() {
			continue
		}
		if o.Side == trading.Buy {
			rep.BidLots += o.RemainingLots()
			if o.PriceTicks > bestBid {
				bestBid = o.PriceTicks
			}
		} else {
			rep.AskLots += o.RemainingLots()
			if bestAsk == 0 || o.PriceTicks < bestAsk {
				bestAsk = o.PriceTicks
			}
		}
	}
	if bestBid > 0 && bestAsk > 0 {
		spread := bestAsk - bestBid
		rep.SpreadTicks = &spread
	}
	rep.MeetsQuote = rep.BidLots >= p.MinQuoteLots && rep.AskLots >= p.MinQuoteLots &&
		(p.MaxSpreadTicks == 0 || (rep.SpreadTicks != nil && *rep.SpreadTicks <= p.MaxSpreadTicks))
	return rep, nil
}

// --- Copy trading ---

func (s *Service) ApplyLeader(ctx context.Context, principal identity.Principal, handle, bio, agreement string) (CopyLeader, error) {
	if err := s.requireEnabled(); err != nil {
		return CopyLeader{}, err
	}
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return CopyLeader{}, ErrForbidden
	}
	handle = strings.TrimSpace(handle)
	if len(handle) < 3 || len(handle) > 32 || strings.ContainsAny(handle, "@ \t") || agreement == "" {
		return CopyLeader{}, fmt.Errorf("%w: handle/agreement invalid", ErrValidation)
	}
	leaders, err := list[CopyLeader](s, ctx, KindCopyLeader, "", "")
	if err != nil {
		return CopyLeader{}, err
	}
	for _, l := range leaders {
		if l.OwnerUID == principal.ID && l.Status != "rejected" {
			return CopyLeader{}, fmt.Errorf("%w: leader application already exists", ErrState)
		}
		if strings.EqualFold(l.Handle, handle) && l.Status != "rejected" {
			return CopyLeader{}, fmt.Errorf("%w: handle taken", ErrState)
		}
	}
	l := CopyLeader{ID: newID("lead_"), OwnerUID: principal.ID, Handle: handle, Bio: bio,
		Status: "pending", AgreementVersion: agreement, MaxFollowers: 100,
		CreatedAt: s.now(), UpdatedAt: s.now()}
	return l, s.put(ctx, KindCopyLeader, l.ID, l.OwnerUID, l.Status, l)
}

func (s *Service) ReviewLeader(ctx context.Context, principal identity.Principal, leaderID string, approve bool) (CopyLeader, error) {
	if !rbac.Authorize(principal, rbac.PermStrategyManage) {
		return CopyLeader{}, ErrForbidden
	}
	l, err := get[CopyLeader](s, ctx, KindCopyLeader, leaderID)
	if err != nil {
		return CopyLeader{}, err
	}
	if l.OwnerUID == principal.ID {
		return CopyLeader{}, ErrForbidden
	}
	if l.Status != "pending" {
		return CopyLeader{}, ErrState
	}
	if approve {
		l.Status = "approved"
	} else {
		l.Status = "rejected"
	}
	l.ReviewedBy = principal.ID
	l.UpdatedAt = s.now()
	return l, s.put(ctx, KindCopyLeader, l.ID, l.OwnerUID, l.Status, l)
}

func (s *Service) PauseLeader(ctx context.Context, principal identity.Principal, leaderID string, pause bool) (CopyLeader, error) {
	l, err := get[CopyLeader](s, ctx, KindCopyLeader, leaderID)
	if err != nil {
		return CopyLeader{}, err
	}
	if l.OwnerUID != principal.ID {
		return CopyLeader{}, ErrForbidden
	}
	if pause && l.Status == "approved" {
		l.Status = "paused"
	} else if !pause && l.Status == "paused" {
		l.Status = "approved"
	} else {
		return CopyLeader{}, ErrState
	}
	l.UpdatedAt = s.now()
	return l, s.put(ctx, KindCopyLeader, l.ID, l.OwnerUID, l.Status, l)
}

func (s *Service) Leaders(ctx context.Context, publicOnly bool) ([]CopyLeader, error) {
	status := ""
	if publicOnly {
		status = "approved"
	}
	return list[CopyLeader](s, ctx, KindCopyLeader, "", status)
}

func (s *Service) LeaderStats(ctx context.Context, leaderID string) (LeaderStats, error) {
	l, err := get[CopyLeader](s, ctx, KindCopyLeader, leaderID)
	if err != nil {
		return LeaderStats{}, err
	}
	subs, _ := list[CopySubscription](s, ctx, KindCopySubscription, "", "")
	followers := 0
	for _, sub := range subs {
		if sub.LeaderID == leaderID && sub.State == "active" {
			followers++
		}
	}
	trades, err := s.trading.AllTrades(ctx, 500)
	if err != nil {
		return LeaderStats{}, err
	}
	stats := LeaderStats{LeaderID: l.ID, Handle: l.Handle, Status: l.Status,
		Followers: followers, Performance: "unavailable_no_verified_track_record",
		Earnings: "0", RiskDisclosure: riskDisclosure}
	volume := ledger.Zero()
	for _, tr := range trades {
		if tr.BuyerUID == l.OwnerUID || tr.SellerUID == l.OwnerUID {
			stats.LocalFills++
			volume = volume.Add(tr.QuoteAmount)
		}
	}
	stats.VolumeQuote = volume.String()
	return stats, nil
}

func (s *Service) LeaderForOwner(ctx context.Context, ownerUID string) (CopyLeader, bool) {
	leaders, err := s.Leaders(ctx, false)
	if err != nil {
		return CopyLeader{}, false
	}
	for _, l := range leaders {
		if l.OwnerUID == ownerUID {
			return l, true
		}
	}
	return CopyLeader{}, false
}

// ClaimLeaderEarnings records the caller's claim against their leader
// profile's real accrued earnings (LeaderStats.Earnings) for the
// current UTC month. The claim amount must be positive and no larger
// than accrued earnings; the record stays pending_review — no payout
// path exists, so no funds move and the claim is never marked paid.
// Idempotent by idempotency key (same key replays the same claim;
// a different amount under the same key is a conflict), and at most
// one open claim per leader per period.
func (s *Service) ClaimLeaderEarnings(ctx context.Context, principal identity.Principal, idempotencyKey, amountQuote string) (LeaderEarningsClaim, bool, error) {
	if err := s.requireEnabled(); err != nil {
		return LeaderEarningsClaim{}, false, err
	}
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return LeaderEarningsClaim{}, false, ErrForbidden
	}
	if strings.TrimSpace(idempotencyKey) == "" {
		return LeaderEarningsClaim{}, false, fmt.Errorf("%w: idempotency_key required", ErrValidation)
	}
	leader, ok := s.LeaderForOwner(ctx, principal.ID)
	if !ok {
		return LeaderEarningsClaim{}, false, ErrNotFound
	}
	claimHash := sha256.Sum256([]byte(leader.ID + "|" + idempotencyKey))
	claimID := "lclaim_" + hex.EncodeToString(claimHash[:12])
	if existing, err := get[LeaderEarningsClaim](s, ctx, KindLeaderEarningsClaim, claimID); err == nil {
		if existing.AmountQuote != amountQuote {
			return LeaderEarningsClaim{}, false, fmt.Errorf("%w: idempotency_key reused with a different amount", ErrValidation)
		}
		return existing, true, nil
	}
	stats, err := s.LeaderStats(ctx, leader.ID)
	if err != nil {
		return LeaderEarningsClaim{}, false, err
	}
	accrued := amountOf(stats.Earnings)
	amount := amountOf(amountQuote)
	if amount.Sign() <= 0 {
		return LeaderEarningsClaim{}, false, fmt.Errorf("%w: amount_quote_atomic must be positive", ErrValidation)
	}
	if amount.Cmp(accrued) > 0 {
		return LeaderEarningsClaim{}, false, fmt.Errorf("%w: amount exceeds accrued earnings (%s)", ErrState, stats.Earnings)
	}
	period := s.now().Format("2006-01")
	claims, _ := list[LeaderEarningsClaim](s, ctx, KindLeaderEarningsClaim, principal.ID, "pending_review")
	for _, c := range claims {
		if c.Period == period {
			return LeaderEarningsClaim{}, false, fmt.Errorf("%w: a claim already exists for earnings period %s", ErrState, period)
		}
	}
	claim := LeaderEarningsClaim{
		ID: claimID, LeaderID: leader.ID, OwnerUID: principal.ID,
		Period: period, AmountQuote: amountQuote, AccruedQuote: stats.Earnings,
		Status: "pending_review", IdempotencyKey: idempotencyKey,
		CreatedAt: s.now(), UpdatedAt: s.now(),
	}
	if err := s.put(ctx, KindLeaderEarningsClaim, claim.ID, claim.OwnerUID, claim.Status, claim); err != nil {
		return LeaderEarningsClaim{}, false, err
	}
	return claim, false, nil
}

// LeaderClaims lists the leader's own earnings claims (any status),
// newest first. Used by the lead-earnings page and tests; staff/CS
// reads go through their own investigation endpoints.
func (s *Service) LeaderClaims(ctx context.Context, ownerUID string) ([]LeaderEarningsClaim, error) {
	claims, err := list[LeaderEarningsClaim](s, ctx, KindLeaderEarningsClaim, ownerUID, "")
	if err != nil {
		return nil, err
	}
	sort.Slice(claims, func(i, j int) bool { return claims[i].CreatedAt.After(claims[j].CreatedAt) })
	return claims, nil
}

// CopyPreview validates a SubscribeRequest and computes the copy-setup
// preview from real data (leader, caps, caller quote balance) without
// creating a subscription or moving funds. Consent/idempotency are
// not required for a preview; the follower cap is reported as
// headroom rather than enforced.
func (s *Service) CopyPreview(ctx context.Context, principal identity.Principal, req SubscribeRequest) (CopyPreview, error) {
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return CopyPreview{}, ErrForbidden
	}
	leader, err := get[CopyLeader](s, ctx, KindCopyLeader, req.LeaderID)
	if err != nil {
		return CopyPreview{}, err
	}
	if leader.Status != "approved" {
		return CopyPreview{}, fmt.Errorf("%w: leader not approved", ErrState)
	}
	if leader.OwnerUID == principal.ID {
		return CopyPreview{}, fmt.Errorf("%w: cannot copy yourself", ErrValidation)
	}
	m, err := s.trading.Market(req.Symbol)
	if err != nil {
		return CopyPreview{}, fmt.Errorf("%w: unknown symbol", ErrValidation)
	}
	alloc := amountOf(req.AllocationQuote)
	if alloc.Sign() <= 0 || amountOf(req.MaxOrderQuote).Sign() <= 0 ||
		amountOf(req.DailyCapQuote).Sign() <= 0 || amountOf(req.LossLimitQuote).Sign() <= 0 ||
		req.SlippageBps < 0 || req.SlippageBps > 5000 {
		return CopyPreview{}, fmt.Errorf("%w: caps/slippage required", ErrValidation)
	}
	if amountOf(req.FixedQuote).Sign() <= 0 && (req.RatioBps <= 0 || req.RatioBps > 10000) {
		return CopyPreview{}, fmt.Errorf("%w: fixed_quote or ratio_bps required", ErrValidation)
	}
	followers := 0
	allSubs, _ := list[CopySubscription](s, ctx, KindCopySubscription, "", "active")
	for _, sub := range allSubs {
		if sub.LeaderID == req.LeaderID {
			followers++
		}
	}
	remaining := -1
	if leader.MaxFollowers > 0 {
		remaining = leader.MaxFollowers - followers
	}
	available := ledger.Zero()
	if balances, err := s.ledger.UserBalances(ctx, principal.ID); err == nil {
		for _, b := range balances {
			if b.AssetID == m.QuoteAsset {
				available = b.Available
			}
		}
	}
	preview := CopyPreview{
		LeaderID: leader.ID, Handle: leader.Handle, LeaderStatus: leader.Status,
		Symbol: m.Symbol, AllocationQuote: req.AllocationQuote,
		FixedQuote: req.FixedQuote, RatioBps: req.RatioBps,
		MaxOrderQuote: req.MaxOrderQuote, DailyCapQuote: req.DailyCapQuote,
		LossLimitQuote: req.LossLimitQuote, SlippageBps: req.SlippageBps,
		Followers: followers, FollowerCapRemaining: remaining,
		AvailableQuote: available.String(), SufficientFunds: available.Cmp(alloc) >= 0,
	}
	if amountOf(req.FixedQuote).Sign() > 0 {
		preview.EstimatedOrderQuote = req.FixedQuote
	}
	return preview, nil
}

type SubscribeRequest struct {
	LeaderID        string
	Symbol          string
	AllocationQuote string
	FixedQuote      string
	RatioBps        int64
	MaxOrderQuote   string
	DailyCapQuote   string
	LossLimitQuote  string
	SlippageBps     int64
	ConsentVersion  string
	IdempotencyKey  string
}

func (s *Service) Subscribe(ctx context.Context, principal identity.Principal, req SubscribeRequest) (CopySubscription, error) {
	if err := s.requireEnabled(); err != nil {
		return CopySubscription{}, err
	}
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return CopySubscription{}, ErrForbidden
	}
	if s.halted(ctx, "copy") {
		return CopySubscription{}, ErrHalted
	}
	leader, err := get[CopyLeader](s, ctx, KindCopyLeader, req.LeaderID)
	if err != nil {
		return CopySubscription{}, err
	}
	if leader.Status != "approved" {
		return CopySubscription{}, fmt.Errorf("%w: leader not approved", ErrState)
	}
	if leader.OwnerUID == principal.ID {
		return CopySubscription{}, fmt.Errorf("%w: cannot copy yourself", ErrValidation)
	}
	m, err := s.trading.Market(req.Symbol)
	if err != nil {
		return CopySubscription{}, fmt.Errorf("%w: unknown symbol", ErrValidation)
	}
	alloc := amountOf(req.AllocationQuote)
	if alloc.Sign() <= 0 || amountOf(req.MaxOrderQuote).Sign() <= 0 ||
		amountOf(req.DailyCapQuote).Sign() <= 0 || amountOf(req.LossLimitQuote).Sign() <= 0 ||
		req.SlippageBps < 0 || req.SlippageBps > 5000 || req.ConsentVersion == "" ||
		req.IdempotencyKey == "" {
		return CopySubscription{}, fmt.Errorf("%w: caps/consent/idempotency required", ErrValidation)
	}
	if amountOf(req.FixedQuote).Sign() <= 0 && (req.RatioBps <= 0 || req.RatioBps > 10000) {
		return CopySubscription{}, fmt.Errorf("%w: fixed_quote or ratio_bps required", ErrValidation)
	}
	subs, _ := list[CopySubscription](s, ctx, KindCopySubscription, principal.ID, "")
	followers := 0
	for _, sub := range subs {
		if sub.LeaderID == req.LeaderID && sub.State == "active" {
			return CopySubscription{}, fmt.Errorf("%w: active subscription exists", ErrState)
		}
	}
	allSubs, _ := list[CopySubscription](s, ctx, KindCopySubscription, "", "active")
	for _, sub := range allSubs {
		if sub.LeaderID == req.LeaderID {
			followers++
		}
	}
	if leader.MaxFollowers > 0 && followers >= leader.MaxFollowers {
		return CopySubscription{}, fmt.Errorf("%w: leader follower cap reached", ErrState)
	}
	sub := CopySubscription{
		ID: newID("csub_"), FollowerUID: principal.ID, LeaderID: req.LeaderID,
		Symbol: m.Symbol, State: "active", AllocationQuote: req.AllocationQuote,
		FixedQuote: req.FixedQuote, RatioBps: req.RatioBps,
		MaxOrderQuote: req.MaxOrderQuote, DailyCapQuote: req.DailyCapQuote,
		LossLimitQuote: req.LossLimitQuote, SlippageBps: req.SlippageBps,
		ConsentVersion: req.ConsentVersion, Version: 1,
		CreatedAt: s.now(), UpdatedAt: s.now(),
	}
	sub.AccountUID = subAccountUID(principal.ID, sub.ID)
	// Isolated allocation: follower -> strategy subaccount (ledger journal).
	if _, _, err := s.ledger.Transfer(ctx, s.actor, principal.ID, sub.AccountUID,
		m.QuoteAsset, alloc, ledger.Zero(), "copy-alloc:"+req.IdempotencyKey); err != nil {
		return CopySubscription{}, err
	}
	if err := s.put(ctx, KindCopySubscription, sub.ID, sub.FollowerUID, sub.State, sub); err != nil {
		return CopySubscription{}, err
	}
	return sub, nil
}

func (s *Service) Subscriptions(ctx context.Context, followerUID string) ([]CopySubscription, error) {
	return list[CopySubscription](s, ctx, KindCopySubscription, followerUID, "")
}

func (s *Service) SubscriptionByID(ctx context.Context, followerUID, id string) (CopySubscription, error) {
	sub, err := get[CopySubscription](s, ctx, KindCopySubscription, id)
	if err != nil || sub.FollowerUID != followerUID {
		return CopySubscription{}, ErrNotFound
	}
	return sub, nil
}

// GetSubscription returns a subscription by id regardless of owner,
// for CS investigation reads (staff permission is enforced by the
// HTTP layer; this method itself performs no redaction).
func (s *Service) GetSubscription(ctx context.Context, id string) (CopySubscription, error) {
	return get[CopySubscription](s, ctx, KindCopySubscription, id)
}

// GetDCAPlan returns a DCA plan by id regardless of owner, for CS
// investigation reads (see GetSubscription).
func (s *Service) GetDCAPlan(ctx context.Context, id string) (DCAPlan, error) {
	return get[DCAPlan](s, ctx, KindDCAPlan, id)
}

func (s *Service) DCAPlanByID(ctx context.Context, ownerUID, id string) (DCAPlan, error) {
	plan, err := get[DCAPlan](s, ctx, KindDCAPlan, id)
	if err != nil || plan.OwnerUID != ownerUID {
		return DCAPlan{}, ErrNotFound
	}
	return plan, nil
}

// Valuation computes the loss-limit valuation described on CopyValuation.
func (s *Service) Valuation(ctx context.Context, sub CopySubscription) (CopyValuation, error) {
	m, err := s.trading.Market(sub.Symbol)
	if err != nil {
		return CopyValuation{}, err
	}
	balances, err := s.ledger.UserBalances(ctx, sub.AccountUID)
	if err != nil {
		return CopyValuation{}, err
	}
	quote, base := ledger.Zero(), ledger.Zero()
	for _, b := range balances {
		total := b.Available.Add(b.Hold)
		switch b.AssetID {
		case m.QuoteAsset:
			quote = quote.Add(total)
		case m.BaseAsset:
			base = base.Add(total)
		default:
			if total.Sign() != 0 {
				return CopyValuation{SubscriptionID: sub.ID, Method: "unavailable_unexpected_asset",
					AllocationQuote: sub.AllocationQuote, LossLimitQuote: sub.LossLimitQuote}, nil
			}
		}
	}
	out := CopyValuation{SubscriptionID: sub.ID, Method: "local_last_trade_floor",
		AllocationQuote: sub.AllocationQuote, LossLimitQuote: sub.LossLimitQuote}
	value := quote
	if base.Sign() > 0 {
		last, ok, err := s.trading.LastTradeTicks(ctx, sub.Symbol)
		if err != nil {
			return CopyValuation{}, err
		}
		if !ok {
			out.Method = "unavailable_no_local_last_trade"
			return out, nil
		}
		out.LastTradeTicks = last
		asset, _ := assets.Lookup(m.BaseAsset)
		num := new(big.Int).Mul(base.Big(), big.NewInt(last))
		num.Mul(num, bigOf(m.TickAtomic))
		den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(asset.Decimals)), nil)
		baseValue, err := ledger.FromBig(new(big.Int).Quo(num, den))
		if err != nil {
			return CopyValuation{}, err
		}
		value = value.Add(baseValue)
	}
	loss := amountOf(sub.AllocationQuote).Sub(value)
	out.ValueQuote = value.String()
	out.LossQuote = loss.String()
	out.Breached = amountOf(sub.LossLimitQuote).Sign() > 0 &&
		loss.Cmp(amountOf(sub.LossLimitQuote)) >= 0
	return out, nil
}

func bigOf(s string) *big.Int {
	v, _ := new(big.Int).SetString(s, 10)
	return v
}

func (s *Service) SetSubscriptionState(ctx context.Context, principal identity.Principal, id, state string) (CopySubscription, error) {
	sub, err := get[CopySubscription](s, ctx, KindCopySubscription, id)
	if err != nil {
		return CopySubscription{}, err
	}
	if sub.FollowerUID != principal.ID {
		return CopySubscription{}, ErrNotFound
	}
	switch state {
	case "paused":
		if sub.State != "active" {
			return CopySubscription{}, ErrState
		}
	case "active":
		if sub.State != "paused" {
			return CopySubscription{}, ErrState
		}
		if s.halted(ctx, "copy") {
			return CopySubscription{}, ErrHalted
		}
	case "stopped":
		if sub.State == "stopped" {
			return CopySubscription{}, ErrState
		}
	default:
		return CopySubscription{}, ErrValidation
	}
	sub.State = state
	sub.Version++
	sub.UpdatedAt = s.now()
	if err := s.put(ctx, KindCopySubscription, sub.ID, sub.FollowerUID, sub.State, sub); err != nil {
		return CopySubscription{}, err
	}
	if state == "stopped" {
		if err := s.returnBalances(ctx, sub.AccountUID, sub.FollowerUID, "copy-stop:"+sub.ID); err != nil {
			return sub, err
		}
	}
	return sub, nil
}

// returnBalances moves all available subaccount balances back to the owner.
// Held amounts (open child orders) stay until they settle/cancel.
func (s *Service) returnBalances(ctx context.Context, accountUID, ownerUID, keyPrefix string) error {
	balances, err := s.ledger.UserBalances(ctx, accountUID)
	if err != nil {
		return err
	}
	for _, b := range balances {
		if b.Available.Sign() <= 0 {
			continue
		}
		if _, _, err := s.ledger.Transfer(ctx, s.actor, accountUID, ownerUID,
			b.AssetID, b.Available, ledger.Zero(), keyPrefix+":"+b.AssetID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Executions(ctx context.Context, followerUID string) ([]CopyExecution, error) {
	subs, err := s.Subscriptions(ctx, followerUID)
	if err != nil {
		return nil, err
	}
	own := map[string]bool{}
	for _, sub := range subs {
		own[sub.ID] = true
	}
	all, err := list[CopyExecution](s, ctx, KindCopyExecution, "", "")
	if err != nil {
		return nil, err
	}
	out := []CopyExecution{}
	for _, e := range all {
		if own[e.SubscriptionID] {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// ProcessCopySignals consumes settled leader fills (local trades only)
// and places capped IOC child orders for active followers. Duplicate
// signals are deduped by (subscription, signal) execution records and
// deterministic child client order IDs. Returns executions created.
func (s *Service) ProcessCopySignals(ctx context.Context) (int, error) {
	if !s.Enabled || s.halted(ctx, "copy") {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	leaders, err := list[CopyLeader](s, ctx, KindCopyLeader, "", "approved")
	if err != nil {
		return 0, err
	}
	if len(leaders) == 0 {
		return 0, nil
	}
	byOwner := map[string]CopyLeader{}
	for _, l := range leaders {
		byOwner[l.OwnerUID] = l
	}
	trades, err := s.trading.AllTrades(ctx, 500)
	if err != nil {
		return 0, err
	}
	// Oldest first for deterministic processing.
	sort.Slice(trades, func(i, j int) bool {
		if !trades[i].CreatedAt.Equal(trades[j].CreatedAt) {
			return trades[i].CreatedAt.Before(trades[j].CreatedAt)
		}
		return trades[i].ID < trades[j].ID
	})
	subs, err := list[CopySubscription](s, ctx, KindCopySubscription, "", "active")
	if err != nil {
		return 0, err
	}
	created := 0
	for _, tr := range trades {
		// Never signal copied/DCA child orders (feedback loop guard):
		// leader must be a direct party and the leader-side order must
		// not be a strategy child.
		for _, sub := range subs {
			leader, ok := byOwner[tr.BuyerUID]
			side := trading.Buy
			leaderOrderID := tr.MakerOrderID
			if !ok || leader.ID != sub.LeaderID {
				leader, ok = byOwner[tr.SellerUID]
				side = trading.Sell
				leaderOrderID = tr.TakerOrderID
				if tr.SellerUID == tr.BuyerUID {
					continue
				}
				// Determine maker/taker side properly below.
			}
			if !ok || leader.ID != sub.LeaderID || sub.Symbol != tr.Symbol {
				continue
			}
			// Resolve leader side/order from the book records.
			leaderSide, leaderClient, found := s.leaderSide(ctx, tr, leader.OwnerUID)
			if !found || strings.HasPrefix(leaderClient, "copy_") ||
				strings.HasPrefix(leaderClient, "dca_") {
				continue
			}
			side = leaderSide
			_ = leaderOrderID
			execID := "cexec_" + subAccountUID(sub.ID, tr.ID)[len("vx_strategy_"):]
			if _, err := get[CopyExecution](s, ctx, KindCopyExecution, execID); err == nil {
				continue
			}
			exec := s.executeCopy(ctx, sub, tr, side, execID)
			if err := s.put(ctx, KindCopyExecution, exec.ID, sub.FollowerUID, exec.State, exec); err != nil {
				return created, err
			}
			created++
		}
	}
	return created, nil
}

func (s *Service) leaderSide(ctx context.Context, tr trading.Trade, leaderUID string) (trading.Side, string, bool) {
	for _, orderID := range []string{tr.MakerOrderID, tr.TakerOrderID} {
		o, err := s.trading.OrderByID(ctx, tr.Symbol, leaderUID, orderID)
		if err == nil {
			return o.Side, o.ClientOrderID, true
		}
	}
	return "", "", false
}

func (s *Service) executeCopy(ctx context.Context, sub CopySubscription, tr trading.Trade, side trading.Side, execID string) CopyExecution {
	exec := CopyExecution{ID: execID, SubscriptionID: sub.ID, SignalID: tr.ID,
		Symbol: tr.Symbol, Side: string(side), State: "skipped", CreatedAt: s.now()}
	skip := func(reason string) CopyExecution { exec.Reason = reason; return exec }
	m, err := s.trading.Market(tr.Symbol)
	if err != nil {
		return skip("unknown_market")
	}
	if m.Status != trading.MarketEnabledSandbox {
		return skip("market_disabled")
	}
	if fresh, err := get[CopySubscription](s, ctx, KindCopySubscription, sub.ID); err == nil {
		sub = fresh
		if sub.State != "active" {
			return skip("subscription_not_active")
		}
	}
	if val, err := s.Valuation(ctx, sub); err == nil && val.Breached {
		sub.State = "paused"
		sub.PauseReason = "loss_limit"
		sub.Version++
		sub.UpdatedAt = s.now()
		_ = s.put(ctx, KindCopySubscription, sub.ID, sub.FollowerUID, sub.State, sub)
		return skip("loss_limit_auto_paused")
	}
	// Daily cap from today's executed copy quote.
	execs, _ := list[CopyExecution](s, ctx, KindCopyExecution, sub.FollowerUID, "executed")
	dayStart := s.now().Truncate(24 * time.Hour)
	spentToday := ledger.Zero()
	for _, e := range execs {
		if e.SubscriptionID == sub.ID && !e.CreatedAt.Before(dayStart) {
			spentToday = spentToday.Add(amountOf(e.QuoteAtomic))
		}
	}
	dailyRemaining := amountOf(sub.DailyCapQuote).Sub(spentToday)
	if dailyRemaining.Sign() <= 0 {
		return skip("daily_cap")
	}
	balances, err := s.ledger.UserBalances(ctx, sub.AccountUID)
	if err != nil {
		return skip("balance_unavailable")
	}
	avail := map[string]ledger.Amount{}
	for _, b := range balances {
		avail[b.AssetID] = b.Available
	}
	depth, err := s.trading.Depth(ctx, tr.Symbol, 1)
	if err != nil {
		return skip("depth_unavailable")
	}
	clientID := "copy_" + subAccountUID(sub.ID, tr.ID)[len("vx_strategy_"):][:24]
	if side == trading.Buy {
		if len(depth.Asks) == 0 {
			return skip("no_liquidity")
		}
		limitTicks := (tr.PriceTicks*(10000+sub.SlippageBps) + 9999) / 10000
		if depth.Asks[0].PriceTicks > limitTicks {
			return skip("price_guard")
		}
		quote := amountOf(sub.FixedQuote)
		if quote.Sign() <= 0 {
			quote = scaleBps(tr.QuoteAmount, sub.RatioBps)
		}
		quote = minAmount(quote, amountOf(sub.MaxOrderQuote), dailyRemaining, avail[m.QuoteAsset])
		lots := lotsForQuote(m, quote, limitTicks)
		if lots <= 0 || m.Notional(lots, limitTicks).Cmp(amountOf(m.MinNotional)) < 0 {
			return skip("below_min_notional")
		}
		order, _, err := s.trading.PlaceOrder(ctx, customerPrincipal(sub.AccountUID), trading.PlaceRequest{
			Symbol: tr.Symbol, Side: trading.Buy, Type: trading.Limit, TIF: trading.IOC,
			PriceTicks: limitTicks, QtyLots: lots, ClientOrderID: clientID})
		if err != nil {
			return skip("order_rejected:" + errCode(err))
		}
		exec.State = "executed"
		exec.ChildOrderID = order.ID
		exec.QuoteAtomic = order.FilledQuote.String()
		return exec
	}
	// Sell: mirror leader lots capped to strategy-owned base; no shorting.
	if len(depth.Bids) == 0 {
		return skip("no_liquidity")
	}
	limitTicks := tr.PriceTicks * (10000 - sub.SlippageBps) / 10000
	if limitTicks <= 0 || depth.Bids[0].PriceTicks < limitTicks {
		return skip("price_guard")
	}
	ownedLots := lotsForBase(m, avail[m.BaseAsset])
	lots := tr.QtyLots
	if sub.RatioBps > 0 && sub.RatioBps < 10000 {
		lots = lots * sub.RatioBps / 10000
	}
	if lots > ownedLots {
		lots = ownedLots
	}
	// Cap by max order quote at limit price.
	if maxLots := lotsForQuote(m, minAmount(amountOf(sub.MaxOrderQuote), dailyRemaining), limitTicks); lots > maxLots {
		lots = maxLots
	}
	if lots <= 0 || m.Notional(lots, limitTicks).Cmp(amountOf(m.MinNotional)) < 0 {
		return skip("below_min_notional")
	}
	order, _, err := s.trading.PlaceOrder(ctx, customerPrincipal(sub.AccountUID), trading.PlaceRequest{
		Symbol: tr.Symbol, Side: trading.Sell, Type: trading.Limit, TIF: trading.IOC,
		PriceTicks: limitTicks, QtyLots: lots, ClientOrderID: clientID})
	if err != nil {
		return skip("order_rejected:" + errCode(err))
	}
	exec.State = "executed"
	exec.ChildOrderID = order.ID
	exec.QuoteAtomic = order.FilledQuote.String()
	return exec
}

func errCode(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	if len(msg) > 60 {
		msg = msg[:60]
	}
	return strings.ReplaceAll(msg, " ", "_")
}

func scaleBps(amt ledger.Amount, bps int64) ledger.Amount {
	v := new(big.Int).Mul(amt.Big(), big.NewInt(bps))
	v.Quo(v, big.NewInt(10000))
	out, _ := ledger.FromBig(v)
	return out
}

func minAmount(amounts ...ledger.Amount) ledger.Amount {
	min := amounts[0]
	for _, a := range amounts[1:] {
		if a.Cmp(min) < 0 {
			min = a
		}
	}
	return min
}

func lotsForQuote(m trading.Market, quote ledger.Amount, priceTicks int64) int64 {
	perLot := m.Notional(1, priceTicks)
	if perLot.Sign() <= 0 || quote.Sign() <= 0 {
		return 0
	}
	q := new(big.Int).Quo(quote.Big(), perLot.Big())
	if !q.IsInt64() {
		return 0
	}
	return q.Int64()
}

func lotsForBase(m trading.Market, base ledger.Amount) int64 {
	perLot := m.BaseAmount(1)
	if perLot.Sign() <= 0 || base.Sign() <= 0 {
		return 0
	}
	q := new(big.Int).Quo(base.Big(), perLot.Big())
	if !q.IsInt64() {
		return 0
	}
	return q.Int64()
}

// --- DCA ---

type DCARequest struct {
	Symbol         string
	Interval       string
	AnchorUTC      time.Time
	EndAt          *time.Time
	AmountQuote    string
	TotalCapQuote  string
	SlippageBps    int64
	ConsentVersion string
	IdempotencyKey string
}

// NextSlots previews the next n UTC slots at/after from for an anchor.
func NextSlots(anchor time.Time, interval string, from time.Time, n int) []time.Time {
	var out []time.Time
	slot := anchor.UTC()
	for len(out) < n {
		if !slot.Before(from) {
			out = append(out, slot)
		}
		slot = advanceSlot(anchor.UTC(), interval, slot)
		if len(out) == 0 && slot.After(from.Add(400*24*time.Hour)) {
			break
		}
	}
	return out
}

func advanceSlot(anchor time.Time, interval string, slot time.Time) time.Time {
	switch interval {
	case "weekly":
		return slot.AddDate(0, 0, 7)
	case "monthly":
		// Anchor day clamped to month end, returning to anchor day.
		y, mo, _ := slot.Date()
		next := time.Date(y, mo+1, 1, anchor.Hour(), anchor.Minute(), anchor.Second(), 0, time.UTC)
		day := anchor.Day()
		last := time.Date(next.Year(), next.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		if day > last {
			day = last
		}
		return time.Date(next.Year(), next.Month(), day,
			anchor.Hour(), anchor.Minute(), anchor.Second(), 0, time.UTC)
	default: // daily
		return slot.AddDate(0, 0, 1)
	}
}

func (s *Service) CreateDCAPlan(ctx context.Context, principal identity.Principal, req DCARequest) (DCAPlan, error) {
	if err := s.requireEnabled(); err != nil {
		return DCAPlan{}, err
	}
	if !rbac.Authorize(principal, rbac.PermCustomerTradeOwn) {
		return DCAPlan{}, ErrForbidden
	}
	if s.halted(ctx, "dca") {
		return DCAPlan{}, ErrHalted
	}
	m, err := s.trading.Market(req.Symbol)
	if err != nil {
		return DCAPlan{}, fmt.Errorf("%w: unknown symbol", ErrValidation)
	}
	// V24: the DCA market picker never offers disabled/halted
	// markets; enforce the same rule here so a direct API call
	// cannot create a plan on a market that cannot trade.
	if m.Status != trading.MarketEnabledSandbox {
		return DCAPlan{}, fmt.Errorf("%w: market disabled", ErrValidation)
	}
	if req.Interval != "daily" && req.Interval != "weekly" && req.Interval != "monthly" {
		return DCAPlan{}, fmt.Errorf("%w: interval daily|weekly|monthly", ErrValidation)
	}
	amount, capAmt := amountOf(req.AmountQuote), amountOf(req.TotalCapQuote)
	if amount.Sign() <= 0 || capAmt.Cmp(amount) < 0 || req.SlippageBps < 0 ||
		req.SlippageBps > 5000 || req.ConsentVersion == "" || req.IdempotencyKey == "" ||
		req.AnchorUTC.IsZero() {
		return DCAPlan{}, fmt.Errorf("%w: amount/cap/consent/anchor invalid", ErrValidation)
	}
	anchor := req.AnchorUTC.UTC()
	plan := DCAPlan{
		ID: newID("dca_"), OwnerUID: principal.ID, Symbol: m.Symbol,
		Interval: req.Interval, AnchorUTC: anchor, EndAt: req.EndAt,
		AmountQuote: req.AmountQuote, TotalCapQuote: req.TotalCapQuote,
		SpentQuote: "0", SlippageBps: req.SlippageBps, State: "active",
		ConsentVersion: req.ConsentVersion, Version: 1,
		CreatedAt: s.now(), UpdatedAt: s.now(),
	}
	slots := NextSlots(anchor, req.Interval, s.now(), 1)
	if len(slots) == 0 {
		return DCAPlan{}, fmt.Errorf("%w: no future slot", ErrValidation)
	}
	plan.NextSlotUTC = slots[0]
	plan.AccountUID = subAccountUID(principal.ID, plan.ID)
	if _, _, err := s.ledger.Transfer(ctx, s.actor, principal.ID, plan.AccountUID,
		m.QuoteAsset, capAmt, ledger.Zero(), "dca-alloc:"+req.IdempotencyKey); err != nil {
		return DCAPlan{}, err
	}
	if err := s.put(ctx, KindDCAPlan, plan.ID, plan.OwnerUID, plan.State, plan); err != nil {
		return DCAPlan{}, err
	}
	return plan, nil
}

func (s *Service) DCAPlans(ctx context.Context, ownerUID string) ([]DCAPlan, error) {
	return list[DCAPlan](s, ctx, KindDCAPlan, ownerUID, "")
}

func (s *Service) DCARuns(ctx context.Context, ownerUID string) ([]DCARun, error) {
	plans, err := s.DCAPlans(ctx, ownerUID)
	if err != nil {
		return nil, err
	}
	own := map[string]bool{}
	for _, p := range plans {
		own[p.ID] = true
	}
	all, err := list[DCARun](s, ctx, KindDCARun, "", "")
	if err != nil {
		return nil, err
	}
	out := []DCARun{}
	for _, r := range all {
		if own[r.PlanID] {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ScheduledAt.After(out[j].ScheduledAt) })
	return out, nil
}

func (s *Service) SetDCAState(ctx context.Context, principal identity.Principal, id, state string) (DCAPlan, error) {
	plan, err := get[DCAPlan](s, ctx, KindDCAPlan, id)
	if err != nil {
		return DCAPlan{}, err
	}
	if plan.OwnerUID != principal.ID {
		return DCAPlan{}, ErrNotFound
	}
	switch state {
	case "paused":
		if plan.State != "active" {
			return DCAPlan{}, ErrState
		}
	case "active":
		if plan.State != "paused" {
			return DCAPlan{}, ErrState
		}
		if s.halted(ctx, "dca") {
			return DCAPlan{}, ErrHalted
		}
		slots := NextSlots(plan.AnchorUTC, plan.Interval, s.now(), 1)
		if len(slots) > 0 {
			plan.NextSlotUTC = slots[0]
		}
	case "stopped":
		if plan.State == "stopped" || plan.State == "completed" {
			return DCAPlan{}, ErrState
		}
	default:
		return DCAPlan{}, ErrValidation
	}
	plan.State = state
	plan.Version++
	plan.UpdatedAt = s.now()
	if err := s.put(ctx, KindDCAPlan, plan.ID, plan.OwnerUID, plan.State, plan); err != nil {
		return DCAPlan{}, err
	}
	if state == "stopped" {
		if err := s.returnBalances(ctx, plan.AccountUID, plan.OwnerUID, "dca-stop:"+plan.ID); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// RunDueDCA executes due slots once (unique plan+slot run records, no
// catch-up bulk buys: overdue slots beyond grace are skipped_missed_slot).
func (s *Service) RunDueDCA(ctx context.Context) (int, error) {
	if !s.Enabled || s.halted(ctx, "dca") {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	plans, err := list[DCAPlan](s, ctx, KindDCAPlan, "", "active")
	if err != nil {
		return 0, err
	}
	now := s.now()
	created := 0
	for _, plan := range plans {
		if plan.NextSlotUTC.After(now) {
			continue
		}
		slot := plan.NextSlotUTC
		runID := "dcarun_" + subAccountUID(plan.ID, slot.Format(time.RFC3339))[len("vx_strategy_"):]
		if _, err := get[DCARun](s, ctx, KindDCARun, runID); err == nil {
			// Already recorded; just advance.
			plan.NextSlotUTC = advanceSlot(plan.AnchorUTC, plan.Interval, slot)
			plan.UpdatedAt = now
			_ = s.put(ctx, KindDCAPlan, plan.ID, plan.OwnerUID, plan.State, plan)
			continue
		}
		run := DCARun{ID: runID, PlanID: plan.ID, ScheduledAt: slot,
			State: "skipped", RequestedQuote: plan.AmountQuote, CreatedAt: now}
		grace := 24 * time.Hour
		if plan.Interval == "weekly" {
			grace = 7 * 24 * time.Hour
		} else if plan.Interval == "monthly" {
			grace = 30 * 24 * time.Hour
		}
		switch {
		case now.After(slot.Add(grace)):
			run.Reason = "skipped_missed_slot"
		case plan.EndAt != nil && slot.After(*plan.EndAt):
			run.Reason = "plan_ended"
			plan.State = "completed"
		default:
			s.executeDCA(ctx, &plan, &run)
		}
		if err := s.put(ctx, KindDCARun, run.ID, plan.OwnerUID, run.State, run); err != nil {
			return created, err
		}
		created++
		plan.NextSlotUTC = advanceSlot(plan.AnchorUTC, plan.Interval, slot)
		if plan.State == "active" &&
			(amountOf(plan.SpentQuote).Cmp(amountOf(plan.TotalCapQuote)) >= 0 ||
				(plan.EndAt != nil && plan.NextSlotUTC.After(*plan.EndAt))) {
			plan.State = "completed"
		}
		plan.UpdatedAt = now
		if err := s.put(ctx, KindDCAPlan, plan.ID, plan.OwnerUID, plan.State, plan); err != nil {
			return created, err
		}
		if plan.State == "completed" {
			_ = s.returnBalances(ctx, plan.AccountUID, plan.OwnerUID, "dca-complete:"+plan.ID)
		}
	}
	return created, nil
}

func (s *Service) executeDCA(ctx context.Context, plan *DCAPlan, run *DCARun) {
	m, err := s.trading.Market(plan.Symbol)
	if err != nil {
		run.Reason = "unknown_market"
		return
	}
	if m.Status != trading.MarketEnabledSandbox {
		run.Reason = "market_disabled"
		return
	}
	remainingCap := amountOf(plan.TotalCapQuote).Sub(amountOf(plan.SpentQuote))
	amount := minAmount(amountOf(plan.AmountQuote), remainingCap)
	if amount.Sign() <= 0 {
		run.Reason = "cap_exhausted"
		plan.State = "completed"
		return
	}
	balances, err := s.ledger.UserBalances(ctx, plan.AccountUID)
	if err != nil {
		run.Reason = "balance_unavailable"
		return
	}
	var avail ledger.Amount
	for _, b := range balances {
		if b.AssetID == m.QuoteAsset {
			avail = b.Available
		}
	}
	if avail.Cmp(amount) < 0 {
		run.Reason = "insufficient_funds"
		return
	}
	depth, err := s.trading.Depth(ctx, plan.Symbol, 1)
	if err != nil || len(depth.Asks) == 0 {
		run.Reason = "no_liquidity"
		return
	}
	limitTicks := (depth.Asks[0].PriceTicks*(10000+plan.SlippageBps) + 9999) / 10000
	lots := lotsForQuote(m, amount, limitTicks)
	if lots <= 0 || m.Notional(lots, limitTicks).Cmp(amountOf(m.MinNotional)) < 0 {
		run.Reason = "below_min_notional"
		return
	}
	clientID := "dca_" + subAccountUID(plan.ID, run.ScheduledAt.Format(time.RFC3339))[len("vx_strategy_"):][:24]
	order, _, err := s.trading.PlaceOrder(ctx, customerPrincipal(plan.AccountUID), trading.PlaceRequest{
		Symbol: plan.Symbol, Side: trading.Buy, Type: trading.Limit, TIF: trading.IOC,
		PriceTicks: limitTicks, QtyLots: lots, ClientOrderID: clientID})
	if err != nil {
		run.Reason = "order_rejected:" + errCode(err)
		return
	}
	run.State = "executed"
	run.ChildOrderID = order.ID
	run.ActualQuote = order.FilledQuote.String()
	plan.SpentQuote = amountOf(plan.SpentQuote).Add(order.FilledQuote).String()
}

// AdminOverview aggregates strategy state for staff monitoring.
func (s *Service) AdminOverview(ctx context.Context) (map[string]any, error) {
	count := func(kind, status string) int {
		items, _ := list[json.RawMessage](s, ctx, kind, "", status)
		return len(items)
	}
	halts, _ := s.Halts(ctx)
	return map[string]any{
		"enabled":                   s.Enabled,
		"mm_programs_active":        count(KindMMProgram, "active"),
		"copy_leaders_approved":     count(KindCopyLeader, "approved"),
		"copy_leaders_pending":      count(KindCopyLeader, "pending"),
		"copy_subscriptions_active": count(KindCopySubscription, "active"),
		"copy_executions":           count(KindCopyExecution, ""),
		"dca_plans_active":          count(KindDCAPlan, "active"),
		"dca_runs":                  count(KindDCARun, ""),
		"halts":                     halts,
		"note":                      "sandbox only; disabled by default; no performance claims",
	}, nil
}
