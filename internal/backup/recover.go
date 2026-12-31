package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/studiodb"
)

const (
	replacedDir = "replaced"
	// oldPrefix, followed by a Book id, holds the earlier replaced copy until the newer one is in its place.
	oldPrefix   = ".old-"
	journalName = ".restore-journal.json"
)

type restoreJournal struct {
	Version int           `json:"version"`
	Phase   string        `json:"phase"` // "staging" | "committing" | "committed"
	Books   []journalBook `json:"books"`
}

type journalBook struct {
	ID          string `json:"id"`
	Prefix      string `json:"prefix"`
	Unsaved     bool   `json:"unsaved"`
	HadDB       bool   `json:"hadDB"`
	HadMedia    bool   `json:"hadMedia"`
	NewDBDigest string `json:"newDBDigest"`
}

// ReplacedDir is where restore keeps the Books it replaced: the last one per Book under the Book's id, and every
// one with changes that are in no Backup under the id and the time.
func ReplacedDir(dataDir string) string { return filepath.Join(dataDir, replacedDir) }

func journalPath(dataDir string) string { return filepath.Join(dataDir, journalName) }

func writeJournal(dataDir string, j restoreJournal) (err error) {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, ".journal-*") // created 0600
	if err != nil {
		return fmt.Errorf("write restore journal: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), journalPath(dataDir)); err != nil {
		return err
	}
	disk.SyncDir(dataDir)
	return nil
}

func removeJournal(dataDir string) {
	_ = os.Remove(journalPath(dataDir))
	disk.SyncDir(dataDir)
}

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
	if there, _ := exists(journalPath(dataDir)); there {
		return true
	}
	books := filepath.Join(dataDir, book.BooksDir)
	for _, l := range []struct{ dir, prefix string }{
		{books, book.OutgoingPrefix}, {books, book.UnsavedPrefix}, {books, book.IncomingPrefix}, {ReplacedDir(dataDir), oldPrefix},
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
// For v2 journaled restores, Recover checks whether the atomic SQLite transaction committed and rolls forward
// or back accordingly. For legacy v1 restores without a journal, it completes or undoes folder swaps directly.
func Recover(dataDir string) ([]string, error) {
	if there, err := exists(journalPath(dataDir)); err != nil {
		return nil, err
	} else if there {
		return recoverJournal(dataDir)
	}
	return recoverLegacy(dataDir)
}

func recoverJournal(dataDir string) ([]string, error) {
	data, err := os.ReadFile(journalPath(dataDir))
	if err != nil {
		return nil, fmt.Errorf("read restore journal: %w", err)
	}
	var j restoreJournal
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, fmt.Errorf("parse restore journal: %w", err)
	}
	var committed bool
	switch j.Phase {
	case "committed":
		committed = true
	case "staging":
		committed = false
	case "committing":
		committed, err = journalCommitted(dataDir, j)
		if err != nil {
			return nil, fmt.Errorf("check restore commit state: %w", err)
		}
	default:
		return nil, fmt.Errorf("unknown restore journal phase %q", j.Phase)
	}

	books, replaced := filepath.Join(dataDir, book.BooksDir), ReplacedDir(dataDir)
	var done []string
	if err := finishOldReplaced(replaced); err != nil {
		return done, err
	}

	for _, jb := range j.Books {
		if !book.ValidID(jb.ID) {
			return done, fmt.Errorf("invalid Book id %q in restore journal", jb.ID)
		}
		prefix := jb.Prefix
		if prefix != book.OutgoingPrefix && prefix != book.UnsavedPrefix {
			prefix = book.OutgoingPrefix
			if jb.Unsaved {
				prefix = book.UnsavedPrefix
			}
		}
		incoming := filepath.Join(books, book.IncomingPrefix+jb.ID)
		target := filepath.Join(books, jb.ID)
		aside := filepath.Join(books, prefix+jb.ID)

		inThere, err := exists(incoming)
		if err != nil {
			return done, err
		}
		tThere, err := exists(target)
		if err != nil {
			return done, err
		}
		aThere, err := exists(aside)
		if err != nil {
			return done, err
		}

		if committed {
			if inThere && !tThere {
				if err := os.Rename(incoming, target); err != nil {
					return done, fmt.Errorf("finish placing Book %s: %w", jb.ID, err)
				}
				disk.SyncDir(books)
			} else if inThere && tThere {
				if err := os.RemoveAll(incoming); err != nil {
					return done, fmt.Errorf("remove unpacked Book %s: %w", jb.ID, err)
				}
			}
			if aThere {
				kept := filepath.Join(replaced, jb.ID)
				if jb.Unsaved {
					kept, err = keepPrefix(dataDir, prefix, jb.ID, time.Now())
				} else {
					err = retirePrefix(dataDir, prefix, jb.ID)
				}
				if err != nil {
					return done, fmt.Errorf("finish an interrupted restore: %w", err)
				}
				done = append(done, fmt.Sprintf("Book %s: the interrupted restore had replaced it; the old copy is in %s", jb.ID, kept))
			}
		} else {
			if aThere && !tThere {
				if jb.HadDB {
					_ = os.Remove(filepath.Join(aside, dbName))
					removeSQLiteSidecars(filepath.Join(aside, dbName))
				}
				if jb.HadMedia {
					if err := os.Rename(aside, target); err != nil {
						return done, fmt.Errorf("restore Book %s: %w", jb.ID, err)
					}
					disk.SyncDir(books)
					done = append(done, fmt.Sprintf("Book %s: the interrupted restore had not replaced it; it is back as it was", jb.ID))
				} else {
					if err := os.RemoveAll(aside); err != nil {
						return done, fmt.Errorf("remove staging copy of Book %s: %w", jb.ID, err)
					}
				}
			} else if aThere && tThere {
				if jb.HadDB {
					_ = os.Remove(filepath.Join(aside, dbName))
					removeSQLiteSidecars(filepath.Join(aside, dbName))
				}
				if err := os.RemoveAll(aside); err != nil {
					return done, fmt.Errorf("remove staging copy of Book %s: %w", jb.ID, err)
				}
			}
			if inThere {
				if err := os.RemoveAll(incoming); err != nil {
					return done, fmt.Errorf("remove the files of an interrupted restore: %w", err)
				}
			}
		}
	}

	removeJournal(dataDir)
	return done, nil
}

