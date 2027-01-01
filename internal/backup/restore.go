package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/studiodb"
)

// Action is what restore does with one Book.
type Action int

// The actions.
const (
	Add     Action = iota // the Book is not here
	Same                  // it is here as it is in the file
	Replace               // it is here, unchanged since the last backup or restore
	Ask                   // the author chooses; keeping is the default
)

// Item is one Book of a restore.
type Item struct {
	ID     string
	Title  string
	Action Action
	// Why says, for Ask, what speaks against replacing without asking.
	Why string
	// Take is set by the caller to replace a Book whose Action is Ask.
	Take bool
	// CacheHere and CacheInFile say whether the Book here and the one in the file have a Chunk cache.
	CacheHere, CacheInFile bool
	// Kept is where Apply put the replaced copy. Unsaved says that it has changes that are in no Backup.
	Kept    string
	Unsaved bool

	book     bookList
	hadDB    bool
	hadMedia bool
}

// Writes reports whether the restore puts the Book of the file in place.
func (i Item) Writes() bool {
	return i.Action == Add || i.Action == Replace || i.Action == Ask && i.Take
}

// Restore is one restore of a checked Backup into a data folder.
type Restore struct {
	Archive *Archive
	DataDir string
	Items   []Item

	// Replaced by tests.
	free func(string) (uint64, error)
	step func(name string)
	now  func() time.Time
}

const spare = 64 << 20

// Plan says what would happen to each Book of the Backup. It only reads.
func Plan(ctx context.Context, a *Archive, dataDir string) (*Restore, error) {
	r := &Restore{Archive: a, DataDir: dataDir, free: disk.Free, now: time.Now}
	st := readState(dataDir)
	older := a.manifest.CreatedAt.Before(st.LastAt)

	var localDB *sql.DB
	dbPath := filepath.Join(dataDir, dbName)
	dbInfo, statErr := os.Lstat(dbPath)
	switch {
	case errors.Is(statErr, os.ErrNotExist):
		// Target has no studio.db yet.
	case statErr != nil:
		return nil, statErr
	case !dbInfo.Mode().IsRegular():
		return nil, fmt.Errorf("%q is a link or not a normal file", dbPath)
	default:
		db, err := openReadOnlyDB(dbPath)
		if err != nil {
			return nil, fmt.Errorf("open studio.db: %w", err)
		}
		localDB = db
		defer func() { _ = localDB.Close() }()
	}

	for _, b := range a.manifest.Books {
		it := Item{
			ID:          b.ID,
			Title:       b.Title,
			book:        b,
			CacheInFile: slices.ContainsFunc(b.Files, func(f file) bool { return inCache(f.Path) }),
		}
		dir := filepath.Join(dataDir, book.BooksDir, b.ID)
		info, statErr := os.Lstat(dir)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			it.hadMedia = false
		case statErr != nil:
			return nil, statErr
		case !info.IsDir():
			return nil, fmt.Errorf("%q is a link or a file, not a Book folder; move it away and try again", dir)
		default:
			it.hadMedia = true
			it.CacheHere = hasFiles(filepath.Join(dir, cacheDir))
		}

		if localDB != nil {
			var one int
			err := localDB.QueryRowContext(ctx, `SELECT 1 FROM books WHERE id = ?`, b.ID).Scan(&one)
			switch {
			case err == nil:
				it.hadDB = true
			case errors.Is(err, sql.ErrNoRows):
				it.hadDB = false
			default:
				return nil, fmt.Errorf("query studio.db for Book %s: %w", b.ID, err)
			}
		}

		switch {
		case !it.hadDB && !it.hadMedia:
			it.Action = Add
		case a.manifest.Version == 1:
			// A version 1 Backup has no studio.db digest; always ask before replacing an existing local Book.
			it.Action = Ask
			it.Unsaved = true
			if it.hadDB {
				it.Why = "the Book here is in studio.db and the file is a version 1 Backup"
			} else {
				it.Why = "the Book here exists on disk and the file is a version 1 Backup"
			}
		case !it.hadDB && it.hadMedia:
			it.Action = Ask
			it.Unsaved = true
			it.Why = "the Book here cannot be read completely (it is missing from studio.db)"
		default:
			have, err := localDigestV2(ctx, localDB, b.ID, dir)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			noted, known := st.Books[b.ID]
			it.Unsaved = err != nil || have != noted.Digest && !slices.Contains(noted.History, have) && have != b.Digest
			switch {
			case err != nil:
				it.Action, it.Why = Ask, fmt.Sprintf("the Book here cannot be read completely (%v)", err)
			case have == b.Digest:
				it.Action = Same
			case !known:
				it.Action, it.Why = Ask, "it differs, and the Book here was never backed up"
			case noted.Digest != have:
				it.Action, it.Why = Ask, "the Book here changed since the last backup or restore"
			case older:
				it.Action, it.Why = Ask, "the file is older than the last backup or restore here"
			case !slices.Contains(b.History, have):
				it.Action, it.Why = Ask, "the file does not continue from the Book here: both changed, or the file is from before"
			default:
				it.Action = Replace
			}
		}
		r.Items = append(r.Items, it)
	}
	return r, nil
}

