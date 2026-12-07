package identity

import (
	"strings"
	"testing"
)

func TestNewPublicUIDFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		uid, err := NewPublicUID()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidPublicUID(uid) || len(uid) != 10 {
			t.Fatalf("bad public uid %q", uid)
		}
		seen[uid] = true
	}
	if len(seen) < 490 {
		t.Fatalf("public UIDs not random enough: %d unique of 500", len(seen))
	}
	for _, bad := range []string{"", "12345678", "0123456789", "123456789", "12345678901", "12345678a0", "vx_1234567"} {
		if ValidPublicUID(bad) {
			t.Fatalf("accepted bad public uid %q", bad)
		}
	}
	if MaskPublicUID("1234567890") != "12***90" || MaskPublicUID("vx_x") != "***" {
		t.Fatal("mask mismatch")
	}
}

func TestNewUIDOpaqueUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		uid, err := NewUID()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(uid, "vx_") || strings.Contains(uid, "@") || len(uid) != 35 {
			t.Fatalf("bad uid %q", uid)
		}
		if seen[uid] {
			t.Fatalf("duplicate uid %q", uid)
		}
		seen[uid] = true
	}
}
