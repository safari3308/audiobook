package book

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// KindIntroduction marks the Introduction: the short Chapter at the start of a Book that Studio writes from the
// Book details (spec 025). There is at most one and it is always first.
const KindIntroduction = "introduction"

var errIntroductionShape = fmt.Errorf("%w: the Introduction cannot be split or merged", ErrInvalid)

// maxVoiceName bounds the saved display name of a voice, in characters.
const maxVoiceName = 100

// technicalVoice is an id meant for programs ("xiaoao", "af_heart"): it sounds wrong when spoken.
var technicalVoice = regexp.MustCompile(`^[a-z0-9_.\-]+$`)

func cleanVoiceName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > maxVoiceName {
		return ""
	}
	return name
}

// spokenVoice is the voice name the Introduction says, or empty when the voice has only a technical id. A
// built-in voice is known by its id, which is a name, after the engine part that Vocadock put in front of the
// ids of its VieNeu voices.
func spokenVoice(m Manifest) string {
	bare := strings.TrimPrefix(m.Voice, "vieneu:")
	name := m.VoiceName
	if name == "" || name == m.Voice {
		name = bare
	}
	// A service may name a voice by its id without the engine part.
	if name == bare && technicalVoice.MatchString(name) {
		return ""
	}
	return name
}

type introductionWords struct {
	title, author, translators, editors, voice string
}

var introductionText = map[string]introductionWords{
	"vi": {title: "Giới thiệu", author: "Tác giả: %s", translators: "Người dịch: %s", editors: "Biên tập: %s", voice: "Giọng đọc: %s"},
	"en": {title: "Introduction", author: "Written by %s", translators: "Translated by %s", editors: "Edited by %s", voice: "Narrated by %s"},
}

// introduction writes the Introduction from the Book details: its title and one paragraph per line, leaving out
// lines without a value. Compilers, publishers, other Contributors and Credits are never spoken.
func introduction(m Manifest, cid string) (string, ChapterContent) {
	words, ok := introductionText[m.Language]
	if !ok {
		words = introductionText["en"]
	}
	named := func(role string) string {
		var names []string
		for _, c := range m.Contributors {
			if c.Role == role {
				names = append(names, c.Name)
			}
		}
		return strings.Join(names, ", ")
	}
	content := ChapterContent{ID: cid}
	for _, line := range []struct{ format, value string }{
		{"%s", m.Title},
		{words.author, m.Author},
		{words.translators, named(RoleTranslator)},
		{words.editors, named(RoleEditor)},
		{words.voice, spokenVoice(m)},
	} {
		if line.value == "" {
			continue
		}
		text := fmt.Sprintf(line.format, line.value)
		if last, _ := utf8.DecodeLastRuneInString(text); !strings.ContainsRune(".!?…", last) {
			text += "."
		}
		if p, ok := buildParagraph(KindText, text, m.Language); ok {
			content.Paragraphs = append(content.Paragraphs, p)
		}
	}
	reindex(content.Paragraphs)
	return words.title, content
}

// introductionAt is the index of the Introduction, or -1.
func (m Manifest) introductionAt() int {
	return slices.IndexFunc(m.Chapters, func(c ChapterMeta) bool { return c.Kind == KindIntroduction })
}

// firstOfText is the index of the first Chapter of the book's own text.
func (m Manifest) firstOfText() int {
	if len(m.Chapters) > 0 && m.Chapters[0].Kind == KindIntroduction {
		return 1
	}
	return 0
}

// followDetails rewrites an Introduction that the author has not edited, in memory and on disk. The caller saves
// the manifest.
func (s *Store) followDetails(m *Manifest) error {
	i := m.introductionAt()
	if i < 0 || m.Chapters[i].Edited {
		return nil
	}
	cid := m.Chapters[i].ID
	title, content := introduction(*m, cid)
	m.Chapters[i].Title = title
	old, err := s.readChapter(m.ID, cid)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil && hashText(old) == hashText(content) {
		return nil
	}
	rewritten := err == nil
	if err := s.saveChapter(m.ID, content); err != nil {
		return err
	}
	if rewritten && s.introductionRewritten != nil {
		s.introductionRewritten(m.ID, cid, title)
	}
	return nil
}

