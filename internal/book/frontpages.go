package book

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Front pages (spec 025 C): the text before the first numbered Chapter. A page that lists the Chapters or holds
// labelled details is proposed for Leave out or Text only, and the labelled lines are read into proposals.

// Fields a labelled line can propose.
const (
	FieldTitle      = "title"
	FieldAuthor     = "author"
	FieldTranslator = "translator"
	FieldEditor     = "editor"
	FieldSource     = "source"
)

// Why a page is proposed.
const (
	FrontContents    = "contents"
	FrontInformation = "information"
)

const (
	maxFrontPages = 5
	// minContents names of Chapters close together make a contents list.
	minContents = 10
	// minLabels labelled lines make an information page.
	minLabels = 2
	// maxOtherText is how much text besides its list and labelled lines a proposed page may hold, in characters.
	// More than that may be a Chapter of the story that was not marked.
	maxOtherText = 3000
	// maxProse is how much such text a page may hold and still be ticked. More reads like a foreword.
	maxProse = 300
	// Longer values are sentences, not names.
	maxNameValue  = 100
	maxTitleValue = 200
	maxAdLines    = 8
	maxSnippet    = 160
)

// FrontPage is a page proposed for Leave out, or for Text only when it has Prose.
type FrontPage struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Snippet string `json:"snippet"`
	// Prose is set when the page holds real text besides its list and labels. It is listed but not ticked.
	Prose bool `json:"prose,omitempty"`
	// Ads are lines with a web address, a phone number or an offer to sell. They are only shown.
	Ads []string `json:"ads,omitempty"`
}

// FrontDetail is one labelled line.
type FrontDetail struct {
	Chapter string `json:"chapter"`
	Field   string `json:"field"`
	Value   string `json:"value"`
	// Flagged lines hold a web address, a phone number or an offer to sell, and are never ticked.
	Flagged bool `json:"flagged,omitempty"`
	// Mixed values still hold another label, and are never ticked.
	Mixed bool `json:"mixed,omitempty"`
}

// FrontPages is what the pages before the first numbered Chapter hold.
type FrontPages struct {
	Pages   []FrontPage   `json:"pages"`
	Details []FrontDetail `json:"details"`
}

type openingChapter struct {
	title   string
	content ChapterContent
}

// labelStart finds a label with its colon. Longer names come first, so that the longest one is read.
var labelStart = regexp.MustCompile(`(?i)(tên truyện|thể loại truyện|loại truyện|thể loại|tác giả|author|dịch giả|người dịch|nhóm dịch|bản dịch|dịch|translator|người biên tập|nhóm biên tập|biên tập|editor|truyện|title|nguồn|source|tình trạng|số chương|nhà xuất bản|phát hành|converter|convert|beta|genre|status|publisher)[\s\p{Zs}]*[:：]`)

// labelFields maps the labels that propose a detail. The other labels labelStart knows only end a value.
var labelFields = map[string]string{
	"tác giả": FieldAuthor, "author": FieldAuthor,
	"dịch giả": FieldTranslator, "người dịch": FieldTranslator, "dịch": FieldTranslator, "translator": FieldTranslator,
	"biên tập": FieldEditor, "editor": FieldEditor,
	"tên truyện": FieldTitle, "truyện": FieldTitle, "title": FieldTitle,
	"nguồn": FieldSource, "source": FieldSource,
}

var (
	// bullets may stand before a label that starts its paragraph.
	bullets = regexp.MustCompile(`^[\s\p{Zs}\-–—*•·\[(]*$`)
	// separated ends the text before a label that follows a break or a separator.
	separated = regexp.MustCompile(`(\n|[|;•·/]|[\s\p{Zs}][\-–—])[\s\p{Zs}\[(]*$`)
	// separator ends a value.
	separator = regexp.MustCompile(`\n|[|;•·]|[\s\p{Zs}][\-–—]+[\s\p{Zs}]`)
	// anotherLabel is a label written without its colon inside a value.
	anotherLabel = regexp.MustCompile(`(?i)(^|[^\p{L}])(tác giả|dịch giả|người dịch|biên tập|translator|editor)([^\p{L}]|$)`)
)

var (
	webAddress  = regexp.MustCompile(`(?i)(https?://|www\.|[\p{L}\d-]\.(com|net|org|vn|info|xyz|me|io|co|top|site|online)([^\p{L}\d]|$)|@[\p{L}\d])`)
	social      = regexp.MustCompile(`(?i)(^|[^\p{L}])(zalo|facebook|fb|telegram|youtube|tiktok|instagram|discord)([^\p{L}]|$)`)
	phoneNumber = regexp.MustCompile(`\+?\d(?:[ .\-()]{0,2}\d){8,}`)
	offer       = regexp.MustCompile(`(?i)(^|[^\p{L}])(liên hệ|đặt mua|giá bán|đơn giá|mua|bán|ủng hộ|donate|buy|sell|for sale|order)([^\p{L}]|$)`)
)

// advertises reports whether a line holds a web address, a phone number or an offer to sell.
func advertises(line string) bool {
	return webAddress.MatchString(line) || social.MatchString(line) || phoneNumber.MatchString(line) || offer.MatchString(line)
}

// labelled is one label of a paragraph with what follows it.
type labelled struct {
	// field is empty for a label that proposes nothing.
	field, value string
	// rest is the text after the separator that ends the value.
	rest string
}

