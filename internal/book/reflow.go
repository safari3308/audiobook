package book

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// recordHash identifies the narration record of a Chapter; empty without one.
func recordHash(dir, cid string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "audio", cid+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// HasReflowUndo reports whether the last Reflow of the Book can be undone.
func (s *Store) HasReflowUndo(id string) bool {
	dir, err := s.bookDir(id)
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, reflowDir, reflowPlan))
	return err == nil
}

type reflowPiece struct {
	cid, title string
	old, new   []Paragraph
}

// Reflow puts paragraph breaks into the Chapters named and answers how many changed. Everything is checked
// first: an unknown break or a text that changed since its preview changes nothing. It then saves a snapshot
// of the Chapter files (replacing the one of the Reflow before), keeps each old text as a Version and writes
// the Chapters. A write that fails takes back what was written.
func (s *Store) Reflow(id string, choices []ReflowChoice) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return 0, err
	}
	dir, err := s.bookDir(id)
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
	for _, ch := range choices {
		cm, known := chapterOf[ch.Chapter]
		if !known {
			return 0, fmt.Errorf("%w: a chapter was removed since the preview", ErrConflict)
		}
		if seen[ch.Chapter] || cm.Kind == KindIntroduction {
			return 0, fmt.Errorf("%w: a chapter is named twice or cannot be reflowed", ErrInvalid)
		}
		seen[ch.Chapter] = true
		c, err := s.readChapter(id, ch.Chapter)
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
		audio, err := recordHash(dir, ch.Chapter)
		if err != nil {
			return 0, err
		}
		plan = append(plan, reflowPiece{cid: ch.Chapter, title: cm.Title, old: c.Paragraphs, new: paras})
		entries = append(entries, reflowEntry{Chapter: ch.Chapter, Before: before, After: hashText(ChapterContent{Paragraphs: paras}), Audio: audio})
	}
	if len(plan) == 0 {
		return 0, fmt.Errorf("%w: nothing to reflow", ErrInvalid)
	}
	if err := s.snapshotReflow(dir, entries); err != nil {
		return 0, err
	}
	written := 0
	fail := func(err error) (int, error) {
		// Best effort to leave the Book as it was. The snapshot goes only when every Chapter is back, and the one
		// before then takes its place again.
		for _, p := range plan[:written] {
			if rerr := s.restoreReflowed(dir, p.cid); rerr != nil {
				return 0, errors.Join(err, rerr)
			}
		}
		_ = os.RemoveAll(filepath.Join(dir, reflowDir))
		_ = os.Rename(filepath.Join(dir, reflowPrevious), filepath.Join(dir, reflowDir))
		return 0, err
	}
	for _, p := range plan {
		if err := s.step("version"); err != nil {
			return fail(err)
		}
		if err := s.addVersion(id, p.cid, p.title, p.old); err != nil {
			return fail(err)
		}
		if err := s.step("chapter"); err != nil {
			return fail(err)
		}
		if err := s.saveChapter(id, ChapterContent{ID: p.cid, Paragraphs: p.new}); err != nil {
			return fail(err)
		}
		written++
	}
	_ = os.RemoveAll(filepath.Join(dir, reflowPrevious))
	return len(plan), nil
}

// snapshotReflow copies the Chapter files and writes the plan beside them, then puts that in place of the
// snapshot of the Reflow before, which is set aside until the new Reflow has succeeded.
func (s *Store) snapshotReflow(dir string, entries []reflowEntry) (err error) {
	tmp := filepath.Join(dir, reflowDir+".tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := os.MkdirAll(filepath.Join(tmp, chapters), dirPerm); err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Chapter + ".json"
		data, err := os.ReadFile(filepath.Join(dir, chapters, name))
		if err != nil {
			return err
		}
		if err := s.step("snapshot-chapter"); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, chapters, name), data, filePerm); err != nil {
			return err
		}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if err := s.step("snapshot-plan"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, reflowPlan), data, filePerm); err != nil {
		return err
	}
	if err := s.step("snapshot-replace"); err != nil {
		return err
	}
	current, previous := filepath.Join(dir, reflowDir), filepath.Join(dir, reflowPrevious)
	// What a stopped program left here is of an older Reflow and must never come back.
	if err := os.RemoveAll(previous); err != nil {
		return err
	}
	if err := os.Rename(current, previous); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Rename(previous, current)
		}
	}()
	if err := s.step("snapshot-rename"); err != nil {
		return err
	}
	return os.Rename(tmp, current)
}

// restoreReflowed puts the Chapter file of the snapshot back, byte for byte.
func (s *Store) restoreReflowed(dir, cid string) error {
	data, err := os.ReadFile(filepath.Join(dir, reflowDir, chapters, cid+".json"))
	if err != nil {
		return err
	}
	if err := s.step("restore"); err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, chapters, cid+".json"), data)
}

// UndoReflow puts the Chapter files of the last Reflow back. A Chapter whose text is no longer what the
// Reflow made of it (edited, split, merged or removed) is left alone and counted, and so is one narrated anew
// since, whose new audio would become outdated. A Chapter that still has its old text, after an interrupted
// Reflow or undo, counts as restored.
func (s *Store) UndoReflow(id string) (restored, skipped int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.bookDir(id)
	if err != nil {
		return 0, 0, err
	}
	var entries []reflowEntry
	if err := readJSON(filepath.Join(dir, reflowDir, reflowPlan), &entries); err != nil {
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
	for _, e := range entries {
		if !present[e.Chapter] {
			skipped++
			continue
		}
		c, err := s.readChapter(id, e.Chapter)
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
			audio, err := recordHash(dir, e.Chapter)
			if err != nil {
				return 0, 0, err
			}
			if audio != "" && audio != e.Audio {
				skipped++
				continue
			}
			if err := s.restoreReflowed(dir, e.Chapter); err != nil {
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
	// The plan goes first: without it there is nothing left to offer.
	if err := os.Remove(filepath.Join(dir, reflowDir, reflowPlan)); err != nil {
		return 0, 0, err
	}
	_ = os.RemoveAll(filepath.Join(dir, reflowDir))
	// A stopped Reflow may have left an older snapshot aside, which holds texts too.
	_ = os.RemoveAll(filepath.Join(dir, reflowPrevious))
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
