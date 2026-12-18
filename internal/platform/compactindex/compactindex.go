// Package compactindex is a memory-compact hash index from string
// keys to int64 offsets (archive file positions or slice indexes),
// replacing map[string]int64 in the memory-store archives (V31).
//
// A map entry with a realistic archive key costs ~83 heap bytes
// (measured, docs/engine-persistence.md V31); an entry here is a
// 16-byte (hash, offset) pair in a sorted slice. Keys are not
// stored: lookups collect candidate offsets by 64-bit FNV-1a hash
// and the caller verifies each candidate against the archived
// record itself, so hash collisions cost extra record reads, never
// correctness. Duplicate keys are allowed (multi-index: one entry
// per record per indexed field).
//
// Appends land in a small pending buffer; when it fills, it is
// sorted and merged into the main sorted slice (amortised
// O(log n) per append, O(n) merge every pendingCap appends).
// Lookups binary-search the sorted slice and linear-scan the
// bounded pending buffer. Not safe for concurrent use; callers
// hold their store lock, as with the maps this replaces.
package compactindex

import (
	"hash/fnv"
	"sort"
)

const pendingCap = 2048

type entry struct {
	hash   uint64
	offset int64
}

// Index maps string keys to offsets. The zero value is ready.
type Index struct {
	sorted  []entry
	pending []entry
}

// Hash is the index hash of a key (exported for tests).
func Hash(key string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return h.Sum64()
}

// Add indexes offset under key. Duplicate keys keep every entry.
func (ix *Index) Add(key string, offset int64) {
	ix.pending = append(ix.pending, entry{Hash(key), offset})
	if len(ix.pending) >= pendingCap {
		ix.flush()
	}
}

// Len reports the number of indexed entries.
func (ix *Index) Len() int { return len(ix.sorted) + len(ix.pending) }

// Bytes reports the heap bytes held by the index slices
// (capacity-based, the documented bound is 16 bytes/entry plus
// slice growth slack).
func (ix *Index) Bytes() int {
	return (cap(ix.sorted) + cap(ix.pending)) * 16
}

func (ix *Index) flush() {
	if len(ix.pending) == 0 {
		return
	}
	sort.Slice(ix.pending, func(i, j int) bool {
		if ix.pending[i].hash != ix.pending[j].hash {
			return ix.pending[i].hash < ix.pending[j].hash
		}
		return ix.pending[i].offset < ix.pending[j].offset
	})
	merged := make([]entry, 0, len(ix.sorted)+len(ix.pending))
	i, j := 0, 0
	for i < len(ix.sorted) && j < len(ix.pending) {
		if ix.sorted[i].hash < ix.pending[j].hash ||
			(ix.sorted[i].hash == ix.pending[j].hash && ix.sorted[i].offset <= ix.pending[j].offset) {
			merged = append(merged, ix.sorted[i])
			i++
		} else {
			merged = append(merged, ix.pending[j])
			j++
		}
	}
	merged = append(merged, ix.sorted[i:]...)
	merged = append(merged, ix.pending[j:]...)
	ix.sorted = merged
	ix.pending = ix.pending[:0]
}

// Candidates returns every offset indexed under key's hash,
// ascending by offset. Callers must verify each candidate against
// the record it points at (hash collisions return foreign offsets).
func (ix *Index) Candidates(key string) []int64 {
	h := Hash(key)
	var out []int64
	lo := sort.Search(len(ix.sorted), func(i int) bool { return ix.sorted[i].hash >= h })
	for i := lo; i < len(ix.sorted) && ix.sorted[i].hash == h; i++ {
		out = append(out, ix.sorted[i].offset)
	}
	for _, e := range ix.pending {
		if e.hash == h {
			out = append(out, e.offset)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Lookup returns the first candidate offset (ascending) for which
// verify reports true.
func (ix *Index) Lookup(key string, verify func(offset int64) bool) (int64, bool) {
	for _, off := range ix.Candidates(key) {
		if verify(off) {
			return off, true
		}
	}
	return 0, false
}
