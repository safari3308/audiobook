package book

import (
	"fmt"
	"strings"
)

// Tests change one paragraph, or split at one, to set up a Book. The app itself saves whole Chapters and
// splits at the cursor, so these are not part of it.

// Split starts a new chapter at paragraph index at (1 <= at < paragraph count). Without a title the
// paragraph names the new chapter (see openChapter). No text is ever removed.
func (s *Store) Split(id, cid string, at int, title string) (ChapterMeta, error) {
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
		title = openChapter(tailParas, false)
	}
	tail := ChapterContent{ID: newCID, Paragraphs: tailParas}
	cur.Paragraphs = cur.Paragraphs[:at]
	// Order matters: the tail file and the manifest are written before the head is truncated, so a
	// failure part-way leaves duplicated paragraphs (recoverable) instead of lost ones.
	meta := m.Chapters[idx].splitOff(newCID, title)
	if err := upsertChapterTx(s.db, id, idx+1, meta, tail); err != nil {
		return ChapterMeta{}, err
	}
	m.Chapters = append(m.Chapters[:idx+1], append([]ChapterMeta{meta}, m.Chapters[idx+1:]...)...)
	if err := s.saveManifest(&m); err != nil {
		return ChapterMeta{}, err
	}
	s.dropHistory(id, cid)
	return meta, s.saveChapter(id, cur)
}

// EditParagraph replaces the text of paragraph n; the new text is cleaned and re-split into sentences.
func (s *Store) EditParagraph(id, cid string, n int, raw string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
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
	if p.Text() != c.Paragraphs[n].Text() {
		if m.Chapters[idx].Kind == KindIntroduction && !m.Chapters[idx].Edited {
			m.Chapters[idx].Edited = true
			if err := s.saveManifest(&m); err != nil {
				return err
			}
		}
	}
	c.Paragraphs[n] = p
	return s.saveChapter(id, c)
}

// DeleteParagraph removes paragraph n. A chapter always keeps at least one paragraph; exclude it instead.
func (s *Store) DeleteParagraph(id, cid string, n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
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
	if len(c.Paragraphs) == 1 {
		return fmt.Errorf("%w: a chapter needs at least one paragraph; exclude the chapter instead", ErrInvalid)
	}
	if m.Chapters[idx].Kind == KindIntroduction && !m.Chapters[idx].Edited {
		m.Chapters[idx].Edited = true
		if err := s.saveManifest(&m); err != nil {
			return err
		}
	}
	c.Paragraphs = append(c.Paragraphs[:n], c.Paragraphs[n+1:]...)
	return s.saveChapter(id, c)
}
