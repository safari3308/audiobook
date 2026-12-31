package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// dated are the copies of a Book in replaced/ that no restore removes.
func (c *computer) dated(id string) []string {
	c.t.Helper()
	found, err := filepath.Glob(filepath.Join(ReplacedDir(c.data), id+"-*"))
	must(c.t, err)
	return found
}

func TestACopyThatWasInNoBackupOutlivesLaterRestores(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Shared")
	b.restore(a.backup(), false)

	b.edit(id, "Only on B")
	only := b.book(id)
	a.edit(id, "Second")
	b.restore(a.backup(), true)
	first := b.dated(id)
	if len(first) != 1 {
		t.Fatalf("dated copies = %v", first)
	}
	// Two more rounds: the ordinary copy is replaced each time, the dated one stays.
	for _, title := range []string{"Third", "Fourth"} {
		a.edit(id, title)
		b.restore(a.backup(), true)
	}
	// Dated copy keeps old media plus old studio.db.
	gotMedia := snapshot(t, first[0], false)
	delete(gotMedia, dbName)
	same(t, gotMedia, only, "the copy that was in no Backup")
	if got := b.dbTitle(first[0]); got != "Only on B" {
		t.Errorf("dated db title = %q, want Only on B", got)
	}
	if got := b.dbTitle(filepath.Join(ReplacedDir(b.data), id)); got != "Third" || len(b.dated(id)) != 1 {
		t.Errorf("latest = %q, dated = %v", got, b.dated(id))
	}

	// Two changed copies in the same second get two names.
	for _, title := range []string{"Again", "And again"} {
		b.edit(id, title+" on B")
		a.edit(id, title)
		file := a.backup()
		r := b.plan(file)
		r.now = func() time.Time { return tick }
		r.Items[0].Take = true
		done, err := r.Apply(ctx)
		must(t, err)
		if !done.Replaced[0].Unsaved || done.Replaced[0].Kept == "" {
			t.Fatalf("replaced = %+v", done.Replaced[0])
		}
	}
	if len(b.dated(id)) != 3 {
		t.Errorf("dated = %v", b.dated(id))
	}
}

func TestAnInterruptedRestoreKeepsAnUnsavedCopyForGood(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Shared")
	b.restore(a.backup(), false)
	b.edit(id, "Only on B")
	only := b.book(id)
	a.edit(id, "Second")
	r := b.plan(a.backup())
	r.Items[0].Take = true
	stop := errors.New("stop")
	r.step = func(s string) {
		if s == "placed "+id {
			panic(stop)
		}
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = r.Apply(ctx)
	}()
	if !Pending(b.data) {
		t.Fatal("nothing to recover")
	}
	done, err := Recover(b.data)
	must(t, err)
	kept := b.dated(id)
	if len(kept) != 1 || len(done) != 1 || !strings.Contains(done[0], kept[0]) {
		t.Fatalf("kept = %v, done = %v", kept, done)
	}
	gotMedia := snapshot(t, kept[0], false)
	delete(gotMedia, dbName)
	same(t, gotMedia, only, "the copy")
	if got := b.dbTitle(kept[0]); got != "Only on B" {
		t.Errorf("kept db title = %q, want Only on B", got)
	}
}

func TestAKeptBookLeavesTheStateAsItWas(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Shared")
	b.restore(a.backup(), false)
	b.edit(id, "Only on B")
	a.edit(id, "Second")
	before := readState(b.data)
	for range 2 {
		b.restore(a.backup(), false)
	}
	after := readState(b.data)
	if !after.LastAt.Equal(before.LastAt) || after.Books[id].Digest != before.Books[id].Digest {
		t.Errorf("state changed with nothing written: %+v, was %+v", after, before)
	}
}

func TestARestoreThatStopsBeforeTheFirstBookNotesNothing(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	a.add("One")
	a.add("Two")
	r := b.plan(a.backup())
	stopped, cancel := context.WithCancel(context.Background())
	r.step = func(s string) {
		if strings.HasPrefix(s, "unpacked ") {
			cancel()
		}
	}
	if _, err := r.Apply(stopped); err == nil {
		t.Fatal("not stopped")
	}
	if _, err := os.Stat(filepath.Join(b.data, stateName)); !os.IsNotExist(err) {
		t.Error("a state was written:", err)
	}
}

