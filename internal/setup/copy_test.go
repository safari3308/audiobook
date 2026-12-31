package setup

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/disk"
	"github.com/safari3308/audiobook/internal/studiodb"
)

// addBook makes a small Book with a few files in the data folder.
func addBook(t *testing.T, data, id string) {
	t.Helper()
	for name, content := range map[string]string{
		"book.json": `{"id":"` + id + `"}`, "chapters/a.json": "text of " + id,
		"audio/a.m4a": strings.Repeat("sound", 1000), "cache/tts/c/x.wav": "wav",
	} {
		write(t, filepath.Join(data, "books", id, name), content)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// snapshot describes everything below root: kind, content, and time of files.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == root {
			return nil
		}
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			to, _ := os.Readlink(path)
			out[rel] = "link " + to
		case d.IsDir():
			out[rel] = "dir"
		default:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			info, _ := d.Info()
			out[rel] = info.ModTime().UTC().Format(time.RFC3339) + " " + string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, what string, a, b map[string]string) {
	t.Helper()
	if len(a) != len(b) {
		t.Fatalf("%s: %d entries, was %d: %v", what, len(b), len(a), b)
	}
	for k, v := range a {
		if b[k] != v {
			t.Fatalf("%s: %s differs", what, k)
		}
	}
}

func TestFirstRunCopiesTheBooks(t *testing.T) {
	w := newWorld(t)
	addBook(t, "data", "0123456789ab")
	addBook(t, "data", "ba9876543210")
	write(t, "data/app.db", "not a Book")
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes("data/books/0123456789ab/book.json", old, old); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, "data")

	s, err := w.run(t, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	chosen := studiocfg.DefaultDataDir(w.home)
	same(t, "source", before, snapshot(t, "data"))
	same(t, "copy", snapshot(t, "data/books"), snapshot(t, filepath.Join(chosen, "books")))
	abs, _ := filepath.Abs("data")
	for _, want := range []string{"Copied 2 Book(s)", "The old folder " + abs + " was not changed", "no longer used"} {
		if !strings.Contains(s.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
	entries, _ := os.ReadDir(chosen)
	if len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
	if info, _ := os.Stat(chosen); info.Mode().Perm() != 0o700 {
		t.Fatalf("data mode = %o", info.Mode().Perm())
	}
}

func TestBothHaveBooks(t *testing.T) {
	w := newWorld(t)
	chosen := studiocfg.DefaultDataDir(w.home)
	addBook(t, "data", "0123456789ab")
	addBook(t, chosen, "ba9876543210")
	before := snapshot(t, chosen)
	s, err := w.run(t, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "have Books. Nothing is copied") {
		t.Fatal(s.String())
	}
	same(t, "target", before, snapshot(t, chosen))
	w.saved(t)
}

func TestTheOldFolderItself(t *testing.T) {
	w := newWorld(t)
	addBook(t, "data", "0123456789ab")
	before := snapshot(t, "data")
	if _, err := w.run(t, "data", "", "", ""); err != nil {
		t.Fatal(err)
	}
	same(t, "source", before, snapshot(t, "data"))
	if abs, _ := filepath.Abs("data"); w.saved(t)["dataDir"] != abs {
		t.Fatal(w.saved(t))
	}
}

func TestEmptyTargetWithDSStore(t *testing.T) {
	w := newWorld(t)
	chosen := studiocfg.DefaultDataDir(w.home)
	addBook(t, "data", "0123456789ab")
	write(t, filepath.Join(chosen, "books", ".DS_Store"), "mac")
	if _, err := w.run(t, "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	same(t, "copy", snapshot(t, "data/books"), snapshot(t, filepath.Join(chosen, "books")))
	if entries, _ := os.ReadDir(chosen); len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
}

// Every failure leaves the source and the target as they were, and saves nothing.
func TestFailedCopyChangesNothing(t *testing.T) {
	const book = "data/books/0123456789ab"
	cases := map[string]struct {
		prepare func(t *testing.T, w *world, chosen string)
		options func(t *testing.T, w *world, o *Options, cancel func())
		// sourceChanges is set when the test itself changes the source during the copy.
		sourceChanges bool
		want          string
	}{
		"full disk": {
			options: func(_ *testing.T, _ *world, o *Options, _ func()) {
				o.freeSpace = func(string) (uint64, error) { return 1000, nil }
			},
			want: "not enough free space",
		},
		"free space unknown": {
			options: func(_ *testing.T, _ *world, o *Options, _ func()) {
				o.freeSpace = func(string) (uint64, error) { return 0, errors.New("no answer") }
			},
			want: "check free space",
		},
		"interrupted": {
			options: func(_ *testing.T, _ *world, o *Options, cancel func()) {
				o.copied = func(string) { cancel() }
			},
			want: ErrInterrupted.Error(),
		},
		"a file of the source changed": {
			options: func(t *testing.T, _ *world, o *Options, _ func()) {
				o.copied = func(string) { write(t, book+"/chapters/a.json", "TEXT OF 0123456789ab") }
			},
			sourceChanges: true, want: "does not match",
		},
		"a file appeared in the source": {
			options: func(t *testing.T, _ *world, o *Options, _ func()) {
				o.copied = func(string) { write(t, book+"/new", "x") }
			},
			sourceChanges: true, want: "changed during the copy",
		},
		"a file was renamed in the source": {
			options: func(t *testing.T, _ *world, o *Options, _ func()) {
				o.copied = func(string) {
					if err := os.Rename(book+"/chapters/a.json", book+"/chapters/b.json"); err != nil {
						t.Fatal(err)
					}
				}
			},
			sourceChanges: true, want: "changed during the copy",
		},
		"a file of the copy is damaged": {
			options: func(t *testing.T, _ *world, o *Options, _ func()) {
				o.copied = func(temp string) { write(t, filepath.Join(temp, "0123456789ab", "book.json"), "{}") }
			},
			want: "does not match",
		},
		"the target has other files": {
			prepare: func(t *testing.T, _ *world, chosen string) { write(t, chosen+"/books/notes.txt", "mine") },
			want:    "has other files",
		},
		"the target is a file": {
			prepare: func(t *testing.T, _ *world, chosen string) { write(t, chosen+"/books", "mine") },
			want:    "not a folder",
		},
		"the target is a link": {
			prepare: func(t *testing.T, w *world, chosen string) {
				link(t, t.TempDir(), chosen+"/books")
			},
			want: "not a folder",
		},
		"a link in the source": {
			prepare: func(t *testing.T, w *world, _ string) { link(t, w.path(), book+"/link") },
			want:    "is a link",
		},
		"the source is a link": {
			prepare: func(t *testing.T, _ *world, _ string) {
				if err := os.Rename("data/books", "real"); err != nil {
					t.Fatal(err)
				}
				abs, _ := filepath.Abs("real")
				link(t, abs, "data/books")
			},
			want: "links are not followed",
		},
		"the target is inside the source": {
			prepare: func(t *testing.T, w *world, _ string) {
				w.env["AUDIOBOOK_DATA_DIR"] = "data/books/inner"
			},
			want: "inside each other",
		},
		"a file that cannot be read": {
			prepare: func(t *testing.T, _ *world, _ string) {
				if os.Getuid() == 0 {
					t.Skip("root reads everything")
				}
				if err := os.Chmod(book+"/audio/a.m4a", 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(filepath.Join(book, "audio", "a.m4a"), 0o600) })
			},
			sourceChanges: true, want: "permission denied",
		},
		"a Studio is running": {
			prepare: func(_ *testing.T, w *world, _ string) { w.running = true },
			want:    "a Studio is running",
		},
		"the settings cannot be saved": {
			options: func(t *testing.T, w *world, o *Options, _ func()) {
				o.copied = func(string) { write(t, w.path(), "{broken") }
			},
			want: "not valid",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			chosen := studiocfg.DefaultDataDir(w.home)
			addBook(t, "data", "0123456789ab")
			if tc.prepare != nil {
				tc.prepare(t, w, chosen)
			}
			answers := []string{"", "", "", ""}
			if w.env["AUDIOBOOK_DATA_DIR"] != "" {
				answers = []string{"y", "", "", ""}
			}
			var source map[string]string
			if !tc.sourceChanges {
				source = snapshot(t, "data")
			}
			target := snapshot(t, chosen)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			term := &script{answers: answers}
			o := w.options(term)
			if tc.options != nil {
				tc.options(t, w, &o, cancel)
			}
			err := Run(ctx, o)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if source != nil {
				same(t, "source", source, snapshot(t, "data"))
			}
			same(t, "target", target, snapshot(t, chosen))
			for _, claim := range []string{"Copied ", "no longer used"} {
				if strings.Contains(term.String(), claim) {
					t.Fatalf("the output says %q after a failure:\n%s", claim, term)
				}
			}
			if name != "the settings cannot be saved" {
				w.nothingSaved(t)
				if _, err := os.Stat(filepath.Join(w.home, ".audiobook")); len(target) == 0 && !errors.Is(err, os.ErrNotExist) {
					t.Fatal("a folder was left behind")
				}
			}
		})
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Skip("no symbolic links here: ", err)
	}
}

func TestCopyStopsAtACancelledContext(t *testing.T) {
	data := t.TempDir()
	addBook(t, data, "0123456789ab")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	to := filepath.Join(t.TempDir(), "new")
	_, err := copier{from: data, to: to, freeSpace: disk.Free}.run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("target made")
	}
	if _, err := (contextReader{ctx, strings.NewReader("x")}).Read(make([]byte, 1)); !errors.Is(err, context.Canceled) {
		t.Fatal("reader goes on")
	}
}

