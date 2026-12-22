package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Versions of a Chapter are its title and text as they were before an editing session. They live in
// history/<chapter-id>/ in the Book folder, which Publish and Export never read.
const (
	historyDir  = "history"
	changedFile = "changed.json" // when the Chapter was last changed in the editor
	maxVersions = 10
	// sessionGap without a change ends an editing session.
	sessionGap = 10 * time.Minute
)

// Version is the title and text a Chapter had.
type Version struct {
	N          int         `json:"n"`
	Time       time.Time   `json:"time"`
	Title      string      `json:"title"`
	Paragraphs []Paragraph `json:"paragraphs"`
}

// VersionInfo names a Version in a list.
type VersionInfo struct {
	N     int       `json:"n"`
	Time  time.Time `json:"time"`
	Title string    `json:"title"`
}

func (s *Store) historyPath(id, cid string) (string, error) {
	dir, err := s.bookDir(id)
	if err != nil {
		return "", err
	}
	if !ValidID(cid) {
		return "", ErrNotFound
	}
	return filepath.Join(dir, historyDir, cid), nil
}

func versionFile(n int) string { return fmt.Sprintf("%06d.json", n) }

// versionNumbers lists the numbers of the kept Versions, oldest first.
func versionNumbers(dir string) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []int
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if n, err := strconv.Atoi(name); ok && err == nil && n > 0 {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// latestVersion is the newest Version that can be read, or nil.
func latestVersion(dir string) *Version {
	numbers, _ := versionNumbers(dir)
	for _, n := range slices.Backward(numbers) {
		var v Version
		if readJSON(filepath.Join(dir, versionFile(n)), &v) == nil {
			readMarks(v.Paragraphs)
			return &v
		}
	}
	return nil
}

// addVersion keeps a title and text, unless the newest Version already holds them, and drops the oldest ones,
// passing over the numbers in spare.
func (s *Store) addVersion(id, cid, title string, paras []Paragraph, spare ...int) error {
	dir, err := s.historyPath(id, cid)
	if err != nil {
		return err
	}
	if v := latestVersion(dir); v != nil && v.Title == title && slices.EqualFunc(v.Paragraphs, paras, sameParagraph) {
		return nil
	}
	numbers, err := versionNumbers(dir)
	if err != nil {
		return err
	}
	n := 1
	if len(numbers) > 0 {
		n = numbers[len(numbers)-1] + 1
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, versionFile(n)), Version{N: n, Time: s.now().UTC(), Title: title, Paragraphs: paras}); err != nil {
		return err
	}
	excess := len(numbers) + 1 - maxVersions
	for i := 0; excess > 0 && i < len(numbers); i++ {
		if slices.Contains(spare, numbers[i]) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, versionFile(numbers[i]))); err != nil {
			return err
		}
		excess--
	}
	return nil
}

// keepBeforeChange keeps the present title and text when a change starts an editing session, or when force is set.
func (s *Store) keepBeforeChange(id, cid, title string, paras []Paragraph, force bool) error {
	dir, err := s.historyPath(id, cid)
	if err != nil {
		return err
	}
	var last time.Time
	_ = readJSON(filepath.Join(dir, changedFile), &last) // absent or unreadable starts a session
	if !force && s.now().Sub(last) < sessionGap {
		return nil
	}
	return s.addVersion(id, cid, title, paras)
}

// markChanged notes the time of a change, which keeps the editing session going.
func (s *Store) markChanged(id, cid string) error {
	dir, err := s.historyPath(id, cid)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, changedFile), s.now().UTC())
}

// dropHistory forgets the Versions of a Chapter whose text was moved by a split or a merge: an older text
// would repeat or miss what moved.
func (s *Store) dropHistory(id, cid string) {
	if dir, err := s.historyPath(id, cid); err == nil {
		_ = os.RemoveAll(dir)
	}
}

