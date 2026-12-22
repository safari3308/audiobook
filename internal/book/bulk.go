package book

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	undoDir  = "undo"
	undoPlan = "plan.json"
)

// Cut is a place in a chapter where a new chapter starts. Positions count characters (Unicode code points)
// in the paragraph's text.
type Cut struct {
	Paragraph int `json:"paragraph"`
	Offset    int `json:"offset"`
	// HeadingEnd is where the new chapter's heading ends in the same paragraph; the rest stays as text.
	// 0 follows the rule for whole paragraphs (see openChapter).
	HeadingEnd int `json:"headingEnd"`
	// Text is what the author saw at this place. When the chapter no longer has it there, nothing is cut.
	Text string `json:"text"`
}

// ChapterCuts names where to start new chapters in one chapter: at whole paragraphs, or at exact places.
type ChapterCuts struct {
	Chapter    string `json:"chapter"`
	Paragraphs []int  `json:"paragraphs,omitempty"`
	Cuts       []Cut  `json:"cuts,omitempty"`
}

// FirstChange is what a bulk split changes on the first chapter of the book, which keeps the opening pages.
// Nil fields are left alone.
type FirstChange struct {
	Title    *string `json:"title"`
	Excluded *bool   `json:"excluded"`
}

// undoEntry records which chapters a bulk split created out of one chapter, and the title and Exclude state
// it changed there. The last two are missing in snapshots written before spec 024.
type undoEntry struct {
	Chapter  string          `json:"chapter"`
	Created  []string        `json:"created"`
	Title    *change[string] `json:"title,omitempty"`
	Excluded *change[bool]   `json:"excluded,omitempty"`
}

type change[T comparable] struct {
	From T `json:"from"`
	To   T `json:"to"`
}

// revert puts the old value back unless somebody changed the new one since.
func (c *change[T]) revert(v *T) {
	if c != nil && *v == c.To {
		*v = c.From
	}
}

// Scan looks for headings hidden inside the chapters of a book: places that match pattern (case-insensitive,
// Go regexp syntax). It says which ones a split should use, and why not for the others (see judge). It reads
// each chapter once, keeps no state and takes the lock only per chapter, so other requests are not held up.
func (s *Store) Scan(ctx context.Context, id, pattern string) (ScanResult, error) {
	hp, err := compileHeadingPattern(pattern)
	if err != nil {
		return ScanResult{}, err
	}
	m, err := s.Get(id)
	if err != nil {
		return ScanResult{}, err
	}
	facts := make([]chapterFacts, 0, len(m.Chapters))
	total := 0
	for _, cm := range m.Chapters {
		if err := ctx.Err(); err != nil {
			return ScanResult{}, err
		}
		c, err := s.ChapterContent(id, cm.ID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue // removed while scanning
			}
			return ScanResult{}, err
		}
		f := hp.find(cm.Title, c)
		if total += len(f.matches); total > maxMatches {
			return ScanResult{}, fmt.Errorf("%w: the pattern matches more than %d places; make it narrower", ErrInvalid, maxMatches)
		}
		facts = append(facts, f)
	}
	return judge(facts), nil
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
// chapter files, the manifest once, and the truncated chapters. A write error reverts what was done. A cut
// whose text is no longer there gives ErrConflict. first, when given, needs a cut in the first chapter.
func (s *Store) SplitBulk(id string, cuts []ChapterCuts, first *FirstChange) (created int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(cuts) == 0 {
		return 0, fmt.Errorf("%w: nothing to split", ErrInvalid)
	}
	m, err := s.readManifest(id)
	if err != nil {
		return 0, err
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
		for _, cut := range c.Cuts {
			if cut.HeadingEnd == 0 {
				return 0, fmt.Errorf("%w: a cut at an exact place needs the end of its heading", ErrInvalid)
			}
		}
		if !known && len(c.Cuts) > 0 {
			return 0, fmt.Errorf("%w: a chapter was removed since the search; search again", ErrConflict)
		}
		if !known || seen[c.Chapter] {
			return 0, fmt.Errorf("%w: unknown or repeated chapter", ErrInvalid)
		}
		seen[c.Chapter] = true
		content, err := s.readChapter(id, c.Chapter)
		if err != nil {
			return 0, err
		}
		plan, err := planSplit(content, ex, append(atParagraphs(c.Paragraphs), c.Cuts...))
		if err != nil {
			return 0, err
		}
		plans = append(plans, planned{c.Chapter, plan})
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
	if first != nil {
		if !seen[m.Chapters[0].ID] {
			return 0, fmt.Errorf("%w: the first chapter is not split", ErrInvalid)
		}
		for i := range entries {
			if entries[i].Chapter == m.Chapters[0].ID {
				if err := first.apply(&m.Chapters[0], &entries[i]); err != nil {
					return 0, err
				}
			}
		}
	}
	if err := s.snapshot(id, entries); err != nil {
		return 0, err
	}
	fail := func(err error) (int, error) {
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
		return 0, err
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
	return created, nil
}

// apply changes the first chapter's entry and notes in the undo entry what it was.
func (f *FirstChange) apply(cm *ChapterMeta, undo *undoEntry) error {
	if f.Title != nil {
		t := strings.TrimSpace(*f.Title)
		if t == "" {
			return fmt.Errorf("%w: chapter title is required", ErrInvalid)
		}
		if t != cm.Title {
			undo.Title = &change[string]{From: cm.Title, To: t}
			cm.Title = t
		}
	}
	if f.Excluded != nil && *f.Excluded != cm.Excluded {
		undo.Excluded = &change[bool]{From: cm.Excluded, To: *f.Excluded}
		cm.Excluded = *f.Excluded
	}
	return nil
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
// created are removed (with their audio) and the cut chapter gets its old text back, and also the title and
// Exclude state the split changed, unless they were changed again since. A chapter that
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
	restore := map[string]undoEntry{}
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
		restore[e.Chapter] = e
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
				e := restore[cm.ID]
				e.Title.revert(&cm.Title)
				e.Excluded.revert(&cm.Excluded)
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