func TestSizeAndSpace(t *testing.T) {
	for n, want := range map[uint64]string{1: "1 KB", 5 << 20: "5.0 MB", 3 << 30: "3.0 GB"} {
		if got := size(n); got != want {
			t.Errorf("size(%d) = %s", n, got)
		}
	}
	if free, err := disk.Free(t.TempDir()); err != nil || free == 0 {
		t.Fatal(free, err)
	}
	if _, err := disk.Free("/does/not/exist"); err == nil {
		t.Fatal("no error")
	}
}

// A Book that another Studio writes into the empty target during the copy stays where it is.
func TestBookAddedToTheTargetDuringTheCopy(t *testing.T) {
	for name, made := range map[string]bool{"empty folder before": true, "no folder before": false} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			chosen := studiocfg.DefaultDataDir(w.home)
			addBook(t, "data", "0123456789ab")
			if made {
				if err := os.MkdirAll(filepath.Join(chosen, "books"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			source := snapshot(t, "data")
			var target map[string]string
			s := &script{answers: []string{"", "", "", ""}}
			o := w.options(s)
			o.copied = func(string) {
				addBook(t, chosen, "ba9876543210")
				target = snapshot(t, filepath.Join(chosen, "books"))
			}
			err := Run(context.Background(), o)
			if err == nil || !strings.Contains(err.Error(), "Nothing was saved") {
				t.Fatal(err)
			}
			same(t, "source", source, snapshot(t, "data"))
			same(t, "target", target, snapshot(t, filepath.Join(chosen, "books")))
			if entries, _ := os.ReadDir(chosen); len(entries) != 1 {
				t.Fatalf("left behind: %v", entries)
			}
			w.nothingSaved(t)
		})
	}
}

