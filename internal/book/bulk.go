package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	undoDir        = "undo"
	maxPatternLen  = 200
	maxNumberDigit = 9
)

// ScanMatch is a paragraph of a chapter that matches a heading pattern.
type ScanMatch struct {
	Paragraph int    `json:"paragraph"`
	Number    int    `json:"number"` // 0 when the match has no number
	Text      string `json:"text"`
}

// ChapterScan lists the matches inside one chapter.
type ChapterScan struct {
	ID      string      `json:"id"`
	Matches []ScanMatch `json:"matches"`
}

// ChapterCuts names the paragraphs of one chapter to start new chapters at.
type ChapterCuts struct {
	Chapter    string `json:"chapter"`
	Paragraphs []int  `json:"paragraphs"`
}

var digits = regexp.MustCompile(`\d+`)

// numberOf reads a chapter number from a match: the first capture group when the pattern has one,
// otherwise the first run of digits in the matched text.
func numberOf(re *regexp.Regexp, text string) int {
	m := re.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	src := m[0]
	if len(m) > 1 {
		src = m[1]
	}
	d := digits.FindString(src)
	if d == "" || len(d) > maxNumberDigit {
		return 0
	}
	n, _ := strconv.Atoi(d)
	return n
}

// Scan finds, in every chapter, the paragraphs after the first that match pattern (case-insensitive,
// Go regexp syntax). Chapters without a match are left out. It reads each chapter once and keeps no state.
func (s *Store) Scan(id, pattern string) ([]ChapterScan, error) {
	if pattern == "" || len(pattern) > maxPatternLen {
		return nil, fmt.Errorf("%w: pattern must be 1 to %d characters", ErrInvalid, maxPatternLen)
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if re.MatchString("") {
		return nil, fmt.Errorf("%w: pattern matches empty text", ErrInvalid)
	}
	s.mu.Lock()
	m, err := s.readManifest(id)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var out []ChapterScan
	for _, cm := range m.Chapters {
		s.mu.Lock()
		c, err := s.readChapter(id, cm.ID)
		s.mu.Unlock()
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue // removed while scanning
			}
			return nil, err
		}
		var found []ScanMatch
		for i := 1; i < len(c.Paragraphs); i++ {
			text := c.Paragraphs[i].Text()
			if re.MatchString(text) {
				found = append(found, ScanMatch{Paragraph: i, Number: numberOf(re, text), Text: splitTitle(text)})
			}
		}
		if len(found) > 0 {
			out = append(out, ChapterScan{ID: cm.ID, Matches: found})
		}
	}
	return out, nil
}

// HasUndo reports whether the last bulk split of the book can be undone.
func (s *Store) HasUndo(id string) bool {
	dir, err := s.bookDir(id)
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, undoDir, manifest))
	return err == nil
}

// SplitBulk splits several chapters at once. Before anything changes it saves the manifest and the
// chapter files it will touch, replacing any earlier snapshot, so UndoSplit can restore them. Cuts that
// would leave a chapter empty are skipped and counted. Invalid indexes or chapters change nothing.
func (s *Store) SplitBulk(id string, cuts []ChapterCuts) (created, skipped int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(cuts) == 0 {
		return 0, 0, fmt.Errorf("%w: nothing to split", ErrInvalid)
	}
	m, err := s.readManifest(id)
	if err != nil {
		return 0, 0, err
	}
	known := map[string]bool{}
	for _, cm := range m.Chapters {
		known[cm.ID] = true
	}
	seen := map[string]bool{}
	for _, c := range cuts {
		if !known[c.Chapter] || seen[c.Chapter] {
			return 0, 0, fmt.Errorf("%w: unknown or repeated chapter", ErrInvalid)
		}
		seen[c.Chapter] = true
		content, err := s.readChapter(id, c.Chapter)
		if err != nil {
			return 0, 0, err
		}
		if len(c.Paragraphs) == 0 {
			return 0, 0, fmt.Errorf("%w: no paragraphs to split at", ErrInvalid)
		}
		for _, p := range c.Paragraphs {
			if p < 1 || p >= len(content.Paragraphs) {
				return 0, 0, fmt.Errorf("%w: paragraph %d is outside chapter %s", ErrInvalid, p, c.Chapter)
			}
		}
	}
	if err := s.snapshot(id, cuts); err != nil {
		return 0, 0, err
	}
	for _, c := range cuts {
		metas, sk, err := s.splitManyLocked(id, c.Chapter, c.Paragraphs)
		switch {
		case err == nil:
			created += len(metas)
			skipped += sk
		case errors.Is(err, ErrInvalid) && sk > 0:
			skipped += sk // every cut here would leave a chapter empty
		default:
			return created, skipped, err
		}
	}
	return created, skipped, nil
}

// snapshot saves book.json and the named chapters under undo/, replacing the previous snapshot.
func (s *Store) snapshot(id string, cuts []ChapterCuts) error {
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, undoDir+".tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(tmp, chapters), dirPerm); err != nil {
		return err
	}
	copyTo := func(from, to string) error {
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, filePerm)
	}
	if err := copyTo(filepath.Join(dir, manifest), filepath.Join(tmp, manifest)); err != nil {
		return err
	}
	for _, c := range cuts {
		name := c.Chapter + ".json"
		if err := copyTo(filepath.Join(dir, chapters, name), filepath.Join(tmp, chapters, name)); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, undoDir)); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, undoDir))
}

// UndoSplit restores the chapter list and the split chapters' text from the last bulk split. Chapters
// the split created are removed together with any audio they got. Title, author, voice and cover stay.
func (s *Store) UndoSplit(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	var snap Manifest
	if err := readJSON(filepath.Join(dir, undoDir, manifest), &snap); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	m, err := s.readManifest(id)
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, cm := range snap.Chapters {
		keep[cm.ID] = true
	}
	// Chapter files first, then the manifest: a crash in between leaves extra files, never a manifest
	// pointing at a missing chapter.
	entries, err := os.ReadDir(filepath.Join(dir, undoDir, chapters))
	if err != nil {
		return err
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, undoDir, chapters, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, chapters, e.Name()), data, filePerm); err != nil {
			return err
		}
	}
	m.Chapters = snap.Chapters
	if err := s.saveManifest(&m); err != nil {
		return err
	}
	for _, sub := range []string{chapters, "audio", "timing"} {
		files, _ := filepath.Glob(filepath.Join(dir, sub, "*"))
		for _, f := range files {
			base := filepath.Base(f)
			cid := strings.TrimSuffix(base, filepath.Ext(base))
			if i := strings.IndexByte(cid, '-'); i > 0 {
				cid = cid[:i]
			}
			if ValidID(cid) && !keep[cid] {
				_ = os.Remove(f)
			}
		}
	}
	return os.RemoveAll(filepath.Join(dir, undoDir))
}
