package book

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/text"
)

// UpdateChapter changes a chapter's title and/or choice. Nil fields are left alone.
func (s *Store) UpdateChapter(id, cid string, title *string, choice *Choice) (ChapterMeta, error) {
	if choice != nil {
		if err := choice.valid(); err != nil {
			return ChapterMeta{}, err
		}
	}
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
	if choice != nil {
		m.Chapters[idx].setChoice(*choice)
	}
	return m.Chapters[idx], s.saveManifest(&m)
}

// SetChoice sets the choice of the named chapters in one manifest write. An unknown id fails the whole call and
// changes nothing; when every chapter already has the choice nothing is written.
func (s *Store) SetChoice(id string, ids []string, choice Choice) error {
	if len(ids) == 0 {
		return fmt.Errorf("%w: name the chapters to change", ErrInvalid)
	}
	if err := choice.valid(); err != nil {
		return err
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
		if m.Chapters[i].setChoice(choice) {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveManifest(&m)
}

// MergeNext appends the following chapter to this one and removes it in one transaction.
func (s *Store) MergeNext(id, cid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	idx := slices.IndexFunc(m.Chapters, func(cm ChapterMeta) bool { return cm.ID == cid })
	if idx < 0 {
		return ErrNotFound
	}
	if idx+1 >= len(m.Chapters) {
		return fmt.Errorf("%w: this is the last chapter", ErrInvalid)
	}
	next := m.Chapters[idx+1]
	if m.Chapters[idx].Kind == KindIntroduction || next.Kind == KindIntroduction {
		return errIntroductionShape
	}
	s.chapterContentReads.Add(2)
	cur, err := readChapterContentTx(tx, id, cid)
	if err != nil {
		return err
	}
	nxt, err := readChapterContentTx(tx, id, next.ID)
	if err != nil {
		return err
	}
	cur.Paragraphs = append(cur.Paragraphs, nxt.Paragraphs...)
	if err := saveChapterContentTx(tx, id, cur); err != nil {
		return err
	}
	m.Chapters = append(m.Chapters[:idx+1], m.Chapters[idx+2:]...)
	m.UpdatedAt = s.now().UTC()
	if err := saveManifestTx(tx, &m); err != nil {
		return err
	}
	if err := dropHistoryTx(tx, id, cid); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if dir, derr := s.bookDir(id); derr == nil {
		removeChapterFiles(dir, next.ID)
	}
	return nil
}

// SplitMany starts a new chapter at every paragraph index in at, titled from that paragraph, in one
// transaction (see openChapter). No text is ever removed.
// Indexes outside 1 <= n < paragraph count are invalid and nothing is changed.
func (s *Store) SplitMany(id, cid string, at []int) ([]ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return nil, err
	}
	idx := slices.IndexFunc(m.Chapters, func(cm ChapterMeta) bool { return cm.ID == cid })
	if idx < 0 {
		return nil, ErrNotFound
	}
	if m.Chapters[idx].Kind == KindIntroduction {
		return nil, errIntroductionShape
	}
	s.chapterContentReads.Add(1)
	cur, err := readChapterContentTx(tx, id, cid)
	if err != nil {
		return nil, err
	}
	plan, err := planSplit(cur, m.Chapters[idx], atParagraphs(at))
	if err != nil {
		return nil, err
	}
	for i, t := range plan.tails {
		if err := upsertChapterTx(tx, id, idx+1+i, plan.metas[i], t); err != nil {
			return nil, err
		}
	}
	m.Chapters = append(m.Chapters[:idx+1], append(append([]ChapterMeta(nil), plan.metas...), m.Chapters[idx+1:]...)...)
	m.UpdatedAt = s.now().UTC()
	if err := saveManifestTx(tx, &m); err != nil {
		return nil, err
	}
	if err := saveChapterContentTx(tx, id, plan.head); err != nil {
		return nil, err
	}
	if err := dropHistoryTx(tx, id, cid); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return plan.metas, nil
}

// splitPlan is the outcome of cutting one chapter, computed without touching the disk.
type splitPlan struct {
	metas []ChapterMeta
	tails []ChapterContent
	head  ChapterContent // the chapter itself, truncated before the first cut
	// opened is false when the lowest cut asked for was left out, so the head holds its heading.
	opened bool
}

// atParagraphs turns paragraph indexes into cuts that follow the rule for whole paragraphs (see openChapter).
func atParagraphs(indexes []int) []Cut {
	cuts := make([]Cut, len(indexes))
	for i, p := range indexes {
		cuts[i].Paragraph = p
	}
	return cuts
}

// errNothingToCut means that every cut would leave a Chapter of nothing but scene breaks.
var errNothingToCut = fmt.Errorf("%w: a new chapter would have no text", ErrInvalid)

// planSplit works out the new chapters for cuts in a chapter. The pieces hold every word of the chapter in
// the old order; only a space at a cut goes.
func planSplit(cur ChapterContent, from ChapterMeta, at []Cut) (splitPlan, error) {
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
	lowest := cuts[0]
	cuts = cutsWithText(cur.Paragraphs, cuts)
	if len(cuts) == 0 {
		return splitPlan{}, errNothingToCut
	}
	plan := splitPlan{metas: make([]ChapterMeta, len(cuts)), tails: make([]ChapterContent, len(cuts)), opened: cuts[0] == lowest}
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
		plan.metas[i] = from.splitOff(newCID, title)
	}
	plan.head = ChapterContent{ID: cur.ID, Paragraphs: between(cur.Paragraphs, Cut{}, cuts[0])}
	return plan, nil
}

