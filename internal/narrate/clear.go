package narrate

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
)

// ChapterStorage is what one Chapter holds on disk.
type ChapterStorage struct {
	// HasAudio is true when the Chapter has a narration record.
	HasAudio   bool  `json:"hasAudio"`
	AudioBytes int64 `json:"audioBytes"`
	// CacheBytes counts the Chapter's own cache folder; chunks in the old flat layout cannot be told apart.
	CacheBytes int64 `json:"cacheBytes"`
}

// Storage is the disk use of a Book's narration: Parts and timings, and the chunk cache.
type Storage struct {
	// AudioChapters is how many Chapters have a narration record.
	AudioChapters int   `json:"audioChapters"`
	AudioBytes    int64 `json:"audioBytes"`
	CacheBytes    int64 `json:"cacheBytes"`
	// Chapters lists only Chapters that hold audio or cache files.
	Chapters map[string]ChapterStorage `json:"chapters"`
}

// Cleared reports what a clear operation removed.
type Cleared struct {
	Chapters int   `json:"chapters"`
	Bytes    int64 `json:"bytes"`
}

// chapterOfFile returns the Chapter id a file in audio/ or timing/ belongs to ("<id>.json", "<id>-01.m4a").
func chapterOfFile(name string) (string, bool) {
	if len(name) < 13 || !book.ValidID(name[:12]) || (name[12] != '.' && name[12] != '-') {
		return "", false
	}
	return name[:12], true
}

// Storage measures a Book's audio and chunk cache. It only reads, and costs one directory listing per
// folder, so it is cheap enough to call on demand.
func (m *Manager) Storage(bookID string) (Storage, error) {
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return Storage{}, err
	}
	st := Storage{Chapters: map[string]ChapterStorage{}}
	for _, sub := range []string{"audio", "timing"} {
		entries, _ := os.ReadDir(filepath.Join(dir, sub))
		for _, e := range entries {
			cid, ok := chapterOfFile(e.Name())
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			st.AudioBytes += info.Size()
			if !ok {
				continue
			}
			c := st.Chapters[cid]
			c.AudioBytes += info.Size()
			if sub == "audio" && e.Name() == cid+".json" {
				c.HasAudio = true
				st.AudioChapters++
			}
			st.Chapters[cid] = c
		}
	}
	entries, _ := os.ReadDir(ttsCacheDir(dir))
	for _, e := range entries {
		if e.IsDir() {
			if !book.ValidID(e.Name()) {
				continue
			}
			n := dirBytes(filepath.Join(ttsCacheDir(dir), e.Name()))
			st.CacheBytes += n
			if n > 0 {
				c := st.Chapters[e.Name()]
				c.CacheBytes = n
				st.Chapters[e.Name()] = c
			}
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			st.CacheBytes += info.Size()
		}
	}
	return st, nil
}

// dirBytes sums the sizes of the regular files directly inside dir.
func dirBytes(dir string) int64 {
	var n int64
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
	}
	return n
}

// guardIdle takes the manager lock and refuses while a job of the Book runs. The caller unlocks.
func (m *Manager) guardIdle(bookID string) error {
	m.mu.Lock()
	if m.runningLocked(bookID) {
		m.mu.Unlock()
		return ErrBusy
	}
	return nil
}

// removeFiles deletes the regular files directly inside dir that match. It never descends into folders or
// follows links.
func removeFiles(dir string, match func(name string) bool) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Type().IsRegular() && match(e.Name()) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// ClearAudio deletes the audio of every Chapter of the Book and its whole chunk cache. Records go first,
// so a crash never leaves a record that points at missing Parts. It refuses with ErrBusy while the
// Book's job runs. The Book's finished or paused job and its feed are dropped. Hosting is never touched.
func (m *Manager) ClearAudio(bookID string) (Cleared, error) {
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return Cleared{}, err
	}
	st, err := m.Storage(bookID)
	if err != nil {
		return Cleared{}, err
	}
	if err := m.guardIdle(bookID); err != nil {
		return Cleared{}, err
	}
	defer m.mu.Unlock()
	audio, timing := filepath.Join(dir, "audio"), filepath.Join(dir, "timing")
	removeFiles(audio, func(n string) bool { return strings.HasSuffix(n, ".json") })
	removeFiles(audio, func(string) bool { return true })
	removeFiles(timing, func(string) bool { return true })
	if err := os.RemoveAll(ttsCacheDir(dir)); err != nil {
		return Cleared{}, err
	}
	if m.job != nil && m.job.BookID == bookID {
		m.job = nil
		m.feed.Clear()
	}
	m.feed.Notify(Event{Kind: EventAudioCleared, BookID: bookID})
	return Cleared{Chapters: st.AudioChapters, Bytes: st.AudioBytes + st.CacheBytes}, nil
}

// ClearChapterAudio deletes one Chapter's record, Parts, timings and chunk cache folder. For chunks in
// the old flat layout it removes the ones the Chapter's text gives under the Book's current voice and
// speed. It refuses with ErrBusy while the Book's job runs.
func (m *Manager) ClearChapterAudio(bookID, chapterID string) (Cleared, error) {
	if !book.ValidID(chapterID) {
		return Cleared{}, book.ErrNotFound
	}
	man, err := m.books.Get(bookID)
	if err != nil {
		return Cleared{}, err
	}
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return Cleared{}, err
	}
	content, err := m.books.ChapterContent(bookID, chapterID)
	if err != nil {
		return Cleared{}, err
	}
	st, err := m.Storage(bookID)
	if err != nil {
		return Cleared{}, err
	}
	if err := m.guardIdle(bookID); err != nil {
		return Cleared{}, err
	}
	defer m.mu.Unlock()
	cs := st.Chapters[chapterID]
	out := Cleared{Bytes: cs.AudioBytes + cs.CacheBytes}
	if cs.HasAudio {
		out.Chapters = 1
	}
	_ = os.Remove(filepath.Join(dir, "audio", chapterID+".json"))
	for _, sub := range []string{"audio", "timing"} {
		removeFiles(filepath.Join(dir, sub), func(n string) bool {
			id, ok := chapterOfFile(n)
			return ok && id == chapterID
		})
	}
	if err := os.RemoveAll(chapterCacheDir(dir, chapterID)); err != nil {
		return Cleared{}, err
	}
	for _, c := range ChunkChapter(content.Paragraphs) {
		p := legacyCachePath(dir, chunkKey(c.Text, man.Language, man.Voice, speedOrDefault(man.Speed)))
		if info, err := os.Stat(p); err == nil && os.Remove(p) == nil {
			out.Bytes += info.Size()
		}
	}
	m.feed.Notify(Event{Kind: EventAudioCleared, BookID: bookID, ChapterID: chapterID})
	return out, nil
}

// ClearCache deletes the Book's whole chunk cache and keeps its narrated audio. It refuses with ErrBusy
// while the Book's job runs.
func (m *Manager) ClearCache(bookID string) (Cleared, error) {
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return Cleared{}, err
	}
	st, err := m.Storage(bookID)
	if err != nil {
		return Cleared{}, err
	}
	if err := m.guardIdle(bookID); err != nil {
		return Cleared{}, err
	}
	defer m.mu.Unlock()
	if err := os.RemoveAll(ttsCacheDir(dir)); err != nil {
		return Cleared{}, err
	}
	return Cleared{Bytes: st.CacheBytes}, nil
}