// The second of two setups must not move the finished copy of the first out of the way.
func TestTwoSetupsAtOnce(t *testing.T) {
	w := newWorld(t)
	chosen := studiocfg.DefaultDataDir(w.home)
	addBook(t, "data", "0123456789ab")
	if err := os.MkdirAll(filepath.Join(chosen, "books"), 0o700); err != nil {
		t.Fatal(err)
	}
	first := w.options(&script{answers: []string{"", "", "", ""}})
	second := w.options(&script{answers: []string{"", "", "", ""}})
	var firstErr error
	second.copied = func(string) { firstErr = Run(context.Background(), first) }
	err := Run(context.Background(), second)
	if firstErr != nil {
		t.Fatal(firstErr)
	}
	if err == nil {
		t.Fatal("the second setup reported success")
	}
	same(t, "copy", snapshot(t, "data/books"), snapshot(t, filepath.Join(chosen, "books")))
	if entries, _ := os.ReadDir(chosen); len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
}

// When saving fails, a copy that got a new Book in the meantime is not removed.
func TestUndoKeepsWhatWasAddedSince(t *testing.T) {
	w := newWorld(t)
	chosen := studiocfg.DefaultDataDir(w.home)
	addBook(t, "data", "0123456789ab")
	s := &script{answers: []string{"", "", "", ""}}
	o := w.options(s)
	o.saving = func() {
		addBook(t, chosen, "ba9876543210")
		write(t, w.path(), "{broken")
	}
	if err := Run(context.Background(), o); err == nil {
		t.Fatal("saved")
	}
	for _, id := range []string{"0123456789ab", "ba9876543210"} {
		if _, err := os.Stat(filepath.Join(chosen, "books", id, "book.json")); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(s.String(), "changed since it was made; it is kept") {
		t.Fatal(s.String())
	}
}

func TestLeftoverOfAnEarlierCopyIsNamed(t *testing.T) {
	w := newWorld(t)
	left := filepath.Join(studiocfg.DefaultDataDir(w.home), ".books-copy-123")
	addBook(t, "data", "0123456789ab")
	write(t, filepath.Join(left, "x"), "y")
	s, err := w.run(t, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.String(), "delete: "+left) {
		t.Fatal(s.String())
	}
}

// --data-dir, or a value of the environment that is not saved, may name the old folder: it stays in use.
func TestOldFolderStaysInUse(t *testing.T) {
	for name, tc := range map[string]struct {
		flag, env string
		answers   []string
	}{
		"flag":            {flag: "./data", answers: []string{"", "", "", ""}},
		"value not saved": {env: "data", answers: []string{"n", "", "", "", ""}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			addBook(t, "data", "0123456789ab")
			if tc.env != "" {
				w.env["AUDIOBOOK_DATA_DIR"] = tc.env
			}
			s := &script{answers: tc.answers}
			o := w.options(s)
			o.FlagDataDir = tc.flag
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(studiocfg.DefaultDataDir(w.home)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("something was copied")
			}
			if strings.Contains(s.String(), "no longer used") || !strings.Contains(s.String(), "stays in use") {
				t.Fatal(s.String())
			}
		})
	}
}

