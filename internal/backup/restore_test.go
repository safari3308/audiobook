package backup

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
)

func TestRestoreIntoAnEmptyFolderGivesTheSameBooks(t *testing.T) {
	a := newComputer(t)
	id, other := a.add("First"), a.add("Second")
	a.write(id, ".DS_Store", "finder")
	a.write(id, ".write-123", "half")
	a.write(id, "undo.tmp/plan.json", "half")

	zipPath := a.backup()
	// Confirm the archive itself is format version 2 with studio.db and no book.json.
	ar, err := Open(ctx, zipPath)
	must(t, err)
	if ar.Version() != 2 {
		t.Fatalf("version = %d, want 2", ar.Version())
	}
	must(t, ar.Close())
	zr, err := zip.OpenReader(zipPath)
	must(t, err)
	hasDB := false
	for _, f := range zr.File {
		if f.Name == dbName {
			hasDB = true
		}
		if strings.HasSuffix(f.Name, "/"+bookJSON) {
			t.Errorf("v2 archive unexpectedly holds %s", f.Name)
		}
	}
	must(t, zr.Close())
	if !hasDB {
		t.Fatal("v2 archive missing studio.db")
	}

	b := newComputer(t)
	got := b.restore(zipPath, false)
	if got[id] != Add || got[other] != Add {
		t.Fatalf("actions = %v", got)
	}
	want := a.book(id)
	delete(want, ".DS_Store")
	delete(want, ".write-123")
	delete(want, "undo.tmp/plan.json")
	same(t, b.book(id), want, "first Book")
	same(t, b.book(other), a.book(other), "second Book")
	if _, err := os.Stat(b.path(id, "cache")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the Chunk cache came along")
	}
	if b.title(id) != "First" || b.title(other) != "Second" {
		t.Errorf("titles = %q, %q", b.title(id), b.title(other))
	}
	// Narration record and timing were restored into studio.db.
	bs := b.store()
	m, err := bs.Get(id)
	must(t, err)
	rec, err := narrate.LoadRecord(bs.DB(), id, m.Chapters[0].ID)
	must(t, err)
	must(t, bs.Close())
	if rec == nil || len(rec.Parts) != 1 || rec.TextHash != "hash-First" {
		t.Fatalf("narration record = %+v", rec)
	}
	// Studio tells from the modification times whether a published Book changed.
	rel := "publish.json"
	was, err := os.Stat(a.path(id, rel))
	must(t, err)
	is, err := os.Stat(b.path(id, rel))
	must(t, err)
	if !is.ModTime().Equal(was.ModTime()) {
		t.Errorf("modification time %v, want %v", is.ModTime(), was.ModTime())
	}
	if got := b.restore(zipPath, false); got[id] != Same {
		t.Errorf("a second restore = %v", got)
	}
}

func TestBackupWithCacheAndOneBook(t *testing.T) {
	a := newComputer(t)
	id, other := a.add("First"), a.add("Second")
	file := a.backup(func(o *Options) { o.WithCache = true; o.Books = []string{id, id} })
	b := newComputer(t)
	got := b.restore(file, false)
	if len(got) != 1 || got[id] != Add {
		t.Fatalf("actions = %v", got)
	}
	same(t, snapshot(t, filepath.Join(b.data, "books", id), true), snapshot(t, filepath.Join(a.data, "books", id), true), "with cache")
	bs := b.store()
	_, err := bs.Get(other)
	must(t, bs.Close())
	if !errors.Is(err, book.ErrNotFound) {
		t.Errorf("the other Book was restored: %v", err)
	}
}

