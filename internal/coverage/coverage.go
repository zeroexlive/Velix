// Package coverage closes sandbox-honest route concepts after Phase 9:
// knowledge base, incidents, manual blacklist cases, verification-case
// records, account-closure requests, SLA policies, ticket attachments
// (quarantined: malware scanning is unavailable, never claimed) and
// maker-checker risk-policy proposals. Nothing here satisfies a launch
// gate, performs KYC, scans files, or enables production.
package coverage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
)

var (
	ErrValidation = errors.New("coverage: validation failed")
	ErrNotFound   = errors.New("coverage: not found")
	ErrState      = errors.New("coverage: state does not allow this operation")
	ErrForbidden  = errors.New("coverage: forbidden")
)

const (
	KindKB           = "kb_article"
	KindIncident     = "incident"
	KindBlacklist    = "blacklist"
	KindVerification = "verification_case"
	KindClosure      = "closure_request"
	KindSLAPolicy    = "sla_policy"
	KindAttachment   = "ticket_attachment"
	KindPolicy       = "risk_policy"
	KindTransfer     = "internal_transfer"
	KindInquiry      = "public_inquiry"
	KindFeedback     = "product_feedback"
	KindListing      = "listing_application"
	KindEvent        = "event"
	// KindEventJoin records one customer's participation in a published
	// event (campaign). It records participation only; no rewards are
	// granted by joining. One record per user+event (deterministic id).
	KindEventJoin = "event_join"
	KindJob       = "job"
	KindChannel   = "verified_channel"
	KindDownload  = "download_release"
)

var validStatuses = map[string]map[string]bool{
	KindKB:           {"draft": true, "published": true, "archived": true},
	KindIncident:     {"investigating": true, "identified": true, "monitoring": true, "resolved": true},
	KindBlacklist:    {"proposed": true, "active": true, "rejected": true, "revoked": true},
	KindVerification: {"submitted": true, "under_review": true, "needs_information": true, "closed_undecided": true},
	KindClosure:      {"requested": true, "blocked": true, "completed": true, "cancelled": true},
	KindSLAPolicy:    {"active": true, "archived": true},
	KindAttachment:   {"quarantined": true},
	KindPolicy:       {"proposed": true, "approved": true, "rejected": true},
	KindTransfer:     {"completed": true},
	KindInquiry:      {"received": true, "triaged": true, "closed": true},
	KindFeedback:     {"received": true, "triaged": true, "closed": true},
	KindListing:      {"received": true, "under_review": true, "closed": true},
	KindEvent:        {"proposed": true, "published": true, "rejected": true, "archived": true},
	KindEventJoin:    {"joined": true},
	KindJob:          {"proposed": true, "published": true, "rejected": true, "archived": true},
	KindChannel:      {"proposed": true, "published": true, "rejected": true, "archived": true},
	KindDownload:     {"proposed": true, "published": true, "rejected": true, "archived": true},
}