func addSQLiteBook(t *testing.T, data, title string, withMedia bool) string {
	t.Helper()
	s, err := book.NewStore(filepath.Join(data, book.BooksDir))
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Create(book.NewBook{
		Title: title, Language: "en",
		Chapters: []book.NewChapter{{Title: "One", Paragraphs: []book.RawParagraph{{Text: "SQLite words."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if withMedia {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
			t.Fatal(err)
		}
		if err := s.SetCover(m.ID, buf.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	// Checkpoint and convert to DELETE mode so tests can inspect clean files without WAL sidecars when needed.
	_, _ = s.DB().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return m.ID
}

func TestFirstRunCopiesStudioDBAndMedia(t *testing.T) {
	w := newWorld(t)
	id1 := addSQLiteBook(t, "data", "SQLite One", true)
	id2 := addSQLiteBook(t, "data", "SQLite Two", false)
	before := snapshot(t, "data")

	s, err := w.run(t, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	chosen := studiocfg.DefaultDataDir(w.home)
	same(t, "source", before, snapshot(t, "data"))
	if !strings.Contains(s.String(), "Copied 2 Book(s)") {
		t.Fatalf("unexpected output:\n%s", s.String())
	}
	cs, err := book.NewStore(filepath.Join(chosen, book.BooksDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	for id, want := range map[string]string{id1: "SQLite One", id2: "SQLite Two"} {
		m, err := cs.Get(id)
		if err != nil || m.Title != want {
			t.Fatalf("copied book %s = (%+v, %v), want %q", id, m, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(chosen, "books", id1, "cover.jpg")); err != nil {
		t.Fatalf("cover missing in copy: %v", err)
	}
}

func TestCopyStudioDBOnlyWithoutBooksDir(t *testing.T) {
	from := t.TempDir()
	id := addSQLiteBook(t, from, "DB Only", false)
	_ = os.RemoveAll(filepath.Join(from, book.BooksDir))
	to := filepath.Join(t.TempDir(), "new-data")
	res, err := (copier{from: from, to: to, freeSpace: disk.Free}).run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.books != 1 {
		t.Fatalf("books = %d, want 1", res.books)
	}
	dbPath := filepath.Join(to, studioDB)
	db, err := studiodb.OpenReadOnly("file:" + dbPath + "?immutable=1")
	if err != nil {
		t.Fatal(err)
	}
	var title string
	err = db.QueryRow(`SELECT title FROM books WHERE id = ?`, id).Scan(&title)
	_ = db.Close()
	if err != nil || title != "DB Only" {
		t.Fatalf("copied book = (%q, %v)", title, err)
	}
	if err := res.undo(); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, studioDB)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("studio.db survived undo: %v", err)
	}
}

func TestCopyStudioDBWithWALAndMixedLegacy(t *testing.T) {
	from := t.TempDir()
	dbID := addSQLiteBook(t, from, "In DB", true)
	addBook(t, from, "0123456789ab")
	// Leave a non-empty WAL file on disk by writing with an open WAL connection.
	db, err := studiodb.Open(filepath.Join(from, studioDB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE books SET title = 'In DB WAL' WHERE id = ?`, dbID); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "new-data")
	res, err := (copier{from: from, to: to, freeSpace: disk.Free}).run(context.Background())
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res.books != 2 {
		t.Fatalf("books = %d, want 2 (1 DB + 1 legacy)", res.books)
	}
	cs, err := book.NewStore(filepath.Join(to, book.BooksDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cs.Close() }()
	m, err := cs.Get(dbID)
	if err != nil || m.Title != "In DB WAL" {
		t.Fatalf("WAL update missing in copy: (%+v, %v)", m, err)
	}
	if _, err := os.Stat(filepath.Join(to, "books", "0123456789ab", "book.json")); err != nil {
		t.Fatalf("legacy book.json missing in copy: %v", err)
	}
}

func TestCopyStudioDBRefusesExistingOrSymlink(t *testing.T) {
	from := t.TempDir()
	addSQLiteBook(t, from, "One", false)
	to := t.TempDir()
	write(t, filepath.Join(to, studioDB), "existing")
	if _, err := (copier{from: from, to: to, freeSpace: disk.Free}).run(context.Background()); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected existing db error, got %v", err)
	}

	linkFrom := t.TempDir()
	link(t, filepath.Join(from, studioDB), filepath.Join(linkFrom, studioDB))
	if _, err := (copier{from: linkFrom, to: t.TempDir(), freeSpace: disk.Free}).run(context.Background()); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Fatalf("expected symlink error, got %v", err)
	}
}

func TestCopyStudioDBUndoKeepsModifiedDB(t *testing.T) {
	from := t.TempDir()
	id := addSQLiteBook(t, from, "Original", false)
	to := filepath.Join(t.TempDir(), "target")
	res, err := (copier{from: from, to: to, freeSpace: disk.Free}).run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Simulate another Studio modifying copied studio.db.
	cs, err := book.NewStore(filepath.Join(to, book.BooksDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cs.UpdateMetadata(id, "Modified", "", "en"); err != nil {
		t.Fatal(err)
	}
	_ = cs.Close()
	if err := res.undo(); err == nil || !strings.Contains(err.Error(), "changed since it was made") {
		t.Fatalf("undo should keep modified db, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, studioDB)); err != nil {
		t.Fatalf("modified studio.db was removed: %v", err)
	}
}

func TestCopyStudioDBUndoKeepsUncheckpointedWAL(t *testing.T) {
	from := t.TempDir()
	addSQLiteBook(t, from, "Original", false)
	to := filepath.Join(t.TempDir(), "target")
	res, err := (copier{from: from, to: to, freeSpace: disk.Free}).run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an uncheckpointed WAL write leaving studio.db itself byte-for-byte identical.
	write(t, filepath.Join(to, studioDB+"-wal"), "uncheckpointed-frames")
	if err := res.undo(); err == nil || !strings.Contains(err.Error(), "changed since it was made") {
		t.Fatalf("undo should keep db with uncheckpointed WAL, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, studioDB)); err != nil {
		t.Fatalf("studio.db was removed despite WAL: %v", err)
	}
}

func TestCopyStudioDBWithWALUndoLeavesNoSHM(t *testing.T) {
	from := t.TempDir()
	dbID := addSQLiteBook(t, from, "In DB", false)
	db, err := studiodb.Open(filepath.Join(from, studioDB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE books SET title = 'WAL Title' WHERE id = ?`, dbID); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	to := filepath.Join(t.TempDir(), "new-data")
	res, err := (copier{from: from, to: to, freeSpace: disk.Free}).run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.books != 1 {
		t.Fatalf("books = %d, want 1", res.books)
	}
	if _, err := os.Stat(filepath.Join(to, studioDB+"-shm")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("countCopiedBooks created studio.db-shm in target: %v", err)
	}
	if err := res.undo(); err != nil {
		t.Fatalf("undo failed: %v", err)
	}
	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		entries, _ := os.ReadDir(to)
		t.Fatalf("target dir survived undo with %v: %v", entries, err)
	}
}
