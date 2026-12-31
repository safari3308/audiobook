// Package book defines the Book package on disk (ADR-0002) and the operations Studio performs on it.
package book

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/credits"
	"github.com/safari3308/audiobook/internal/text"
)

// Errors returned by the Store. Handlers map them to HTTP status codes.
var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid request")
	ErrConflict = errors.New("changed meanwhile")
)

// Paragraph kinds. A break is a scene break: it has no Sentences, so it takes no Sentence position.
const (
	KindText    = "text"
	KindHeading = "heading"
	KindQuote   = "quote"
	KindBreak   = "break"
)

// Mark formats a part of a text (ADR-0009).
type Mark = text.Mark

// Sentence is the smallest narrated unit. Its ID is stable for unchanged text (text.SentenceID).
type Sentence struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Marks []Mark `json:"marks,omitempty"`
}

// Paragraph is a block of text made of sentences.
type Paragraph struct {
	Kind      string     `json:"kind"`
	Sentences []Sentence `json:"sentences"`
}

// Text joins the sentences of a paragraph.
func (p Paragraph) Text() string {
	parts := make([]string, len(p.Sentences))
	for i, s := range p.Sentences {
		parts[i] = s.Text
	}
	return strings.Join(parts, " ")
}

// Marked is the text of a paragraph and its formatting, with positions in that text.
func (p Paragraph) Marked() (string, []Mark) {
	parts := make([]string, len(p.Sentences))
	marks := make([][]Mark, len(p.Sentences))
	for i, s := range p.Sentences {
		parts[i], marks[i] = s.Text, s.Marks
	}
	return text.JoinMarks(parts, marks)
}

// Formatted reports whether any paragraph has something a reader without formatting would not show.
func Formatted(paragraphs []Paragraph) bool {
	for _, p := range paragraphs {
		if p.Kind == KindQuote || p.Kind == KindBreak {
			return true
		}
		for _, s := range p.Sentences {
			if len(s.Marks) > 0 {
				return true
			}
		}
	}
	return false
}

// hasText reports whether there is anything to narrate: scene breaks alone are not a Chapter's text.
func hasText(paragraphs []Paragraph) bool {
	return slices.ContainsFunc(paragraphs, func(p Paragraph) bool { return len(p.Sentences) > 0 })
}

func sceneBreak() Paragraph { return Paragraph{Kind: KindBreak, Sentences: []Sentence{}} }

// bodyKind is the kind of a paragraph that is not a heading; an unknown one is plain text.
func bodyKind(kind string) string {
	if kind == KindQuote {
		return KindQuote
	}
	return KindText
}

// ChapterContent is the content of one chapter file.
type ChapterContent struct {
	ID         string      `json:"id"`
	Paragraphs []Paragraph `json:"paragraphs"`
}

// ChapterMeta is a chapter's entry in the manifest; the manifest order is the chapter order.
type ChapterMeta struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Excluded means that the chapter is not narrated. Whether it is published depends on TextOnly; use Choice.
	Excluded bool `json:"excluded"`
	// TextOnly publishes a chapter that is not narrated. Without Excluded it says nothing (ADR-0013).
	TextOnly bool `json:"textOnly,omitempty"`
	// OpeningPages is true while the chapter is not narrated because a review found the book's opening pages in
	// it, not because the author chose to. Only the Studio uses it.
	OpeningPages bool `json:"openingPages,omitempty"`
	// Kind is KindIntroduction for the chapter Studio writes from the Book details, and empty otherwise.
	Kind string `json:"kind,omitempty"`
	// Edited is true once the author changed the Introduction by hand; nothing rewrites it from then on.
	Edited bool `json:"edited,omitempty"`
}

// Choice is what the author wants done with a chapter.
type Choice string

// The choices. Narrate is narrated and published, Text only is published without audio, Leave out is neither.
const (
	Narrate  Choice = "narrate"
	TextOnly Choice = "text"
	LeaveOut Choice = "leaveOut"
)

func (c Choice) valid() error {
	switch c {
	case Narrate, TextOnly, LeaveOut:
		return nil
	}
	return fmt.Errorf("%w: choose narrate, text or leaveOut", ErrInvalid)
}

// Choice reads the two stored flags.
func (c ChapterMeta) Choice() Choice {
	switch {
	case !c.Excluded:
		return Narrate
	case c.TextOnly:
		return TextOnly
	}
	return LeaveOut
}

// setChoice is a change made by hand, which ends what a review decided about the chapter. It reports whether
// anything changed.
func (c *ChapterMeta) setChoice(choice Choice) bool {
	if c.Choice() == choice {
		return false
	}
	c.Excluded, c.TextOnly, c.OpeningPages = choice != Narrate, choice == TextOnly, false
	return true
}

// setChoiceFrom sets the choice to to when it is still from.
func (c *ChapterMeta) setChoiceFrom(from, to Choice) bool {
	return c.Choice() == from && c.setChoice(to)
}

// splitOff is the entry of a chapter split out of this one: it has the same choice. Real chapters found behind
// the opening pages are narrated.
func (c ChapterMeta) splitOff(id, title string) ChapterMeta {
	out := ChapterMeta{ID: id, Title: title}
	if !c.OpeningPages {
		out.setChoice(c.Choice())
	}
	return out
}

// Contributor is a person credited on a Book with a MARC relator role (GLOSSARY: Contributor).
type Contributor = credits.Contributor