func journalCommitted(dataDir string, j restoreJournal) (bool, error) {
	dbPath := filepath.Join(dataDir, dbName)
	there, err := exists(dbPath)
	if err != nil {
		return false, err
	}
	if !there {
		return false, nil
	}
	db, err := studiodb.Open(dbPath)
	if err != nil {
		return false, err
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	for _, jb := range j.Books {
		dig, err := bookDBDigest(ctx, db, jb.ID)
		if err != nil {
			return false, err
		}
		if dig == "" || dig != jb.NewDBDigest {
			return false, nil
		}
	}
	return true, nil
}

func finishOldReplaced(replaced string) error {
	olds, err := leftovers(replaced, oldPrefix)
	if err != nil {
		return err
	}
	for _, id := range olds {
		old, latest := filepath.Join(replaced, oldPrefix+id), filepath.Join(replaced, id)
		there, err := exists(latest)
		if err != nil {
			return err
		}
		if there {
			err = os.RemoveAll(old)
		} else {
			err = os.Rename(old, latest)
		}
		if err != nil {
			return fmt.Errorf("finish an interrupted restore: %w", err)
		}
	}
	return nil
}

func recoverLegacy(dataDir string) ([]string, error) {
	books, replaced := filepath.Join(dataDir, book.BooksDir), ReplacedDir(dataDir)
	var done []string

	if err := finishOldReplaced(replaced); err != nil {
		return done, err
	}

	for _, prefix := range []string{book.OutgoingPrefix, book.UnsavedPrefix} {
		ids, err := leftovers(books, prefix)
		if err != nil {
			return done, err
		}
		for _, id := range ids {
			aside, target := filepath.Join(books, prefix+id), filepath.Join(books, id)
			there, err := exists(target)
			if err != nil {
				return done, err
			}
			kept := filepath.Join(replaced, id)
			switch {
			case !there:
				if err = os.Rename(aside, target); err == nil {
					done = append(done, fmt.Sprintf("Book %s: the interrupted restore had not replaced it; it is back as it was", id))
				}
			case prefix == book.UnsavedPrefix:
				kept, err = keep(dataDir, id, time.Now())
			default:
				err = retire(dataDir, id)
			}
			if err != nil {
				return done, fmt.Errorf("finish an interrupted restore: %w", err)
			}
			if there {
				done = append(done, fmt.Sprintf("Book %s: the interrupted restore had replaced it; the old copy is in %s", id, kept))
			}
			disk.SyncDir(books)
		}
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

// keep moves the copy of a Book with changes that are in no Backup to a dated name in replaced/, which nothing
// removes.
func keep(dataDir, id string, at time.Time) (string, error) {
	return keepPrefix(dataDir, book.UnsavedPrefix, id, at)
}

func keepPrefix(dataDir, prefix, id string, at time.Time) (string, error) {
	replaced := ReplacedDir(dataDir)
	if err := os.MkdirAll(replaced, 0o700); err != nil {
		return "", err
	}
	base := filepath.Join(replaced, id+"-"+at.Format("20060102-150405"))
	dst := base
	for n := 2; ; n++ {
		there, err := exists(dst)
		if err != nil {
			return "", err
		}
		if !there {
			break
		}
		dst = fmt.Sprintf("%s-%d", base, n)
	}
	if err := os.Rename(filepath.Join(dataDir, book.BooksDir, prefix+id), dst); err != nil {
		return "", err
	}
	disk.SyncDir(replaced)
	return dst, nil
}

// retire moves the outgoing copy of a Book to replaced/. The copy that is there goes only once the newer one
// has taken its place.
func retire(dataDir, id string) error {
	return retirePrefix(dataDir, book.OutgoingPrefix, id)
}

func retirePrefix(dataDir, prefix, id string) error {
	replaced := ReplacedDir(dataDir)
	outgoing := filepath.Join(dataDir, book.BooksDir, prefix+id)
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
