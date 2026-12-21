package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

const (
	undoDir        = "undo"
	undoPlan       = "plan.json"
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

// undoEntry records which chapters a bulk split created out of one chapter.
type undoEntry struct {
	Chapter string   `json:"chapter"`
	Created []string `json:"created"`
}

var digits = regexp.MustCompile(`\d+`)

// numberOf reads a chapter number from a match: the first capture group when it took part, otherwise
// the first run of digits in the matched text.
func numberOf(re *regexp.Regexp, text string) int {
	m := re.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	src := m[0]
	if len(m) > 1 && m[1] != "" {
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
	_, err = os.Stat(filepath.Join(dir, undoDir, undoPlan))
	return err == nil
}

// SplitBulk splits several chapters at once. Everything is checked and planned in memory first, so an
// invalid request changes nothing. It then saves the text of the chapters it will cut and what it will
// create (replacing any earlier snapshot, so UndoSplit can revert exactly this split) and writes the new
// chapter files, the manifest once, and the truncated chapters. A write error reverts what was done.
// Cuts that would leave a chapter empty are skipped and counted.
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
	excluded := map[string]bool{}
	for _, cm := range m.Chapters {
		excluded[cm.ID] = cm.Excluded
	}
	type planned struct {
		cid  string
		plan splitPlan
	}
	var plans []planned
	seen := map[string]bool{}
	for _, c := range cuts {
		ex, known := excluded[c.Chapter]
		if !known || seen[c.Chapter] {
			return 0, 0, fmt.Errorf("%w: unknown or repeated chapter", ErrInvalid)
		}
		seen[c.Chapter] = true
		content, err := s.readChapter(id, c.Chapter)
		if err != nil {
			return 0, 0, err
		}
		plan, err := planSplit(content, ex, c.Paragraphs)
		switch {
		case err == nil:
			plans = append(plans, planned{c.Chapter, plan})
			skipped += plan.skipped
		case errors.Is(err, ErrInvalid) && plan.skipped > 0:
			skipped += plan.skipped // every cut here would leave a chapter empty
		default:
			return 0, 0, err
		}
	}
	if len(plans) == 0 {
		return 0, skipped, nil
	}
	entries := make([]undoEntry, len(plans))
	byChapter := map[string][]ChapterMeta{}
	for i, p := range plans {
		entries[i] = undoEntry{Chapter: p.cid}
		for _, meta := range p.plan.metas {
			entries[i].Created = append(entries[i].Created, meta.ID)
		}
		byChapter[p.cid] = p.plan.metas
		created += len(p.plan.metas)
	}
	if err := s.snapshot(id, entries); err != nil {
		return 0, 0, err
	}
	fail := func(err error) (int, int, error) {
		// Best effort to leave the book as it was: revert what reached the manifest, and drop new
		// chapter files that never did.
		_, _, _ = s.undoLocked(id)
		if dir, derr := s.bookDir(id); derr == nil {
			for _, e := range entries {
				for _, c := range e.Created {
					removeChapterFiles(dir, c)
				}
			}
		}
		return 0, 0, err
	}
	for _, p := range plans {
		for _, t := range p.plan.tails {
			if err := s.saveChapter(id, t); err != nil {
				return fail(err)
			}
		}
	}
	var next []ChapterMeta
	for _, cm := range m.Chapters {
		next = append(next, cm)
		next = append(next, byChapter[cm.ID]...)
	}
	m.Chapters = next
	if err := s.saveManifest(&m); err != nil {
		return fail(err)
	}
	for _, p := range plans {
		if err := s.saveChapter(id, p.plan.head); err != nil {
			return fail(err)
		}
	}
	return created, skipped, nil
}

// snapshot saves the text of the chapters about to be cut and the plan of what is created, replacing
// the previous snapshot.
func (s *Store) snapshot(id string, entries []undoEntry) error {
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
	for _, e := range entries {
		name := e.Chapter + ".json"
		data, err := os.ReadFile(filepath.Join(dir, chapters, name))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, chapters, name), data, filePerm); err != nil {
			return err
		}
	}
	if err := writeJSON(filepath.Join(tmp, undoPlan), entries); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(dir, undoDir)); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, undoDir))
}

// UndoSplit reverts the last bulk split chapter by chapter: for each chapter it cut, the chapters it
// created are removed (with their audio) and the cut chapter gets its old text back. A chapter that
// changed structure since (merged, deleted, or one of its new chapters merged away) is left alone and
// counted as skipped. Everything else in the book, including other chapters' titles, stays as it is.
// It returns ErrInvalid when nothing could be restored.
func (s *Store) UndoSplit(id string) (restored, skipped int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.undoLocked(id)
}

func (s *Store) undoLocked(id string) (restored, skipped int, err error) {
	dir, err := s.bookDir(id)
	if err != nil {
		return 0, 0, err
	}
	var entries []undoEntry
	if err := readJSON(filepath.Join(dir, undoDir, undoPlan), &entries); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, 0, ErrNotFound
		}
		return 0, 0, err
	}
	m, err := s.readManifest(id)
	if err != nil {
		return 0, 0, err
	}
	present := map[string]bool{}
	for _, cm := range m.Chapters {
		present[cm.ID] = true
	}
	remove := map[string]bool{}
	var ok []undoEntry
	for _, e := range entries {
		all := present[e.Chapter]
		for _, c := range e.Created {
			all = all && present[c]
		}
		if !all {
			skipped++
			continue
		}
		ok = append(ok, e)
		for _, c := range e.Created {
			remove[c] = true
		}
	}
	// A split that failed before the manifest was written has created nothing: its snapshot is still
	// consistent, so restoring the text is all that is needed. Chapter files first, then the manifest,
	// so a crash in between leaves extra files, never a manifest pointing at a missing chapter.
	for _, e := range ok {
		data, err := os.ReadFile(filepath.Join(dir, undoDir, chapters, e.Chapter+".json"))
		if err != nil {
			return 0, 0, err
		}
		if err := os.WriteFile(filepath.Join(dir, chapters, e.Chapter+".json"), data, filePerm); err != nil {
			return 0, 0, err
		}
	}
	if len(remove) > 0 {
		var kept []ChapterMeta
		for _, cm := range m.Chapters {
			if !remove[cm.ID] {
				kept = append(kept, cm)
			}
		}
		m.Chapters = kept
		if err := s.saveManifest(&m); err != nil {
			return 0, 0, err
		}
	}
	for cid := range remove {
		removeChapterFiles(dir, cid)
	}
	if err := os.RemoveAll(filepath.Join(dir, undoDir)); err != nil {
		return 0, 0, err
	}
	if len(ok) == 0 {
		return 0, skipped, fmt.Errorf("%w: the chapters changed since the split, nothing to restore", ErrInvalid)
	}
	return len(ok), skipped, nil
}

// removeChapterFiles deletes a chapter's text, audio parts, narration record, timings and chunk cache folder.
func removeChapterFiles(dir, cid string) {
	if !ValidID(cid) {
		return
	}
	_ = os.Remove(filepath.Join(dir, chapters, cid+".json"))
	_ = os.RemoveAll(filepath.Join(dir, "cache", "tts", cid))
	for _, sub := range []string{"audio", "timing"} {
		for _, pat := range []string{cid + ".*", cid + "-*"} {
			files, _ := filepath.Glob(filepath.Join(dir, sub, pat))
			for _, f := range files {
				_ = os.Remove(f)
			}
		}
	}
}
