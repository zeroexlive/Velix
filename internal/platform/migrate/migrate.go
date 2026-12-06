// Package migrate is a small PostgreSQL migration runner: filename order,
// SHA-256 checksums, one transaction per file, idempotent re-runs, and a
// hard failure when an applied file's contents change.
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Migration struct {
	Name     string
	SQL      string
	Checksum string
}

// Load reads *.sql files in filename order. Top-level BEGIN;/COMMIT; lines
// are stripped because the runner wraps each file in its own transaction.
func Load(dir string) ([]Migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []Migration
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		sql := stripTxMarkers(string(raw))
		sum := sha256.Sum256([]byte(sql))
		out = append(out, Migration{Name: name, SQL: sql, Checksum: hex.EncodeToString(sum[:])})
	}
	return out, nil
}

func stripTxMarkers(sql string) string {
	lines := strings.Split(sql, "\n")
	kept := lines[:0]
	for _, l := range lines {
		t := strings.TrimSpace(strings.ToUpper(l))
		if t == "BEGIN;" || t == "COMMIT;" {
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "\n")
}

// DB abstracts the runner's database needs so logic is unit-testable
// without a live PostgreSQL; PGDB is the real adapter.
type DB interface {
	EnsureTable(ctx context.Context) error
	Applied(ctx context.Context) (map[string]string, error) // name -> checksum
	ApplyOne(ctx context.Context, m Migration) error        // transactional
}

type Status struct {
	Name     string
	Checksum string
	Applied  bool
}

func Statuses(ctx context.Context, db DB, migs []Migration) ([]Status, error) {
	if err := db.EnsureTable(ctx); err != nil {
		return nil, err
	}
	applied, err := db.Applied(ctx)
	if err != nil {
		return nil, err
	}
	var out []Status
	for _, m := range migs {
		st := Status{Name: m.Name, Checksum: m.Checksum}
		if sum, ok := applied[m.Name]; ok {
			if sum != m.Checksum {
				return nil, fmt.Errorf("migrate: %s checksum mismatch (applied %s, file %s): never edit an applied migration", m.Name, sum, m.Checksum)
			}
			st.Applied = true
		}
		out = append(out, st)
	}
	return out, nil
}

// Apply applies pending migrations in order; already-applied files are
// skipped (idempotent). Returns names applied in this run.
func Apply(ctx context.Context, db DB, migs []Migration) ([]string, error) {
	statuses, err := Statuses(ctx, db, migs)
	if err != nil {
		return nil, err
	}
	var done []string
	for i, st := range statuses {
		if st.Applied {
			continue
		}
		if err := db.ApplyOne(ctx, migs[i]); err != nil {
			return done, fmt.Errorf("migrate: apply %s: %w", st.Name, err)
		}
		done = append(done, st.Name)
	}
	return done, nil
}