// hasFiles reports whether there is a file somewhere below dir.
func hasFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// Done is what became of the Books.
type Done struct {
	Added, Replaced []Item
	// Notes are problems that left every Book whole.
	Notes []string
}

// Apply replaces the selected Books transactionally in target studio.db and swaps their media folders
// without touching other Books. Until the commit step nothing changes permanently, and a journal allows
// Recover to finish or roll back after any crash. The caller holds the lock of the data folder and has run
// Recover.
func (r *Restore) Apply(ctx context.Context) (done Done, err error) {
	books := filepath.Join(r.DataDir, book.BooksDir)
	var write []Item
	var need uint64
	for _, it := range r.Items {
		if !it.Writes() {
			continue
		}
		write = append(write, it)
		for _, f := range it.book.Files {
			need += uint64(f.Size) + 4096
		}
	}
	if r.Archive.manifest.DB != nil {
		need += uint64(r.Archive.manifest.DB.Size)
	}
	st := readState(r.DataDir)
	save := func() {
		if err := writeState(r.DataDir, st); err != nil {
			done.Notes = append(done.Notes, fmt.Sprintf("%v; a later restore will ask about these Books", err))
		}
	}
	noteSame := func() (noted bool) {
		if r.Archive.manifest.Version != 2 {
			return false
		}
		for _, it := range r.Items {
			if it.Action == Same {
				st.note(it.ID, it.book.Digest, it.book.History)
				noted = true
			}
		}
		return noted
	}
	advance := func() {
		made := r.Archive.manifest.CreatedAt
		if now := r.now(); made.After(now) {
			made = now
		}
		if made.After(st.LastAt) {
			st.LastAt = made
		}
	}
	if len(write) == 0 {
		if noteSame() {
			if !slices.ContainsFunc(r.Items, func(i Item) bool { return i.Action == Ask }) {
				advance()
			}
			save()
		}
		return done, nil
	}

	if err := os.MkdirAll(books, 0o700); err != nil {
		return done, err
	}
	free, err := r.free(books)
	if err != nil {
		return done, fmt.Errorf("check free space: %w", err)
	}
	if need += spare; free < need {
		return done, fmt.Errorf("not enough free space in %s: the Books need %d MB and %d MB are free", books, need>>20, free>>20)
	}
	if err := probeReplaced(r.DataDir); err != nil {
		return done, err
	}

	var srcDB *sql.DB
	var newDBDigests map[string]string
	var stageCleanup func()
	// Keep .incoming-<id> once the DB transaction may have committed so Recover can roll forward after a crash.
	keepIncoming := false
	if r.Archive.manifest.Version == 1 {
		srcDB, newDBDigests, stageCleanup, err = r.stageV1Books(ctx, books, write, &keepIncoming)
		if err != nil {
			return done, err
		}
		defer stageCleanup()
	} else {
		srcDB = r.Archive.db
		newDBDigests = make(map[string]string, len(write))
		defer func() {
			if keepIncoming {
				return
			}
			for _, it := range write {
				_ = os.RemoveAll(filepath.Join(books, book.IncomingPrefix+it.ID))
			}
		}()
		for _, it := range write {
			if len(it.book.Files) > 0 {
				if err := r.unpack(ctx, filepath.Join(books, book.IncomingPrefix+it.ID), it.book); err != nil {
					return done, fmt.Errorf("Book %q: %w", it.Title, err)
				}
			}
			dig, err := archiveTargetDigest(ctx, srcDB, it.ID, it.book.DBDigest)
			if err != nil {
				return done, fmt.Errorf("Book %q: %w", it.Title, err)
			}
			newDBDigests[it.ID] = dig
			r.at("unpacked " + it.ID)
		}
	}
	disk.Flush()

	if err := ctx.Err(); err != nil {
		return done, err
	}

	dstDB, err := studiodb.Open(filepath.Join(r.DataDir, dbName))
	if err != nil {
		return done, fmt.Errorf("open studio.db: %w", err)
	}
	defer func() { _ = dstDB.Close() }()

	journal := restoreJournal{Version: formatVersion, Phase: "staging", Books: make([]journalBook, 0, len(write))}
	for _, it := range write {
		prefix := book.OutgoingPrefix
		if it.Unsaved {
			prefix = book.UnsavedPrefix
		}
		journal.Books = append(journal.Books, journalBook{
			ID:          it.ID,
			Prefix:      prefix,
			Unsaved:     it.Unsaved,
			HadDB:       it.hadDB,
			HadMedia:    it.hadMedia,
			NewDBDigest: newDBDigests[it.ID],
		})
	}
	if err := writeJournal(r.DataDir, journal); err != nil {
		return done, err
	}

	// Stage existing Books aside (media folder + old SQLite rows) before committing the DB transaction.
	rollbackStaging := func() {
		for _, jb := range journal.Books {
			aside := filepath.Join(books, jb.Prefix+jb.ID)
			target := filepath.Join(books, jb.ID)
			if there, _ := exists(aside); !there {
				continue
			}
			if jb.HadDB {
				_ = os.Remove(filepath.Join(aside, dbName))
				removeSQLiteSidecars(filepath.Join(aside, dbName))
			}
			if jb.HadMedia {
				_ = os.Rename(aside, target)
			} else {
				_ = os.RemoveAll(aside)
			}
		}
		disk.SyncDir(books)
		removeJournal(r.DataDir)
	}

	writeIDs := make([]string, 0, len(write))
	for i := range write {
		it := &write[i]
		jb := journal.Books[i]
		writeIDs = append(writeIDs, it.ID)
		aside := filepath.Join(books, jb.Prefix+it.ID)
		target := filepath.Join(books, it.ID)
		if jb.HadMedia {
			if err := os.Rename(target, aside); err != nil {
				rollbackStaging()
				return done, fmt.Errorf("Book %q: move the old Book aside: %w", it.Title, err)
			}
			disk.SyncDir(books)
		} else if jb.HadDB {
			if err := os.Mkdir(aside, 0o700); err != nil {
				rollbackStaging()
				return done, fmt.Errorf("Book %q: create staging folder: %w", it.Title, err)
			}
		}
		if jb.HadDB {
			if err := copyFilteredDB(ctx, dstDB, filepath.Join(aside, dbName), []string{it.ID}); err != nil {
				rollbackStaging()
				return done, fmt.Errorf("Book %q: save old database copy: %w", it.Title, err)
			}
			disk.SyncDir(aside)
		}
		r.at("moved aside " + it.ID)
	}

	if err := ctx.Err(); err != nil {
		rollbackStaging()
		return done, err
	}

	journal.Phase = "committing"
	if err := writeJournal(r.DataDir, journal); err != nil {
		rollbackStaging()
		return done, err
	}
	keepIncoming = true

	if err := replaceBooksTx(ctx, dstDB, srcDB, writeIDs); err != nil {
		keepIncoming = false
		rollbackStaging()
		return done, fmt.Errorf("replace Books in studio.db: %w", err)
	}

	journal.Phase = "committed"
	if err := writeJournal(r.DataDir, journal); err != nil {
		done.Notes = append(done.Notes, fmt.Sprintf("could not update restore journal: %v", err))
	}

	if r.Archive.manifest.Version == 2 {
		advance()
		noteSame()
		for i := range write {
			st.note(write[i].ID, write[i].book.Digest, write[i].book.History)
		}
		save()
	}

	var retireErr error
	for i := range write {
		it := &write[i]
		jb := journal.Books[i]
		incoming := filepath.Join(books, book.IncomingPrefix+it.ID)
		target := filepath.Join(books, it.ID)
		aside := filepath.Join(books, jb.Prefix+it.ID)
		if there, _ := exists(incoming); there {
			if err := os.Rename(incoming, target); err != nil {
				return done, fmt.Errorf("Book %q: put media folder in place: %w", it.Title, err)
			}
			disk.SyncDir(books)
		}
		r.at("placed " + it.ID)

		if jb.HadDB || jb.HadMedia {
			kept := filepath.Join(ReplacedDir(r.DataDir), it.ID)
			var err error
			if jb.Unsaved {
				kept, err = keepPrefix(r.DataDir, jb.Prefix, it.ID, r.now())
			} else {
				err = retirePrefix(r.DataDir, jb.Prefix, it.ID)
			}
			if err != nil {
				it.Kept = aside
				done.Replaced = append(done.Replaced, *it)
				if retireErr == nil {
					retireErr = fmt.Errorf("Book %q: the Book is replaced, but the old copy is still in %s and moves when Studio starts: %w", it.Title, aside, err)
				}
				continue
			}
			it.Kept = kept
			done.Replaced = append(done.Replaced, *it)
		} else {
			done.Added = append(done.Added, *it)
		}
		r.at("retired " + it.ID)
	}

	_ = studiodb.IncrementalVacuum(ctx, dstDB)
	if retireErr == nil {
		removeJournal(r.DataDir)
	}
	return done, retireErr
}