// cutsWithText leaves out the cuts that would make a Chapter of nothing but scene breaks; they stay with a
// neighbouring piece.
func cutsWithText(all []Paragraph, cuts []Cut) []Cut {
	var out []Cut
	last := Cut{}
	for _, c := range cuts {
		if hasText(between(all, last, c)) {
			out, last = append(out, c), c
		}
	}
	for len(out) > 0 && !hasText(between(all, out[len(out)-1], Cut{Paragraph: len(all)})) {
		out = out[:len(out)-1]
	}
	return out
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
		return paras, openChapter(paras, from.Offset > 0)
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
	opened := []Paragraph{asHeading(heading)}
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
		lead := utf8.RuneCountInString(string([]rune(s.Text)[from:to])) - utf8.RuneCountInString(strings.TrimLeftFunc(string([]rune(s.Text)[from:to]), unicode.IsSpace))
		marks := text.CutMarks(s.Text, s.Marks, from+lead, from+lead+utf8.RuneCountInString(piece))
		parts := []Sentence{{Text: piece}}
		if p.Kind != KindHeading {
			parts = resplit(piece)
		}
		names := make([]string, len(parts))
		for i, part := range parts {
			names[i] = part.Text
		}
		for i, m := range text.SplitMarks(piece, marks, names) {
			parts[i].Marks = m
		}
		out.Sentences = append(out.Sentences, parts...)
	}
	settleMarks(out.Sentences)
	return out, len(out.Sentences) > 0
}

// openChapter returns the title that the first paragraph with text gives a chapter starting with paras. A short
// body paragraph at the very start becomes the chapter's opening heading; a long one stays as text and only
// lends its first words, and so does one whose formatting a heading would lose. cutInside is true when the
// paragraph is the second part of a cut one. It changes paras in place and never drops a paragraph.
func openChapter(paras []Paragraph, cutInside bool) string {
	i := slices.IndexFunc(paras, func(p Paragraph) bool { return len(p.Sentences) > 0 })
	if i < 0 {
		return ""
	}
	title, cut := cutTitle(paras[i].Text())
	// Scene breaks before the first words are not a paragraph of the text.
	if !hasText(paras[:i]) && !cut && mayBecomeHeading(paras[i], cutInside) {
		paras[i] = asHeading(paras[i])
	}
	return title
}

// mayBecomeHeading reports whether a paragraph can be promoted to a heading. A quote stays a quote. Formatting of
// some words, or a line break, is meant; a whole line in bold or italic is how a heading is often written.
func mayBecomeHeading(p Paragraph, cutInside bool) bool {
	body, marks := p.Marked()
	if p.Kind == KindQuote {
		return false
	}
	n := utf8.RuneCountInString(body)
	for _, m := range marks {
		if cutInside || m.T == text.MarkBreak || m.S != 0 || m.E != n {
			return false
		}
	}
	return true
}

// asHeading is a paragraph as a heading, which holds plain text. It leaves the given one as it is.
func asHeading(p Paragraph) Paragraph {
	out := Paragraph{Kind: KindHeading, Sentences: slices.Clone(p.Sentences)}
	for i := range out.Sentences {
		out.Sentences[i].Marks = nil
	}
	return out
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