// readLabels splits a paragraph at its labels. The importer joins lines, so one paragraph may hold several. A
// label counts at the start of the paragraph, after a break or a separator, or after another label's value, so
// that a colon inside a sentence of the story is not read. lead is the text before the first label.
func readLabels(line string) (lead string, found []labelled) {
	type at struct {
		name       string
		start, end int
	}
	var starts []at
	for _, m := range labelStart.FindAllStringSubmatchIndex(line, -1) {
		before := line[:m[0]]
		if r, _ := utf8.DecodeLastRuneInString(before); unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		if len(starts) == 0 && !bullets.MatchString(before) && !separated.MatchString(before) {
			continue
		}
		starts = append(starts, at{strings.ToLower(line[m[2]:m[3]]), m[0], m[1]})
	}
	if len(starts) == 0 {
		return line, nil
	}
	lead = trimValue(line[:starts[0].start])
	for i, l := range starts {
		end := len(line)
		if i+1 < len(starts) {
			end = starts[i+1].start
		}
		value, rest := strings.TrimSpace(line[l.end:end]), ""
		if cut := separator.FindStringIndex(value); cut != nil {
			value, rest = value[:cut[0]], trimValue(value[cut[1]:])
		}
		found = append(found, labelled{field: labelFields[l.name], value: trimValue(value), rest: rest})
	}
	return lead, found
}

// trimValue drops the separators and the unpaired brackets around a value.
func trimValue(v string) string {
	const around = " \t\n|;,•·/-–—"
	for {
		was := v
		v = strings.TrimRight(strings.TrimLeft(strings.TrimSpace(v), around), around+"[(")
		for _, pair := range []string{"()", "[]"} {
			if strings.HasSuffix(v, pair[1:]) && strings.Count(v, pair[1:]) > strings.Count(v, pair[:1]) {
				v = v[:len(v)-1]
			}
		}
		if v == was {
			return v
		}
	}
}

// cleanValue reports whether a labelled value can be a detail, without the full stop of its sentence.
func cleanValue(field, value string) (string, bool) {
	// The full stop of a sentence goes; the one of an initial stays.
	if r := []rune(value); len(r) > 2 && r[len(r)-1] == '.' && !unicode.IsUpper(r[len(r)-2]) {
		value = strings.TrimRight(value, ".")
	}
	limit := maxNameValue
	if field == FieldTitle || field == FieldSource {
		limit = maxTitleValue
	}
	return value, value != "" && utf8.RuneCountInString(value) <= limit
}

// holdsLabel reports whether a value still holds another label, so it is probably more than one detail.
func holdsLabel(value string) bool {
	return !webAddress.MatchString(value) && strings.ContainsAny(value, ":：") || anotherLabel.MatchString(value)
}

// frontPages reads the pages before the first numbered chapter, at most maxFrontPages. opening holds the first
// chapters of the book's text and book what the judgement knows of all of them.
func frontPages(opening []openingChapter, book []chapterFacts) FrontPages {
	out := FrontPages{Pages: []FrontPage{}, Details: []FrontDetail{}}
	for i, c := range opening {
		facts := book[i]
		listed := contentsLists(facts.matches)
		if facts.titleNumber > 0 ||
			len(facts.matches) > 0 && facts.matches[0].opening && facts.matches[0].Number > 0 && !listed[0] && !outshone(facts.matches, listed) {
			break
		}
		// A heading that will be split off ends the page: what follows it is a Chapter of the story.
		end := len(c.content.Paragraphs)
		split := false
		inList := map[int]bool{}
		entries := 0
		for j, m := range facts.matches {
			if m.Ticked {
				end, split = min(end, m.Paragraph), true
			}
			if listed[j] {
				inList[m.Paragraph] = true
				entries++
			}
		}
		labels, other := 0, 0
		var ads []string
		var snippet []string
		// aside counts text that is neither a detail nor part of a contents list.
		aside := func(text string, counted bool) {
			switch {
			case advertises(text):
				if len(ads) < maxAdLines {
					ads = append(ads, shortLine(text))
				}
			case counted:
				other += utf8.RuneCountInString(text)
			}
		}
		for pi, p := range c.content.Paragraphs[:end] {
			if p.Kind == KindBreak {
				continue
			}
			line := p.Text()
			lead, found := readLabels(line)
			if len(found) == 0 {
				aside(line, !inList[pi])
			} else if lead != "" {
				aside(lead, true)
			}
			for _, l := range found {
				value, ok := cleanValue(l.field, l.value)
				switch {
				case l.field == "":
					aside(l.value, !ok)
				case ok:
					labels++
					out.Details = append(out.Details, FrontDetail{Chapter: c.content.ID, Field: l.field, Value: value, Flagged: advertises(value), Mixed: holdsLabel(value)})
				default:
					aside(l.value, true)
				}
				if l.rest != "" {
					aside(l.rest, true)
				}
			}
			if len(snippet) < 3 {
				snippet = append(snippet, shortLine(line))
			}
		}
		kind := ""
		switch {
		case entries >= minContents:
			kind = FrontContents
		case labels >= minLabels:
			kind = FrontInformation
		}
		// The only chapter of a book is never proposed: nothing would be left to narrate.
		if kind != "" && !split && other <= maxOtherText && len(book) > 1 {
			out.Pages = append(out.Pages, FrontPage{ID: c.content.ID, Kind: kind, Snippet: shortLine(strings.Join(snippet, " · ")), Prose: other > maxProse, Ads: ads})
		}
		if split {
			break
		}
	}
	return out
}

func shortLine(s string) string {
	r := []rune(s)
	if len(r) <= maxSnippet {
		return s
	}
	return string(r[:maxSnippet]) + "…"
}
