package setup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/disk"
)

func TestHoldingTheFolderOfACopy(t *testing.T) {
	// A folder no Studio of this kind used stays untouched.
	dir := t.TempDir()
	release, err := holdFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("something was written")
	}

	// A folder a Studio holds is not copied from.
	unlock, err := disk.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holdFolder(dir); !errors.Is(err, disk.ErrLocked) {
		t.Error(err)
	}
	unlock()
	release, err = holdFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	release()

	// An interrupted restore is finished first, so that its Book is copied too.
	id := "0123456789ab"
	aside := filepath.Join(dir, "books", book.OutgoingPrefix+id)
	if err := os.MkdirAll(aside, 0o700); err != nil {
		t.Fatal(err)
	}
	release, err = holdFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if _, err := os.Stat(filepath.Join(dir, "books", id)); err != nil {
		t.Error(err)
	}
}
