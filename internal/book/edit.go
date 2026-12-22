package book

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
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
		if c := &m.Chapters[idx]; c.Kind == KindIntroduction && c.Title != t {
			c.Edited = true
		}
		m.Chapters[idx].Title = t
	}
	if excluded != nil {
		m.Chapters[idx].setExcluded(*excluded)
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
			m.Chapters[i].setExcluded(excluded)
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
	if m.Chapters[idx].Kind == KindIntroduction || next.Kind == KindIntroduction {
		return errIntroductionShape
	}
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
	s.dropHistory(id, cid)
	s.dropHistory(id, next.ID)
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
		title = openChapter(tailParas)
	}
	tail := ChapterContent{ID: newCID, Paragraphs: tailParas}
	cur.Paragraphs = cur.Paragraphs[:at]
	// Order matters: the tail file and the manifest are written before the head is truncated, so a
	// failure part-way leaves duplicated paragraphs (recoverable) instead of lost ones.
	if err := s.saveChapter(id, tail); err != nil {
		return ChapterMeta{}, err
	}
	meta := ChapterMeta{ID: newCID, Title: title, Excluded: m.Chapters[idx].excludesNew()}
	m.Chapters = append(m.Chapters[:idx+1], append([]ChapterMeta{meta}, m.Chapters[idx+1:]...)...)
	if err := s.saveManifest(&m); err != nil {
		return ChapterMeta{}, err
	}
	s.dropHistory(id, cid)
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
	if m.Chapters[idx].Kind == KindIntroduction {
		return nil, errIntroductionShape
	}
	cur, err := s.readChapter(id, cid)
	if err != nil {
		return nil, err
	}
	plan, err := planSplit(cur, m.Chapters[idx].excludesNew(), atParagraphs(at))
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
	s.dropHistory(id, cid)
	return plan.metas, s.saveChapter(id, plan.head)
}

// splitPlan is the outcome of cutting one chapter, computed without touching the disk.
type splitPlan struct {
	metas []ChapterMeta
	tails []ChapterContent
	head  ChapterContent // the chapter itself, truncated before the first cut
}

// atParagraphs turns paragraph indexes into cuts that follow the rule for whole paragraphs (see openChapter).
func atParagraphs(indexes []int) []Cut {
	cuts := make([]Cut, len(indexes))
	for i, p := range indexes {
		cuts[i].Paragraph = p
	}
	return cuts
}

// planSplit works out the new chapters for cuts in a chapter. The pieces hold every word of the chapter in
// the old order; only a space at a cut goes.
func planSplit(cur ChapterContent, excluded bool, at []Cut) (splitPlan, error) {
	n := len(cur.Paragraphs)
	type place struct{ paragraph, offset int }
	seen := map[place]bool{}
	texts := map[int][]rune{}
	var cuts []Cut
	for _, c := range at {
		if c.HeadingEnd != 0 {
			if c.Paragraph >= 0 && c.Paragraph < n && texts[c.Paragraph] == nil {
				texts[c.Paragraph] = []rune(cur.Paragraphs[c.Paragraph].Text())
			}
			if err := checkCut(c, texts[c.Paragraph]); err != nil {
				return splitPlan{}, err
			}
		} else if c.Paragraph < 1 || c.Paragraph >= n {
			return splitPlan{}, fmt.Errorf("%w: paragraph must be between 1 and %d", ErrInvalid, n-1)
		}
		if p := (place{c.Paragraph, c.Offset}); !seen[p] {
			seen[p] = true
			cuts = append(cuts, c)
		}
	}
	if len(cuts) == 0 {
		return splitPlan{}, fmt.Errorf("%w: no paragraphs to split at", ErrInvalid)
	}
	sort.Slice(cuts, func(i, j int) bool {
		if cuts[i].Paragraph != cuts[j].Paragraph {
			return cuts[i].Paragraph < cuts[j].Paragraph
		}
		return cuts[i].Offset < cuts[j].Offset
	})
	plan := splitPlan{metas: make([]ChapterMeta, len(cuts)), tails: make([]ChapterContent, len(cuts))}
	for i, c := range cuts {
		end := Cut{Paragraph: n}
		if i+1 < len(cuts) {
			end = cuts[i+1]
		}
		paras, title := pieceAt(cur.Paragraphs, c, end)
		newCID, err := newID()
		if err != nil {
			return splitPlan{}, err
		}
		plan.tails[i] = ChapterContent{ID: newCID, Paragraphs: paras}
		plan.metas[i] = ChapterMeta{ID: newCID, Title: title, Excluded: excluded}
	}
	plan.head = ChapterContent{ID: cur.ID, Paragraphs: between(cur.Paragraphs, Cut{}, cuts[0])}
	return plan, nil
}