func TestBackupAndRestoreTextOnlyBook(t *testing.T) {
	a := newComputer(t)
	id := a.addTextOnly("Pure Text")
	file := a.backup()

	b := newComputer(t)
	got := b.restore(file, false)
	if got[id] != Add {
		t.Fatalf("action = %v, want Add", got[id])
	}
	if b.title(id) != "Pure Text" {
		t.Fatalf("title = %q, want Pure Text", b.title(id))
	}
	if got := b.restore(file, false); got[id] != Same {
		t.Fatalf("second restore = %v, want Same", got[id])
	}
	a.edit(id, "Pure Text Edited")
	if got := b.restore(a.backup(), false); got[id] != Replace {
		t.Fatalf("replace = %v, want Replace", got[id])
	}
	if b.title(id) != "Pure Text Edited" {
		t.Fatalf("title = %q, want Pure Text Edited", b.title(id))
	}
	if got := b.dbTitle(filepath.Join(ReplacedDir(b.data), id)); got != "Pure Text" {
		t.Fatalf("replaced db title = %q, want Pure Text", got)
	}
}

func TestRestoreLegacyV1ArchiveIntoStudioDB(t *testing.T) {
	const id = "123456abcdef"
	v1File := createLegacyV1Archive(t, id, "From V1", true)

	b := newComputer(t)
	own := b.add("Stay Untouched")
	ownBefore := b.book(own)

	got := b.restore(v1File, false)
	if got[id] != Add {
		t.Fatalf("action = %v, want Add", got[id])
	}
	if b.title(id) != "From V1" {
		t.Fatalf("restored title = %q, want From V1", b.title(id))
	}
	// Legacy JSON files were migrated into studio.db, leaving only binary media + publish.json + cache.
	for _, legacy := range []string{"book.json", "chapters", "history", "timing", "audio/aaaaaaaaaaaa.json"} {
		if _, err := os.Stat(b.path(id, legacy)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("legacy path %q still exists on disk", legacy)
		}
	}
	for _, kept := range []string{"cover.jpg", "audio/aaaaaaaaaaaa-01.m4a", "publish.json", "cache/tts/aaaaaaaaaaaa/old.wav"} {
		if _, err := os.Stat(b.path(id, kept)); err != nil {
			t.Errorf("media path %q missing: %v", kept, err)
		}
	}
	// History, narration record, and timing imported into studio.db.
	bs := b.store()
	hist, err := bs.Versions(id, "aaaaaaaaaaaa")
	must(t, err)
	rec, err := narrate.LoadRecord(bs.DB(), id, "aaaaaaaaaaaa")
	must(t, err)
	tm, err := narrate.LoadTiming(bs.DB(), id, "aaaaaaaaaaaa", 1)
	must(t, err)
	must(t, bs.Close())
	if len(hist) != 1 || hist[0].Title != "Old One" {
		t.Errorf("history = %+v", hist)
	}
	if rec == nil || len(rec.Parts) != 1 || rec.TextHash != "th1" {
		t.Errorf("record = %+v", rec)
	}
	if tm == nil || len(tm.Sentences) != 1 || tm.Sentences[0].ID != "s1" {
		t.Errorf("timing = %+v", tm)
	}
	// Existing Book untouched.
	if b.title(own) != "Stay Untouched" {
		t.Errorf("existing book changed: %q", b.title(own))
	}
	same(t, b.book(own), ownBefore, "existing Book media")

	// Restoring a v1 archive over an existing studio.db Book asks before replacing.
	r := b.plan(v1File)
	if len(r.Items) != 1 || r.Items[0].Action != Ask || !strings.Contains(r.Items[0].Why, "version 1") {
		t.Fatalf("plan over existing DB book = %+v", r.Items)
	}
}

