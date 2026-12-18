package compactindex

import (
	"fmt"
	"testing"
)

func TestIndexLookupAndDuplicates(t *testing.T) {
	var ix Index
	records := map[int64]string{}
	for i := 0; i < 10000; i++ {
		key := fmt.Sprintf("owner-%d", i%50)
		off := int64(i * 100)
		ix.Add(key, off)
		records[off] = key
	}
	if ix.Len() != 10000 {
		t.Fatalf("len %d", ix.Len())
	}
	// Multi-index: every duplicate returned, ascending, verified.
	cands := ix.Candidates("owner-7")
	if len(cands) != 200 {
		t.Fatalf("candidates %d want 200", len(cands))
	}
	for i, off := range cands {
		if records[off] != "owner-7" {
			t.Fatalf("candidate %d record %q", i, records[off])
		}
		if i > 0 && off <= cands[i-1] {
			t.Fatalf("candidates not ascending at %d", i)
		}
	}
	off, ok := ix.Lookup("owner-7", func(o int64) bool { return records[o] == "owner-7" })
	if !ok || off != cands[0] {
		t.Fatalf("lookup %d %v", off, ok)
	}
	if _, ok := ix.Lookup("owner-absent", func(int64) bool { return true }); ok {
		t.Fatal("absent key found")
	}
	// Verify rejects foreign candidates (collision simulation):
	// a key whose candidates all fail verification is not found.
	if _, ok := ix.Lookup("owner-7", func(int64) bool { return false }); ok {
		t.Fatal("unverified candidate returned")
	}
	if b := ix.Bytes(); b > 10000*16*2 {
		t.Fatalf("bytes %d exceeds 2x bound", b)
	}
}