// stageV1Books unpacks legacy v1 Book files into a temporary folder, migrates them into a staging SQLite DB
// using book.Store.MigrateLegacy, and moves the remaining binary media folders to books/.incoming-<id>.
func (r *Restore) stageV1Books(ctx context.Context, books string, write []Item, keepIncoming *bool) (*sql.DB, map[string]string, func(), error) {
	stageDir, err := os.MkdirTemp(r.DataDir, ".restore-v1-*")
	if err != nil {
		return nil, nil, nil, err
	}
	var stageDB *sql.DB
	cleanup := func() {
		if stageDB != nil {
			_ = stageDB.Close()
		}
		_ = os.RemoveAll(stageDir)
		if keepIncoming != nil && *keepIncoming {
			return
		}
		for _, it := range write {
			_ = os.RemoveAll(filepath.Join(books, book.IncomingPrefix+it.ID))
		}
	}
	stageBooksDir := filepath.Join(stageDir, book.BooksDir)
	if err := os.MkdirAll(stageBooksDir, 0o700); err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	for _, it := range write {
		if err := r.unpack(ctx, filepath.Join(stageBooksDir, it.ID), it.book); err != nil {
			cleanup()
			return nil, nil, nil, fmt.Errorf("Book %q: %w", it.Title, err)
		}
		r.at("unpacked " + it.ID)
	}
	stageDB, err = studiodb.Open(filepath.Join(stageDir, dbName))
	if err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	stageStore, err := book.NewStoreWithDB(stageBooksDir, stageDB)
	if err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	if _, err := stageStore.MigrateLegacy(ctx); err != nil {
		cleanup()
		return nil, nil, nil, fmt.Errorf("migrate legacy Backup: %w", err)
	}
	digests := make(map[string]string, len(write))
	for _, it := range write {
		dig, err := bookDBDigest(ctx, stageDB, it.ID)
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		if dig == "" {
			cleanup()
			return nil, nil, nil, fmt.Errorf("Book %q was not imported from legacy Backup", it.Title)
		}
		digests[it.ID] = dig
		srcMedia := filepath.Join(stageBooksDir, it.ID)
		if hasFiles(srcMedia) {
			if err := os.Rename(srcMedia, filepath.Join(books, book.IncomingPrefix+it.ID)); err != nil {
				cleanup()
				return nil, nil, nil, fmt.Errorf("Book %q: stage media folder: %w", it.Title, err)
			}
		}
	}
	return stageDB, digests, cleanup, nil
}

