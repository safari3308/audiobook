package book

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/safari3308/audiobook/internal/text"
)

// OpenChapter is a Chapter as the editor shows it.
type OpenChapter struct {
	ChapterMeta
	// Version identifies the title and text. A save names the one it is based on.
	Version string `json:"version"`
	// HeadingTitle is true when the first paragraph is a heading that gives the title: the two are one line.
	HeadingTitle bool        `json:"headingTitle"`
	Paragraphs   []Paragraph `json:"paragraphs"`
	// UndoSplit is true when the split that made this Chapter can still be taken back.
	UndoSplit bool `json:"undoSplit,omitempty"`
	// SplitFrom is then the Chapter the text of this one was split off.
	SplitFrom string `json:"splitFrom,omitempty"`
}

// TextSave is the whole title and text of a Chapter as the editor has them.
type TextSave struct {
	// Base is the Version the text was typed on.
	Base  string `json:"base"`
	Title string `json:"title"`
	// ReadAloud puts the title into the text as its opening heading.
	ReadAloud bool `json:"readAloud"`
	// Paragraphs is the text below the title line.
	Paragraphs []RawParagraph `json:"paragraphs"`
	// Keep keeps the replaced text as a Version whatever its age: the author chose theirs over another one.
	Keep bool `json:"keep"`
	// Formatted is set by a page that knows formatting. A save without it is refused for a formatted Chapter,
	// because it would drop the formatting: the page was loaded before Studio was updated.
	Formatted bool `json:"formatted,omitempty"`
}

// titleEnd is punctuation that separates a title from what follows it; it is not part of the title.
const titleEnd = " :;,-–—."

// sameTitle compares as the text is saved: a title typed or imported in another form of Unicode, or with a
// footnote mark, is still the title of the heading that was cleaned of them.
func sameTitle(a, b string) bool {
	trim := func(s string) string { return strings.TrimRight(text.Clean(s), titleEnd) }
	return trim(a) == trim(b)
}

// givesTitle tells whether an opening heading is where the title comes from.
func givesTitle(paras []Paragraph, title string) bool {
	if len(paras) == 0 || paras[0].Kind != KindHeading {
		return false
	}
	heading := paras[0].Text()
	return sameTitle(heading, title) || sameTitle(splitTitle(heading), title)
}

// chapterVersion has one part for the title and one for the text, so that a save can tell which of the two
// changed since its base.
func chapterVersion(title string, paras []Paragraph) string {
	named := ChapterContent{Paragraphs: []Paragraph{{Sentences: []Sentence{{Text: title}}}}}
	return hashText(named)[:16] + "." + hashText(ChapterContent{Paragraphs: paras})[:16]
}

// overwrites reports whether saving target over current would lose a change made since base: a part that
// neither is what the author typed on nor already is what they want.
func overwrites(current, base, target string) bool {
	c, b, t := strings.Split(current, "."), strings.Split(base, "."), strings.Split(target, ".")
	if len(b) != len(c) {
		return current != target
	}
	for i := range c {
		if c[i] != b[i] && c[i] != t[i] {
			return true
		}
	}
	return false
}

func opened(cm ChapterMeta, paras []Paragraph) OpenChapter {
	return OpenChapter{ChapterMeta: cm, Version: chapterVersion(cm.Title, paras), HeadingTitle: givesTitle(paras, cm.Title), Paragraphs: paras}
}

