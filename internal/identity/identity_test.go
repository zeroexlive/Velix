package identity

import (
	"strings"
	"testing"
)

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