func TestThereAndBackAgain(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Draft")
	b.restore(a.backup(), false)
	b.edit(id, "Edited on B")
	// Opening, reading and narrating from the cache on A change nothing that counts.
	a.write(id, "cache/tts/x/new.wav", "more cache")
	a.write(id, ".DS_Store", "finder")

	got := a.restore(b.backup(), false)
	if got[id] != Replace {
		t.Fatalf("action on A = %v, want Replace", got[id])
	}
	if a.title(id) != "Edited on B" {
		t.Errorf("title = %q", a.title(id))
	}
	old := filepath.Join(ReplacedDir(a.data), id)
	if got := a.dbTitle(old); got != "Draft" {
		t.Errorf("the replaced copy title = %q, want Draft", got)
	}
	// And a third round keeps working, with one replaced copy: the latest.
	a.edit(id, "Edited on A")
	if got := b.restore(a.backup(), false); got[id] != Replace {
		t.Fatalf("action on B = %v", got[id])
	}
	b.edit(id, "Again on B")
	if got := a.restore(b.backup(), false); got[id] != Replace {
		t.Fatalf("action on A = %v", got[id])
	}
	if got := a.dbTitle(old); got != "Edited on A" {
		t.Errorf("the replaced copy is not the latest: %q", got)
	}
	entries, err := os.ReadDir(ReplacedDir(a.data))
	must(t, err)
	if len(entries) != 1 {
		t.Errorf("replaced/ has %d entries", len(entries))
	}
}

func TestQuestions(t *testing.T) {
	cases := []struct {
		name  string
		setup func(a, b *computer, id string) string // returns the file to restore on A
		why   string
	}{
		{"changed on both sides", func(a, b *computer, id string) string {
			b.restore(a.backup(), false)
			b.edit(id, "B")
			file := b.backup()
			a.edit(id, "A")
			return file
		}, "changed since"},
		{"changed on both sides, and backed up on A afterwards", func(a, b *computer, id string) string {
			b.restore(a.backup(), false)
			a.edit(id, "A")
			a.backup()
			b.edit(id, "B")
			return b.backup()
		}, "does not continue"},
		{"an older file", func(a, b *computer, id string) string {
			file := a.backup()
			a.edit(id, "Newer")
			a.backup()
			return file
		}, "older"},
		{"never backed up", func(a, b *computer, id string) string {
			b.restore(a.backup(), false)
			b.edit(id, "B")
			file := b.backup()
			must(t, os.Remove(filepath.Join(a.data, stateName)))
			return file
		}, "never backed up"},
		{"a damaged note", func(a, b *computer, id string) string {
			b.restore(a.backup(), false)
			b.edit(id, "B")
			file := b.backup()
			must(t, os.WriteFile(filepath.Join(a.data, stateName), []byte("{"), 0o600))
			return file
		}, "never backed up"},
		{"a file Studio does not know", func(a, b *computer, id string) string {
			b.restore(a.backup(), false)
			b.edit(id, "B")
			file := b.backup()
			a.write(id, "my notes.txt", "mine")
			return file
		}, "changed since"},
		{"a link in the Book", func(a, b *computer, id string) string {
			b.restore(a.backup(), false)
			b.edit(id, "B")
			file := b.backup()
			if err := os.Symlink("publish.json", a.path(id, "link.json")); err != nil {
				t.Skip(err)
			}
			return file
		}, "cannot be read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, b := newComputer(t), newComputer(t)
			id := a.add("Start")
			file := tc.setup(a, b, id)
			before := a.books()
			r := a.plan(file)
			if len(r.Items) != 1 || r.Items[0].Action != Ask || !strings.Contains(r.Items[0].Label(), tc.why) {
				t.Fatalf("item = %+v, label %q", r.Items[0].Action, r.Items[0].Label())
			}
			// Keeping is what happens without an answer, and the question comes again.
			done, err := r.Apply(ctx)
			must(t, err)
			if len(done.Added)+len(done.Replaced) != 0 {
				t.Error("something was written")
			}
			same(t, a.books(), before, "kept")
			if got := a.plan(file).Items[0].Action; got != Ask {
				t.Errorf("the second time = %v", got)
			}
			if tc.name == "a link in the Book" {
				return
			}
			want := r.Items[0].Title
			a.restore(file, true)
			if a.title(id) != want {
				t.Errorf("title = %q, want %q", a.title(id), want)
			}
		})
	}
}

