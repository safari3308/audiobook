package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/disk"
)

const (
	replacedDir = "replaced"
	// oldPrefix, followed by a Book id, holds the earlier replaced copy until the newer one is in its place.
	oldPrefix = ".old-"
)

// ReplacedDir is where restore keeps the Book it replaced last, one per Book.
func ReplacedDir(dataDir string) string { return filepath.Join(dataDir, replacedDir) }

// leftovers lists the ids that have a folder of the prefix in dir.
func leftovers(dir, prefix string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if id, ok := strings.CutPrefix(e.Name(), prefix); ok && e.IsDir() && book.ValidID(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func exists(p string) (bool, error) {
	_, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Pending reports whether an interrupted restore left something for Recover to do.
func Pending(dataDir string) bool {
	books := filepath.Join(dataDir, book.BooksDir)
	for _, l := range []struct{ dir, prefix string }{
		{books, book.OutgoingPrefix}, {books, book.IncomingPrefix}, {ReplacedDir(dataDir), oldPrefix},
	} {
		if ids, _ := leftovers(l.dir, l.prefix); len(ids) > 0 {
			return true
		}
	}
	return false
}

// Recover puts right what an interrupted restore left in dataDir, and says what it did. Every step can be
// interrupted and run again. The caller holds the lock of the data folder.
//
// A Book moved out of the way whose successor never arrived goes back; one whose successor is in place goes on
// to replaced/. Unpacked files that never moved into place are copies of what the Backup holds, and are removed.
func Recover(dataDir string) ([]string, error) {
	books, replaced := filepath.Join(dataDir, book.BooksDir), ReplacedDir(dataDir)
	var done []string

	olds, err := leftovers(replaced, oldPrefix)
	if err != nil {
		return done, err
	}
	for _, id := range olds {
		old, latest := filepath.Join(replaced, oldPrefix+id), filepath.Join(replaced, id)
		there, err := exists(latest)
		if err != nil {
			return done, err
		}
		if there {
			err = os.RemoveAll(old)
		} else {
			err = os.Rename(old, latest)
		}
		if err != nil {
			return done, fmt.Errorf("finish an interrupted restore: %w", err)
		}
	}

	out, err := leftovers(books, book.OutgoingPrefix)
	if err != nil {
		return done, err
	}
	for _, id := range out {
		outgoing, target := filepath.Join(books, book.OutgoingPrefix+id), filepath.Join(books, id)
		there, err := exists(target)
		if err != nil {
			return done, err
		}
		if there {
			if err = retire(dataDir, id); err == nil {
				done = append(done, fmt.Sprintf("Book %s: the interrupted restore had replaced it; the old copy is in %s", id, filepath.Join(replaced, id)))
			}
		} else if err = os.Rename(outgoing, target); err == nil {
			done = append(done, fmt.Sprintf("Book %s: the interrupted restore had not replaced it; it is back as it was", id))
		}
		if err != nil {
			return done, fmt.Errorf("finish an interrupted restore: %w", err)
		}
		disk.SyncDir(books)
	}

	in, err := leftovers(books, book.IncomingPrefix)
	if err != nil {
		return done, err
	}
	for _, id := range in {
		if err := os.RemoveAll(filepath.Join(books, book.IncomingPrefix+id)); err != nil {
			return done, fmt.Errorf("remove the files of an interrupted restore: %w", err)
		}
	}
	return done, nil
}

// retire moves the outgoing copy of a Book to replaced/. The copy that is there goes only once the newer one
// has taken its place.
func retire(dataDir, id string) error {
	replaced := ReplacedDir(dataDir)
	outgoing := filepath.Join(dataDir, book.BooksDir, book.OutgoingPrefix+id)
	latest, old := filepath.Join(replaced, id), filepath.Join(replaced, oldPrefix+id)
	if err := os.MkdirAll(replaced, 0o700); err != nil {
		return err
	}
	there, err := exists(latest)
	if err != nil {
		return err
	}
	if there {
		if err := os.RemoveAll(old); err != nil { // superseded: latest is there
			return err
		}
		if err := os.Rename(latest, old); err != nil {
			return err
		}
	}
	if err := os.Rename(outgoing, latest); err != nil {
		if there {
			_ = os.Rename(old, latest)
		}
		return err
	}
	disk.SyncDir(replaced)
	// Failing leaves a folder that the next Recover removes.
	_ = os.RemoveAll(old)
	return nil
}
