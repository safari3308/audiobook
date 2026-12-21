package narrate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
)

func narratedBook(t *testing.T) (*book.Store, book.Manifest, *Manager, string) {
	t.Helper()
	store, bk := newBook(t)
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	dir, _ := store.Dir(bk.ID)
	return store, bk, m, dir
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// runPaused starts a job that blocks in the TTS service and returns once it is running.
func runPaused(t *testing.T, store *book.Store, bk book.Manifest) (*Manager, *fakeSynth) {
	t.Helper()
	syn := &fakeSynth{gate: make(chan struct{})}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	return m, syn
}

func TestChunksAreCachedPerChapterAndPrunedOnFinish(t *testing.T) {
	store, bk, m, dir := narratedBook(t)
	c1 := bk.Chapters[0].ID
	entries, _ := os.ReadDir(filepath.Join(dir, "cache", "tts"))
	for _, e := range entries {
		if !e.IsDir() {
			t.Fatalf("flat cache file written: %s", e.Name())
		}
	}
	if n := countFiles(t, filepath.Join(dir, "cache", "tts", c1)); n != 3 { // heading, two paragraphs
		t.Fatalf("chapter 1 holds %d chunks", n)
	}
	// A new voice narrates chapter 1 again; the old voice's chunks are dropped when it finishes.
	if _, err := m.SetVoice(bk.ID, "Mai Anh", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(bk.ID, []string{c1}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	if n := countFiles(t, filepath.Join(dir, "cache", "tts", c1)); n != 3 {
		t.Fatalf("after the new voice: %d chunks, want only the new run's 3", n)
	}
	_ = store
}

func TestFlatCacheStillReadButNothingIsWrittenFlat(t *testing.T) {
	store, bk := newBook(t)
	dir, _ := store.Dir(bk.ID)
	content, _ := store.ChapterContent(bk.ID, bk.Chapters[1].ID)
	chunks := ChunkChapter(content.Paragraphs)
	for _, c := range chunks {
		key := chunkKey(c.Text, "vi", "Hải Đăng", 1)
		w := wavBytes(24000, time.Duration(utf8.RuneCountInString(c.Text))*50*time.Millisecond)
		if err := writeFileAtomic(legacyCachePath(dir, key), w); err != nil {
			t.Fatal(err)
		}
	}
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, []string{bk.Chapters[1].ID}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	if syn.calls.Load() != 0 {
		t.Fatalf("the flat cache was ignored: %d calls", syn.calls.Load())
	}
	if _, err := os.Stat(chapterCacheDir(dir, bk.Chapters[1].ID)); !os.IsNotExist(err) {
		t.Fatal("a flat hit must not be copied into the chapter folder")
	}
}

func TestStorageAndClearCacheKeepsAudio(t *testing.T) {
	_, bk, m, dir := narratedBook(t)
	st, err := m.Storage(bk.ID)
	if err != nil || st.AudioChapters != 2 || st.AudioBytes <= 0 || st.CacheBytes <= 0 || !st.Chapters[bk.Chapters[0].ID].HasAudio || st.Chapters[bk.Chapters[0].ID].CacheBytes <= 0 {
		t.Fatalf("%+v %v", st, err)
	}
	c, err := m.ClearCache(bk.ID)
	if err != nil || c.Bytes != st.CacheBytes {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cache", "tts")); !os.IsNotExist(err) {
		t.Fatal("cache must be gone")
	}
	states, _ := m.Chapters(bk.ID)
	if states[0].State != StateReady || states[1].State != StateReady {
		t.Fatalf("narrated audio must stay: %+v", states)
	}
}

func TestClearAudioWholeBook(t *testing.T) {
	_, bk, m, dir := narratedBook(t)
	// Foreign files and folders inside audio/ and timing/ other than regular files are left alone.
	if err := os.MkdirAll(filepath.Join(dir, "audio", "keepdir"), 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := m.ClearAudio(bk.ID)
	if err != nil || c.Chapters != 2 || c.Bytes <= 0 {
		t.Fatalf("%+v %v", c, err)
	}
	if n := countFiles(t, filepath.Join(dir, "audio")) + countFiles(t, filepath.Join(dir, "timing")) + countFiles(t, filepath.Join(dir, "cache")); n != 0 {
		t.Fatalf("%d files left", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "audio", "keepdir")); err != nil {
		t.Fatal("folders are not touched")
	}
	if j := m.Job(bk.ID); j != nil {
		t.Fatalf("job must be dropped: %+v", j)
	}
	states, _ := m.Chapters(bk.ID)
	if states[0].State != StateNone || states[1].State != StateNone {
		t.Fatalf("%+v", states)
	}
	if _, err := m.ClearAudio("aaaaaaaaaaaa"); !errors.Is(err, book.ErrNotFound) {
		t.Fatalf("unknown book = %v", err)
	}
}

func TestClearChapterAudioOnlyThatChapter(t *testing.T) {
	store, bk, m, dir := narratedBook(t)
	c1, c2 := bk.Chapters[0].ID, bk.Chapters[1].ID
	// A flat chunk of the old layout that chapter 1's text gives under the current voice.
	content, _ := store.ChapterContent(bk.ID, c1)
	first := ChunkChapter(content.Paragraphs)[0]
	legacy := legacyCachePath(dir, chunkKey(first.Text, "vi", "Hải Đăng", 1))
	_ = writeFileAtomic(legacy, []byte("old"))
	other := legacyCachePath(dir, "feedface")
	_ = writeFileAtomic(other, []byte("x"))

	c, err := m.ClearChapterAudio(bk.ID, c1)
	if err != nil || c.Chapters != 1 || c.Bytes <= 0 {
		t.Fatalf("%+v %v", c, err)
	}
	states, _ := m.Chapters(bk.ID)
	if states[0].State != StateNone || states[1].State != StateReady {
		t.Fatalf("%+v", states)
	}
	for _, p := range []string{legacy, chapterCacheDir(dir, c1), filepath.Join(dir, "audio", c1+"-01.m4a"), filepath.Join(dir, "timing", c1+"-01.json")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should be gone", p)
		}
	}
	for _, p := range []string{other, chapterCacheDir(dir, c2), filepath.Join(dir, "audio", c2+"-01.m4a")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s should stay: %v", p, err)
		}
	}
	for _, bad := range []string{"../../etc", "short", "AAAAAAAAAAAA", ""} {
		if _, err := m.ClearChapterAudio(bk.ID, bad); !errors.Is(err, book.ErrNotFound) {
			t.Errorf("%q = %v", bad, err)
		}
	}
	if _, err := m.ClearChapterAudio(bk.ID, "aaaaaaaaaaaa"); !errors.Is(err, book.ErrNotFound) {
		t.Fatalf("unknown chapter = %v", err)
	}
}

func TestClearCleansChunksLeftByAPausedJob(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	dir, _ := store.Dir(bk.ID)
	// A chapter interrupted half way leaves chunk files and no record.
	cid := bk.Chapters[0].ID
	_ = writeFileAtomic(cachePath(dir, cid, "abc"), []byte("partial"))
	st, _ := m.Storage(bk.ID)
	if st.Chapters[cid].CacheBytes == 0 || st.Chapters[cid].HasAudio {
		t.Fatalf("%+v", st.Chapters[cid])
	}
	if _, err := m.ClearChapterAudio(bk.ID, cid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(chapterCacheDir(dir, cid)); !os.IsNotExist(err) {
		t.Fatal("chunk files must be gone")
	}
}

func TestClearAndVoiceAreRefusedWhileAJobRuns(t *testing.T) {
	store, bk := newBook(t)
	m, syn := runPaused(t, store, bk)
	defer func() { close(syn.gate); m.Wait() }()
	if !m.Running(bk.ID) {
		t.Fatal("job must be running")
	}
	for name, err := range map[string]error{
		"audio":   second(m.ClearAudio(bk.ID)),
		"chapter": second(m.ClearChapterAudio(bk.ID, bk.Chapters[0].ID)),
		"cache":   second(m.ClearCache(bk.ID)),
		"voice":   second(m.SetVoice(bk.ID, "Mai Anh", 1)),
	} {
		if !errors.Is(err, ErrBusy) {
			t.Errorf("%s = %v, want ErrBusy", name, err)
		}
	}
	// While it is being paused the goroutine still runs, so the refusal holds.
	m.Cancel()
	if err := second(m.ClearCache(bk.ID)); !errors.Is(err, ErrBusy) && m.Running(bk.ID) {
		t.Fatalf("clear while pausing = %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestSetVoiceMarksAPausedJob(t *testing.T) {
	store, bk := newBook(t)
	m, syn := runPaused(t, store, bk)
	m.Cancel()
	m.Wait()
	_ = syn
	if j := m.Job(bk.ID); j.State != JobCancelled || j.VoiceChanged {
		t.Fatalf("%+v", j)
	}
	// Saving the same voice and speed changes nothing.
	if _, err := m.SetVoice(bk.ID, "Hải Đăng", 1); err != nil || m.Job(bk.ID).VoiceChanged {
		t.Fatalf("same voice: %v %+v", err, m.Job(bk.ID))
	}
	if _, err := m.SetVoice(bk.ID, "Hải Đăng", 1.25); err != nil || !m.Job(bk.ID).VoiceChanged {
		t.Fatalf("new speed must mark the job: %v %+v", err, m.Job(bk.ID))
	}
	if _, err := m.SetVoice(bk.ID, "x", 9); !errors.Is(err, book.ErrInvalid) {
		t.Fatalf("bad speed = %v", err)
	}
	if _, err := m.SetVoice("aaaaaaaaaaaa", "x", 1); !errors.Is(err, book.ErrNotFound) {
		t.Fatalf("unknown book = %v", err)
	}
}