func TestAnInterruptedRestoreGoesOnWithoutQuestions(t *testing.T) {
	a, file, _, _, _, _ := twoReplaced(t)
	r := a.plan(file)
	stop := errors.New("stop")
	r.step = func(step string) {
		if strings.HasPrefix(step, "retired ") {
			panic(stop)
		}
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = r.Apply(ctx)
	}()
	_, err := Recover(a.data)
	must(t, err)
	for _, it := range a.plan(file).Items {
		if it.Action == Ask {
			t.Errorf("asks about %s: %s", it.Title, it.Why)
		}
	}
}

func TestBooksThatAreNotInTheFileStay(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	a.add("From A")
	own := b.add("Only on B")
	before := b.book(own)
	b.restore(a.backup(), true)
	same(t, b.book(own), before, "the Book of B")
	if b.title(own) != "Only on B" {
		t.Errorf("own title = %q", b.title(own))
	}
}

func TestADamagedBookHereIsKeptUnlessAsked(t *testing.T) {
	a := newComputer(t)
	id := a.add("Whole")
	file := a.backup()
	s := a.store()
	_, err := s.DB().Exec(`DELETE FROM books WHERE id = ?`, id)
	must(t, err)
	must(t, s.Close())
	if got := a.restore(file, false); got[id] != Ask {
		t.Fatalf("actions = %v", got)
	}
	a.restore(file, true)
	if a.title(id) != "Whole" {
		t.Error("not restored")
	}
	// It was missing from studio.db, so it is kept for good.
	if kept := a.dated(id); len(kept) != 1 {
		t.Error("the damaged Book was not kept:", kept)
	}
}

func TestALinkInPlaceOfABookIsNotTouched(t *testing.T) {
	a := newComputer(t)
	id := a.add("Whole")
	file := a.backup()
	dir := filepath.Join(a.data, "books", id)
	elsewhere := filepath.Join(t.TempDir(), "moved")
	must(t, os.Rename(dir, elsewhere))
	if err := os.Symlink(elsewhere, dir); err != nil {
		t.Skip(err)
	}
	ar, err := Open(ctx, file)
	must(t, err)
	defer ar.Close()
	if _, err := Plan(ctx, ar, a.data); err == nil {
		t.Error("planned over a link")
	}
}

// twoReplaced is a computer with two Books, each with an earlier replaced copy, and a file that replaces both
// and adds a third.
func twoReplaced(t *testing.T) (a *computer, file string, ids []string, old, new map[string]map[string]string, earlier map[string]map[string]string) {
	a, b := newComputer(t), newComputer(t)
	ids = []string{a.add("One"), a.add("Two")}
	b.restore(a.backup(), false)
	for _, id := range ids {
		b.edit(id, "Round 1")
	}
	a.restore(b.backup(), false) // replaced/ now has the first versions
	for _, id := range ids {
		b.edit(id, "Round 2")
	}
	third := b.add("Three")
	file = b.backup()
	old, new, earlier = map[string]map[string]string{}, map[string]map[string]string{}, map[string]map[string]string{}
	for _, id := range ids {
		old[id] = a.book(id)
		new[id] = b.book(id)
		earlier[id] = snapshot(t, filepath.Join(ReplacedDir(a.data), id), false)
		delete(earlier[id], dbName)
	}
	new[third] = b.book(third)
	return a, file, append(ids, third), old, new, earlier
}

func equal(x, y map[string]string) bool {
	if len(x) != len(y) {
		return false
	}
	for k, v := range x {
		if y[k] != v {
			return false
		}
	}
	return true
}

