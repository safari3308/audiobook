package publish

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
)

// What changes while the files are hashed is found before anything is sent.
func TestHashAndVerifyFindAMixedChapter(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{
		Title: "T", Author: "A", Language: "en", SourceFormat: "txt", SourceFileName: "t.txt",
		Chapters: []book.NewChapter{{Title: "C1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "text"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := m.Chapters[0].ID
	dir, _ := store.Dir(m.ID)
	recA := narrate.Record{Voice: "v", Language: "en", Speed: 1, TextHash: "h"}
	recB := narrate.Record{Voice: "w", Language: "en", Speed: 1, TextHash: "h"}
	write := func(rel, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkg := func() *Package {
		write("chapters/"+id+".json", "text")
		if err := narrate.SaveRecord(store.DB(), m.ID, id, recA, nil); err != nil {
			t.Fatal(err)
		}
		loaded, err := narrate.LoadRecord(store.DB(), m.ID, id)
		if err != nil || loaded == nil {
			t.Fatalf("LoadRecord: %v", err)
		}
		recBytes, err := json.Marshal(loaded)
		if err != nil {
			t.Fatal(err)
		}
		sha, _, _, err := hashFile(filepath.Join(dir, "chapters", id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		p := &Package{Manifest: library.Manifest{ID: m.ID}, books: store, dir: dir,
			paths: map[string]string{}, mtimes: map[string]int64{},
			audio: []audioSource{{chapterID: id, record: recBytes, text: sha}}}
		if _, err := p.add(dir, "chapters/"+id+".json"); err != nil {
			t.Fatal(err)
		}
		return p
	}
	verify := func(p *Package) error {
		if err := p.HashFiles(context.Background()); err != nil {
			return err
		}
		return p.Verify()
	}

	if err := verify(pkg()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(){
		"another narration": func() { _ = narrate.SaveRecord(store.DB(), m.ID, id, recB, nil) },
		"a narration going": func() { _ = narrate.DeleteRecord(store.DB(), m.ID, id) },
		"other text":        func() { write("chapters/"+id+".json", "else") },
		"other size":        func() { write("chapters/"+id+".json", "longer text") },
		"file gone":         func() { _ = os.Remove(filepath.Join(dir, "chapters", id+".json")) },
	} {
		p := pkg()
		change()
		if err := verify(p); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p := pkg()
	_ = p.HashFiles(context.Background())
	f := p.Files[0]
	if !p.unchanged(f) {
		t.Error("unchanged file")
	}
	write("chapters/"+id+".json", "else")
	if p.unchanged(f) || p.unchanged(library.File{Path: "gone"}) {
		t.Error("changed file")
	}
}

func TestVirtualChapterAndTiming(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{
		Title: "T", Author: "A", Language: "en", SourceFormat: "txt", SourceFileName: "t.txt",
		Chapters: []book.NewChapter{{Title: "C1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello world."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	timingJSON := []byte(`{"part":1,"durationSeconds":1,"sentences":[]}`)
	dir, _ := store.Dir(m.ID)
	if err := os.MkdirAll(filepath.Join(dir, "audio"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audio", cid+"-01.m4a"), []byte("m4a"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := narrate.Record{
		Voice: "v", Language: "en", Speed: 1.0, TextHash: "h",
		Parts: []narrate.PartInfo{{Index: 1, File: cid + "-01.m4a", DurationSeconds: 1, FirstSentence: "s0", LastSentence: "s0", Size: 3}},
	}
	if err := narrate.SaveRecord(store.DB(), m.ID, cid, rec, map[int][]byte{1: timingJSON}); err != nil {
		t.Fatal(err)
	}

	p := &Package{
		Manifest: library.Manifest{ID: m.ID}, books: store, dir: dir,
		paths: map[string]string{}, virtual: map[string]virtualRef{},
		mtimes: map[string]int64{}, stamps: map[string]string{},
	}
	ref := &library.ChapterRef{
		ID: cid,
		Parts: []library.PartRef{{
			Index: 1, Audio: "audio/" + cid + "-01.m4a", Timing: "timing/" + cid + "-01.json",
		}},
	}
	if err := p.addChapter(ref); err != nil {
		t.Fatalf("addChapter: %v", err)
	}
	d1 := p.Digest()
	p.stamps["timing/"+cid+"-01.json"] = "changed"
	if p.Digest() == d1 {
		t.Fatal("digest must follow virtual stamp")
	}
	if err := p.HashFiles(context.Background()); err != nil {
		t.Fatalf("HashFiles: %v", err)
	}
	if _, ok, err := p.ReadVirtual("chapters/" + cid + ".json"); !ok || err != nil {
		t.Fatalf("ReadVirtual chapter: ok=%v err=%v", ok, err)
	}
	if _, ok, _ := p.ReadVirtual("audio/" + cid + "-01.m4a"); ok {
		t.Fatal("audio must remain disk-backed")
	}
	for _, f := range p.Files {
		if !p.unchanged(f) {
			t.Fatalf("%s unexpectedly changed", f.Path)
		}
	}
	_ = narrate.DeleteRecord(store.DB(), m.ID, cid)
	if err := p.HashFiles(context.Background()); !errors.Is(err, ErrChanged) {
		t.Fatalf("removed timing: got %v, want ErrChanged", err)
	}
	if _, err := narrate.LoadTiming(store.DB(), m.ID, cid, 1); err != nil {
		t.Fatalf("LoadTiming missing: %v", err)
	}
	if _, err := p.addVirtual("timing/"+cid+"-01.json", virtualRef{chapterID: cid, timing: true, partIndex: 1}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addVirtual missing timing: %v", err)
	}
	if _, err := p.addVirtual("timing/"+cid+"-00.json", virtualRef{chapterID: cid, timing: true, partIndex: 0}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addVirtual index 0 must not fall back to chapter text: %v", err)
	}
	// Editing a virtual timing entry to same byte length refreshes Digest() in HashFiles.
	sameLenTiming := []byte(`{"part":1,"durationSeconds":2,"sentences":[]}`)
	if err := narrate.SaveRecord(store.DB(), m.ID, cid, rec, map[int][]byte{1: sameLenTiming}); err != nil {
		t.Fatal(err)
	}
	beforeHashDigest := p.Digest()
	if err := p.HashFiles(context.Background()); err != nil {
		t.Fatalf("HashFiles after same-len edit: %v", err)
	}
	if p.Digest() == beforeHashDigest {
		t.Fatal("HashFiles must refresh virtual stamp for same-size edits")
	}
	_ = narrate.DeleteRecord(store.DB(), m.ID, cid)
	if _, err := p.addVirtual("chapters/aaaaaaaaaaaa.json", virtualRef{chapterID: "aaaaaaaaaaaa"}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addVirtual missing chapter: %v", err)
	}
	if _, err := p.addVirtual("notes.txt", virtualRef{chapterID: cid}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addVirtual disallowed path: %v", err)
	}
	// Invalid part index (< 1) through addChapter returns ErrNotReady.
	badRef := &library.ChapterRef{
		ID:    cid,
		Parts: []library.PartRef{{Index: 0, Audio: "audio/" + cid + "-01.m4a", Timing: "timing/" + cid + "-00.json"}},
	}
	if err := p.addChapter(badRef); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addChapter index 0: %v", err)
	}
	// Missing timing through addChapter returns ErrNotReady.
	if err := p.addChapter(ref); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addChapter missing timing: %v", err)
	}
	// Missing audio through addChapter returns ErrNotReady.
	_ = os.Remove(filepath.Join(dir, "audio", cid+"-01.m4a"))
	if err := p.addChapter(ref); !errors.Is(err, ErrNotReady) {
		t.Fatalf("addChapter missing audio: %v", err)
	}
}

func TestReadAudioStates(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{
		Title: "T", Author: "A", Language: "en", SourceFormat: "txt", SourceFileName: "t.txt",
		Chapters: []book.NewChapter{{Title: "C1", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Hello world."}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID

	// Missing narration record.
	if a, err := readAudio(store, m.ID, cid); err != nil || a.rec != nil || a.current {
		t.Fatalf("missing: %+v err=%v", a, err)
	}

	writeRec := func(textHash string, parts []narrate.PartInfo) {
		t.Helper()
		rec := narrate.Record{Voice: "v", Language: "en", Speed: 1, TextHash: textHash, Parts: parts}
		if err := narrate.SaveRecord(store.DB(), m.ID, cid, rec, nil); err != nil {
			t.Fatal(err)
		}
	}

	// Empty parts.
	writeRec("any", nil)
	if a, err := readAudio(store, m.ID, cid); err != nil || a.rec != nil {
		t.Fatalf("empty parts: %+v err=%v", a, err)
	}

	// Matching hash.
	content, err := store.ChapterContent(m.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	parts := []narrate.PartInfo{{Index: 1, File: cid + "-01.m4a", DurationSeconds: 1, FirstSentence: "s0", LastSentence: "s0", Size: 10}}
	writeRec(book.TextHash(content.Paragraphs), parts)
	a, err := readAudio(store, m.ID, cid)
	if err != nil || a.rec == nil || !a.current || !a.recordUnchanged(store.DB(), m.ID) {
		t.Fatalf("matching: %+v err=%v", a, err)
	}

	// Stale hash.
	writeRec("old-hash", parts)
	a2, err := readAudio(store, m.ID, cid)
	if err != nil || a2.rec == nil || a2.current {
		t.Fatalf("stale: %+v err=%v", a2, err)
	}
	if a.recordUnchanged(store.DB(), m.ID) {
		t.Fatal("previous record should no longer match")
	}
}