func TestAFileFromTheFutureCountsAsNow(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Shared")
	file := a.backup(func(o *Options) { o.Now = func() time.Time { return tick.Add(24 * time.Hour) } })
	b.restore(file, false)
	if got := readState(b.data).LastAt; !got.Equal(tick) {
		t.Errorf("last = %v, want %v", got, tick)
	}
	// A file made now, on a computer with a right clock, does not count as older.
	b.edit(id, "On B")
	c := b.backup()
	a.restore(c, false)
	if readState(a.data).LastAt.IsZero() {
		t.Error("nothing noted")
	}
}

func TestAReplacedBookWhoseOldCopyCannotMoveIsStillNoted(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Shared")
	b.restore(a.backup(), false)
	a.edit(id, "Second")
	r := b.plan(a.backup())
	replaced := ReplacedDir(b.data)
	r.step = func(s string) {
		if s == "placed "+id {
			// A file where the folder has to be makes the last move fail.
			must(t, os.RemoveAll(replaced))
			must(t, os.WriteFile(replaced, nil, 0o600))
		}
	}
	done, err := r.Apply(ctx)
	if err == nil || len(done.Replaced) != 1 || !strings.Contains(done.Replaced[0].Kept, ".outgoing-"+id) {
		t.Fatalf("done = %+v, %v", done, err)
	}
	must(t, os.Remove(replaced))
	_, err = Recover(b.data)
	must(t, err)
	if got := b.plan(a.backup()).Items[0].Action; got != Same {
		t.Errorf("action = %v, the restore was not noted", got)
	}
}

func TestABookThatLiesAboutItsSizeIsCutOff(t *testing.T) {
	a := newComputer(t)
	id := a.add("Whole")
	opened, err := Open(ctx, a.backup())
	must(t, err)
	defer func() { _ = opened.Close() }()
	fl := opened.manifest.Books[0].Files[0]
	// The header of the entry allows more than the list says, so only the limit of the copy stops it.
	fl.Size = 1
	n := &counter{}
	err = opened.copy(ctx, n, id, fl)
	if err == nil || n.n > 2 {
		t.Errorf("wrote %d bytes, %v", n.n, err)
	}
}

type counter struct{ n int }

func (c *counter) Write(p []byte) (int, error) { c.n += len(p); return len(p), nil }

var _ io.Writer = (*counter)(nil)

func TestTheListSaysWhatBecomesOfTheChunkCache(t *testing.T) {
	a, b := newComputer(t), newComputer(t)
	id := a.add("Shared")
	plain := a.backup()
	b.restore(plain, false)
	b.write(id, "cache/tts/x/y.wav", "cached")
	if got := b.plan(plain).Items[0].Label(); strings.Contains(got, "Chunk cache") {
		t.Errorf("same, without a cache in the file: %q", got)
	}
	withCache := a.backup(func(o *Options) { o.WithCache = true })
	if got := b.plan(withCache).Items[0].Label(); !strings.Contains(got, "cache in the file is not used") {
		t.Errorf("same: %q", got)
	}
	a.edit(id, "Second")
	if got := b.plan(a.backup()).Items[0].Label(); !strings.Contains(got, "drops the Chunk cache here") {
		t.Errorf("replace: %q", got)
	}
	both := a.backup(func(o *Options) { o.WithCache = true })
	if got := b.plan(both).Items[0].Label(); !strings.Contains(got, "puts the Chunk cache of the file") {
		t.Errorf("replace with cache: %q", got)
	}
	b.edit(id, "On B")
	if got := b.plan(a.backup()).Items[0].Label(); !strings.HasPrefix(got, "ask: ") || !strings.Contains(got, "drops the Chunk cache here") {
		t.Errorf("ask: %q", got)
	}
}

// bookFile puts content in the crafted Book as rel, in place of the file it has of that name.
func bookFile(rel, content string) func(*manifest, *[]entry) {
	if rel != bookJSON {
		return with(rel, content)
	}
	return func(m *manifest, entries *[]entry) {
		b := &m.Books[0]
		b.Files[0] = file{Path: rel, Size: int64(len(content)), SHA256: sum(content)}
		b.Digest = digest(b.Files)
		(*entries)[0].content = content
	}
}