// whole checks that after Recover every Book is the old or the new one, and that nothing was lost.
func whole(t *testing.T, step string, data string, ids []string, old, new, earlier map[string]map[string]string) {
	t.Helper()
	c := &computer{t: t, data: data}
	for _, id := range ids {
		have := c.book(id)
		kept := snapshot(t, filepath.Join(ReplacedDir(data), id), false)
		delete(kept, dbName)
		switch {
		case old[id] == nil: // added by the restore
			if len(have) != 0 && !equal(have, new[id]) {
				t.Errorf("%s: added Book %s is a mix", step, id)
			}
		case equal(have, old[id]):
			if !equal(kept, earlier[id]) {
				t.Errorf("%s: Book %s is the old one, but its earlier replaced copy is gone", step, id)
			}
		case equal(have, new[id]):
			if !equal(kept, old[id]) {
				t.Errorf("%s: Book %s is new, but the old one is not in replaced/", step, id)
			}
		default:
			t.Errorf("%s: Book %s is neither the old nor the new one (%d files)", step, id, len(have))
		}
	}
	for _, dir := range []string{filepath.Join(data, "books"), ReplacedDir(data)} {
		entries, err := os.ReadDir(dir)
		must(t, err)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				t.Errorf("%s: %s is left in %s", step, e.Name(), dir)
			}
		}
	}
}

// A crash leaves the folder as it is at that moment: a copy of the folder, recovered, stands for it.
func TestEveryBreakLeavesEveryBookWhole(t *testing.T) {
	a, file, ids, old, new, earlier := twoReplaced(t)
	r := a.plan(file)
	var steps []string
	r.step = func(step string) {
		steps = append(steps, step)
		crashed := t.TempDir()
		must(t, os.CopyFS(crashed, os.DirFS(a.data)))
		if _, err := Recover(crashed); err != nil {
			t.Fatal(step, err)
		}
		whole(t, step, crashed, ids, old, new, earlier)
	}
	done, err := r.Apply(ctx)
	must(t, err)
	if len(done.Replaced) != 2 || len(done.Added) != 1 || len(steps) != 3*4 {
		t.Fatalf("done = %d replaced, %d added, steps %q", len(done.Replaced), len(done.Added), steps)
	}
	whole(t, "end", a.data, ids, old, new, earlier)
}

func TestRecoverV2JournalCommittingPhase(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Old")
	b.restore(a.backup(), false)
	b.edit(id, "New")
	file := b.backup()

	ar, err := Open(ctx, file)
	must(t, err)
	defer func() { _ = ar.Close() }()
	newDBDig := ar.manifest.Books[0].DBDigest

	// Case 1: DB did NOT commit -> Recover rolls back.
	books := filepath.Join(a.data, book.BooksDir)
	must(t, os.Rename(filepath.Join(books, id), filepath.Join(books, book.OutgoingPrefix+id)))
	must(t, os.Mkdir(filepath.Join(books, book.IncomingPrefix+id), 0o700))
	must(t, writeJournal(a.data, restoreJournal{
		Version: 2, Phase: "committing",
		Books: []journalBook{{ID: id, Prefix: book.OutgoingPrefix, HadDB: true, HadMedia: true, NewDBDigest: newDBDig}},
	}))
	if !Pending(a.data) {
		t.Fatal("expected pending journal")
	}
	done, err := Recover(a.data)
	must(t, err)
	if len(done) != 1 || !strings.Contains(done[0], "back as it was") {
		t.Fatalf("done = %v", done)
	}
	if a.title(id) != "Old" || Pending(a.data) {
		t.Fatalf("rollback failed: title=%q pending=%v", a.title(id), Pending(a.data))
	}

	// Case 2: DB DID commit -> Recover rolls forward.
	must(t, os.Rename(filepath.Join(books, id), filepath.Join(books, book.OutgoingPrefix+id)))
	must(t, os.Mkdir(filepath.Join(books, book.IncomingPrefix+id), 0o700))
	must(t, os.WriteFile(filepath.Join(books, book.IncomingPrefix+id, "publish.json"), []byte(`{"target":"https://new.example"}`), 0o600))
	dstDB, err := openReadOnlyDB(filepath.Join(a.data, dbName))
	must(t, err)
	must(t, dstDB.Close())
	rwDB := a.store()
	must(t, replaceBooksTx(ctx, rwDB.DB(), ar.db, []string{id}))
	must(t, rwDB.Close())
	must(t, writeJournal(a.data, restoreJournal{
		Version: 2, Phase: "committing",
		Books: []journalBook{{ID: id, Prefix: book.OutgoingPrefix, HadDB: true, HadMedia: true, NewDBDigest: newDBDig}},
	}))
	done, err = Recover(a.data)
	must(t, err)
	if len(done) != 1 || !strings.Contains(done[0], "had replaced it") {
		t.Fatalf("done = %v", done)
	}
	if a.title(id) != "New" || Pending(a.data) {
		t.Fatalf("roll-forward failed: title=%q pending=%v", a.title(id), Pending(a.data))
	}
	data, err := os.ReadFile(a.path(id, "publish.json"))
	must(t, err)
	if !strings.Contains(string(data), "new.example") {
		t.Fatalf("media not rolled forward: %s", data)
	}
}