// Contributor roles (MARC relator codes). RoleContributor is the default for an unknown role.
const (
	RoleTranslator  = credits.RoleTranslator
	RoleEditor      = credits.RoleEditor
	RoleIllustrator = credits.RoleIllustrator
	RoleCompiler    = credits.RoleCompiler
	RolePublisher   = credits.RolePublisher
	RoleContributor = credits.RoleContributor
)

// Limits on the free-form credit fields and Series name.
const (
	MaxContributors    = credits.MaxContributors
	MaxContributorName = credits.MaxContributorName
	MaxCreditsRunes    = credits.MaxCreditsRunes
	MaxSeriesRunes     = 200
)

// CleanSeries trims name, checks its rune limit and that index is finite and >= 0, and normalizes index to 0
// when name is empty.
func CleanSeries(name string, index float64) (string, float64, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxSeriesRunes {
		return "", 0, fmt.Errorf("%w: series must be at most %d characters", ErrInvalid, MaxSeriesRunes)
	}
	if math.IsNaN(index) || math.IsInf(index, 0) || index < 0 {
		return "", 0, fmt.Errorf("%w: series index must be a finite number >= 0", ErrInvalid)
	}
	if name == "" {
		return "", 0, nil
	}
	return name, index, nil
}

// ValidRole reports whether role is one of the supported MARC relator codes.
func ValidRole(role string) bool { return credits.ValidRole(role) }

// Manifest is book.json.
type Manifest struct {
	ID             string        `json:"id"`
	Title          string        `json:"title"`
	Author         string        `json:"author"`
	Language       string        `json:"language"`
	SourceFormat   string        `json:"sourceFormat"`
	SourceFileName string        `json:"sourceFileName"`
	Cover          string        `json:"cover,omitempty"`
	Contributors   []Contributor `json:"contributors,omitempty"`
	Credits        string        `json:"credits,omitempty"`
	Voice          string        `json:"voice,omitempty"`
	Speed          float64       `json:"speed,omitempty"`
	// VoiceName is the name to show for Voice, saved with it so the Introduction does not depend on the TTS
	// service. Empty when it is not known.
	VoiceName   string        `json:"voiceName,omitempty"`
	Series      string        `json:"series,omitempty"`
	SeriesIndex float64       `json:"seriesIndex,omitempty"`
	CreatedAt   time.Time     `json:"createdAt"`
	UpdatedAt   time.Time     `json:"updatedAt"`
	Chapters    []ChapterMeta `json:"chapters"`
}

// RawParagraph is imported text before sentence splitting.
type RawParagraph struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Marks have positions in Text.
	Marks []Mark `json:"marks,omitempty"`
}

// NewChapter is an imported chapter.
type NewChapter struct {
	Title      string
	Paragraphs []RawParagraph
}

// Cover is an image taken from the source file. Ext is ".jpg", ".png", ".gif" or ".webp".
type Cover struct {
	Ext  string
	Data []byte
}

// NewBook is everything the importers produce.
type NewBook struct {
	Title          string
	Author         string
	Language       string
	SourceFormat   string
	SourceFileName string
	Cover          *Cover
	Contributors   []Contributor
	Credits        string
	Chapters       []NewChapter
	// Introduction asks for an Introduction Chapter at the start of the new Book.
	Introduction bool
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{12}$`)

// ValidID reports whether id is a well-formed book or chapter id (12 lowercase hex digits).
func ValidID(id string) bool { return idPattern.MatchString(id) }

// buildParagraph turns raw text into a paragraph; sentence ids are assigned by reindex. A heading holds plain
// text.
func buildParagraph(kind, raw, lang string, marks ...Mark) (Paragraph, bool) {
	if kind == KindBreak {
		return sceneBreak(), true
	}
	if kind == KindHeading {
		marks = nil
	} else {
		kind = bodyKind(kind)
	}
	clean, marks := text.CleanMarked(raw, marks)
	if clean == "" {
		return Paragraph{}, false
	}
	parts := []string{clean}
	if kind != KindHeading {
		parts = text.SplitSentences(clean, lang)
	}
	return Paragraph{Kind: kind, Sentences: markedSentences(clean, marks, parts)}, true
}

// markedSentences makes the Sentences of a paragraph text cut into parts.
func markedSentences(paragraph string, marks []Mark, parts []string) []Sentence {
	split := text.SplitMarks(paragraph, marks, parts)
	out := make([]Sentence, len(parts))
	for i, p := range parts {
		out[i] = Sentence{Text: p, Marks: split[i]}
	}
	settleMarks(out)
	return out
}

// settleMarks is the normal form of the marks of a paragraph's Sentences, which every path that makes or reads a
// paragraph goes through: a line break may stand after a Sentence that another one follows, never at the end of
// the paragraph.
func settleMarks(sentences []Sentence) {
	for i := range sentences {
		s := &sentences[i]
		if i == len(sentences)-1 {
			s.Marks = text.Normalize(s.Text, s.Marks)
		} else {
			s.Marks = text.NormalizeSentence(s.Text, s.Marks)
		}
	}
}

// reindex assigns sentence ids from the chapter-wide sentence position.
func reindex(paragraphs []Paragraph) {
	n := 0
	for pi := range paragraphs {
		for si := range paragraphs[pi].Sentences {
			s := &paragraphs[pi].Sentences[si]
			s.ID = text.SentenceID(s.Text, n)
			n++
		}
	}
}
