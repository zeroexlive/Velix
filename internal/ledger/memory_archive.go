package ledger

// Memory-store history archival (V30, docs/engine-persistence.md).
//
// The V29 soak decomposition showed the ledger memory store is
// essentially the whole remaining heap slope (~2.3 KB/command live:
// 1.3 journals + 1.3 outbox events + 0.8 holds + 1.3 idempotency
// records per command, retained forever). Hot state now keeps a
// bounded window of each; older committed records evict to an
// append-only JSON-lines archive file with offset indexes, exactly
// like the trading memory store's V29 archive. Queries merge
// archive + hot (hot wins), so API responses are identical.
//
// Eviction runs at WithTx start, under the store lock, and only
// ever touches records committed by earlier transactions — a
// rolled-back transaction's writes are never archived, so rollback
// semantics are unchanged. Active holds never evict. Archive
// lifetime is the store instance (sandbox dev/test store). If the
// temp directory cannot be created or an append fails, eviction
// stops and heap grows linearly again; that fallback is recorded
// in archive.failed and asserted not taken in tests, never silent.

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/zeroexlive/Velix/internal/platform/compactindex"
)

const (
	defaultLedgerJournalWindow = 32768
	defaultLedgerHoldWindow    = 32768
	defaultLedgerOutboxWindow  = 32768
)

type ledgerArchiveRecord struct {
	Kind      string       `json:"kind"` // journal | hold | idem | outbox
	Journal   *Journal     `json:"journal,omitempty"`
	Hold      *Hold        `json:"hold,omitempty"`
	Key       string       `json:"key,omitempty"`
	Hash      string       `json:"hash,omitempty"`
	JournalID string       `json:"journal_id,omitempty"`
	Outbox    *OutboxEvent `json:"outbox,omitempty"`
}

type ledgerArchive struct {
	dir    string
	file   *os.File // nil in fallback mode
	failed bool
	// Compact hash indexes (V31, 16 bytes/entry vs ~83 for a
	// map entry): key -> offset (or slice index in fallback).
	journals compactindex.Index // journal id
	holds    compactindex.Index // hold id
	holdJrn  compactindex.Index // journal id -> hold record
	idem     compactindex.Index // idempotency key
	// archivedPublished holds ids of outbox events marked published
	// after archival. It stays small when the consumer drains
	// within the hot window (events then evict already-published);
	// it grows only by drain lag beyond the window.
	archivedPublished map[string]bool
	records           []ledgerArchiveRecord // fallback mode only
}

func newLedgerArchive() *ledgerArchive {
	return &ledgerArchive{
		archivedPublished: map[string]bool{},
	}
}

func (a *ledgerArchive) ensureFile() {
	if a.file != nil || a.failed {
		return
	}
	dir, err := os.MkdirTemp("", "velix-ledger-archive-")
	if err != nil {
		a.failed = true
		return
	}
	a.dir = dir
	f, err := os.OpenFile(filepath.Join(dir, "ledger.jsonl"),
		os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		a.failed = true
		return
	}
	a.file = f
}

func (a *ledgerArchive) index(rec ledgerArchiveRecord, at int64) {
	switch rec.Kind {
	case "journal":
		a.journals.Add(rec.Journal.ID, at)
	case "hold":
		a.holds.Add(rec.Hold.ID, at)
		a.holdJrn.Add(rec.Hold.JournalID, at)
	case "idem":
		a.idem.Add(rec.Key, at)
	}
}

// appendRecords durably appends one eviction batch and indexes it.
// On failure nothing is indexed and the caller keeps records hot.
func (a *ledgerArchive) appendRecords(recs []ledgerArchiveRecord) error {
	if len(recs) == 0 {
		return nil
	}
	a.ensureFile()
	if a.file == nil {
		// Fallback: in-memory slices (heap grows again; recorded).
		for _, rec := range recs {
			a.index(rec, int64(len(a.records)))
			a.records = append(a.records, rec)
		}
		return nil
	}
	info, err := a.file.Stat()
	if err != nil {
		return err
	}
	pos := info.Size()
	offsets := make([]int64, len(recs))
	var buf []byte
	for i, rec := range recs {
		raw, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		offsets[i] = pos
		buf = append(buf, raw...)
		buf = append(buf, '\n')
		pos += int64(len(raw)) + 1
	}
	if _, err := a.file.Write(buf); err != nil {
		return err
	}
	if err := a.file.Sync(); err != nil {
		return err
	}
	for i, rec := range recs {
		a.index(rec, offsets[i])
	}
	return nil
}

func (a *ledgerArchive) readAt(at int64) (ledgerArchiveRecord, error) {
	if a.file == nil {
		return a.records[at], nil
	}
	// Records are single JSON lines; read a bounded chunk and cut
	// at the newline. Journal lines can be large (many lines), so
	// grow until newline/EOF.
	var buf []byte
	chunk := make([]byte, 64*1024)
	off := at
	for {
		n, err := a.file.ReadAt(chunk, off)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			if i := indexByte(buf, '\n'); i >= 0 {
				buf = buf[:i]
				break
			}
			off += int64(n)
		}
		if err != nil {
			break // EOF: last line without newline (should not happen)
		}
	}
	var rec ledgerArchiveRecord
	err := json.Unmarshal(buf, &rec)
	return rec, err
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// scan visits every archived record in append order. History
// merges are O(archive) per call, as the pre-archival in-memory
// scans were O(history); documented in docs/engine-persistence.md.
func (a *ledgerArchive) scan(fn func(ledgerArchiveRecord)) error {
	if a.file == nil {
		for _, rec := range a.records {
			fn(rec)
		}
		return nil
	}
	if _, err := a.file.Seek(0, 0); err != nil {
		return err
	}
	sc := bufio.NewScanner(a.file)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var rec ledgerArchiveRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			return err
		}
		fn(rec)
	}
	return sc.Err()
}

func (a *ledgerArchive) journal(id string) (Journal, bool, error) {
	var out Journal
	_, ok := a.journals.Lookup(id, func(at int64) bool {
		rec, err := a.readAt(at)
		if err == nil && rec.Kind == "journal" && rec.Journal.ID == id {
			out = *rec.Journal
			return true
		}
		return false
	})
	return out, ok, nil
}

// hasJournal reports whether a journal id is archived (duplicate
// insert guard).
func (a *ledgerArchive) hasJournal(id string) bool {
	_, ok, _ := a.journal(id)
	return ok
}

func (a *ledgerArchive) hold(id string) (Hold, bool, error) {
	var out Hold
	_, ok := a.holds.Lookup(id, func(at int64) bool {
		rec, err := a.readAt(at)
		if err == nil && rec.Kind == "hold" && rec.Hold.ID == id {
			out = *rec.Hold
			return true
		}
		return false
	})
	return out, ok, nil
}

func (a *ledgerArchive) holdByJournal(journalID string) (Hold, bool, error) {
	var out Hold
	_, ok := a.holdJrn.Lookup(journalID, func(at int64) bool {
		rec, err := a.readAt(at)
		if err == nil && rec.Kind == "hold" && rec.Hold.JournalID == journalID {
			out = *rec.Hold
			return true
		}
		return false
	})
	return out, ok, nil
}

func (a *ledgerArchive) idempotency(key string) (hash, journalID string, found bool, err error) {
	_, ok := a.idem.Lookup(key, func(at int64) bool {
		rec, err := a.readAt(at)
		if err == nil && rec.Kind == "idem" && rec.Key == key {
			hash, journalID = rec.Hash, rec.JournalID
			return true
		}
		return false
	})
	return hash, journalID, ok, nil
}
