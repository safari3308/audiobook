package book

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// UpdateChapter changes a chapter's title and/or exclusion flag. Nil fields are left alone.
func (s *Store) UpdateChapter(id, cid string, title *string, excluded *bool) (ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return ChapterMeta{}, err
	}
	if title != nil {
		t := strings.TrimSpace(*title)
		if t == "" {
			return ChapterMeta{}, fmt.Errorf("%w: chapter title is required", ErrInvalid)
		}
		m.Chapters[idx].Title = t
	}
	if excluded != nil {
		m.Chapters[idx].Excluded = *excluded
	}
	return m.Chapters[idx], s.saveManifest(&m)
}

// MergeNext appends the following chapter to this one and removes it.
func (s *Store) MergeNext(id, cid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return err
	}
	if idx+1 >= len(m.Chapters) {
		return fmt.Errorf("%w: this is the last chapter", ErrInvalid)
	}
	next := m.Chapters[idx+1]
	cur, err := s.readChapter(id, cid)
	if err != nil {
		return err
	}
	nxt, err := s.readChapter(id, next.ID)
	if err != nil {
		return err
	}
	cur.Paragraphs = append(cur.Paragraphs, nxt.Paragraphs...)
	if err := s.saveChapter(id, cur); err != nil {
		return err
	}
	m.Chapters = append(m.Chapters[:idx+1], m.Chapters[idx+2:]...)
	if err := s.saveManifest(&m); err != nil {
		return err
	}
	dir, _ := s.bookDir(id)
	_ = os.Remove(filepath.Join(dir, chapters, next.ID+".json"))
	return nil
}

// Split starts a new chapter at paragraph index at (1 <= at < paragraph count).
func (s *Store) Split(id, cid string, at int, title string) (ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return ChapterMeta{}, err
	}
	cur, err := s.readChapter(id, cid)
	if err != nil {
		return ChapterMeta{}, err
	}
	if at < 1 || at >= len(cur.Paragraphs) {
		return ChapterMeta{}, fmt.Errorf("%w: paragraph must be between 1 and %d", ErrInvalid, len(cur.Paragraphs)-1)
	}
	newCID, err := newID()
	if err != nil {
		return ChapterMeta{}, err
	}
	title = strings.TrimSpace(title)
	tailParas := append([]Paragraph(nil), cur.Paragraphs[at:]...)
	if title == "" {
		// No explicit title: the clicked paragraph names the new chapter. A heading stays in the body
		// so narration still speaks it; a body paragraph moves out so it is not narrated twice.
		title = splitTitle(tailParas[0].Text())
		if tailParas[0].Kind != KindHeading {
			if len(tailParas) == 1 {
				return ChapterMeta{}, fmt.Errorf("%w: a chapter cannot start at its last paragraph unless it is a heading", ErrInvalid)
			}
			tailParas = tailParas[1:]
		}
	}
	tail := ChapterContent{ID: newCID, Paragraphs: tailParas}
	cur.Paragraphs = cur.Paragraphs[:at]
	// Order matters: the tail file and the manifest are written before the head is truncated, so a
	// failure part-way leaves duplicated paragraphs (recoverable) instead of lost ones.
	if err := s.saveChapter(id, tail); err != nil {
		return ChapterMeta{}, err
	}
	meta := ChapterMeta{ID: newCID, Title: title, Excluded: m.Chapters[idx].Excluded}
	m.Chapters = append(m.Chapters[:idx+1], append([]ChapterMeta{meta}, m.Chapters[idx+1:]...)...)
	if err := s.saveManifest(&m); err != nil {
		return ChapterMeta{}, err
	}
	return meta, s.saveChapter(id, cur)
}

// maxSplitTitle is the longest chapter title derived from a paragraph, in characters.
const maxSplitTitle = 80

// splitTitle turns paragraph text into a chapter title, cut at a word boundary with an ellipsis when long.
func splitTitle(raw string) string {
	t := strings.Join(strings.Fields(raw), " ")
	r := []rune(t)
	if len(r) <= maxSplitTitle {
		return t
	}
	cut := string(r[:maxSplitTitle])
	if r[maxSplitTitle] != ' ' {
		if i := strings.LastIndex(cut, " "); i > 0 {
			cut = cut[:i]
		}
	}
	if trimmed := strings.TrimRight(cut, " ,;:."); trimmed != "" {
		cut = trimmed
	}
	return cut + "…"
}

// EditParagraph replaces the text of paragraph n; the new text is cleaned and re-split into sentences.
func (s *Store) EditParagraph(id, cid string, n int, raw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, _, err := s.locate(id, cid)
	if err != nil {
		return err
	}
	c, err := s.readChapter(id, cid)
	if err != nil {
		return err
	}
	if n < 0 || n >= len(c.Paragraphs) {
		return fmt.Errorf("%w: no paragraph %d", ErrNotFound, n)
	}
	p, ok := buildParagraph(c.Paragraphs[n].Kind, raw, m.Language)
	if !ok {
		return fmt.Errorf("%w: paragraph text is empty", ErrInvalid)
	}
	c.Paragraphs[n] = p
	return s.saveChapter(id, c)
}

// DeleteParagraph removes paragraph n. A chapter always keeps at least one paragraph; exclude it instead.
func (s *Store) DeleteParagraph(id, cid string, n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.locate(id, cid); err != nil {
		return err
	}
	c, err := s.readChapter(id, cid)
	if err != nil {
		return err
	}
	if n < 0 || n >= len(c.Paragraphs) {
		return fmt.Errorf("%w: no paragraph %d", ErrNotFound, n)
	}
	if len(c.Paragraphs) == 1 {
		return fmt.Errorf("%w: a chapter needs at least one paragraph; exclude the chapter instead", ErrInvalid)
	}
	c.Paragraphs = append(c.Paragraphs[:n], c.Paragraphs[n+1:]...)
	return s.saveChapter(id, c)
}

// locate returns the manifest and the index of chapter cid.
func (s *Store) locate(id, cid string) (Manifest, int, error) {
	m, err := s.readManifest(id)
	if err != nil {
		return Manifest{}, 0, err
	}
	for i, cm := range m.Chapters {
		if cm.ID == cid {
			return m, i, nil
		}
	}
	return Manifest{}, 0, ErrNotFound
}
