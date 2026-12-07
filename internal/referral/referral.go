// Package referral implements referral codes, immutable signup
// attribution, affiliate applications, and fee-share commission.
//
// Honesty rules: commission policy is versioned and maker-checker, and
// the default is disabled with rate 0 — nothing accrues until an
// approved policy enables it. Accrual is computed only from actual
// trading-fee ledger entries (the fee-income credit line of the trade
// settlement journal), idempotent per fee entry, with self-trade and
// referrer-as-counterparty exclusion. Payouts move fee income to the
// referrer through the ledger under maker-checker; no balance is ever
// created outside a balanced journal. Launch gates stay BLOCKED.
package referral

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
)

var (
	ErrValidation = errors.New("referral: validation failed")
	ErrNotFound   = errors.New("referral: not found")
	ErrState      = errors.New("referral: state does not allow this operation")
	ErrForbidden  = errors.New("referral: forbidden")
)

const (
	KindCode        = "code"
	KindAttribution = "attribution"
	KindAffiliate   = "affiliate_application"
	KindPolicy      = "commission_policy"
	KindCommission  = "commission"
	KindPayout      = "payout"
	KindAbuse       = "abuse_event"
)

// Record is the generic persisted envelope (migration 0012), mirroring
// the coverage store shape. Data is the JSON payload of the typed value.
type Record struct {
	Kind      string          `json:"kind"`
	ID        string          `json:"id"`
	OwnerUID  string          `json:"owner_uid,omitempty"`
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type Store interface {
	Ping(ctx context.Context) error
	Put(ctx context.Context, r Record) error
	Get(ctx context.Context, kind, id string) (Record, error)
	List(ctx context.Context, kind, ownerUID, status string) ([]Record, error)
}

// Code is one customer's referral code. Tier is standard|affiliate.
type Code struct {
	UID       string    `json:"uid"`
	Code      string    `json:"code"`
	Custom    bool      `json:"custom"`
	Tier      string    `json:"tier"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Attribution is immutable: one referee, one referrer, set at signup.
type Attribution struct {
	RefereeUID  string    `json:"referee_uid"`
	ReferrerUID string    `json:"referrer_uid"`
	Code        string    `json:"code"`
	Source      string    `json:"source"`                  // signup
	WindowDays  int       `json:"attribution_window_days"` // policy snapshot; 0 = no expiry configured
	CreatedAt   time.Time `json:"created_at"`
}

type AffiliateApplication struct {
	ID            string     `json:"id"`
	UID           string     `json:"uid"`
	RequestedCode string     `json:"requested_code,omitempty"`
	Note          string     `json:"note,omitempty"`
	Status        string     `json:"status"` // pending|approved|rejected
	ReviewedBy    string     `json:"reviewed_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ReviewedAt    *time.Time `json:"reviewed_at,omitempty"`
}

// Policy is a versioned commission policy. Version 0 is the implicit
// default: disabled, rate 0. Caps are atomic units per asset; 0 means
// no cap configured. AffiliateRateBps 0 falls back to RateBps.
type Policy struct {
	ID               string     `json:"id"`
	Version          int        `json:"version"`
	Enabled          bool       `json:"enabled"`
	RateBps          int64      `json:"rate_bps"`
	AffiliateRateBps int64      `json:"affiliate_rate_bps"`
	CapPerReferee    string     `json:"cap_per_referee_atomic"`
	CapDaily         string     `json:"cap_daily_atomic"`
	WindowDays       int        `json:"attribution_window_days"`
	Status           string     `json:"status"` // proposed|approved|rejected
	ProposedBy       string     `json:"proposed_by"`
	ReviewedBy       string     `json:"reviewed_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	ReviewedAt       *time.Time `json:"reviewed_at,omitempty"`
}

type Commission struct {
	ID            string    `json:"id"`
	ReferrerUID   string    `json:"referrer_uid"`
	RefereeUID    string    `json:"referee_uid"`
	AssetID       string    `json:"asset_id"`
	FeeAtomic     string    `json:"fee_atomic"`
	AmountAtomic  string    `json:"amount_atomic"`
	RateBps       int64     `json:"rate_bps"`
	PolicyVersion int       `json:"policy_version"`
	JournalID     string    `json:"journal_id"`
	TradeID       string    `json:"trade_id,omitempty"`
	Status        string    `json:"status"` // accrued|paid|reversed|reversal_due
	PayoutID      string    `json:"payout_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Payout struct {
	ID           string     `json:"id"`
	ReferrerUID  string     `json:"referrer_uid"`
	AssetID      string     `json:"asset_id"`
	AmountAtomic string     `json:"amount_atomic"`
	Status       string     `json:"status"` // proposed|paid|rejected|failed
	ProposedBy   string     `json:"proposed_by"`
	ReviewedBy   string     `json:"reviewed_by,omitempty"`
	JournalID    string     `json:"journal_id,omitempty"`
	Failure      string     `json:"failure,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
}

// AbuseEvent logs rejected attribution attempts (self, cycle, duplicate,
// invalid code, blacklisted/frozen referrer or referee).
type AbuseEvent struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	ActorUID   string    `json:"actor_uid,omitempty"`
	SubjectUID string    `json:"subject_uid,omitempty"`
	Code       string    `json:"code,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type Service struct {
	Store  Store
	Ledger *ledger.Service
	Now    func() time.Time
	mu     sync.Mutex // serializes uniqueness checks in-process
}

func NewService(store Store, led *ledger.Service) *Service {
	return &Service{Store: store, Ledger: led, Now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func (s *Service) put(ctx context.Context, kind, id, owner, status string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	now := s.now()
	rec := Record{Kind: kind, ID: id, OwnerUID: owner, Status: status, Data: data, UpdatedAt: now}
	if existing, err := s.Store.Get(ctx, kind, id); err == nil {
		rec.CreatedAt = existing.CreatedAt
	} else {
		rec.CreatedAt = now
	}
	return s.Store.Put(ctx, rec)
}

func decode[T any](r Record) (T, error) {
	var v T
	err := json.Unmarshal(r.Data, &v)
	return v, err
}

func list[T any](ctx context.Context, s *Service, kind, owner, status string) ([]T, error) {
	records, err := s.Store.List(ctx, kind, owner, status)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(records))
	for _, r := range records {
		v, err := decode[T](r)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// --- Codes ---

var codeAlphabet = []byte("ABCDEFGHJKMNPQRSTUVWXYZ23456789") // no ambiguous chars

func generateCode() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, 10)
	copy(out, "VX")
	for i, c := range b {
		out[2+i] = codeAlphabet[int(c)%len(codeAlphabet)]
	}
	return string(out)
}

var customCodeRe = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{2,23}$`)

var reservedCodes = map[string]bool{
	"ADMIN": true, "VELIX": true, "SUPPORT": true, "OFFICIAL": true,
	"SYSTEM": true, "ROOT": true, "STAFF": true, "CS": true,
}

func NormalizeCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func ValidateCustomCode(code string) error {
	code = NormalizeCode(code)
	if !customCodeRe.MatchString(code) || reservedCodes[code] {
		return fmt.Errorf("%w: custom code invalid or reserved", ErrValidation)
	}
	return nil
}

func (s *Service) codeRecord(ctx context.Context, uid string) (Code, error) {
	r, err := s.Store.Get(ctx, KindCode, uid)
	if err != nil {
		return Code{}, ErrNotFound
	}
	return decode[Code](r)
}

// EnsureCode returns the customer's code, creating a unique one lazily.
func (s *Service) EnsureCode(ctx context.Context, uid string) (Code, error) {
	if uid == "" {
		return Code{}, ErrValidation
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, err := s.codeRecord(ctx, uid); err == nil {
		return c, nil
	}
	for attempt := 0; attempt < 20; attempt++ {
		code := generateCode()
		if _, err := s.lookupCodeLocked(ctx, code); err == nil {
			continue // collision, retry
		}
		now := s.now()
		c := Code{UID: uid, Code: code, Tier: "standard", CreatedAt: now, UpdatedAt: now}
		if err := s.put(ctx, KindCode, uid, uid, "active", c); err != nil {
			return Code{}, err
		}
		return c, nil
	}
	return Code{}, fmt.Errorf("%w: code generation collision", ErrState)
}

func (s *Service) lookupCodeLocked(ctx context.Context, code string) (Code, error) {
	codes, err := list[Code](ctx, s, KindCode, "", "")
	if err != nil {
		return Code{}, err
	}
	for _, c := range codes {
		if c.Code == code {
			return c, nil
		}
	}
	return Code{}, ErrNotFound
}

// LookupCode resolves a referral code (case-insensitive).
func (s *Service) LookupCode(ctx context.Context, code string) (Code, error) {
	return s.lookupCodeLocked(ctx, NormalizeCode(code))
}

// --- Attribution ---

func (s *Service) AttributionFor(ctx context.Context, refereeUID string) (Attribution, error) {
	r, err := s.Store.Get(ctx, KindAttribution, refereeUID)
	if err != nil {
		return Attribution{}, ErrNotFound
	}
	return decode[Attribution](r)
}

func (s *Service) ReferralsOf(ctx context.Context, referrerUID string) ([]Attribution, error) {
	all, err := list[Attribution](ctx, s, KindAttribution, "", "")
	if err != nil {
		return nil, err
	}
	out := []Attribution{}
	for _, a := range all {
		if a.ReferrerUID == referrerUID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// LogAbuse records a rejected attribution attempt for admin review.
func (s *Service) LogAbuse(ctx context.Context, kind, actorUID, subjectUID, code, detail string) {
	ev := AbuseEvent{ID: newID("abuse_"), Kind: kind, ActorUID: actorUID,
		SubjectUID: subjectUID, Code: NormalizeCode(code), Detail: detail, CreatedAt: s.now()}
	_ = s.put(ctx, KindAbuse, ev.ID, actorUID, kind, ev)
}

func (s *Service) AbuseEvents(ctx context.Context, limit int) ([]AbuseEvent, error) {
	out, err := list[AbuseEvent](ctx, s, KindAbuse, "", "")
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Attribute records signup attribution. Immutable: a second attempt for
// the same referee is rejected and logged. Self-referral and cycles are
// rejected and logged. referrerEligible=false (frozen/blacklisted, as
// checked by the caller against auth/coverage) rejects and logs.
func (s *Service) Attribute(ctx context.Context, refereeUID, code string, referrerEligible bool) (Attribution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	code = NormalizeCode(code)
	owner, err := s.lookupCodeLocked(ctx, code)
	if err != nil {
		s.LogAbuse(ctx, "invalid_code", refereeUID, "", code, "code not found at signup")
		return Attribution{}, fmt.Errorf("%w: referral code not found", ErrValidation)
	}
	if owner.UID == refereeUID {
		s.LogAbuse(ctx, "self_referral", refereeUID, owner.UID, code, "referee is the code owner")
		return Attribution{}, fmt.Errorf("%w: self-referral refused", ErrValidation)
	}
	if _, err := s.AttributionFor(ctx, refereeUID); err == nil {
		s.LogAbuse(ctx, "duplicate_attribution", refereeUID, owner.UID, code, "attribution is immutable")
		return Attribution{}, fmt.Errorf("%w: already attributed", ErrState)
	}
	// Cycle check: walk the referrer's own chain upward.
	seen := map[string]bool{}
	cur := owner.UID
	for cur != "" && !seen[cur] {
		if cur == refereeUID {
			s.LogAbuse(ctx, "cycle", refereeUID, owner.UID, code, "referrer chain contains referee")
			return Attribution{}, fmt.Errorf("%w: referral cycle refused", ErrValidation)
		}
		seen[cur] = true
		up, err := s.AttributionFor(ctx, cur)
		if err != nil {
			break
		}
		cur = up.ReferrerUID
	}
	if !referrerEligible {
		s.LogAbuse(ctx, "referrer_ineligible", refereeUID, owner.UID, code, "referrer frozen or blacklisted")
		return Attribution{}, fmt.Errorf("%w: referrer not eligible", ErrValidation)
	}
	policy, _ := s.EffectivePolicy(ctx)
	attr := Attribution{RefereeUID: refereeUID, ReferrerUID: owner.UID, Code: code,
		Source: "signup", WindowDays: policy.WindowDays, CreatedAt: s.now()}
	if err := s.put(ctx, KindAttribution, refereeUID, refereeUID, "active", attr); err != nil {
		return Attribution{}, err
	}
	return attr, nil
}

// Verify reports whether refereeUID is a referral of referrerUID.
func (s *Service) Verify(ctx context.Context, referrerUID, refereeUID string) (Attribution, bool) {
	attr, err := s.AttributionFor(ctx, refereeUID)
	if err != nil || attr.ReferrerUID != referrerUID {
		return Attribution{}, false
	}
	return attr, true
}

// --- Affiliate ---

func (s *Service) AffiliateFor(ctx context.Context, uid string) (AffiliateApplication, error) {
	apps, err := list[AffiliateApplication](ctx, s, KindAffiliate, uid, "")
	if err != nil || len(apps) == 0 {
		return AffiliateApplication{}, ErrNotFound
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].CreatedAt.After(apps[j].CreatedAt) })
	return apps[0], nil
}

func (s *Service) ApplyAffiliate(ctx context.Context, uid, requestedCode, note string) (AffiliateApplication, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if uid == "" || len(note) > 500 {
		return AffiliateApplication{}, ErrValidation
	}
	if requestedCode != "" {
		if err := ValidateCustomCode(requestedCode); err != nil {
			return AffiliateApplication{}, err
		}
		requestedCode = NormalizeCode(requestedCode)
		if owner, err := s.lookupCodeLocked(ctx, requestedCode); err == nil && owner.UID != uid {
			return AffiliateApplication{}, fmt.Errorf("%w: code already taken", ErrState)
		}
	}
	if c, err := s.codeRecord(ctx, uid); err == nil && c.Tier == "affiliate" {
		return AffiliateApplication{}, fmt.Errorf("%w: already an affiliate", ErrState)
	}
	if latest, err := s.AffiliateFor(ctx, uid); err == nil && latest.Status == "pending" {
		return AffiliateApplication{}, fmt.Errorf("%w: application already pending", ErrState)
	}
	app := AffiliateApplication{ID: newID("aff_"), UID: uid, RequestedCode: requestedCode,
		Note: note, Status: "pending", CreatedAt: s.now()}
	if err := s.put(ctx, KindAffiliate, app.ID, uid, app.Status, app); err != nil {
		return AffiliateApplication{}, err
	}
	return app, nil
}

func (s *Service) AffiliateApplications(ctx context.Context, status string) ([]AffiliateApplication, error) {
	out, err := list[AffiliateApplication](ctx, s, KindAffiliate, "", status)
	if out == nil {
		out = []AffiliateApplication{}
	}
	return out, err
}

// ReviewAffiliate is maker-checker in effect: the reviewer is staff and
// can never be the applicant. Approval sets the affiliate tier and, if
// requested and still free, the custom code (the old code stops working).
func (s *Service) ReviewAffiliate(ctx context.Context, id, reviewerUID string, approve bool) (AffiliateApplication, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.Store.Get(ctx, KindAffiliate, id)
	if err != nil {
		return AffiliateApplication{}, ErrNotFound
	}
	app, err := decode[AffiliateApplication](r)
	if err != nil {
		return AffiliateApplication{}, err
	}
	if app.Status != "pending" {
		return AffiliateApplication{}, ErrState
	}
	if reviewerUID == "" || reviewerUID == app.UID {
		return AffiliateApplication{}, ErrForbidden
	}
	now := s.now()
	app.ReviewedBy, app.ReviewedAt = reviewerUID, &now
	if !approve {
		app.Status = "rejected"
	} else {
		app.Status = "approved"
		code, err := s.codeRecord(ctx, app.UID)
		if err != nil { // applicant never opened the dashboard
			code = Code{UID: app.UID, Code: generateCode(), Tier: "standard", CreatedAt: now}
		}
		if app.RequestedCode != "" {
			if owner, err := s.lookupCodeLocked(ctx, app.RequestedCode); err == nil && owner.UID != app.UID {
				return AffiliateApplication{}, fmt.Errorf("%w: requested code taken since application", ErrState)
			}
			code.Code, code.Custom = app.RequestedCode, true
		}
		code.Tier, code.UpdatedAt = "affiliate", now
		if err := s.put(ctx, KindCode, app.UID, app.UID, "active", code); err != nil {
			return AffiliateApplication{}, err
		}
	}
	if err := s.put(ctx, KindAffiliate, app.ID, app.UID, app.Status, app); err != nil {
		return AffiliateApplication{}, err
	}
	return app, nil
}

// --- Commission policy ---

func parseCap(v string) (*big.Int, error) {
	if v == "" {
		return big.NewInt(0), nil
	}
	n, ok := new(big.Int).SetString(strings.TrimSpace(v), 10)
	if !ok || n.Sign() < 0 {
		return nil, fmt.Errorf("%w: cap must be a nonnegative atomic integer", ErrValidation)
	}
	return n, nil
}

func (s *Service) Policies(ctx context.Context) ([]Policy, error) {
	out, err := list[Policy](ctx, s, KindPolicy, "", "")
	if out == nil {
		out = []Policy{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, err
}

// EffectivePolicy is the latest approved policy, or the implicit
// version-0 default (disabled, rate 0).
func (s *Service) EffectivePolicy(ctx context.Context) (Policy, error) {
	policies, err := s.Policies(ctx)
	if err != nil {
		return Policy{}, err
	}
	effective := Policy{Version: 0, Enabled: false, RateBps: 0, Status: "default_disabled",
		CapPerReferee: "0", CapDaily: "0"}
	for _, p := range policies {
		if p.Status == "approved" && p.Version > effective.Version {
			effective = p
		}
	}
	return effective, nil
}

func (s *Service) ProposePolicy(ctx context.Context, actorUID string, p Policy) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if actorUID == "" || p.RateBps < 0 || p.RateBps > 10000 ||
		p.AffiliateRateBps < 0 || p.AffiliateRateBps > 10000 ||
		p.WindowDays < 0 || p.WindowDays > 3650 {
		return Policy{}, fmt.Errorf("%w: rate/window out of range", ErrValidation)
	}
	if p.Enabled && p.RateBps == 0 {
		return Policy{}, fmt.Errorf("%w: enabled policy needs a positive rate", ErrValidation)
	}
	if _, err := parseCap(p.CapPerReferee); err != nil {
		return Policy{}, err
	}
	if _, err := parseCap(p.CapDaily); err != nil {
		return Policy{}, err
	}
	if p.CapPerReferee == "" {
		p.CapPerReferee = "0"
	}
	if p.CapDaily == "" {
		p.CapDaily = "0"
	}
	policies, err := s.Policies(ctx)
	if err != nil {
		return Policy{}, err
	}
	p.Version = 1
	for _, existing := range policies {
		if existing.Version >= p.Version {
			p.Version = existing.Version + 1
		}
	}
	p.ID, p.Status, p.ProposedBy, p.CreatedAt = newID("rpol_"), "proposed", actorUID, s.now()
	p.ReviewedBy, p.ReviewedAt = "", nil
	if err := s.put(ctx, KindPolicy, p.ID, actorUID, p.Status, p); err != nil {
		return Policy{}, err
	}
	return p, nil
}

func (s *Service) ReviewPolicy(ctx context.Context, id, reviewerUID string, approve bool) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.Store.Get(ctx, KindPolicy, id)
	if err != nil {
		return Policy{}, ErrNotFound
	}
	p, err := decode[Policy](r)
	if err != nil {
		return Policy{}, err
	}
	if p.Status != "proposed" {
		return Policy{}, ErrState
	}
	if reviewerUID == "" || reviewerUID == p.ProposedBy {
		return Policy{}, ErrForbidden // maker-checker
	}
	now := s.now()
	p.ReviewedBy, p.ReviewedAt = reviewerUID, &now
	if approve {
		p.Status = "approved"
	} else {
		p.Status = "rejected"
	}
	if err := s.put(ctx, KindPolicy, p.ID, p.ProposedBy, p.Status, p); err != nil {
		return Policy{}, err
	}
	return p, nil
}

// --- Commission accrual ---

// FeeEvent is one side of one settled trade: the payer paid FeeAtomic of
// AssetID, credited to fee income in JournalID.
type FeeEvent struct {
	TradeID         string
	JournalID       string
	PayerUID        string
	CounterpartyUID string
	AssetID         string
	FeeAtomic       string
}

// AccrueResult reports one fee event outcome; Skip is empty on accrual.
type AccrueResult struct {
	Commission Commission `json:"commission,omitempty"`
	Skip       string     `json:"skip,omitempty"`
}

func commissionID(journalID, assetID, payerUID string) string {
	sum := sha256.Sum256([]byte(journalID + "|" + assetID + "|" + payerUID))
	return "rcom_" + hex.EncodeToString(sum[:12])
}

func (s *Service) CommissionsOf(ctx context.Context, referrerUID string) ([]Commission, error) {
	out, err := list[Commission](ctx, s, KindCommission, referrerUID, "")
	if out == nil {
		out = []Commission{}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, err
}

func (s *Service) AllCommissions(ctx context.Context) ([]Commission, error) {
	out, err := list[Commission](ctx, s, KindCommission, "", "")
	if out == nil {
		out = []Commission{}
	}
	return out, err
}

// AccrueFee accrues commission for one actual fee entry. The fee is
// verified against the settlement journal's fee-income credit line, so
// no commission can exist without a real fee. Idempotent per
// (journal, asset, payer).
func (s *Service) AccrueFee(ctx context.Context, ev FeeEvent) (AccrueResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	policy, err := s.EffectivePolicy(ctx)
	if err != nil {
		return AccrueResult{}, err
	}
	if !policy.Enabled || policy.RateBps == 0 {
		return AccrueResult{Skip: "policy_disabled"}, nil
	}
	fee, ok := new(big.Int).SetString(strings.TrimSpace(ev.FeeAtomic), 10)
	if !ok || fee.Sign() <= 0 {
		return AccrueResult{Skip: "zero_fee"}, nil
	}
	if ev.PayerUID == ev.CounterpartyUID {
		return AccrueResult{Skip: "self_trade"}, nil
	}
	attr, err := s.AttributionFor(ctx, ev.PayerUID)
	if err != nil {
		return AccrueResult{Skip: "no_referrer"}, nil
	}
	if attr.ReferrerUID == ev.CounterpartyUID {
		return AccrueResult{Skip: "referrer_counterparty"}, nil // wash exclusion
	}
	if attr.WindowDays > 0 && s.now().After(attr.CreatedAt.AddDate(0, 0, attr.WindowDays)) {
		return AccrueResult{Skip: "attribution_window_expired"}, nil
	}
	id := commissionID(ev.JournalID, ev.AssetID, ev.PayerUID)
	if existing, err := s.Store.Get(ctx, KindCommission, id); err == nil {
		c, _ := decode[Commission](existing)
		return AccrueResult{Commission: c, Skip: "duplicate"}, nil
	}
	// Verify the fee against the actual ledger journal.
	if s.Ledger == nil {
		return AccrueResult{}, fmt.Errorf("%w: ledger unavailable for fee verification", ErrState)
	}
	journal, err := s.Ledger.JournalByID(ctx, ev.JournalID)
	if err != nil {
		return AccrueResult{Skip: "fee_journal_not_found"}, nil
	}
	verified := false
	for _, line := range journal.Lines {
		if line.Account.Kind == ledger.KindFeeIncome && line.Side == ledger.Credit &&
			line.Account.AssetID == ev.AssetID && line.Amount.String() == fee.String() {
			verified = true
		}
	}
	if !verified {
		return AccrueResult{Skip: "fee_not_in_journal"}, nil
	}
	rate := policy.RateBps
	if code, err := s.codeRecord(ctx, attr.ReferrerUID); err == nil &&
		code.Tier == "affiliate" && policy.AffiliateRateBps > 0 {
		rate = policy.AffiliateRateBps
	}
	amount := new(big.Int).Mul(fee, big.NewInt(rate))
	amount.Div(amount, big.NewInt(10000)) // floor
	if amount.Sign() <= 0 {
		return AccrueResult{Skip: "zero_amount"}, nil
	}
	// Caps (atomic per asset; 0 = no cap configured).
	existing, err := s.CommissionsOf(ctx, attr.ReferrerUID)
	if err != nil {
		return AccrueResult{}, err
	}
	capReferee, _ := parseCap(policy.CapPerReferee)
	capDaily, _ := parseCap(policy.CapDaily)
	now := s.now()
	usedReferee, usedDaily := big.NewInt(0), big.NewInt(0)
	for _, c := range existing {
		if c.AssetID != ev.AssetID || c.Status == "reversed" {
			continue
		}
		v, _ := new(big.Int).SetString(c.AmountAtomic, 10)
		if c.RefereeUID == ev.PayerUID {
			usedReferee.Add(usedReferee, v)
		}
		if c.CreatedAt.Year() == now.Year() && c.CreatedAt.YearDay() == now.YearDay() {
			usedDaily.Add(usedDaily, v)
		}
	}
	for _, cap := range []struct{ limit, used *big.Int }{{capReferee, usedReferee}, {capDaily, usedDaily}} {
		if cap.limit.Sign() > 0 {
			remaining := new(big.Int).Sub(cap.limit, cap.used)
			if remaining.Sign() <= 0 {
				return AccrueResult{Skip: "cap_reached"}, nil
			}
			if amount.Cmp(remaining) > 0 {
				amount = remaining
			}
		}
	}
	c := Commission{ID: id, ReferrerUID: attr.ReferrerUID, RefereeUID: ev.PayerUID,
		AssetID: ev.AssetID, FeeAtomic: fee.String(), AmountAtomic: amount.String(),
		RateBps: rate, PolicyVersion: policy.Version, JournalID: ev.JournalID,
		TradeID: ev.TradeID, Status: "accrued", CreatedAt: now, UpdatedAt: now}
	if err := s.put(ctx, KindCommission, c.ID, c.ReferrerUID, c.Status, c); err != nil {
		return AccrueResult{}, err
	}
	return AccrueResult{Commission: c}, nil
}

// ReverseCommissionsForJournal handles a reversed settlement journal:
// accrued commissions reverse; already-paid ones become reversal_due
// (recorded honestly, no silent clawback).
func (s *Service) ReverseCommissionsForJournal(ctx context.Context, journalID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.AllCommissions(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range all {
		if c.JournalID != journalID {
			continue
		}
		switch c.Status {
		case "accrued":
			c.Status = "reversed"
		case "paid":
			c.Status = "reversal_due"
		default:
			continue
		}
		c.UpdatedAt = s.now()
		if err := s.put(ctx, KindCommission, c.ID, c.ReferrerUID, c.Status, c); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// --- Payout ---

func (s *Service) PayoutsOf(ctx context.Context, referrerUID string) ([]Payout, error) {
	out, err := list[Payout](ctx, s, KindPayout, referrerUID, "")
	if out == nil {
		out = []Payout{}
	}
	return out, err
}

func (s *Service) AllPayouts(ctx context.Context) ([]Payout, error) {
	out, err := list[Payout](ctx, s, KindPayout, "", "")
	if out == nil {
		out = []Payout{}
	}
	return out, err
}

func accruedTotal(commissions []Commission, assetID string) *big.Int {
	total := big.NewInt(0)
	for _, c := range commissions {
		if c.AssetID == assetID && c.Status == "accrued" {
			v, _ := new(big.Int).SetString(c.AmountAtomic, 10)
			total.Add(total, v)
		}
	}
	return total
}

func (s *Service) ProposePayout(ctx context.Context, actorUID, referrerUID, assetID, amountAtomic string) (Payout, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	amount, ok := new(big.Int).SetString(strings.TrimSpace(amountAtomic), 10)
	if actorUID == "" || referrerUID == "" || assetID == "" || !ok || amount.Sign() <= 0 {
		return Payout{}, ErrValidation
	}
	commissions, err := s.CommissionsOf(ctx, referrerUID)
	if err != nil {
		return Payout{}, err
	}
	if accruedTotal(commissions, assetID).Cmp(amount) < 0 {
		return Payout{}, fmt.Errorf("%w: amount exceeds accrued commission", ErrState)
	}
	p := Payout{ID: newID("rpay_"), ReferrerUID: referrerUID, AssetID: assetID,
		AmountAtomic: amount.String(), Status: "proposed", ProposedBy: actorUID, CreatedAt: s.now()}
	if err := s.put(ctx, KindPayout, p.ID, referrerUID, p.Status, p); err != nil {
		return Payout{}, err
	}
	return p, nil
}

// ReviewPayout is maker-checker. Approval pays from fee income through
// the ledger (balanced journal, idempotent by payout id) and consumes
// accrued commissions oldest-first, splitting the last one if partial.
func (s *Service) ReviewPayout(ctx context.Context, id, reviewerUID string, approve bool) (Payout, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.Store.Get(ctx, KindPayout, id)
	if err != nil {
		return Payout{}, ErrNotFound
	}
	p, err := decode[Payout](r)
	if err != nil {
		return Payout{}, err
	}
	if p.Status != "proposed" {
		return Payout{}, ErrState
	}
	if reviewerUID == "" || reviewerUID == p.ProposedBy {
		return Payout{}, ErrForbidden
	}
	now := s.now()
	p.ReviewedBy, p.ReviewedAt = reviewerUID, &now
	if !approve {
		p.Status = "rejected"
		if err := s.put(ctx, KindPayout, p.ID, p.ReferrerUID, p.Status, p); err != nil {
			return Payout{}, err
		}
		return p, nil
	}
	amount, _ := new(big.Int).SetString(p.AmountAtomic, 10)
	commissions, err := s.CommissionsOf(ctx, p.ReferrerUID)
	if err != nil {
		return Payout{}, err
	}
	if accruedTotal(commissions, p.AssetID).Cmp(amount) < 0 {
		return Payout{}, fmt.Errorf("%w: accrued commission no longer covers payout", ErrState)
	}
	if s.Ledger == nil {
		return Payout{}, fmt.Errorf("%w: ledger unavailable", ErrState)
	}
	ledgerAmount, err := ledger.ParseAtomic(p.AmountAtomic)
	if err != nil {
		return Payout{}, err
	}
	actor := identity.Principal{ID: "svc_referral", Realm: identity.RealmService}
	journal, _, err := s.Ledger.ReferralPayout(ctx, actor, p.ReferrerUID, p.AssetID,
		ledgerAmount, "referral-payout:"+p.ID)
	if err != nil {
		p.Status, p.Failure = "failed", err.Error()
		_ = s.put(ctx, KindPayout, p.ID, p.ReferrerUID, p.Status, p)
		return p, err
	}
	p.Status, p.JournalID = "paid", journal.ID
	remaining := new(big.Int).Set(amount)
	for _, c := range commissions {
		if remaining.Sign() <= 0 {
			break
		}
		if c.AssetID != p.AssetID || c.Status != "accrued" {
			continue
		}
		v, _ := new(big.Int).SetString(c.AmountAtomic, 10)
		if v.Cmp(remaining) <= 0 {
			c.Status, c.PayoutID, c.UpdatedAt = "paid", p.ID, now
			remaining.Sub(remaining, v)
			if err := s.put(ctx, KindCommission, c.ID, c.ReferrerUID, c.Status, c); err != nil {
				return Payout{}, err
			}
		} else {
			// Split: paid part + remaining accrued part.
			paidPart := c
			paidPart.ID = c.ID + ":paid:" + p.ID
			paidPart.AmountAtomic = remaining.String()
			paidPart.Status, paidPart.PayoutID, paidPart.UpdatedAt = "paid", p.ID, now
			c.AmountAtomic = new(big.Int).Sub(v, remaining).String()
			c.UpdatedAt = now
			remaining.SetInt64(0)
			if err := s.put(ctx, KindCommission, paidPart.ID, c.ReferrerUID, paidPart.Status, paidPart); err != nil {
				return Payout{}, err
			}
			if err := s.put(ctx, KindCommission, c.ID, c.ReferrerUID, c.Status, c); err != nil {
				return Payout{}, err
			}
		}
	}
	if err := s.put(ctx, KindPayout, p.ID, p.ReferrerUID, p.Status, p); err != nil {
		return Payout{}, err
	}
	return p, nil
}

// --- Stats ---

type Stats struct {
	Codes          int               `json:"codes"`
	Attributions   int               `json:"attributions"`
	Affiliates     int               `json:"affiliates_approved"`
	PendingApps    int               `json:"affiliate_applications_pending"`
	AbuseByKind    map[string]int    `json:"abuse_by_kind"`
	AccruedByAsset map[string]string `json:"commission_accrued_atomic_by_asset"`
	PaidByAsset    map[string]string `json:"commission_paid_atomic_by_asset"`
	PayoutsPaid    int               `json:"payouts_paid"`
}

func (s *Service) Stats(ctx context.Context) (Stats, error) {
	stats := Stats{AbuseByKind: map[string]int{},
		AccruedByAsset: map[string]string{}, PaidByAsset: map[string]string{}}
	codes, err := list[Code](ctx, s, KindCode, "", "")
	if err != nil {
		return stats, err
	}
	stats.Codes = len(codes)
	for _, c := range codes {
		if c.Tier == "affiliate" {
			stats.Affiliates++
		}
	}
	attrs, err := list[Attribution](ctx, s, KindAttribution, "", "")
	if err != nil {
		return stats, err
	}
	stats.Attributions = len(attrs)
	apps, err := s.AffiliateApplications(ctx, "pending")
	if err != nil {
		return stats, err
	}
	stats.PendingApps = len(apps)
	abuse, err := s.AbuseEvents(ctx, 0)
	if err != nil {
		return stats, err
	}
	for _, ev := range abuse {
		stats.AbuseByKind[ev.Kind]++
	}
	commissions, err := s.AllCommissions(ctx)
	if err != nil {
		return stats, err
	}
	accrued, paid := map[string]*big.Int{}, map[string]*big.Int{}
	for _, c := range commissions {
		v, _ := new(big.Int).SetString(c.AmountAtomic, 10)
		switch c.Status {
		case "accrued":
			if accrued[c.AssetID] == nil {
				accrued[c.AssetID] = big.NewInt(0)
			}
			accrued[c.AssetID].Add(accrued[c.AssetID], v)
		case "paid":
			if paid[c.AssetID] == nil {
				paid[c.AssetID] = big.NewInt(0)
			}
			paid[c.AssetID].Add(paid[c.AssetID], v)
		}
	}
	for asset, v := range accrued {
		stats.AccruedByAsset[asset] = v.String()
	}
	for asset, v := range paid {
		stats.PaidByAsset[asset] = v.String()
	}
	payouts, err := s.AllPayouts(ctx)
	if err != nil {
		return stats, err
	}
	for _, p := range payouts {
		if p.Status == "paid" {
			stats.PayoutsPaid++
		}
	}
	return stats, nil
}
