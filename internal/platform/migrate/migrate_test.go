package migrate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeDB struct {
	applied map[string]string
	order   []string
}

func (f *fakeDB) EnsureTable(context.Context) error { return nil }
func (f *fakeDB) Applied(context.Context) (map[string]string, error) {
	return f.applied, nil
}
func (f *fakeDB) ApplyOne(_ context.Context, m Migration) error {
	f.applied[m.Name] = m.Checksum
	f.order = append(f.order, m.Name)
	return nil
}

func TestLoadApplyIdempotentChecksum(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "0002_b.sql"), []byte("BEGIN;\nSELECT 2;\nCOMMIT;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0001_a.sql"), []byte("SELECT 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	migs, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(migs) != 2 || migs[0].Name != "0001_a.sql" {
		t.Fatalf("order: %+v", migs)
	}
	if strings.Contains(migs[1].SQL, "BEGIN;") {
		t.Fatal("tx markers not stripped")
	}
	db := &fakeDB{applied: map[string]string{}}
	done, err := Apply(context.Background(), db, migs)
	if err != nil || len(done) != 2 {
		t.Fatalf("apply: %v %v", done, err)
	}
	done, err = Apply(context.Background(), db, migs)
	if err != nil || len(done) != 0 {
		t.Fatalf("idempotent re-apply: %v %v", done, err)
	}
	db.applied["0001_a.sql"] = "tampered"
	if _, err := Apply(context.Background(), db, migs); err == nil {
		t.Fatal("checksum mismatch must fail")
	}
}

func TestRepoMigrationsLoad(t *testing.T) {
	migs, err := Load("../../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	if len(migs) < 2 {
		t.Fatalf("want >=2 migrations, got %d", len(migs))
	}
}
