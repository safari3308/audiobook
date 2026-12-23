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
