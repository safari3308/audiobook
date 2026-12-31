package book

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// The snapshot of the latest Reflow lives in reflow/ in the Book folder, which Publish and Export never read:
// the Chapter files as they were, and a plan of what each of them became.
const (
	reflowDir = "reflow"
	// reflowPrevious holds the snapshot of the Reflow before while a new Reflow is being written.
	reflowPrevious = "reflow.previous"
	reflowPlan     = "plan.json"
)

// ReflowChapter is what a Reflow would do to one Chapter.
type ReflowChapter struct {
	Chapter string `json:"chapter"`
	// Version identifies the text the breaks were found in; Apply names it.
	Version string `json:"version"`
	// Long is the number of long paragraphs that get breaks, Paragraphs the number the Chapter has now.
	Long       int `json:"long"`
	Paragraphs int `json:"paragraphs"`
	// Breaks are the positions in the Chapter, counted in Sentences, of those that start a new paragraph.
	Breaks []int `json:"breaks"`
}

// ReflowChoice is the breaks the author wants in one Chapter.
type ReflowChoice struct {
	Chapter string `json:"chapter"`
	Version string `json:"version"`
	Breaks  []int  `json:"breaks"`
}

type reflowEntry struct {
	Chapter string `json:"chapter"`
	// Before and After are the hashes of the text before and after the Reflow.
	Before string `json:"before"`
	After  string `json:"after"`
	// Audio is the hash of the Chapter's narration record at the time, empty without one.
	Audio string `json:"audio,omitempty"`
}

// step is called before every write of a Reflow and of its undo, so a test can stop there.
func (s *Store) step(name string) error {
	if s.beforeWrite != nil {
		return s.beforeWrite(name)
	}
	return nil
}

// reflowsIn works out the Reflow of a Chapter: its breaks and the number of paragraphs that get them.
func reflowsIn(c ChapterContent) (breaks []int, long int) {
	at := 0
	for _, p := range c.Paragraphs {
		if p.Kind == KindText {
			found := reflowBreaks(p.Sentences)
			for _, b := range found {
				breaks = append(breaks, at+b)
			}
			if len(found) > 0 {
				long++
			}
		}
		at += len(p.Sentences)
	}
	return breaks, long
}

// PreviewReflow says what a Reflow would do to the Chapters named, or to all of them without names. Only
// Chapters that would change are answered. The Introduction is written from the Book details and is left
// out. It changes nothing and takes the lock per Chapter, so other requests are not held up.
func (s *Store) PreviewReflow(ctx context.Context, id string, ids []string) ([]ReflowChapter, error) {
	m, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, cid := range ids {
		wanted[cid] = true
	}
	for _, cm := range m.Chapters {
		delete(wanted, cm.ID)
	}
	if len(wanted) > 0 {
		return nil, fmt.Errorf("%w: unknown chapter in the request", ErrInvalid)
	}
	out := []ReflowChapter{}
	for _, cm := range m.Chapters {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if cm.Kind == KindIntroduction || len(ids) > 0 && !slices.Contains(ids, cm.ID) {
			continue
		}
		c, err := s.ChapterContent(id, cm.ID)
		if errors.Is(err, ErrNotFound) {
			continue // removed meanwhile
		}
		if err != nil {
			return nil, err
		}
		if breaks, long := reflowsIn(c); len(breaks) > 0 {
			out = append(out, ReflowChapter{Chapter: cm.ID, Version: hashText(c), Long: long, Paragraphs: len(c.Paragraphs), Breaks: breaks})
		}
	}
	return out, nil
}

// withBreaks cuts the text paragraphs of a Chapter at the positions given, which count Sentences from the
// start of the Chapter. No Sentence changes. A position that is not between two Sentences of one text
// paragraph, or that would drop a line break, is refused.
func withBreaks(paragraphs []Paragraph, breaks []int) ([]Paragraph, error) {
	sorted := slices.Sorted(slices.Values(breaks))
	var out []Paragraph
	at, next := 0, 0
	for _, p := range paragraphs {
		start := 0
		for next < len(sorted) && sorted[next] < at+len(p.Sentences) {
			i := sorted[next] - at
			if p.Kind != KindText || i <= start || endsWithBreak(p.Sentences[i-1]) {
				return nil, fmt.Errorf("%w: a break must be between two sentences of a text paragraph", ErrInvalid)
			}
			out = append(out, Paragraph{Kind: p.Kind, Sentences: p.Sentences[start:i]})
			start, next = i, next+1
		}
		if start == 0 {
			out = append(out, p)
		} else {
			out = append(out, Paragraph{Kind: p.Kind, Sentences: p.Sentences[start:]})
		}
		at += len(p.Sentences)
	}
	if next < len(sorted) {
		return nil, fmt.Errorf("%w: a break must be between two sentences of a text paragraph", ErrInvalid)
	}
	return out, nil
}

// HasReflowUndo reports whether the last Reflow of the Book can be undone.
func (s *Store) HasReflowUndo(id string) bool {
	return hasUndoSnapshot(s.db, id, undoKindReflow)
}

type reflowPiece struct {
	cid, title string
	old        ChapterContent
	new        []Paragraph
}

