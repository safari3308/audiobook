package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/safari3308/audiobook/internal/text"
)

// The latest split at the cursor has its own snapshot, beside the one of the latest Bulk Split.
const (
	cursorUndoDir   = "undo-split"
	cursorUndoFile  = "plan.json"
	cursorUndoFirst = "chapter.json"
)

// SplitPlace is the cursor at which a new Chapter starts.
type SplitPlace struct {
	// Base is the Version of the Chapter the cursor is in.
	Base      string `json:"base"`
	Paragraph int    `json:"paragraph"`
	// Text is the whole paragraph as the author sees it, and Before the part of it before the cursor.
	Text   string `json:"text"`
	Before string `json:"before"`
}

type cursorUndo struct {
	Chapter string `json:"chapter"`
	Created string `json:"created"`
	// Head and Tail are the versions of the two Chapters as the split left them.
	Head string `json:"head"`
	Tail string `json:"tail"`
}

var errChangedSinceSplit = fmt.Errorf("%w: the chapters changed since the split, so it can no longer be undone", ErrConflict)

// SplitAt starts a new Chapter at the cursor: everything after it moves there, and no text is lost. A short
// first paragraph becomes the new Chapter's heading and title; a long one only lends it its first words.
func (s *Store) SplitAt(id, cid string, place SplitPlace) (ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return ChapterMeta{}, err
	}
	if m.Chapters[idx].Kind == KindIntroduction {
		return ChapterMeta{}, errIntroductionShape
	}
	cur, err := s.readChapter(id, cid)
	if err != nil {
		return ChapterMeta{}, err
	}
	cut, err := cutAtCursor(cur.Paragraphs, m.Chapters[idx].Title, place)
	if err != nil {
		return ChapterMeta{}, err
	}
	newCID, err := newID()
	if err != nil {
		return ChapterMeta{}, err
	}
	tail := ChapterContent{ID: newCID, Paragraphs: between(cur.Paragraphs, cut, Cut{Paragraph: len(cur.Paragraphs)})}
	head := ChapterContent{ID: cid, Paragraphs: between(cur.Paragraphs, Cut{}, cut)}
	meta := ChapterMeta{ID: newCID, Title: openChapter(tail.Paragraphs, cut.Offset > 0), Excluded: m.Chapters[idx].excludesNew()}
	undo := cursorUndo{Chapter: cid, Created: newCID, Head: chapterVersion(m.Chapters[idx].Title, head.Paragraphs), Tail: chapterVersion(meta.Title, tail.Paragraphs)}
	if err := s.snapshotCursorSplit(id, undo); err != nil {
		return ChapterMeta{}, err
	}
	// The same order as every split: the new file and the manifest first, the shortened chapter last.
	if err := s.saveChapter(id, tail); err != nil {
		return ChapterMeta{}, err
	}
	m.Chapters = append(m.Chapters[:idx+1], append([]ChapterMeta{meta}, m.Chapters[idx+1:]...)...)
	if err := s.saveManifest(&m); err != nil {
		return ChapterMeta{}, err
	}
	if err := s.saveChapter(id, head); err != nil {
		return ChapterMeta{}, err
	}
	s.dropHistory(id, cid)
	return meta, nil
}

// cutAtCursor turns the cursor into a place in the saved paragraphs.
func cutAtCursor(paras []Paragraph, title string, place SplitPlace) (Cut, error) {
	stale := fmt.Errorf("%w: the text of the chapter changed; try again", ErrConflict)
	if chapterVersion(title, paras) != place.Base || place.Paragraph < 0 || place.Paragraph >= len(paras) {
		return Cut{}, stale
	}
	all := paras[place.Paragraph].Text()
	before := text.Clean(place.Before)
	if text.Clean(place.Text) != text.Clean(all) || !strings.HasPrefix(all, before) {
		return Cut{}, stale
	}
	cut := Cut{Paragraph: place.Paragraph, Offset: len([]rune(before))}
	if strings.TrimSpace(all[len(before):]) == "" { // the end of a paragraph is the start of the next
		cut = Cut{Paragraph: place.Paragraph + 1}
		// A scene break there stays with the text it closes.
		for cut.Paragraph < len(paras) && paras[cut.Paragraph].Kind == KindBreak {
			cut.Paragraph++
		}
	}
	end := Cut{Paragraph: len(paras)}
	if cut.Paragraph >= len(paras) || !hasText(between(paras, Cut{}, cut)) || !hasText(between(paras, cut, end)) {
		return Cut{}, fmt.Errorf("%w: a new chapter cannot start at the very start or end of this one", ErrInvalid)
	}
	return cut, nil
}

// snapshotCursorSplit keeps what Undo needs, byte for byte, replacing the snapshot of an earlier split.
func (s *Store) snapshotCursorSplit(id string, undo cursorUndo) error {
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, cursorUndoDir+".tmp")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, dirPerm); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, chapters, undo.Chapter+".json"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, cursorUndoFirst), data, filePerm); err != nil {
		return err
	}
	if err := copyFolder(filepath.Join(dir, historyDir, undo.Chapter), filepath.Join(tmp, historyDir)); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(tmp, cursorUndoFile), undo); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(dir, cursorUndoDir)); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, cursorUndoDir))
}

// undoable returns the snapshot that made Chapter created, when neither Chapter changed since.
func (s *Store) undoable(id string, m Manifest, created string) (cursorUndo, error) {
	dir, err := s.bookDir(id)
	if err != nil {
		return cursorUndo{}, err
	}
	var u cursorUndo
	if err := readJSON(filepath.Join(dir, cursorUndoDir, cursorUndoFile), &u); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return u, ErrNotFound
		}
		return u, err
	}
	if u.Created != created || !ValidID(u.Chapter) {
		return u, ErrNotFound
	}
	for i := 1; i < len(m.Chapters); i++ {
		head, tail := m.Chapters[i-1], m.Chapters[i]
		if head.ID != u.Chapter || tail.ID != u.Created {
			continue
		}
		for _, side := range []struct {
			meta ChapterMeta
			want string
		}{{head, u.Head}, {tail, u.Tail}} {
			c, err := s.readChapter(id, side.meta.ID)
			if err != nil {
				return u, err
			}
			if chapterVersion(side.meta.Title, c.Paragraphs) != side.want {
				return u, errChangedSinceSplit
			}
		}
		return u, nil
	}
	return u, errChangedSinceSplit
}

// UndoSplitAt takes back the split that made Chapter created, while neither Chapter changed since.
func (s *Store) UndoSplitAt(id, created string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return err
	}
	u, err := s.undoable(id, m, created)
	if err != nil {
		return err
	}
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, cursorUndoDir, cursorUndoFirst))
	if err != nil {
		return err
	}
	// The text comes back before the new chapter goes, so a failure leaves it twice, never not at all.
	if err := writeFile(filepath.Join(dir, chapters, u.Chapter+".json"), data); err != nil {
		return err
	}
	kept := m.Chapters[:0]
	for _, cm := range m.Chapters {
		if cm.ID != created {
			kept = append(kept, cm)
		}
	}
	m.Chapters = kept
	if err := s.saveManifest(&m); err != nil {
		return err
	}
	removeChapterFiles(dir, created)
	// The Versions are those from before the split, also when there were none then.
	if err := restoreFolder(filepath.Join(dir, cursorUndoDir, historyDir), filepath.Join(dir, historyDir, u.Chapter)); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(dir, cursorUndoDir))
}