// The moments inside the move to replaced/, and a break of Recover itself, leave states that are made by hand.
func TestRecoverFromEveryState(t *testing.T) {
	const id = "0123456789ab"
	states := map[string]struct {
		dirs map[string]string // folder below the data folder -> content of its book.json
		want map[string]string
	}{
		"moved aside": {
			map[string]string{"books/.outgoing-" + id: "old", "books/.incoming-" + id: "new", "replaced/" + id: "first"},
			map[string]string{"books/" + id: "old", "replaced/" + id: "first"},
		},
		"new one in place": {
			map[string]string{"books/.outgoing-" + id: "old", "books/" + id: "new", "replaced/" + id: "first"},
			map[string]string{"books/" + id: "new", "replaced/" + id: "old"},
		},
		"earlier copy set aside": {
			map[string]string{"books/.outgoing-" + id: "old", "books/" + id: "new", "replaced/.old-" + id: "first"},
			map[string]string{"books/" + id: "new", "replaced/" + id: "old"},
		},
		"both in replaced": {
			map[string]string{"books/" + id: "new", "replaced/" + id: "old", "replaced/.old-" + id: "first"},
			map[string]string{"books/" + id: "new", "replaced/" + id: "old"},
		},
		"recover broke after setting the earlier copy back": {
			map[string]string{"books/.outgoing-" + id: "old", "books/" + id: "new", "replaced/" + id: "first"},
			map[string]string{"books/" + id: "new", "replaced/" + id: "old"},
		},
		"first replacement ever": {
			map[string]string{"books/.outgoing-" + id: "old", "books/" + id: "new"},
			map[string]string{"books/" + id: "new", "replaced/" + id: "old"},
		},
		"unpacking": {
			map[string]string{"books/" + id: "old", "books/.incoming-" + id: "half"},
			map[string]string{"books/" + id: "old"},
		},
	}
	for name, s := range states {
		t.Run(name, func(t *testing.T) {
			data := t.TempDir()
			for dir, content := range s.dirs {
				p := filepath.Join(data, filepath.FromSlash(dir))
				must(t, os.MkdirAll(p, 0o700))
				must(t, os.WriteFile(filepath.Join(p, "book.json"), []byte(content), 0o600))
			}
			must(t, os.MkdirAll(filepath.Join(data, "books"), 0o700))
			if !Pending(data) {
				t.Error("not seen as pending")
			}
			if !book.HasBooks(data) && s.dirs["books/"+id] == "" {
				// HasBooks counts the Book that was moved aside.
				t.Error("HasBooks does not count it")
			}
			_, err := Recover(data)
			must(t, err)
			got := map[string]string{}
			for k, v := range snapshot(t, data, true) {
				got[strings.TrimSuffix(k, "/book.json")] = v
			}
			same(t, got, s.want, name)
			if Pending(data) {
				t.Error("still pending")
			}
		})
	}
}

func TestAFullDiskChangesNothing(t *testing.T) {
	a, file, _, _, _, _ := twoReplaced(t)
	before := snapshot(t, a.data, true)
	r := a.plan(file)
	r.free = func(string) (uint64, error) { return 1 << 20, nil }
	if _, err := r.Apply(ctx); err == nil || !strings.Contains(err.Error(), "free space") {
		t.Fatal(err)
	}
	r.free = func(string) (uint64, error) { return 0, errors.New("no answer") }
	if _, err := r.Apply(ctx); err == nil {
		t.Fatal("applied without knowing the free space")
	}
	same(t, snapshot(t, a.data, true), before, "after")
}