// OnIntroductionRewritten sets what is told when an Introduction gets new text. Call it before the Store is
// used. f runs under the Store's lock: it must not wait or call the Store.
func (s *Store) OnIntroductionRewritten(f func(bookID, chapterID, title string)) {
	s.introductionRewritten = f
}

// markEdited records that the author changed the Introduction by hand. It is saved before the text is, so no
// failure in between can leave hand-written text that a later change of the details would replace.
func (s *Store) markEdited(m *Manifest, i int) error {
	if c := &m.Chapters[i]; c.Kind != KindIntroduction || c.Edited {
		return nil
	}
	m.Chapters[i].Edited = true
	return s.saveManifest(m)
}

// AddIntroduction adds the Introduction at the start of the Book, or makes the present one follow the Book
// details again, which replaces its title and text. voiceName, when given, is saved as the name of the voice.
func (s *Store) AddIntroduction(id, voiceName string) (ChapterMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.readManifest(id)
	if err != nil {
		return ChapterMeta{}, err
	}
	if name := cleanVoiceName(voiceName); name != "" && m.Voice != "" {
		m.VoiceName = name
	}
	i := m.introductionAt()
	if i < 0 {
		cid, err := newID()
		if err != nil {
			return ChapterMeta{}, err
		}
		m.Chapters = append([]ChapterMeta{{ID: cid, Kind: KindIntroduction}}, m.Chapters...)
		i = 0
	}
	if c := m.Chapters[i]; c.Edited {
		// The author's own text is about to be replaced.
		old, err := s.readChapter(id, c.ID)
		if err != nil {
			return ChapterMeta{}, err
		}
		if err := s.addVersion(id, c.ID, c.Title, old.Paragraphs); err != nil {
			return ChapterMeta{}, err
		}
	}
	m.Chapters[i].Edited = false
	if err := s.followDetails(&m); err != nil {
		return ChapterMeta{}, err
	}
	return m.Chapters[i], s.saveManifest(&m)
}

// DeleteChapter removes a Chapter with its text, audio, timings and chunk cache. The manifest is written first,
// so a failure or a crash leaves extra files, never a Chapter whose files are missing. A Book keeps at least one
// Chapter besides its Introduction.
func (s *Store) DeleteChapter(id, cid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, idx, err := s.locate(id, cid)
	if err != nil {
		return err
	}
	last := !slices.ContainsFunc(m.Chapters, func(c ChapterMeta) bool { return c.ID != cid && c.Kind != KindIntroduction })
	if len(m.Chapters) == 1 || last && m.Chapters[idx].Kind != KindIntroduction {
		return fmt.Errorf("%w: a book needs at least one chapter", ErrInvalid)
	}
	m.Chapters = slices.Delete(m.Chapters, idx, idx+1)
	if err := s.saveManifest(&m); err != nil {
		return err
	}
	dir, err := s.bookDir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, chapters)); err == nil {
		removeChapterFiles(dir, cid)
	}
	return nil
}

// SetFrontPages sets front pages the review found to Text only or Leave out. Unlike a choice by hand, Chapters
// split out of them later are narrated (see OpeningPages). Chapters that are not narrated already are left as
// they are.
func (s *Store) SetFrontPages(id string, ids []string, choice Choice) error {
	if len(ids) == 0 {
		return fmt.Errorf("%w: name the chapters to change", ErrInvalid)
	}
	if choice != TextOnly && choice != LeaveOut {
		return fmt.Errorf("%w: a front page is set to text or leaveOut", ErrInvalid)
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
	for _, cid := range ids {
		i, ok := at[cid]
		if !ok {
			return fmt.Errorf("%w: unknown chapter in the request", ErrInvalid)
		}
		if m.Chapters[i].Kind == KindIntroduction {
			return fmt.Errorf("%w: the Introduction is not a front page", ErrInvalid)
		}
		if c := &m.Chapters[i]; !c.Excluded {
			c.setChoice(choice)
			c.OpeningPages = true
		}
	}
	return s.saveManifest(&m)
}
