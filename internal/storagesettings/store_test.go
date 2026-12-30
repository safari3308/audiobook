package storagesettings

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/safari3308/audiobook/internal/secretbox"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	b, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStoreCRUDAndSingleMain(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	s, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	box := testBox(t)
	sealed, err := sealAll(box, "main", map[string]string{"secretKey": "top-secret-db-value"})
	if err != nil {
		t.Fatal(err)
	}

	r1 := Record{
		Name:       "main",
		Label:      "Primary",
		Kind:       "s3",
		Fields:     map[string]string{"endpoint": "s3.example.com", "region": "us-east-1", "bucket": "b1"},
		Secrets:    sealed,
		LimitBytes: 1000,
		TakesAudio: true,
		Main:       true,
		Position:   0,
	}
	if err := s.Insert(ctx, r1); err != nil {
		t.Fatal(err)
	}

	// Second main row violates unique partial index.
	rDupMain := r1
	rDupMain.Name = "other"
	if err := s.Insert(ctx, rDupMain); !errors.Is(err, ErrExists) {
		t.Fatalf("second main: %v, want ErrExists", err)
	}

	// Plaintext secret must not appear anywhere in app.db file.
	var dbPath string
	if err := db.QueryRow(`PRAGMA database_list`).Scan(new(int), new(string), &dbPath); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "top-secret-db-value") {
		t.Fatal("plaintext secret found in app.db")
	}

	got, err := s.Get(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Label != "Primary" || !got.Main || !got.TakesAudio || !got.HasSecrets["secretKey"] {
		t.Fatalf("got = %+v", got)
	}

	got.Label = "Renamed"
	got.TakesAudio = false
	if err := s.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Label != "Renamed" || list[0].TakesAudio {
		t.Fatalf("list = %+v err=%v", list, err)
	}

	if err := s.Delete(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if err := s.Delete(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "main"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}

	// Non-constraint SQLite errors must not be wrapped as ErrExists.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Insert(canceled, r1); errors.Is(err, ErrExists) || err == nil {
		t.Fatalf("canceled insert: got %v, want non-ErrExists error", err)
	}
}

func TestStoreImportEnvIsOneTime(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	s, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	if imported, err := s.EnvImported(ctx); err != nil || imported {
		t.Fatalf("initial imported=%v err=%v", imported, err)
	}
	recs := []Record{{
		Name:       "main",
		Label:      "Main",
		Kind:       "folder",
		Fields:     map[string]string{"folder": "main"},
		TakesAudio: true,
		Main:       true,
		Position:   0,
	}}
	ok, err := s.ImportEnv(ctx, recs)
	if err != nil || !ok {
		t.Fatalf("ImportEnv: ok=%v err=%v", ok, err)
	}
	// Delete all rows, then call ImportEnv again: must NOT re-import.
	if err := s.Delete(ctx, "main"); err != nil {
		t.Fatal(err)
	}
	ok, err = s.ImportEnv(ctx, recs)
	if err != nil || ok {
		t.Fatalf("second ImportEnv: ok=%v err=%v", ok, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("list after skipped re-import = %+v err=%v", list, err)
	}
}