// Reflow puts paragraph breaks into the Chapters named inside one transaction and answers how many changed.
// Everything is checked first: an unknown break or a text that changed since its preview changes nothing.
// It then saves a snapshot of the Chapters (replacing the one of the Reflow before), keeps each old text as
// a Version and writes the Chapters.
func (s *Store) Reflow(id string, choices []ReflowChoice) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return 0, err
	}
	chapterOf := map[string]ChapterMeta{}
	for _, cm := range m.Chapters {
		chapterOf[cm.ID] = cm
	}
	seen := map[string]bool{}
	var plan []reflowPiece
	var entries []reflowEntry
	snap := reflowUndoSnapshot{Chapters: map[string]ChapterContent{}}
	for _, ch := range choices {
		cm, known := chapterOf[ch.Chapter]
		if !known {
			return 0, fmt.Errorf("%w: a chapter was removed since the preview", ErrConflict)
		}
		if seen[ch.Chapter] || cm.Kind == KindIntroduction {
			return 0, fmt.Errorf("%w: a chapter is named twice or cannot be reflowed", ErrInvalid)
		}
		seen[ch.Chapter] = true
		s.chapterContentReads.Add(1)
		c, err := readChapterContentTx(tx, id, ch.Chapter)
		if err != nil {
			return 0, err
		}
		before := hashText(c)
		if before != ch.Version {
			return 0, fmt.Errorf("%w: the text of a chapter changed since the preview", ErrConflict)
		}
		if len(ch.Breaks) == 0 {
			continue
		}
		paras, err := withBreaks(c.Paragraphs, ch.Breaks)
		if err != nil {
			return 0, err
		}
		audio, err := recordHashDB(tx, id, ch.Chapter)
		if err != nil {
			return 0, err
		}
		plan = append(plan, reflowPiece{cid: ch.Chapter, title: cm.Title, old: c, new: paras})
		entries = append(entries, reflowEntry{Chapter: ch.Chapter, Before: before, After: hashText(ChapterContent{Paragraphs: paras}), Audio: audio})
		snap.Chapters[ch.Chapter] = c
	}
	if len(plan) == 0 {
		return 0, fmt.Errorf("%w: nothing to reflow", ErrInvalid)
	}
	snap.Entries = entries
	if err := s.step("snapshot-plan"); err != nil {
		return 0, err
	}
	if err := saveUndoSnapshotTx(tx, id, undoKindReflow, snap); err != nil {
		return 0, err
	}
	now := s.now().UTC()
	for _, p := range plan {
		if err := s.step("version"); err != nil {
			return 0, err
		}
		if err := addVersionTx(tx, id, p.cid, p.title, p.old.Paragraphs, now); err != nil {
			return 0, err
		}
		if err := s.step("chapter"); err != nil {
			return 0, err
		}
		if err := saveChapterContentTx(tx, id, ChapterContent{ID: p.cid, Paragraphs: p.new}); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(plan), nil
}

// UndoReflow puts the Chapters of the last Reflow back inside one transaction. A Chapter whose text is no
// longer what the Reflow made of it (edited, split, merged or removed) is left alone and counted, and so is
// one narrated anew since, whose new audio would become outdated.
func (s *Store) UndoReflow(id string) (restored, skipped int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ValidID(id) {
		return 0, 0, fmt.Errorf("%w: bad book id", ErrNotFound)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var snap reflowUndoSnapshot
	if err := loadUndoSnapshotTx(tx, id, undoKindReflow, &snap); err != nil {
		return 0, 0, err
	}
	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return 0, 0, err
	}
	present := map[string]bool{}
	for _, cm := range m.Chapters {
		present[cm.ID] = true
	}
	for _, e := range snap.Entries {
		if !present[e.Chapter] {
			skipped++
			continue
		}
		s.chapterContentReads.Add(1)
		c, err := readChapterContentTx(tx, id, e.Chapter)
		if errors.Is(err, ErrNotFound) {
			skipped++
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		switch hashText(c) {
		case e.Before:
			restored++
		case e.After:
			audio, err := recordHashDB(tx, id, e.Chapter)
			if err != nil {
				return 0, 0, err
			}
			if audio != "" && audio != e.Audio {
				skipped++
				continue
			}
			old, ok := snap.Chapters[e.Chapter]
			if !ok {
				return 0, 0, fmt.Errorf("reflow snapshot missing chapter %s", e.Chapter)
			}
			if err := s.step("restore"); err != nil {
				return 0, 0, err
			}
			readMarks(old.Paragraphs)
			if err := saveChapterContentTx(tx, id, old); err != nil {
				return 0, 0, err
			}
			restored++
		default:
			skipped++
		}
	}
	if err := s.step("remove-snapshot"); err != nil {
		return 0, 0, err
	}
	if err := deleteUndoSnapshotTx(tx, id, undoKindReflow); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return restored, skipped, nil
}

// longParagraphs counts the paragraphs a Reflow would break up.
func longParagraphs(paragraphs []Paragraph) int {
	n := 0
	for _, p := range paragraphs {
		// The length in bytes is never less than the number of characters, so most paragraphs need no look.
		size := 0
		for _, sentence := range p.Sentences {
			size += len(sentence.Text) + 1
		}
		if p.Kind == KindText && size > longParagraph && utf8.RuneCountInString(p.Text()) > longParagraph && len(reflowBreaks(p.Sentences)) > 0 {
			n++
		}
	}
	return n
}
