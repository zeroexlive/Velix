package coverage

import (
	"context"
	"errors"
	"testing"
)

func TestKBPublicFallbackAndNoSeed(t *testing.T) {
	ctx := context.Background()
	s := NewService(NewMemoryStore())
	if got, _ := s.PublicKB(ctx, "fa"); len(got) != 0 {
		t.Fatalf("seeded KB: %v", got)
	}
	_, err := s.Create(ctx, Record{Kind: KindKB, Status: "published", Title: "Fees", Body: "x",
		Locale: "en", Data: map[string]string{"slug": "fees"}, CreatedBy: "staff1"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(ctx, Record{Kind: KindKB, Status: "draft", Title: "Draft", Body: "x",
		Locale: "fa", Data: map[string]string{"slug": "fees"}, CreatedBy: "staff1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.PublicKB(ctx, "fa")
	if err != nil || len(got) != 1 || got[0].Data["locale_fallback_en"] != "true" {
		t.Fatalf("fallback %+v %v", got, err)
	}
}

func TestBlacklistMakerCheckerAndMatch(t *testing.T) {
	ctx := context.Background()
	s := NewService(NewMemoryStore())
	r, err := s.Create(ctx, Record{Kind: KindBlacklist, Status: "proposed",
		Data:      map[string]string{"subject_type": "email", "subject": "Bad@Example.com", "reason": "manual case"},
		CreatedBy: "sec1"})
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Blacklisted(ctx, "email", "bad@example.com"); ok {
		t.Fatal("proposed must not enforce")
	}
	if _, err := s.Review(ctx, KindBlacklist, r.ID, "sec1", true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self review %v", err)
	}
	if _, err := s.Review(ctx, KindBlacklist, r.ID, "sec2", true); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.Blacklisted(ctx, "email", "bad@example.com"); !ok {
		t.Fatal("active blacklist must match")
	}
}

func TestVerificationRecordsOnlyAndPolicy(t *testing.T) {
	ctx := context.Background()
	s := NewService(NewMemoryStore())
	if _, err := s.Create(ctx, Record{Kind: KindVerification, Status: "submitted", OwnerUID: "vx_1",
		Data: map[string]string{"kyc_decision": "approved", "provider": "x"}}); err == nil {
		t.Fatal("KYC approval must be impossible in records-only model")
	}
	p, err := s.Create(ctx, Record{Kind: KindPolicy, Status: "proposed",
		Data: map[string]string{"key": "internal_transfers_enabled", "value": "false"}, CreatedBy: "ops1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.EffectivePolicy(ctx, "internal_transfers_enabled", "true"); got != "true" {
		t.Fatalf("proposed policy effective: %s", got)
	}
	if _, err := s.Review(ctx, KindPolicy, p.ID, "sec1", true); err != nil {
		t.Fatal(err)
	}
	if got := s.EffectivePolicy(ctx, "internal_transfers_enabled", "true"); got != "false" {
		t.Fatalf("approved policy not effective: %s", got)
	}
}

func TestGasPolicyKeys(t *testing.T) {
	ctx := context.Background()
	s := NewService(NewMemoryStore())
	// Valid per-network keys, zero allowed.
	for _, key := range []string{"gas_threshold_atomic_ethereum", "gas_topup_atomic_bsc",
		"gas_threshold_atomic_tron", "gas_topup_atomic_solana", "gas_threshold_atomic_ton"} {
		p, err := s.Create(ctx, Record{Kind: KindPolicy, Status: "proposed",
			Data: map[string]string{"key": key, "value": "1000000000000000000"}, CreatedBy: "ops1"})
		if err != nil {
			t.Fatalf("gas key %s: %v", key, err)
		}
		if _, err := s.Review(ctx, KindPolicy, p.ID, "sec1", true); err != nil {
			t.Fatal(err)
		}
		if got := s.EffectivePolicy(ctx, key, ""); got != "1000000000000000000" {
			t.Fatalf("gas key %s effective: %s", key, got)
		}
	}
	// Invalid: unknown network, token network, bad values.
	for _, tc := range []struct{ key, value string }{
		{"gas_threshold_atomic_bitcoin", "1"},
		{"gas_threshold_atomic_", "1"},
		{"gas_threshold_atomic_ethereum", "-1"},
		{"gas_threshold_atomic_ethereum", "1.5"},
		{"gas_threshold_atomic_ethereum", ""},
		{"gas_threshold_atomic_ethereum", "1000000000000000000000000000000000000"}, // 10^36, at max
		{"gas_topup_atomic_ethereum", "12x"},
		{"gas_fee_atomic_ethereum", "1"},
	} {
		if err := ValidatePolicy(tc.key, tc.value); err == nil {
			t.Fatalf("gas key %q=%q must be rejected", tc.key, tc.value)
		}
	}
	if err := ValidatePolicy("gas_threshold_atomic_ethereum", "0"); err != nil {
		t.Fatalf("zero threshold must be valid: %v", err)
	}
}

func TestAttachmentQuarantineValidation(t *testing.T) {
	ctx := context.Background()
	s := NewService(NewMemoryStore())
	_, err := s.Create(ctx, Record{Kind: KindAttachment, Status: "quarantined", OwnerUID: "vx_1",
		Content: []byte("hello"),
		Data:    map[string]string{"ticket_id": "t1", "filename": "a.txt", "malware_scan": "clean"}})
	if err == nil {
		t.Fatal("scan must never claim clean")
	}
	r, err := s.Create(ctx, Record{Kind: KindAttachment, Status: "quarantined", OwnerUID: "vx_1",
		Content: []byte("hello"),
		Data:    map[string]string{"ticket_id": "t1", "filename": "a.txt", "malware_scan": "unavailable"}})
	if err != nil {
		t.Fatal(err)
	}
	if AttachmentMeta(r).Content != nil {
		t.Fatal("metadata must strip content")
	}
}
