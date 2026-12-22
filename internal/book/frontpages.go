package book

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Front pages (spec 025 C): the text before the first numbered Chapter. A page that lists the Chapters or holds
// labelled details is proposed for Exclude, and the labelled lines are read into proposals.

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
	// Longer values are sentences, not names.
	maxNameValue  = 100
	maxTitleValue = 200
	maxAdLines    = 8
	maxSnippet    = 160
)

// FrontPage is a page proposed for Exclude.
type FrontPage struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Snippet string `json:"snippet"`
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

var labelLine = regexp.MustCompile(`(?i)^[\s\-–—*•·\[(]*(tác giả|author|dịch giả|người dịch|dịch|translator|biên tập|editor|tên truyện|truyện|title|nguồn|source)\s*[:：]\s*(.+)$`)

var labelFields = map[string]string{
	"tác giả": FieldAuthor, "author": FieldAuthor,
	"dịch giả": FieldTranslator, "người dịch": FieldTranslator, "dịch": FieldTranslator, "translator": FieldTranslator,
	"biên tập": FieldEditor, "editor": FieldEditor,
	"tên truyện": FieldTitle, "truyện": FieldTitle, "title": FieldTitle,
	"nguồn": FieldSource, "source": FieldSource,
}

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

// readLabel reads a labelled line into a field and its value.
func readLabel(line string) (field, value string, ok bool) {
	m := labelLine.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	field = labelFields[strings.ToLower(m[1])]
	value = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(m[2]), "])"))
	// The full stop of a sentence goes; the one of an initial stays.
	if r := []rune(value); len(r) > 2 && r[len(r)-1] == '.' && !unicode.IsUpper(r[len(r)-2]) {
		value = strings.TrimRight(value, ".")
	}
	limit := maxNameValue
	if field == FieldTitle || field == FieldSource {
		limit = maxTitleValue
	}
	if value == "" || utf8.RuneCountInString(value) > limit {
		return "", "", false
	}
	return field, value, true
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
		for pi, p := range c.content.Paragraphs[:end] {
			line := p.Text()
			flagged := advertises(line)
			field, value, labelled := readLabel(line)
			switch {
			case labelled:
				labels++
				out.Details = append(out.Details, FrontDetail{Chapter: c.content.ID, Field: field, Value: value, Flagged: flagged})
			case flagged:
				if len(ads) < maxAdLines {
					ads = append(ads, shortLine(line))
				}
			case !inList[pi]:
				other += utf8.RuneCountInString(line)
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
			out.Pages = append(out.Pages, FrontPage{ID: c.content.ID, Kind: kind, Snippet: shortLine(strings.Join(snippet, " · ")), Ads: ads})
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
