package backup

import (
	"context"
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

	book bookList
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
	for _, b := range a.manifest.Books {
		it := Item{ID: b.ID, Title: b.Title, book: b, CacheInFile: slices.ContainsFunc(b.Files, func(f file) bool { return inCache(f.Path) })}
		dir := filepath.Join(dataDir, book.BooksDir, b.ID)
		info, err := os.Lstat(dir)
		switch {
		case errors.Is(err, os.ErrNotExist):
			it.Action = Add
		case err != nil:
			return nil, err
		case !info.IsDir():
			return nil, fmt.Errorf("%q is a link or a file, not a Book folder; move it away and try again", dir)
		default:
			it.CacheHere = hasFiles(filepath.Join(dir, cacheDir))
			have, err := localDigest(ctx, dir)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			noted, known := st.Books[b.ID]
			// In a Backup: this computer noted the Book like this at a backup or restore.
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

// Apply unpacks every Book to be written beside its place and checks it, and only then moves them into place,
// each one whole. Until the first move nothing changes, so a full disk or a damaged file changes nothing. The
// caller holds the lock of the data folder and has run Recover.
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
	// Noted only once a Book moved, so that nothing changes before, and after each one, so that an interrupted
	// restore is known for the part it did.
	st := readState(r.DataDir)
	save := func() {
		if err := writeState(r.DataDir, st); err != nil {
			done.Notes = append(done.Notes, fmt.Sprintf("%v; a later restore will ask about these Books", err))
		}
	}
	noteSame := func() (noted bool) {
		for _, it := range r.Items {
			if it.Action == Same {
				st.note(it.ID, it.book.Digest, it.book.History)
				noted = true
			}
		}
		return noted
	}
	// The computer has now seen the Books as they were when the file was made. The time of the restore itself
	// would make the same file count as older after an interrupted restore. A file cannot come from the future,
	// whatever the clock of the other computer says.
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
			// A Book that was kept leaves this computer not up to date with the file.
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
	defer func() {
		// What did not move into place is a copy of the file.
		for _, it := range write {
			_ = os.RemoveAll(filepath.Join(books, book.IncomingPrefix+it.ID))
		}
	}()
	for _, it := range write {
		if err := r.unpack(ctx, filepath.Join(books, book.IncomingPrefix+it.ID), it.book); err != nil {
			return done, fmt.Errorf("Book %q: %w", it.Title, err)
		}
		r.at("unpacked " + it.ID)
	}
	disk.Flush()

	for _, it := range write {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		placed, err := r.swap(books, &it)
		if placed {
			// Also when the old copy could not be moved on: the new Book is here.
			if it.Kept != "" {
				done.Replaced = append(done.Replaced, it)
			} else {
				done.Added = append(done.Added, it)
			}
			advance()
			noteSame()
			st.note(it.ID, it.book.Digest, it.book.History)
			save()
		}
		if err != nil {
			return done, fmt.Errorf("Book %q: %w", it.Title, err)
		}
	}
	return done, nil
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

// swap moves the unpacked Book into place. A Book that is there goes first to a hidden name in the same
// folder, then the new one takes its name, then the old one moves to replaced/. Recover knows each of these
// states. Nothing here needs disk space. placed says that the new Book is in place, also with an error; it.Kept
// then names where the old one is.
func (r *Restore) swap(books string, it *Item) (placed bool, err error) {
	target := filepath.Join(books, it.ID)
	incoming := filepath.Join(books, book.IncomingPrefix+it.ID)
	prefix := book.OutgoingPrefix
	if it.Unsaved {
		prefix = book.UnsavedPrefix
	}
	aside := filepath.Join(books, prefix+it.ID)
	there, err := exists(target)
	if err != nil {
		return false, err
	}
	if there {
		if err := os.Rename(target, aside); err != nil {
			return false, fmt.Errorf("move the old Book aside: %w", err)
		}
		disk.SyncDir(books)
		r.at("moved aside " + it.ID)
	}
	if err := os.Rename(incoming, target); err != nil {
		if there {
			if back := os.Rename(aside, target); back != nil {
				return false, fmt.Errorf("the new Book could not be put in place (%w); the old one is in %s and comes back when Studio starts", err, aside)
			}
		}
		return false, fmt.Errorf("put the Book in place: %w", err)
	}
	disk.SyncDir(books)
	r.at("placed " + it.ID)
	if !there {
		return true, nil
	}
	kept := filepath.Join(ReplacedDir(r.DataDir), it.ID)
	if it.Unsaved {
		kept, err = keep(r.DataDir, it.ID, r.now())
	} else {
		err = retire(r.DataDir, it.ID)
	}
	if err != nil {
		it.Kept = aside
		return true, fmt.Errorf("the Book is replaced, but the old copy is still in %s and moves when Studio starts: %w", aside, err)
	}
	it.Kept = kept
	r.at("retired " + it.ID)
	return true, nil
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
