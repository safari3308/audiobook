package book

import (
	"fmt"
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

// SplitAt starts a new Chapter at the cursor in one transaction: everything after it moves there, and no
// text is lost. A short first paragraph becomes the new Chapter's heading and title; a long one only lends
// it its first words.
func (s *Store) SplitAt(id, cid string, place SplitPlace) (ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return ChapterMeta{}, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return ChapterMeta{}, err
	}
	idx := -1
	for i, cm := range m.Chapters {
		if cm.ID == cid {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ChapterMeta{}, ErrNotFound
	}
	if m.Chapters[idx].Kind == KindIntroduction {
		return ChapterMeta{}, errIntroductionShape
	}
	s.chapterContentReads.Add(1)
	cur, err := readChapterContentTx(tx, id, cid)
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
	meta := m.Chapters[idx].splitOff(newCID, openChapter(tail.Paragraphs, cut.Offset > 0))
	// Compute chapterVersion on reindexed copies so undoable matches the saved rows.
	reindex(head.Paragraphs)
	reindex(tail.Paragraphs)
	undo := cursorUndo{Chapter: cid, Created: newCID, Head: chapterVersion(m.Chapters[idx].Title, head.Paragraphs), Tail: chapterVersion(meta.Title, tail.Paragraphs)}
	hb, err := backupHistoryTx(tx, id, cid)
	if err != nil {
		return ChapterMeta{}, err
	}
	if err := saveUndoSnapshotTx(tx, id, undoKindCursorSplit, cursorUndoSnapshot{Undo: undo, Chapter: cur, History: hb}); err != nil {
		return ChapterMeta{}, err
	}
	if err := upsertChapterTx(tx, id, idx+1, meta, tail); err != nil {
		return ChapterMeta{}, err
	}
	m.Chapters = append(m.Chapters[:idx+1], append([]ChapterMeta{meta}, m.Chapters[idx+1:]...)...)
	m.UpdatedAt = s.now().UTC()
	if err := saveManifestTx(tx, &m); err != nil {
		return ChapterMeta{}, err
	}
	if err := saveChapterContentTx(tx, id, head); err != nil {
		return ChapterMeta{}, err
	}
	if err := dropHistoryTx(tx, id, cid); err != nil {
		return ChapterMeta{}, err
	}
	if err := tx.Commit(); err != nil {
		return ChapterMeta{}, err
	}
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

// undoable returns the snapshot that made Chapter created, when neither Chapter changed since.
func (s *Store) undoable(id string, m Manifest, created string) (cursorUndo, error) {
	snap, err := s.undoableTx(s.db, id, m, created)
	return snap.Undo, err
}

func (s *Store) undoableTx(q dbExec, id string, m Manifest, created string) (cursorUndoSnapshot, error) {
	var snap cursorUndoSnapshot
	if err := loadUndoSnapshotTx(q, id, undoKindCursorSplit, &snap); err != nil {
		return cursorUndoSnapshot{}, err
	}
	u := snap.Undo
	if u.Created != created || !ValidID(u.Chapter) {
		return cursorUndoSnapshot{}, ErrNotFound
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
			s.chapterContentReads.Add(1)
			c, err := readChapterContentTx(q, id, side.meta.ID)
			if err != nil {
				return cursorUndoSnapshot{}, err
			}
			if chapterVersion(side.meta.Title, c.Paragraphs) != side.want {
				return cursorUndoSnapshot{}, errChangedSinceSplit
			}
		}
		return snap, nil
	}
	return cursorUndoSnapshot{}, errChangedSinceSplit
}

// UndoSplitAt takes back the split that made Chapter created in one transaction, while neither Chapter changed since.
func (s *Store) UndoSplitAt(id, created string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return err
	}
	snap, err := s.undoableTx(tx, id, m, created)
	if err != nil {
		return err
	}
	u := snap.Undo
	readMarks(snap.Chapter.Paragraphs)
	if err := saveChapterContentTx(tx, id, snap.Chapter); err != nil {
		return err
	}
	kept := m.Chapters[:0]
	for _, cm := range m.Chapters {
		if cm.ID != created {
			kept = append(kept, cm)
		}
	}
	m.Chapters = kept
	m.UpdatedAt = s.now().UTC()
	if err := saveManifestTx(tx, &m); err != nil {
		return err
	}
	if err := restoreHistoryTx(tx, id, u.Chapter, snap.History); err != nil {
		return err
	}
	if err := deleteUndoSnapshotTx(tx, id, undoKindCursorSplit); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	removeChapterFiles(dir, created)
	return nil
}