// Open returns a Chapter for the editor. It writes nothing.
func (s *Store) Open(id, cid string) (OpenChapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	c, err := s.readChapter(id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	out := opened(m.Chapters[idx], c.Paragraphs)
	if u, err := s.undoable(id, m, cid); err == nil {
		out.UndoSplit, out.SplitFrom = true, u.Chapter
	}
	return out, nil
}

// SaveText saves the whole title and text of a Chapter in one transaction. Paragraphs that did not change keep their Sentences,
// and nothing is written when nothing changed. When the Chapter was changed since save.Base in a way the save
// would overwrite, it answers ErrConflict with the present Chapter.
func (s *Store) SaveText(id, cid string, save TextSave) (OpenChapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveTextLocked(id, cid, save)
}

func (s *Store) saveTextLocked(id, cid string, save TextSave) (OpenChapter, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return OpenChapter{}, err
	}
	defer func() { _ = tx.Rollback() }()

	s.manifestReads.Add(1)
	m, err := readManifestTx(tx, id)
	if err != nil {
		return OpenChapter{}, err
	}
	idx := slices.IndexFunc(m.Chapters, func(cm ChapterMeta) bool { return cm.ID == cid })
	if idx < 0 {
		return OpenChapter{}, ErrNotFound
	}
	s.chapterContentReads.Add(1)
	old, err := readChapterContentTx(tx, id, cid)
	if err != nil {
		return OpenChapter{}, err
	}
	cm := m.Chapters[idx]
	if !save.Formatted && Formatted(old.Paragraphs) {
		return OpenChapter{}, fmt.Errorf("%w: this chapter has formatting that this page does not know; reload the page", ErrInvalid)
	}
	title, typed, err := titleAndText(cm.Title, old.Paragraphs, save)
	if err != nil {
		return OpenChapter{}, err
	}
	paras := matchParagraphs(old.Paragraphs, typed, m.Language, func() []Paragraph {
		if v := latestVersionTx(tx, id, cid); v != nil {
			return v.Paragraphs
		}
		return nil
	})
	if !hasText(paras) {
		return OpenChapter{}, fmt.Errorf("%w: a chapter needs some text; delete it or set it to Leave out instead", ErrInvalid)
	}
	current, target := chapterVersion(cm.Title, old.Paragraphs), chapterVersion(title, paras)
	if overwrites(current, save.Base, target) {
		return opened(cm, old.Paragraphs), fmt.Errorf("%w: the chapter was changed elsewhere", ErrConflict)
	}
	textChanged := !slices.EqualFunc(old.Paragraphs, paras, sameParagraph)
	if !textChanged && title == cm.Title {
		return opened(cm, old.Paragraphs), nil
	}
	now := s.now().UTC()
	if err := keepBeforeChangeTx(tx, id, cid, cm.Title, old.Paragraphs, now, save.Keep); err != nil {
		return OpenChapter{}, err
	}
	if cm.Kind == KindIntroduction {
		m.Chapters[idx].Edited = differsFromDetails(m, cid, target)
	}
	if textChanged {
		if err := saveChapterContentTx(tx, id, ChapterContent{ID: cid, Paragraphs: paras}); err != nil {
			return OpenChapter{}, err
		}
	} else {
		paras = old.Paragraphs
	}
	if m.Chapters[idx].Title = title; m.Chapters[idx] != cm {
		m.UpdatedAt = now
		if err := saveManifestTx(tx, &m); err != nil {
			return OpenChapter{}, err
		}
	} else if err := touchBookTx(tx, id, now); err != nil {
		return OpenChapter{}, err
	}
	if err := markChangedTx(tx, id, cid, now); err != nil {
		return OpenChapter{}, err
	}
	if err := tx.Commit(); err != nil {
		return OpenChapter{}, err
	}
	return opened(m.Chapters[idx], paras), nil
}

// differsFromDetails reports whether the version of an Introduction's title and text is not the one the Book
// details give. It counts as edited as long as it is not, so that taking a change back follows the details again.
func differsFromDetails(m Manifest, cid, version string) bool {
	written, content := introduction(m, cid)
	return version != chapterVersion(written, content.Paragraphs)
}