func TestAFailureWhileUnpackingChangesNothing(t *testing.T) {
	a, file, _, _, _, _ := twoReplaced(t)
	before := a.books()
	replaced := snapshot(t, ReplacedDir(a.data), true)
	r := a.plan(file)
	// The second Book cannot be written, as when the disk fills up meanwhile.
	r.step = func(step string) {
		if step == "unpacked "+r.Items[0].ID {
			must(t, os.WriteFile(filepath.Join(a.data, "books", book.IncomingPrefix+r.Items[1].ID), nil, 0o600))
		}
	}
	if _, err := r.Apply(ctx); err == nil {
		t.Fatal("applied")
	}
	must(t, os.RemoveAll(filepath.Join(a.data, "books", book.IncomingPrefix+r.Items[1].ID)))
	same(t, a.books(), before, "books")
	same(t, snapshot(t, ReplacedDir(a.data), true), replaced, "replaced")
}

func TestCtrlCBeforeCommitKeepsEveryBookWhole(t *testing.T) {
	a, file, ids, old, new, earlier := twoReplaced(t)
	for _, at := range []string{"unpacked ", "moved aside "} {
		cancel, stop := context.WithCancel(ctx)
		r := a.plan(file)
		r.step = func(step string) {
			if strings.HasPrefix(step, at) {
				stop()
			}
		}
		if _, err := r.Apply(cancel); !errors.Is(err, context.Canceled) {
			t.Fatal(at, err)
		}
		whole(t, at, a.data, ids, old, new, earlier)
		stop()
	}
}

func TestBooksOnAnotherDiskThatCannotMove(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("One")
	b.restore(a.backup(), false)
	b.edit(id, "Two")
	file := b.backup()
	must(t, os.RemoveAll(ReplacedDir(a.data)))
	must(t, os.WriteFile(ReplacedDir(a.data), []byte("in the way"), 0o600))
	before := a.books()
	if _, err := a.plan(file).Apply(ctx); err == nil {
		t.Fatal("applied")
	}
	same(t, a.books(), before, "books")
}

func TestReplacedIsNotListed(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("One")
	b.restore(a.backup(), false)
	b.edit(id, "Two")
	a.restore(b.backup(), false)
	if got := a.readManifest(id); got.Title != "Two" {
		t.Errorf("restored title = %q, want Two", got.Title)
	}
	res, err := Write(ctx, Options{DataDir: a.data, File: filepath.Join(t.TempDir(), "x.zip"), Now: now})
	must(t, err)
	if len(res.Titles) != 1 {
		t.Errorf("backed up %v", res.Titles)
	}
	must(t, os.RemoveAll(filepath.Join(a.data, "books")))
	must(t, os.RemoveAll(filepath.Join(a.data, dbName)))
	if book.HasBooks(a.data) {
		t.Error("replaced/ counts as Books")
	}
}