// Versions lists the kept Versions of a Chapter, newest first.
func (s *Store) Versions(id, cid string) ([]VersionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.locate(id, cid); err != nil {
		return nil, err
	}
	dir, err := s.historyPath(id, cid)
	if err != nil {
		return nil, err
	}
	numbers, err := versionNumbers(dir)
	if err != nil {
		return nil, err
	}
	out := []VersionInfo{}
	for _, n := range slices.Backward(numbers) {
		var v Version
		if readJSON(filepath.Join(dir, versionFile(n)), &v) == nil {
			out = append(out, VersionInfo{N: n, Time: v.Time, Title: v.Title})
		}
	}
	return out, nil
}

// Version returns one kept Version.
func (s *Store) Version(id, cid string, n int) (Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.locate(id, cid); err != nil {
		return Version{}, err
	}
	return s.readVersion(id, cid, n)
}

func (s *Store) readVersion(id, cid string, n int) (Version, error) {
	dir, err := s.historyPath(id, cid)
	if err != nil {
		return Version{}, err
	}
	var v Version
	if n < 1 {
		return v, ErrNotFound
	}
	if err := readJSON(filepath.Join(dir, versionFile(n)), &v); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return v, ErrNotFound
		}
		return v, err
	}
	v.N = n
	readMarks(v.Paragraphs)
	return v, nil
}

// KeepVersion keeps a text the author typed and then gave up for another one, so it is not lost.
func (s *Store) KeepVersion(id, cid string, save TextSave) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return err
	}
	old, err := s.readChapter(id, cid)
	if err != nil {
		return err
	}
	title, typed, err := titleAndText(m.Chapters[idx].Title, old.Paragraphs, save)
	if err != nil {
		return err
	}
	paras := matchParagraphs(old.Paragraphs, typed, m.Language, nil)
	if !hasText(paras) {
		return fmt.Errorf("%w: there is no text to keep", ErrInvalid)
	}
	reindex(paras)
	return s.addVersion(id, cid, title, paras)
}

// Restore puts a Version back, after keeping the present title and text as a Version, so that it can be taken
// back. base is the version of the text the author saw; when it changed meanwhile it answers ErrConflict.
func (s *Store) Restore(id, cid string, n int, base string) (OpenChapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	old, err := s.readChapter(id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	cm := m.Chapters[idx]
	v, err := s.readVersion(id, cid, n)
	if err != nil {
		return OpenChapter{}, err
	}
	current := chapterVersion(cm.Title, old.Paragraphs)
	if overwrites(current, base, chapterVersion(v.Title, v.Paragraphs)) {
		return opened(cm, old.Paragraphs), fmt.Errorf("%w: the chapter was changed elsewhere", ErrConflict)
	}
	if v.Title == cm.Title && slices.EqualFunc(v.Paragraphs, old.Paragraphs, sameParagraph) {
		return opened(cm, old.Paragraphs), nil
	}
	// The Version being put back stays in the list, also when it is the oldest one.
	if err := s.addVersion(id, cid, cm.Title, old.Paragraphs, n); err != nil {
		return OpenChapter{}, err
	}
	edited := cm.Kind == KindIntroduction && differsFromDetails(m, cid, chapterVersion(v.Title, v.Paragraphs))
	// Marked before the text is written, unmarked only after, as in SaveText.
	if edited {
		if err := s.markEdited(&m, idx); err != nil {
			return OpenChapter{}, err
		}
	}
	if err := s.saveChapter(id, ChapterContent{ID: cid, Paragraphs: v.Paragraphs}); err != nil {
		return OpenChapter{}, err
	}
	if unmark := cm.Kind == KindIntroduction && !edited && m.Chapters[idx].Edited; unmark || m.Chapters[idx].Title != v.Title {
		m.Chapters[idx].Title = v.Title
		if unmark {
			m.Chapters[idx].Edited = false
		}
		if err := s.saveManifest(&m); err != nil {
			return OpenChapter{}, err
		}
	}
	if err := s.markChanged(id, cid); err != nil {
		return OpenChapter{}, err
	}
	return opened(m.Chapters[idx], v.Paragraphs), nil
}