// titleAndText turns what the editor holds into the title and the paragraphs of the Chapter.
func titleAndText(oldTitle string, old []Paragraph, save TextSave) (string, []RawParagraph, error) {
	title := save.Title
	if title != oldTitle {
		title = strings.TrimSpace(title)
	}
	if strings.TrimSpace(title) == "" {
		return "", nil, fmt.Errorf("%w: chapter title is required", ErrInvalid)
	}
	for _, p := range save.Paragraphs {
		if err := checkTyped(p); err != nil {
			return "", nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	if !save.ReadAloud {
		return title, save.Paragraphs, nil
	}
	// The title is taken from the heading as it will be saved, so that the two agree when the Chapter is opened.
	line := text.Clean(save.Title)
	if line == "" {
		return "", nil, fmt.Errorf("%w: chapter title is required", ErrInvalid)
	}
	switch {
	case givesTitle(old, oldTitle) && line == old[0].Text():
		title = oldTitle // the line is the heading as it was: the title stays, however it was shortened
	case title != oldTitle:
		title = titleOf([]rune(line), 0, len([]rune(line)))
		if t := strings.TrimRight(title, titleEnd); t != "" {
			title = t
		}
	}
	return title, append([]RawParagraph{{Kind: KindHeading, Text: save.Title}}, save.Paragraphs...), nil
}

// checkTyped refuses formatting that does not fit: marks outside the text or of an unknown type, and a scene
// break with text.
func checkTyped(p RawParagraph) error {
	if p.Kind == KindBreak && (p.Text != "" || len(p.Marks) > 0) {
		return errors.New("a scene break has no text")
	}
	return text.CheckMarks(p.Text, p.Marks)
}

// sameParagraph compares everything that is stored of two paragraphs but the Sentence ids.
func sameParagraph(a, b Paragraph) bool {
	if a.Kind != b.Kind || !slices.EqualFunc(a.Sentences, b.Sentences, func(x, y Sentence) bool { return x.Text == y.Text }) {
		return false
	}
	_, am := a.Marked()
	_, bm := b.Marked()
	return slices.Equal(am, bm)
}

// paragraphKey is what a paragraph is narrated as: a heading, a scene break, or body text. A quote is narrated
// like any text, so turning one into the other keeps the Sentences.
func paragraphKey(kind, raw string) string {
	if kind != KindHeading && kind != KindBreak {
		kind = KindText
	}
	return kind + "\x00" + raw
}

// reformat gives a paragraph another kind and formatting and keeps its Sentences. marks have positions in its
// text.
func reformat(p Paragraph, kind string, marks []Mark) Paragraph {
	if kind == KindHeading {
		marks = nil
	}
	parts := make([]string, len(p.Sentences))
	for i, s := range p.Sentences {
		parts[i] = s.Text
	}
	split := text.SplitMarks(p.Text(), marks, parts)
	out := Paragraph{Kind: kind, Sentences: slices.Clone(p.Sentences)}
	for i := range out.Sentences {
		out.Sentences[i].Marks = split[i]
	}
	settleMarks(out.Sentences)
	return out
}

// matchParagraphs builds the new paragraphs of a Chapter. One with the text of a present paragraph keeps its
// Sentences, also when a split cut them as buildParagraph would not; only its formatting is taken from what was
// typed. Failing that, earlier is tried: the text before this editing session, so that taking a change back
// gives the narrated Sentences again. The others are built anew; empty ones are dropped.
func matchParagraphs(old []Paragraph, typed []RawParagraph, lang string, earlier func() []Paragraph) []Paragraph {
	for i := range typed {
		if typed[i].Kind != KindHeading && typed[i].Kind != KindBreak {
			typed[i].Kind = bodyKind(typed[i].Kind)
		}
	}
	same := func(p Paragraph, r RawParagraph) bool {
		return paragraphKey(p.Kind, p.Text()) == paragraphKey(r.Kind, r.Text)
	}
	out := make([]*Paragraph, len(typed))
	// The unchanged start and end first, so that equal paragraphs ("* * *") keep their places.
	head := 0
	for head < len(old) && head < len(typed) && same(old[head], typed[head]) {
		out[head] = &old[head]
		head++
	}
	endOld, endNew := len(old), len(typed)
	for endOld > head && endNew > head && same(old[endOld-1], typed[endNew-1]) {
		endOld, endNew = endOld-1, endNew-1
		out[endNew] = &old[endOld]
	}
	pool := map[string][]*Paragraph{}
	add := func(paras []Paragraph) {
		for i := range paras {
			key := paragraphKey(paras[i].Kind, paras[i].Text())
			pool[key] = append(pool[key], &paras[i])
		}
	}
	add(old[head:endOld])
	take := func(key string) *Paragraph {
		found := pool[key]
		if len(found) == 0 {
			return nil
		}
		pool[key] = found[1:]
		return found[0]
	}
	var missing []int
	for i := head; i < endNew; i++ {
		if out[i] = take(paragraphKey(typed[i].Kind, typed[i].Text)); out[i] == nil {
			if out[i] = take(paragraphKey(typed[i].Kind, text.Clean(typed[i].Text))); out[i] == nil {
				missing = append(missing, i)
			}
		}
	}
	if len(missing) > 0 && earlier != nil {
		clear(pool)
		add(earlier())
		for _, i := range missing {
			out[i] = take(paragraphKey(typed[i].Kind, text.Clean(typed[i].Text)))
		}
	}
	var paras []Paragraph
	for i, p := range out {
		r := typed[i]
		switch {
		case r.Kind == KindBreak:
			paras = append(paras, sceneBreak())
		case p != nil:
			// The marks are moved along when the Sentences were found by the cleaned text.
			var marks []Mark
			if p.Text() == r.Text {
				marks = text.Normalize(r.Text, r.Marks)
			} else {
				_, marks = text.CleanMarked(r.Text, r.Marks)
			}
			paras = append(paras, reformat(*p, r.Kind, marks))
		default:
			if built, ok := buildParagraph(r.Kind, r.Text, lang, r.Marks...); ok {
				paras = append(paras, built)
			}
		}
	}
	return paras
}