func TestWriteRefuses(t *testing.T) {
	a := newComputer(t)
	out := filepath.Join(t.TempDir(), "x.zip")
	if _, err := Write(ctx, Options{DataDir: a.data, File: out}); err == nil {
		t.Error("a Backup without Books")
	}
	id := a.add("One")
	must(t, os.WriteFile(out, []byte("mine"), 0o600))
	for name, o := range map[string]Options{
		"existing file":    {DataDir: a.data, File: out},
		"unknown Book":     {DataDir: a.data, File: out + ".new", Books: []string{"ffffffffffff"}},
		"inside the Books": {DataDir: a.data, File: filepath.Join(a.data, "books", id, "x.zip")},
		"no such folder":   {DataDir: a.data, File: filepath.Join(t.TempDir(), "no", "x.zip")},
	} {
		if _, err := Write(ctx, o); err == nil {
			t.Error(name, "was accepted")
		}
	}
	if data, _ := os.ReadFile(out); string(data) != "mine" {
		t.Error("the existing file changed")
	}

	// A file that appears while the Backup is written is not replaced either.
	late := filepath.Join(t.TempDir(), "late.zip")
	_, err := Write(ctx, Options{DataDir: a.data, File: late, written: func(string) { must(t, os.WriteFile(late, []byte("late"), 0o600)) }})
	if data, _ := os.ReadFile(late); err == nil || string(data) != "late" {
		t.Errorf("replaced a late file: %v", err)
	}

	// A file that reads back differently never gets its name.
	bad := filepath.Join(t.TempDir(), "bad.zip")
	_, err = Write(ctx, Options{DataDir: a.data, File: bad, written: func(p string) { must(t, os.Truncate(p, 100)) }})
	entries, _ := os.ReadDir(filepath.Dir(bad))
	if err == nil || len(entries) != 0 {
		t.Errorf("err = %v, left %v", err, entries)
	}

	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := Write(stopped, Options{DataDir: a.data, File: bad}); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestWriteRefusesUnmigratedLegacyBook(t *testing.T) {
	a := newComputer(t)
	a.write("abcdef012345", "book.json", `{"id":"abcdef012345","title":"Legacy"}`)
	_, err := Write(ctx, Options{DataDir: a.data, File: filepath.Join(t.TempDir(), "x.zip"), Now: now})
	if err == nil || !strings.Contains(err.Error(), "not been migrated") {
		t.Fatalf("err = %v, want migration error", err)
	}
}

func TestPlanFailsOnUnreadableOrBrokenStudioDB(t *testing.T) {
	a := newComputer(t)
	a.addTextOnly("Pure Text")
	zipPath := a.backup()
	ar, err := Open(ctx, zipPath)
	must(t, err)
	defer func() { _ = ar.Close() }()

	// Corrupt/missing books table must return an error rather than classifying as Add.
	brokenDir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(brokenDir, dbName), []byte("not a sqlite db"), 0o600))
	if _, err := Plan(ctx, ar, brokenDir); err == nil {
		t.Fatal("Plan succeeded on corrupt studio.db")
	}

	// Valid studio.db with cancelled context must return query error rather than Add.
	b := newComputer(t)
	b.addTextOnly("Other")
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := Plan(cancelled, ar, b.data); !errors.Is(err, context.Canceled) {
		t.Fatalf("Plan with cancelled ctx = %v, want context.Canceled", err)
	}

	// Non-regular studio.db (symlink) must fail.
	linkDir := t.TempDir()
	if err := os.Symlink(filepath.Join(b.data, dbName), filepath.Join(linkDir, dbName)); err == nil {
		if _, err := Plan(ctx, ar, linkDir); err == nil {
			t.Fatal("Plan succeeded on symlink studio.db")
		}
	}
}

func TestBackupSaysWhatItLeavesOut(t *testing.T) {
	a := newComputer(t)
	id := a.add("Good")
	a.write(id, "notes.txt", "mine")
	a.write(id, "chapters/legacy.json", "{}")
	must(t, os.WriteFile(filepath.Join(a.data, "books", "aaaaaaaaaaaa"), nil, 0o600))
	file := filepath.Join(t.TempDir(), "x.zip")
	res, err := Write(ctx, Options{DataDir: a.data, File: file})
	must(t, err)
	all := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"notes.txt", "chapters/legacy.json", "aaaaaaaaaaaa"} {
		if !strings.Contains(all, want) {
			t.Errorf("no warning about %s in %q", want, all)
		}
	}
	if !res.Incomplete || len(res.Titles) != 1 {
		t.Errorf("res = %+v", res)
	}
	// A link in a Book stops the backup: what it points to would be missing.
	if err := os.Symlink("publish.json", a.path(id, "link.json")); err != nil {
		t.Skip(err)
	}
	if _, err := Write(ctx, Options{DataDir: a.data, File: file + "3"}); !errors.Is(err, errLink) {
		t.Error(err)
	}
}
