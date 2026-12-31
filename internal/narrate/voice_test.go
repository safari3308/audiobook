package narrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func setVoice(t *testing.T, m *Manager, id, voice string) {
	t.Helper()
	if _, err := m.SetVoice(id, voice, 1); err != nil {
		t.Fatal(err)
	}
}

func wantStates(t *testing.T, m *Manager, id, want string) {
	t.Helper()
	states, err := m.Chapters(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if s.State != want {
			t.Fatalf("chapter %s is %q, want %q", s.ID, s.State, want)
		}
	}
}

// The service now calls the voice it listed as "Hải Đăng" "vieneu:Hải Đăng".
func TestAudioStaysCurrentWhenOnlyTheSpellingOfTheVoiceChanged(t *testing.T) {
	_, bk, m, _ := narratedBook(t)
	setVoice(t, m, bk.ID, "vieneu:Hải Đăng")
	wantStates(t, m, bk.ID, StateReady)
	if err := m.Start(bk.ID, nil); err == nil || !strings.Contains(err.Error(), "already narrated") {
		t.Fatalf("start = %v", err)
	}
	content, err := m.books.ChapterContent(bk.ID, bk.Chapters[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := m.Preview(bk.ID, bk.Chapters[0].ID, "vieneu:Hải Đăng", 1, content.Paragraphs)
	if err != nil || preview.State != StateReady {
		t.Fatalf("preview = %+v %v", preview, err)
	}
}

func TestADifferentVoiceMakesAudioOutdated(t *testing.T) {
	for _, c := range []struct{ recorded, chosen string }{
		{"Hải Đăng", "phonon:Hải Đăng"},
		{"Hải Đăng", "vieneu:Mai Anh"},
		{"Hải Đăng", "other:Hải Đăng"},
		{"Hải Đăng", "Vieneu:Hải Đăng"},
		{"phonon:Harper", "vieneu:phonon:Harper"},
		{"vieneu:Hải Đăng", "Hải Đăng"},
	} {
		t.Run(c.recorded+" to "+c.chosen, func(t *testing.T) {
			store, bk := newBook(t)
			syn := &fakeSynth{}
			m := NewManager(store, syn, &fakeEncoder{})
			setVoice(t, m, bk.ID, c.recorded)
			if err := m.Start(bk.ID, nil); err != nil {
				t.Fatal(err)
			}
			waitDone(t, m, bk.ID)
			before := syn.calls.Load()
			setVoice(t, m, bk.ID, c.chosen)
			wantStates(t, m, bk.ID, StateStale)
			if err := m.Start(bk.ID, nil); err != nil {
				t.Fatal(err)
			}
			waitDone(t, m, bk.ID)
			if syn.calls.Load() != 2*before {
				t.Fatalf("cached audio of another voice was used: %d requests after %d", syn.calls.Load(), before)
			}
		})
	}
}

// Narrating one Chapter again takes the passages cached under the old spelling.
func TestCachedAudioIsReusedUnderTheNewSpelling(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	before := syn.calls.Load()
	setVoice(t, m, bk.ID, "vieneu:Hải Đăng")
	cid := bk.Chapters[0].ID
	dir, _ := store.Dir(bk.ID)
	// Twice: the first run must not prune what the second one reads.
	for range 2 {
		if err := m.Start(bk.ID, []string{cid}); err != nil {
			t.Fatal(err)
		}
		if job := waitDone(t, m, bk.ID); job.State != JobDone {
			t.Fatalf("%+v", job)
		}
	}
	if syn.calls.Load() != before {
		t.Fatalf("synthesized again: %d requests after %d", syn.calls.Load(), before)
	}
	if rec, err := LoadRecord(store.DB(), bk.ID, cid); err != nil || rec.Voice != "vieneu:Hải Đăng" {
		t.Fatalf("%+v %v", rec, err)
	}
	if n := countFiles(t, chapterCacheDir(dir, cid)); n != 3 {
		t.Fatalf("%d chunks cached, want 3", n)
	}
	// A new take asks the service again and drops the old spelling's chunks.
	if err := m.StartReplace(bk.ID, []string{cid}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	if syn.calls.Load() != before+3 || countFiles(t, chapterCacheDir(dir, cid)) != 3 {
		t.Fatalf("%d requests, %d chunks", syn.calls.Load(), countFiles(t, chapterCacheDir(dir, cid)))
	}
}

// Codes of the OpenAI-compatible API are the author's own: "vieneu:x" there need not be "x".
func TestOnlyTheAudiobookAPIRenamedVoices(t *testing.T) {
	store, bk := newBook(t)
	syn := &scopedSynth{scope: "openai"}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	setVoice(t, m, bk.ID, "vieneu:Hải Đăng")
	wantStates(t, m, bk.ID, StateStale)
}

func TestARenamedVoiceDoesNotMarkAPausedJob(t *testing.T) {
	store, bk := newBook(t)
	m, _ := runPaused(t, store, bk)
	m.Cancel()
	m.Wait()
	setVoice(t, m, bk.ID, "vieneu:Hải Đăng")
	if j := m.Job(bk.ID); j.VoiceChanged {
		t.Fatalf("%+v", j)
	}
	setVoice(t, m, bk.ID, "phonon:Hải Đăng")
	if j := m.Job(bk.ID); !j.VoiceChanged {
		t.Fatalf("%+v", j)
	}
}

func TestClearingAChapterRemovesFlatChunksOfTheOldSpelling(t *testing.T) {
	store, bk := newBook(t)
	dir, _ := store.Dir(bk.ID)
	content, _ := store.ChapterContent(bk.ID, bk.Chapters[1].ID)
	var paths []string
	for _, c := range ChunkChapter(content.Paragraphs) {
		p := legacyCachePath(dir, chunkKey(c.Text, "vi", "Hải Đăng", 1))
		w := wavBytes(24000, time.Duration(utf8.RuneCountInString(c.Text))*50*time.Millisecond)
		if err := writeFileAtomic(p, w); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	setVoice(t, m, bk.ID, "vieneu:Hải Đăng")
	if err := m.Start(bk.ID, []string{bk.Chapters[1].ID}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	if syn.calls.Load() != 0 {
		t.Fatalf("the flat cache was ignored: %d requests", syn.calls.Load())
	}
	if _, err := m.ClearChapterAudio(bk.ID, bk.Chapters[1].ID); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("left behind: %s", filepath.Base(p))
		}
	}
}
