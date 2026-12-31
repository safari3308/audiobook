package book

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/studiodb"
)

// Names that `audiobook restore` uses in the folder of the Books while it replaces a Book (spec 030). None of
// them is a Book id, so nothing lists them.
const (
	// OutgoingPrefix, followed by a Book id, holds the Book that is being replaced until the new one is in
	// place. After an interruption it may be the only copy of the Book, so HasBooks counts it.
	OutgoingPrefix = ".outgoing-"
	// UnsavedPrefix is OutgoingPrefix for a Book with changes that are in no Backup: the replaced copy is then
	// kept for good.
	UnsavedPrefix = ".unsaved-"
	// IncomingPrefix, followed by a Book id, holds a Book being unpacked from a Backup.
	IncomingPrefix = ".incoming-"
)

// FormatVersion is the version of the Book folder's format. Raise it when a change would make an older Studio
// lose or damage something of a Book it restores from a Backup.
const FormatVersion = 1

// HasBooks reports whether the data folder dataDir holds at least one Book (in studio.db or legacy FS folders). It only reads.
func HasBooks(dataDir string) bool {
	dbPath := filepath.Join(dataDir, "studio.db")
	if info, err := os.Lstat(dbPath); err == nil && info.Mode().IsRegular() {
		target := dbPath
		if walInfo, werr := os.Lstat(dbPath + "-wal"); os.IsNotExist(werr) || (werr == nil && walInfo.Size() == 0) {
			// No pending WAL frames: immutable avoids creating -shm sidecars and works on read-only dirs.
			target = "file:" + strings.NewReplacer("?", "%3f", "#", "%23", "%", "%25").Replace(dbPath) + "?immutable=1"
		}
		if db, err := studiodb.OpenReadOnly(target); err == nil {
			var one int
			qerr := db.QueryRow(`SELECT 1 FROM books LIMIT 1`).Scan(&one)
			_ = db.Close()
			if qerr == nil {
				return true
			}
		}
	}
	entries, err := os.ReadDir(filepath.Join(dataDir, BooksDir))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() || !ValidID(strings.TrimPrefix(strings.TrimPrefix(e.Name(), OutgoingPrefix), UnsavedPrefix)) {
			continue
		}
		info, err := os.Lstat(filepath.Join(dataDir, BooksDir, e.Name(), manifest))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// BooksDir is the folder of the Books inside a data folder.
const BooksDir = "books"
