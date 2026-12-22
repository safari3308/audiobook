package book

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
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

// SetExcluded includes or excludes the named chapters in one manifest write. An unknown id fails the whole
// call and changes nothing; when every chapter already has the wanted value nothing is written.
func (s *Store) SetExcluded(id string, ids []string, excluded bool) error {
	if len(ids) == 0 {
		return fmt.Errorf("%w: name the chapters to change", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return err
	}
	at := make(map[string]int, len(m.Chapters))
	for i, c := range m.Chapters {
		at[c.ID] = i
	}
	changed := false
	for _, cid := range ids {
		i, ok := at[cid]
		if !ok {
			return fmt.Errorf("%w: unknown chapter in the request", ErrInvalid)
		}
		if m.Chapters[i].Excluded != excluded {
			m.Chapters[i].Excluded = excluded
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveManifest(&m)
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

// Split starts a new chapter at paragraph index at (1 <= at < paragraph count). Without a title the
// paragraph names the new chapter (see openChapter). No text is ever removed.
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
		title = openChapter(tailParas)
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

// SplitMany starts a new chapter at every paragraph index in at, titled from that paragraph, in one
// atomic write (see openChapter). No text is ever removed.
// Indexes outside 1 <= n < paragraph count are invalid and nothing is changed.
func (s *Store) SplitMany(id, cid string, at []int) ([]ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return nil, err
	}
	cur, err := s.readChapter(id, cid)
	if err != nil {
		return nil, err
	}
	plan, err := planSplit(cur, m.Chapters[idx].Excluded, at)
	if err != nil {
		return nil, err
	}
	// Same ordering as Split: new files and the manifest first, the truncated head last.
	for _, t := range plan.tails {
		if err := s.saveChapter(id, t); err != nil {
			return nil, err
		}
	}
	m.Chapters = append(m.Chapters[:idx+1], append(append([]ChapterMeta(nil), plan.metas...), m.Chapters[idx+1:]...)...)
	if err := s.saveManifest(&m); err != nil {
		return nil, err
	}
	return plan.metas, s.saveChapter(id, plan.head)
}

// splitPlan is the outcome of cutting one chapter, computed without touching the disk.
type splitPlan struct {
	metas []ChapterMeta
	tails []ChapterContent
	head  ChapterContent // the chapter itself, truncated before the first cut
}

// planSplit works out the new chapters for cuts at the paragraph indexes in at.
func planSplit(cur ChapterContent, excluded bool, at []int) (splitPlan, error) {
	n := len(cur.Paragraphs)
	seen := map[int]bool{}
	var cuts []int
	for _, a := range at {
		if a < 1 || a >= n {
			return splitPlan{}, fmt.Errorf("%w: paragraph must be between 1 and %d", ErrInvalid, n-1)
		}
		if !seen[a] {
			seen[a] = true
			cuts = append(cuts, a)
		}
	}
	if len(cuts) == 0 {
		return splitPlan{}, fmt.Errorf("%w: no paragraphs to split at", ErrInvalid)
	}
	sort.Ints(cuts)
	plan := splitPlan{metas: make([]ChapterMeta, len(cuts)), tails: make([]ChapterContent, len(cuts))}
	for i, c := range cuts {
		end := n
		if i+1 < len(cuts) {
			end = cuts[i+1]
		}
		paras := append([]Paragraph(nil), cur.Paragraphs[c:end]...)
		title := openChapter(paras)
		newCID, err := newID()
		if err != nil {
			return splitPlan{}, err
		}
		plan.tails[i] = ChapterContent{ID: newCID, Paragraphs: paras}
		plan.metas[i] = ChapterMeta{ID: newCID, Title: title, Excluded: excluded}
	}
	plan.head = ChapterContent{ID: cur.ID, Paragraphs: cur.Paragraphs[:cuts[0]]}
	return plan, nil
}

// openChapter returns the title that the first paragraph gives a chapter starting with paras. A short body
// paragraph becomes the chapter's opening heading; a long one stays as text and only lends its first
// words. It changes paras in place and never drops a paragraph.
func openChapter(paras []Paragraph) string {
	title, cut := cutTitle(paras[0].Text())
	if !cut {
		paras[0].Kind = KindHeading
	}
	return title
}

// maxSplitTitle is the longest chapter title derived from a paragraph, in characters.
const maxSplitTitle = 80

// splitTitle turns paragraph text into a chapter title, cut at a word boundary with an ellipsis when long.
func splitTitle(raw string) string {
	title, _ := cutTitle(raw)
	return title
}

// cutTitle is splitTitle that also reports whether the text was too long and had to be cut.
func cutTitle(raw string) (string, bool) {
	t := strings.Join(strings.Fields(raw), " ")
	r := []rune(t)
	if len(r) <= maxSplitTitle {
		return t, false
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
	return cut + "…", true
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
