package book

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/studiodb"
)

func writeLegacyJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, filePerm); err != nil {
		t.Fatal(err)
	}
}

func writeLegacyRaw(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), filePerm); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacyFullBook(t *testing.T) {
	root := t.TempDir()
	booksDir := filepath.Join(root, BooksDir)
	bookID := "0123456789ab"
	c1 := "aaaaaaaaaaaa"
	c2 := "bbbbbbbbbbbb"
	bookDir := filepath.Join(booksDir, bookID)
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	m := Manifest{
		ID: bookID, Title: "Legacy Book", Author: "Author", Language: "en",
		SourceFormat: "epub", SourceFileName: "legacy.epub", Cover: "cover.jpg",
		Contributors: []Contributor{{Name: "Trans", Role: RoleTranslator}},
		Credits:      "Credits text", Voice: "vieneu:Harper", Speed: 1.1, VoiceName: "Harper",
		CreatedAt: now, UpdatedAt: now,
		Chapters: []ChapterMeta{
			{ID: c1, Title: "Chapter 1"},
			{ID: c2, Title: "Chapter 2", Excluded: true, TextOnly: true},
		},
	}
	ch1 := ChapterContent{ID: c1, Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s0", Text: "Hello world."}}}}}
	ch2 := ChapterContent{ID: c2, Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s1", Text: "Second chapter."}}}}}
	reindex(ch1.Paragraphs)
	reindex(ch2.Paragraphs)

	writeLegacyJSON(t, filepath.Join(bookDir, manifest), m)
	writeLegacyJSON(t, filepath.Join(bookDir, chapters, c1+".json"), ch1)
	writeLegacyJSON(t, filepath.Join(bookDir, chapters, c2+".json"), ch2)

	// History + edit session
	writeLegacyJSON(t, filepath.Join(bookDir, historyDir, c1, "000001.json"), Version{N: 1, Time: now, Title: "Old 1", Paragraphs: ch1.Paragraphs})
	writeLegacyJSON(t, filepath.Join(bookDir, historyDir, c1, changedFile), now)

	// Undo snapshots (bulk, reflow, cursor)
	writeLegacyJSON(t, filepath.Join(bookDir, undoDir, undoPlan), []undoEntry{{Chapter: c1, Created: []string{c2}}})
	writeLegacyJSON(t, filepath.Join(bookDir, undoDir, chapters, c1+".json"), ch1)
	writeLegacyJSON(t, filepath.Join(bookDir, undoDir, historyDir, c1, "000001.json"), Version{N: 1, Time: now, Title: "Old 1", Paragraphs: ch1.Paragraphs})
	writeLegacyJSON(t, filepath.Join(bookDir, reflowDir, reflowPlan), []reflowEntry{{Chapter: c1, Before: "b", After: "a"}})
	writeLegacyJSON(t, filepath.Join(bookDir, reflowDir, chapters, c1+".json"), ch1)
	writeLegacyJSON(t, filepath.Join(bookDir, cursorUndoDir, cursorUndoFile), cursorUndo{Chapter: c1, Created: c2, Head: "h", Tail: "t"})
	writeLegacyJSON(t, filepath.Join(bookDir, cursorUndoDir, cursorUndoFirst), ch1)
	writeLegacyJSON(t, filepath.Join(bookDir, cursorUndoDir, historyDir, "000001.json"), Version{N: 1, Time: now, Title: "Old 1", Paragraphs: ch1.Paragraphs})
	writeLegacyRaw(t, filepath.Join(bookDir, reflowPrevious, "plan.json"), "[]")

	// Valid narration record + timing, plus one invalid record that should be skipped.
	writeLegacyJSON(t, filepath.Join(bookDir, "audio", c1+".json"), legacyRecord{
		Voice: "vieneu:Harper", Language: "en", Speed: 1.1, TextHash: TextHash(ch1.Paragraphs), CreatedAt: now,
		Parts: []legacyPartInfo{{Index: 1, File: c1 + "-01.m4a", DurationSeconds: 12.5, FirstSentence: ch1.Paragraphs[0].Sentences[0].ID, LastSentence: ch1.Paragraphs[0].Sentences[0].ID, Size: 5}},
	})
	writeLegacyRaw(t, filepath.Join(bookDir, "timing", c1+"-01.json"), `{"part":1,"durationSeconds":12.5,"sentences":[]}`)
	writeLegacyRaw(t, filepath.Join(bookDir, "audio", c2+".json"), `{"parts":[{"file":"../../evil"}]}`)

	// Preserved binary/runtime files
	writeLegacyRaw(t, filepath.Join(bookDir, "cover.jpg"), "cover-bytes")
	writeLegacyRaw(t, filepath.Join(bookDir, "audio", c1+"-01.m4a"), "audio")
	writeLegacyRaw(t, filepath.Join(bookDir, "cache", "tts", c1, "k.wav"), "wav")
	writeLegacyRaw(t, filepath.Join(bookDir, "publish.json"), `{"target":"https://books.example"}`)

	db, err := studiodb.Open(filepath.Join(root, "studio.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store, err := NewStoreWithDB(booksDir, db)
	if err != nil {
		t.Fatal(err)
	}
	// Close on NewStoreWithDB must NOT close caller-owned DB.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	n, err := store.MigrateLegacy(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("MigrateLegacy = (%d, %v), want (1, nil)", n, err)
	}

	// Verify book, chapters, stats, history, undo snapshots, narration record & timing.
	got, err := store.Get(bookID)
	if err != nil || got.Title != "Legacy Book" || len(got.Chapters) != 2 || got.Voice != "vieneu:Harper" {
		t.Fatalf("Get = (%+v, %v)", got, err)
	}
	beforeReads := store.ChapterContentReads()
	stats, err := store.Stats(bookID)
	if err != nil || len(stats) != 2 || stats[0].Paragraphs != 1 || store.ChapterContentReads() != beforeReads {
		t.Fatalf("Stats = (%+v, %v), reads delta = %d", stats, err, store.ChapterContentReads()-beforeReads)
	}
	vers, err := store.Versions(bookID, c1)
	if err != nil || len(vers) != 1 || vers[0].Title != "Old 1" {
		t.Fatalf("Versions = (%+v, %v)", vers, err)
	}
	if !store.HasUndo(bookID) || !store.HasReflowUndo(bookID) || !hasUndoSnapshot(db, bookID, undoKindCursorSplit) {
		t.Fatal("expected all 3 undo snapshots migrated")
	}
	var recCount, partCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM narration_records WHERE book_id = ?`, bookID).Scan(&recCount); err != nil || recCount != 1 {
		t.Fatalf("narration_records = %d, err=%v", recCount, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM narration_parts WHERE book_id = ?`, bookID).Scan(&partCount); err != nil || partCount != 1 {
		t.Fatalf("narration_parts = %d, err=%v", partCount, err)
	}

	// Legacy JSON files/folders must be gone.
	for _, gone := range []string{
		manifest, chapters, historyDir, undoDir, cursorUndoDir, reflowDir, reflowPrevious, "timing",
		filepath.Join("audio", c1+".json"), filepath.Join("audio", c2+".json"),
	} {
		if _, err := os.Stat(filepath.Join(bookDir, gone)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s should be removed after migration, err=%v", gone, err)
		}
	}
	// Binary media and publish.json must remain intact.
	for rel, want := range map[string]string{
		"cover.jpg":                                "cover-bytes",
		filepath.Join("audio", c1+"-01.m4a"):       "audio",
		filepath.Join("cache", "tts", c1, "k.wav"): "wav",
		"publish.json":                             `{"target":"https://books.example"}`,
	} {
		data, err := os.ReadFile(filepath.Join(bookDir, rel))
		if err != nil || string(data) != want {
			t.Errorf("%s = (%q, %v), want %q", rel, data, err, want)
		}
	}

	// Re-running migration is a no-op.
	if n, err := store.MigrateLegacy(context.Background()); err != nil || n != 0 {
		t.Fatalf("second MigrateLegacy = (%d, %v), want (0, nil)", n, err)
	}
}

func TestMigrateLegacyIdempotentAfterCrashAndRejectsCorrupt(t *testing.T) {
	root := t.TempDir()
	booksDir := filepath.Join(root, BooksDir)
	s, err := NewStore(booksDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	// Simulate crash after DB commit, before legacy JSON cleanup.
	m := mustCreate(t, s)
	bookDir := filepath.Join(booksDir, m.ID)
	staleManifest := m
	staleManifest.Title = "Old Title Before Edit"
	writeLegacyJSON(t, filepath.Join(bookDir, manifest), staleManifest)
	writeLegacyRaw(t, filepath.Join(bookDir, "audio", m.Chapters[0].ID+".json"), "{}")

	n, err := s.MigrateLegacy(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("crash-recovery MigrateLegacy = (%d, %v), want (0, nil)", n, err)
	}
	got, err := s.Get(m.ID)
	if err != nil || got.Title != m.Title {
		t.Fatalf("crash recovery overwrote newer DB title: got %q, want %q", got.Title, m.Title)
	}
	if _, err := os.Stat(filepath.Join(bookDir, manifest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("leftover book.json should be cleaned up after crash recovery")
	}

	// Corrupt legacy book must fail without removing its files.
	badID := "deadbeef0001"
	badDir := filepath.Join(booksDir, badID)
	writeLegacyRaw(t, filepath.Join(badDir, manifest), "{broken")
	if _, err := s.MigrateLegacy(context.Background()); err == nil {
		t.Fatal("expected error for corrupt book.json")
	}
	if _, err := os.Stat(filepath.Join(badDir, manifest)); err != nil {
		t.Fatal("corrupt book.json must NOT be deleted on failed migration")
	}

	// Cancelled context stops cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.MigrateLegacy(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled ctx err = %v", err)
	}
}

func TestNewStoreWithDBValidation(t *testing.T) {
	if _, err := NewStoreWithDB(t.TempDir(), nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil db err = %v, want ErrInvalid", err)
	}
}

func TestMigrateLegacyTranslatesReflowAudioHash(t *testing.T) {
	root := t.TempDir()
	booksDir := filepath.Join(root, BooksDir)
	bookID := "0123456789ab"
	cMatch := "aaaaaaaaaaaa"
	cMismatch := "bbbbbbbbbbbb"
	bookDir := filepath.Join(booksDir, bookID)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	beforeMatch := ChapterContent{ID: cMatch, Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s0", Text: "One. Two."}}}}}
	afterMatch := ChapterContent{ID: cMatch, Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s0", Text: "One."}}}, {Kind: KindText, Sentences: []Sentence{{ID: "s1", Text: "Two."}}}}}
	beforeMismatch := ChapterContent{ID: cMismatch, Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s0", Text: "Three. Four."}}}}}
	afterMismatch := ChapterContent{ID: cMismatch, Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s0", Text: "Three."}}}, {Kind: KindText, Sentences: []Sentence{{ID: "s1", Text: "Four."}}}}}
	for _, c := range []*ChapterContent{&beforeMatch, &afterMatch, &beforeMismatch, &afterMismatch} {
		reindex(c.Paragraphs)
	}

	m := Manifest{
		ID: bookID, Title: "Reflow Legacy", Language: "en", CreatedAt: now, UpdatedAt: now,
		Chapters: []ChapterMeta{{ID: cMatch, Title: "Ch 1"}, {ID: cMismatch, Title: "Ch 2"}},
	}
	writeLegacyJSON(t, filepath.Join(bookDir, manifest), m)
	writeLegacyJSON(t, filepath.Join(bookDir, chapters, cMatch+".json"), afterMatch)
	writeLegacyJSON(t, filepath.Join(bookDir, chapters, cMismatch+".json"), afterMismatch)

	writeRec := func(cid string, content ChapterContent) string {
		rec := legacyRecord{
			Voice: "v", Language: "en", Speed: 1.0, TextHash: TextHash(content.Paragraphs), CreatedAt: now,
			Parts: []legacyPartInfo{{Index: 1, File: cid + "-01.m4a", DurationSeconds: 1, FirstSentence: "s0", LastSentence: "s0", Size: 10}},
		}
		p := filepath.Join(bookDir, "audio", cid+".json")
		writeLegacyJSON(t, p, rec)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:])
	}
	matchRawHash := writeRec(cMatch, afterMatch)
	_ = writeRec(cMismatch, afterMismatch)

	// cMatch has the exact raw SHA-256 of its current audio/<cid>.json (so UndoReflow MUST restore it).
	// cMismatch has a stale hash (so UndoReflow MUST skip it).
	writeLegacyJSON(t, filepath.Join(bookDir, reflowDir, reflowPlan), []reflowEntry{
		{Chapter: cMatch, Before: hashText(beforeMatch), After: hashText(afterMatch), Audio: matchRawHash},
		{Chapter: cMismatch, Before: hashText(beforeMismatch), After: hashText(afterMismatch), Audio: "different-hash"},
	})
	writeLegacyJSON(t, filepath.Join(bookDir, reflowDir, chapters, cMatch+".json"), beforeMatch)
	writeLegacyJSON(t, filepath.Join(bookDir, reflowDir, chapters, cMismatch+".json"), beforeMismatch)

	s, err := NewStore(booksDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if n, err := s.MigrateLegacy(context.Background()); err != nil || n != 1 {
		t.Fatalf("MigrateLegacy = (%d, %v), want (1, nil)", n, err)
	}

	restored, skipped, err := s.UndoReflow(bookID)
	if err != nil || restored != 1 || skipped != 1 {
		t.Fatalf("UndoReflow = (%d, %d, %v), want (1, 1, nil)", restored, skipped, err)
	}
	gotMatch, err := s.ChapterContent(bookID, cMatch)
	if err != nil || hashText(gotMatch) != hashText(beforeMatch) {
		t.Fatalf("matched chapter was not restored: err=%v", err)
	}
	gotMismatch, err := s.ChapterContent(bookID, cMismatch)
	if err != nil || hashText(gotMismatch) != hashText(afterMismatch) {
		t.Fatalf("mismatched chapter should have been skipped: err=%v", err)
	}
}