func TestABookNamingSomethingElsewhereIsRefused(t *testing.T) {
	cid := "aaaaaaaaaaaa"
	head := `{"id":"` + bid + `","title":"Crafted",`
	cases := map[string]struct{ rel, content string }{
		"cover":         {bookJSON, head + `"cover":"../../backup-state.json"}`},
		"cover, other":  {bookJSON, head + `"cover":"book.json"}`},
		"chapter":       {bookJSON, head + `"chapters":[{"id":"../../x"}]}`},
		"chapter twice": {bookJSON, head + `"chapters":[{"id":"` + cid + `"},{"id":"` + cid + `"}]}`},
		"chapter file":  {"chapters/" + cid + ".json", `{"id":"../../x"}`},
		"undo":          {"undo/plan.json", `[{"chapter":"../../x"}]`},
		"undo created":  {"undo/plan.json", `[{"chapter":"` + cid + `","created":["../x"]}]`},
		"undo split":    {"undo-split/plan.json", `{"chapter":"` + cid + `","created":"../x"}`},
		"reflow":        {"reflow/plan.json", `[{"chapter":"../x"}]`},
		"older reflow":  {"reflow.previous/plan.json", `[{"chapter":""}]`},
		"audio part":    {"audio/" + cid + ".json", `{"parts":[{"file":"../../../../secret"}]}`},
		"another part":  {"audio/" + cid + ".json", `{"parts":[{"file":"` + cid + `-x.m4a"}]}`},
		"snapshot name": {"undo/chapters/" + cid + ".json", `{"id":"../x"}`},
		"split text":    {"undo-split/chapter.json", `{"id":"../x"}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			a, err := Open(ctx, craft(t, bookFile(c.rel, c.content)))
			if err == nil {
				_ = a.Close()
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), "refused") && !strings.Contains(err.Error(), "book.json") {
				t.Fatalf("refused for another reason: %v", err)
			}
		})
	}
}

func TestABackupNeverHoldsABookThatRestoreWouldRefuse(t *testing.T) {
	a := newComputer(t)
	a.add("Whole")
	bad := a.add("Crafted")
	s := a.store()
	_, err := s.DB().Exec(`UPDATE narration_parts SET file = '../../x.m4a' WHERE book_id = ?`, bad)
	must(t, err)
	must(t, s.Close())
	res, err := Write(ctx, Options{DataDir: a.data, File: filepath.Join(t.TempDir(), "b.zip"), Now: now})
	must(t, err)
	if !res.Incomplete || !slices.Equal(res.Titles, []string{"Whole"}) {
		t.Errorf("result = %+v, %s left out expected", res, bad)
	}
}

func TestValidateUndoPayloadRefusesBadIDs(t *testing.T) {
	cases := []struct {
		kind, payload string
		wantErr       bool
	}{
		{"bulk_split", `{"entries":[{"chapter":"aaaaaaaaaaaa","created":["bbbbbbbbbbbb"]}]}`, false},
		{"bulk_split", `{"entries":[{"chapter":"../bad","created":[]}]}`, true},
		{"bulk_split", `{"entries":[{"chapter":"aaaaaaaaaaaa","created":["../bad"]}]}`, true},
		{"reflow", `{"entries":[{"chapter":"aaaaaaaaaaaa"}]}`, false},
		{"reflow", `{"entries":[{"chapter":"../bad"}]}`, true},
		{"cursor_split", `{"undo":{"chapter":"aaaaaaaaaaaa","created":"bbbbbbbbbbbb"}}`, false},
		{"cursor_split", `{"undo":{"chapter":"aaaaaaaaaaaa","created":"../bad"}}`, true},
	}
	for _, tc := range cases {
		err := validateUndoPayload(tc.kind, tc.payload)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s %s: err=%v, wantErr=%v", tc.kind, tc.payload, err, tc.wantErr)
		}
	}
}

// Undo, reflow and Versions in legacy v1 format pass the check and restore into studio.db.
func TestABookWithUndoAndReflowIsAccepted(t *testing.T) {
	const v1ID = "112233445566"
	v1File := createLegacyV1Archive(t, v1ID, "Legacy Edited", false)
	b := newComputer(t)
	got := b.restore(v1File, true)
	if got[v1ID] != Add {
		t.Fatalf("action = %v, want Add", got[v1ID])
	}
	if b.title(v1ID) != "Legacy Edited" {
		t.Fatalf("title = %q, want Legacy Edited", b.title(v1ID))
	}
}
