package book

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasBooks(t *testing.T) {
	data := t.TempDir()
	mk := func(path string) {
		t.Helper()
		full := filepath.Join(data, BooksDir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if HasBooks(data) {
		t.Fatal("no books folder")
	}
	mk("stray")                         // a file
	mk(".tmp-1/book.json")              // not an id
	mk("0123456789ab/other")            // no manifest
	mk("ba9876543210/book.json/deeper") // the manifest is a folder
	if err := os.Symlink(data, filepath.Join(data, BooksDir, "aaaaaaaaaaaa")); err != nil {
		t.Log("no symbolic links here:", err)
	}
	if HasBooks(data) {
		t.Fatal("none of these is a Book")
	}
	mk("cccccccccccc/book.json")
	if !HasBooks(data) {
		t.Fatal("a Book was not seen")
	}
}

func TestHasBooksReadOnlyStudioDB(t *testing.T) {
	data := t.TempDir()
	s, err := NewStore(filepath.Join(data, BooksDir))
	if err != nil {
		t.Fatal(err)
	}
	if HasBooks(data) {
		t.Fatal("empty studio.db should not report books")
	}
	if _, err := s.Create(NewBook{
		Title: "T", Language: "en",
		Chapters: []NewChapter{{Title: "One", Paragraphs: []RawParagraph{{Kind: KindText, Text: "Hello."}}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Remove WAL/SHM sidecars and make DB + directory read-only so any write would fail.
	dbPath := filepath.Join(data, "studio.db")
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	if err := os.Chmod(dbPath, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dbPath, 0o600) })
	if os.Getuid() != 0 {
		if err := os.Chmod(data, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(data, 0o700) })
	}

	if !HasBooks(data) {
		t.Fatal("HasBooks failed to detect books in read-only studio.db")
	}
	for _, sidecar := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
			t.Fatalf("HasBooks created sidecar %s: %v", sidecar, err)
		}
	}
}