// probeReplaced makes sure a folder can move from the Books to replaced/, which fails when the Books are on
// another disk than the rest of the data folder.
func probeReplaced(dataDir string) error {
	replaced := ReplacedDir(dataDir)
	if err := os.MkdirAll(replaced, 0o700); err != nil {
		return err
	}
	from, err := os.MkdirTemp(filepath.Join(dataDir, book.BooksDir), ".probe-")
	if err != nil {
		return err
	}
	defer os.Remove(from)
	to := filepath.Join(replaced, filepath.Base(from))
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("a Book cannot be moved to %s: %w", replaced, err)
	}
	return os.Remove(to)
}

// unpack writes one Book into the new folder dir, reads it again and compares.
func (r *Restore) unpack(ctx context.Context, dir string, b bookList) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	folders := map[string]bool{dir: true}
	for _, f := range b.Files {
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		for d := filepath.Dir(dst); !folders[d]; d = filepath.Dir(d) {
			folders[d] = true
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := r.unpackFile(ctx, dst, b.ID, f); err != nil {
			return err
		}
	}
	for _, f := range b.Files {
		sum, n, err := hashFile(ctx, filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return err
		}
		if n != f.Size || sum != f.SHA256 {
			return fmt.Errorf("%q was not written as it is in the file", f.Path)
		}
	}
	for d := range folders {
		disk.SyncDir(d)
	}
	return nil
}

func (r *Restore) unpackFile(ctx context.Context, dst, id string, f file) (err error) {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err == nil && f.ModTime > 0 {
			t := time.Unix(0, f.ModTime)
			err = os.Chtimes(dst, t, t)
		}
	}()
	if err := r.Archive.copy(ctx, out, id, f); err != nil {
		return err
	}
	return out.Sync()
}

func (r *Restore) at(step string) {
	if r.step != nil {
		r.step(step)
	}
}

// Label is how an Item's action is shown, with what becomes of the Chunk cache.
func (i Item) Label() string {
	var out string
	switch i.Action {
	case Add:
		return "add"
	case Same:
		if i.CacheInFile {
			return "nothing to do, it is the same (the Chunk cache in the file is not used)"
		}
		return "nothing to do, it is the same"
	case Replace:
		out = "replace"
	default:
		out = strings.TrimSpace("ask: " + i.Why)
	}
	switch {
	case i.CacheHere && i.CacheInFile:
		out += " (replacing puts the Chunk cache of the file in place of the one here)"
	case i.CacheHere:
		out += " (replacing drops the Chunk cache here: a paused narration makes its finished passages again)"
	}
	return out
}