// checkCut makes sure that a cut at an exact place still finds its text there. runes is the text of its
// paragraph, nil when there is no such paragraph any more.
func checkCut(c Cut, runes []rune) error {
	if c.Text == "" || c.Paragraph < 0 || c.Offset < 0 || c.Paragraph == 0 && c.Offset == 0 {
		return fmt.Errorf("%w: a cut needs a place after the start of the chapter and the text found there", ErrInvalid)
	}
	want := utf8.RuneCountInString(c.Text)
	if c.Offset > len(runes)-want || string(runes[c.Offset:c.Offset+want]) != c.Text ||
		c.Hash != "" && c.Hash != paragraphHash(string(runes)) {
		return fmt.Errorf("%w: the text of a chapter changed since the search; search again", ErrConflict)
	}
	h := c.HeadingEnd
	if h <= c.Offset || h > len(runes) || strings.TrimSpace(string(runes[c.Offset:h])) == "" ||
		c.Offset > 0 && strings.TrimSpace(string(runes[:c.Offset])) == "" {
		return fmt.Errorf("%w: the heading must end after its start and inside its paragraph", ErrInvalid)
	}
	if h < len(runes) && wordRune(runes[h-1]) && wordRune(runes[h]) {
		return fmt.Errorf("%w: the heading must not end inside a word", ErrInvalid)
	}
	return nil
}

// pieceAt returns the paragraphs from one cut to the next as a new chapter, with its title.
func pieceAt(all []Paragraph, from, to Cut) ([]Paragraph, string) {
	paras := between(all, from, to)
	if from.HeadingEnd == 0 && !(to.Paragraph == from.Paragraph && to.Offset > 0) {
		return paras, openChapter(paras)
	}
	source := all[from.Paragraph]
	runes := []rune(source.Text())
	limit, end := len(runes), from.HeadingEnd
	if to.Paragraph == from.Paragraph {
		limit = to.Offset
	}
	if end == 0 || end > limit {
		end = limit // the next chapter starts before this heading would end
	}
	title := titleOf(runes, from.Offset, end)
	heading, _ := partOf(source, from.Offset, end)
	heading.Kind = KindHeading
	opened := []Paragraph{heading}
	if rest, ok := partOf(source, end, limit); ok {
		if rest.Kind == KindHeading { // a heading is one sentence; as text it has to be split again
			rest = Paragraph{Kind: KindText, Sentences: resplit(rest.Text())}
		}
		opened = append(opened, rest)
	}
	return append(opened, paras[1:]...), title
}

// between copies the paragraphs from one place up to another, cutting the ones a place lies in.
func between(all []Paragraph, from, to Cut) []Paragraph {
	var out []Paragraph
	for i := from.Paragraph; i < len(all) && i <= to.Paragraph; i++ {
		start, end := 0, -1
		if i == from.Paragraph {
			start = from.Offset
		}
		if i == to.Paragraph {
			end = to.Offset
		}
		if start == 0 && end < 0 {
			out = append(out, all[i])
		} else if p, ok := partOf(all[i], start, end); ok {
			out = append(out, p)
		}
	}
	return out
}

// partOf returns the part of a paragraph between two positions; end < 0 means up to its end. Sentences that
// are not cut stay exactly as they are. It is false when there is no text between the positions.
func partOf(p Paragraph, start, end int) (Paragraph, bool) {
	out := Paragraph{Kind: p.Kind}
	at := 0
	for _, s := range p.Sentences {
		length := utf8.RuneCountInString(s.Text)
		from, to := max(start-at, 0), length
		if end >= 0 {
			to = min(end-at, length)
		}
		at += length + 1
		if from >= to {
			continue
		}
		if from == 0 && to == length {
			out.Sentences = append(out.Sentences, s)
			continue
		}
		piece := strings.TrimSpace(string([]rune(s.Text)[from:to]))
		if piece == "" {
			continue
		}
		if p.Kind == KindHeading {
			out.Sentences = append(out.Sentences, Sentence{Text: piece})
		} else {
			out.Sentences = append(out.Sentences, resplit(piece)...)
		}
	}
	return out, len(out.Sentences) > 0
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
		if err := s.markEdited(&m, idx); err != nil {
			return err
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
	if err := s.markEdited(&m, idx); err != nil {
		return err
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
