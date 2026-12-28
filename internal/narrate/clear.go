package narrate

import (
	"errors"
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
// Book's job runs. The Book's finished or paused job is dropped. Hosting is never touched.
func (m *Manager) ClearAudio(bookID string) (cleared Cleared, err error) {
	defer func() { m.reportCleared(false, bookID, "", cleared, err) }()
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
	}
	return Cleared{Chapters: st.AudioChapters, Bytes: st.AudioBytes + st.CacheBytes}, nil
}

// ClearChapterAudio deletes one Chapter's record, Parts, timings and chunk cache folder. For chunks in
// the old flat layout it removes the ones the Chapter's text gives under the Book's current voice and
// speed. It refuses with ErrBusy while the Book's job runs.
func (m *Manager) ClearChapterAudio(bookID, chapterID string) (cleared Cleared, err error) {
	defer func() { m.reportCleared(false, bookID, chapterID, cleared, err) }()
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
		for _, voice := range m.voiceSpellings(man.Voice) {
			p := legacyCachePath(dir, chunkKey(c.Text, man.Language, voice, speedOrDefault(man.Speed)))
			if info, err := os.Stat(p); err == nil && os.Remove(p) == nil {
				out.Bytes += info.Size()
			}
		}
	}
	// A paused job must not treat this Chapter as done or failed: Resume narrates what is left of the plan,
	// and a cleared Chapter has to be narrated again.
	if m.job != nil && m.job.BookID == bookID {
		m.job.Finished = without(m.job.Finished, chapterID)
		kept := m.job.Failures[:0:0]
		for _, f := range m.job.Failures {
			if f.ChapterID != chapterID {
				kept = append(kept, f)
			}
		}
		m.job.Failures = kept
	}
	return out, nil
}

// WhileIdle runs a change of the Book's text while no job of it runs or can start, and refuses with ErrBusy
// while one does.
func (m *Manager) WhileIdle(bookID string, change func() error) error {
	if err := m.guardIdle(bookID); err != nil {
		return err
	}
	defer m.mu.Unlock()
	return change()
}

// DeleteChapter removes a Chapter from the Book. It refuses with ErrBusy while the Book's job runs; taking
// m.mu makes the check and the removal atomic against Start. A paused job forgets the Chapter, so Resume
// narrates what is left of its plan.
func (m *Manager) DeleteChapter(bookID, chapterID string) error {
	if err := m.guardIdle(bookID); err != nil {
		return err
	}
	defer m.mu.Unlock()
	if err := m.books.DeleteChapter(bookID, chapterID); err != nil {
		return err
	}
	m.forget(bookID, chapterID)
	return nil
}

// UndoSplitAt takes back the split that made Chapter created, which removes that Chapter. It is atomic against
// Start, and a paused job forgets the Chapter, as in DeleteChapter.
func (m *Manager) UndoSplitAt(bookID, created string) error {
	if err := m.guardIdle(bookID); err != nil {
		return err
	}
	defer m.mu.Unlock()
	if err := m.books.UndoSplitAt(bookID, created); err != nil {
		return err
	}
	m.forget(bookID, created)
	return nil
}

// forget drops a removed Chapter from the Book's paused job. The caller holds m.mu.
func (m *Manager) forget(bookID, chapterID string) {
	if m.job == nil || m.job.BookID != bookID {
		return
	}
	m.job.Plan = without(m.job.Plan, chapterID)
	m.job.Finished = without(m.job.Finished, chapterID)
	kept := m.job.Failures[:0:0]
	for _, f := range m.job.Failures {
		if f.ChapterID != chapterID {
			kept = append(kept, f)
		}
	}
	m.job.Failures = kept
}

func without(ids []string, id string) []string {
	out := make([]string, 0, len(ids))
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// ChapterStorage measures one Chapter: its record and Parts, and its cache folder. Unlike Storage it
// touches only that Chapter's files, so a Chapter page can ask on every visit.
func (m *Manager) ChapterStorage(bookID, chapterID string) (ChapterStorage, error) {
	if !book.ValidID(chapterID) {
		return ChapterStorage{}, book.ErrNotFound
	}
	dir, err := m.books.Dir(bookID)
	if err != nil {
		return ChapterStorage{}, err
	}
	cs := ChapterStorage{CacheBytes: dirBytes(chapterCacheDir(dir, chapterID))}
	rec, err := LoadRecord(dir, chapterID)
	if err != nil || rec == nil {
		return cs, nil
	}
	cs.HasAudio = true
	files := []string{filepath.Join(dir, "audio", chapterID+".json")}
	for _, p := range rec.Parts {
		files = append(files, filepath.Join(dir, "audio", p.File), filepath.Join(dir, "timing", timingFile(chapterID, p.Index)))
	}
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			cs.AudioBytes += info.Size()
		}
	}
	return cs, nil
}

// ClearCache deletes the Book's whole chunk cache and keeps its narrated audio. It refuses with ErrBusy
// while the Book's job runs.
func (m *Manager) ClearCache(bookID string) (cleared Cleared, err error) {
	defer func() { m.reportCleared(true, bookID, "", cleared, err) }()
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

// expected reports the refusals that are answered to the caller and are not news.
func expected(err error) bool { return errors.Is(err, ErrBusy) || errors.Is(err, book.ErrNotFound) }