// Record is one coverage record. Content is attachment bytes only and is
// never serialized in list/detail JSON (handlers expose metadata only).
type Record struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	OwnerUID  string            `json:"owner_uid,omitempty"`
	Status    string            `json:"status"`
	Title     string            `json:"title,omitempty"`
	Body      string            `json:"body,omitempty"`
	Locale    string            `json:"locale,omitempty"`
	Data      map[string]string `json:"data,omitempty"`
	Content   []byte            `json:"-"`
	CreatedBy string            `json:"created_by"`
	UpdatedBy string            `json:"updated_by,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

type Store interface {
	Ping(ctx context.Context) error
	Put(ctx context.Context, r Record) error
	Get(ctx context.Context, kind, id string) (Record, error)
	List(ctx context.Context, kind, ownerUID, status string) ([]Record, error)
}

type Service struct {
	Store Store
	Now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{Store: store, Now: func() time.Time { return time.Now().UTC() }}
}

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func validate(r Record) error {
	statuses, ok := validStatuses[r.Kind]
	if !ok || !statuses[r.Status] {
		return fmt.Errorf("%w: kind/status", ErrValidation)
	}
	if len(r.Title) > 200 || len(r.Body) > 20000 {
		return fmt.Errorf("%w: title/body too long", ErrValidation)
	}
	for k, v := range r.Data {
		if len(k) > 64 || len(v) > 1000 {
			return fmt.Errorf("%w: data field too long", ErrValidation)
		}
	}
	switch r.Kind {
	case KindKB:
		if strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Body) == "" || r.Locale == "" {
			return fmt.Errorf("%w: kb title/body/locale required", ErrValidation)
		}
	case KindIncident:
		if strings.TrimSpace(r.Title) == "" || !oneOf(r.Data["severity"], "minor", "major", "critical") {
			return fmt.Errorf("%w: incident title/severity required", ErrValidation)
		}
	case KindBlacklist:
		if !oneOf(r.Data["subject_type"], "user", "email", "address") ||
			strings.TrimSpace(r.Data["subject"]) == "" || strings.TrimSpace(r.Data["reason"]) == "" {
			return fmt.Errorf("%w: blacklist subject_type/subject/reason required", ErrValidation)
		}
	case KindVerification:
		if r.OwnerUID == "" {
			return fmt.Errorf("%w: verification owner required", ErrValidation)
		}
		// Records only: KYC/provider decision is undecided by construction.
		if r.Data["kyc_decision"] != "undecided" || r.Data["provider"] != "unavailable" {
			return fmt.Errorf("%w: verification is records-only, kyc undecided", ErrValidation)
		}
	case KindSLAPolicy:
		if !oneOf(r.Data["priority"], "low", "normal", "high", "urgent") {
			return fmt.Errorf("%w: sla priority required", ErrValidation)
		}
		for _, k := range []string{"first_response_minutes", "resolution_minutes"} {
			n, err := strconv.Atoi(r.Data[k])
			if err != nil || n <= 0 || n > 60*24*30 {
				return fmt.Errorf("%w: sla %s invalid", ErrValidation, k)
			}
		}
	case KindAttachment:
		if r.Data["ticket_id"] == "" || r.Data["filename"] == "" ||
			r.Data["malware_scan"] != "unavailable" || len(r.Content) == 0 || len(r.Content) > 1<<20 {
			return fmt.Errorf("%w: attachment ticket/filename/content invalid", ErrValidation)
		}
	case KindPolicy:
		if err := ValidatePolicy(r.Data["key"], r.Data["value"]); err != nil {
			return err
		}
	case KindInquiry, KindFeedback, KindListing:
		if strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Body) == "" ||
			r.Data["consent"] != "true" {
			return fmt.Errorf("%w: title/body/consent required", ErrValidation)
		}
	case KindEvent, KindJob:
		if strings.TrimSpace(r.Title) == "" {
			return fmt.Errorf("%w: title required", ErrValidation)
		}
	case KindEventJoin:
		if strings.TrimSpace(r.Data["event_id"]) == "" || r.OwnerUID == "" {
			return fmt.Errorf("%w: event_id/owner required", ErrValidation)
		}
	case KindChannel:
		if !oneOf(r.Data["channel_type"], "domain", "email", "social") ||
			strings.TrimSpace(r.Data["identifier"]) == "" {
			return fmt.Errorf("%w: channel_type/identifier required", ErrValidation)
		}
	case KindDownload:
		if strings.TrimSpace(r.Data["platform"]) == "" ||
			!strings.HasPrefix(r.Data["url"], "https://") {
			return fmt.Errorf("%w: platform/https url required", ErrValidation)
		}
	}
	return nil
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// Gas policy keys are operator-configured, maker-checker thresholds for
// the gas station, one per native network: the native-asset balance
// below which a top-up is wanted (threshold) and the top-up size
// (top-up), both atomic strings in that network's native asset. They
// are config only: no top-up executes and no native balance is known
// without deployed Custodium custody, so the gas endpoint always
// reports balances unknown and top-ups unavailable. A threshold with
// no known balance is never treated as breached.
const (
	GasThresholdPrefix = "gas_threshold_atomic_"
	GasTopupPrefix     = "gas_topup_atomic_"
)

// gasPolicyValueMax bounds a gas threshold/top-up: 10^36 atomic units,
// far above any native supply (ETH ~1.2e26 wei), small enough to bound.
var gasPolicyValueMax = new(big.Int).Exp(big.NewInt(10), big.NewInt(36), nil)

func isNativeNetwork(network string) bool {
	for _, v := range assets.Variants() {
		if v.Kind == "native" && v.Network == network {
			return true
		}
	}
	return false
}

func validateGasPolicyValue(value string) error {
	if value == "" {
		return fmt.Errorf("%w: gas policy value required", ErrValidation)
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return fmt.Errorf("%w: gas policy value must be a non-negative integer", ErrValidation)
		}
	}
	n, ok := new(big.Int).SetString(value, 10)
	if !ok || n.Sign() < 0 || n.Cmp(gasPolicyValueMax) >= 0 {
		return fmt.Errorf("%w: gas policy value out of range", ErrValidation)
	}
	return nil
}

// ValidatePolicy bounds the enforceable sandbox policy keys. Approval of
// a proposal makes it the effective value read by handlers.
func ValidatePolicy(key, value string) error {
	switch key {
	case "internal_transfers_enabled", "ticket_attachments_enabled":
		if value != "true" && value != "false" {
			return fmt.Errorf("%w: policy %s must be true/false", ErrValidation, key)
		}
	case "attachment_max_bytes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1024 || n > 1<<20 {
			return fmt.Errorf("%w: attachment_max_bytes out of range", ErrValidation)
		}
	default:
		for _, prefix := range []string{GasThresholdPrefix, GasTopupPrefix} {
			if network, ok := strings.CutPrefix(key, prefix); ok {
				if !isNativeNetwork(network) {
					return fmt.Errorf("%w: unknown gas network %q", ErrValidation, network)
				}
				return validateGasPolicyValue(value)
			}
		}
		return fmt.Errorf("%w: unknown policy key %q", ErrValidation, key)
	}
	return nil
}

func (s *Service) Create(ctx context.Context, r Record) (Record, error) {
	if r.ID == "" {
		r.ID = newID(prefixFor(r.Kind))
	}
	if r.Data == nil {
		r.Data = map[string]string{}
	}
	now := s.now()
	r.CreatedAt, r.UpdatedAt = now, now
	if err := validate(r); err != nil {
		return Record{}, err
	}
	if err := s.Store.Put(ctx, r); err != nil {
		return Record{}, err
	}
	return r, nil
}

func prefixFor(kind string) string {
	switch kind {
	case KindKB:
		return "kb_"
	case KindIncident:
		return "inc_"
	case KindBlacklist:
		return "blk_"
	case KindVerification:
		return "ver_"
	case KindClosure:
		return "clo_"
	case KindSLAPolicy:
		return "sla_"
	case KindAttachment:
		return "att_"
	case KindPolicy:
		return "pol_"
	case KindTransfer:
		return "itr_"
	case KindInquiry:
		return "inq_"
	case KindFeedback:
		return "fbk_"
	case KindListing:
		return "lst_"
	case KindEvent:
		return "evt_"
	case KindEventJoin:
		return "evj_"
	case KindJob:
		return "job_"
	case KindChannel:
		return "chn_"
	case KindDownload:
		return "dlr_"
	}
	return "cov_"
}

func (s *Service) Get(ctx context.Context, kind, id string) (Record, error) {
	return s.Store.Get(ctx, kind, id)
}

func (s *Service) List(ctx context.Context, kind, ownerUID, status string) ([]Record, error) {
	out, err := s.Store.List(ctx, kind, ownerUID, status)
	if out == nil {
		out = []Record{}
	}
	return out, err
}

// UpdateStatus transitions a record, optionally merging data fields.
func (s *Service) UpdateStatus(ctx context.Context, kind, id, status, actor string, merge map[string]string) (Record, error) {
	r, err := s.Store.Get(ctx, kind, id)
	if err != nil {
		return Record{}, err
	}
	if r.Data == nil {
		r.Data = map[string]string{}
	}
	for k, v := range merge {
		r.Data[k] = v
	}
	r.Status = status
	r.UpdatedBy = actor
	r.UpdatedAt = s.now()
	if err := validate(r); err != nil {
		return Record{}, err
	}
	if err := s.Store.Put(ctx, r); err != nil {
		return Record{}, err
	}
	return r, nil
}

// ReviewBlacklist / ReviewPolicy enforce maker-checker: proposer != reviewer.
func (s *Service) Review(ctx context.Context, kind, id, actor string, approve bool) (Record, error) {
	r, err := s.Store.Get(ctx, kind, id)
	if err != nil {
		return Record{}, err
	}
	if r.Status != "proposed" {
		return Record{}, ErrState
	}
	if actor == "" || actor == r.CreatedBy {
		return Record{}, ErrForbidden
	}
	status := "rejected"
	if approve {
		if kind == KindBlacklist {
			status = "active"
		} else if kind == KindEvent || kind == KindJob || kind == KindChannel || kind == KindDownload {
			status = "published"
		} else {
			status = "approved"
		}
	}
	return s.UpdateStatus(ctx, kind, id, status, actor, map[string]string{"reviewed_by": actor})
}

// Blacklisted reports an active manual blacklist match. Subject matching
// is exact after trim/lowercase for email/user; addresses are exact-trim
// (case-sensitive chains keep their case, lowercased copy also checked).
func (s *Service) Blacklisted(ctx context.Context, subjectType, subject string) (bool, error) {
	records, err := s.List(ctx, KindBlacklist, "", "active")
	if err != nil {
		return false, err
	}
	want := strings.TrimSpace(subject)
	for _, r := range records {
		if r.Data["subject_type"] != subjectType {
			continue
		}
		got := strings.TrimSpace(r.Data["subject"])
		if got == want || strings.EqualFold(got, want) {
			return true, nil
		}
	}
	return false, nil
}

// EffectivePolicy returns the latest approved value for a key, or def.
func (s *Service) EffectivePolicy(ctx context.Context, key, def string) string {
	records, err := s.List(ctx, KindPolicy, "", "approved")
	if err != nil {
		return def
	}
	value := def
	for _, r := range records { // List is oldest-first; latest wins.
		if r.Data["key"] == key {
			value = r.Data["value"]
		}
	}
	return value
}

// SLAPolicies returns the latest active policy per priority.
func (s *Service) SLAPolicies(ctx context.Context) (map[string]Record, error) {
	records, err := s.List(ctx, KindSLAPolicy, "", "active")
	if err != nil {
		return nil, err
	}
	out := map[string]Record{}
	for _, r := range records {
		out[r.Data["priority"]] = r
	}
	return out, nil
}

// PublicKB returns published articles for a locale with honest en fallback.
func (s *Service) PublicKB(ctx context.Context, locale string) ([]Record, error) {
	records, err := s.List(ctx, KindKB, "", "published")
	if err != nil {
		return nil, err
	}
	bySlug := map[string]Record{}
	for _, r := range records {
		slug := r.Data["slug"]
		if slug == "" {
			slug = r.ID
		}
		cur, ok := bySlug[slug]
		if !ok || r.Locale == locale || (cur.Locale != locale && r.Locale == "en") {
			bySlug[slug] = r
		}
	}
	out := make([]Record, 0, len(bySlug))
	for _, r := range bySlug {
		if r.Data == nil {
			r.Data = map[string]string{}
		}
		r.Data["locale_fallback_en"] = strconv.FormatBool(r.Locale != locale)
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

// AttachmentMeta strips content for API responses.
func AttachmentMeta(r Record) Record {
	r.Content = nil
	return r
}

func SHA256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
