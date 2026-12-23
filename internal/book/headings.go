package book

import (
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"regexp/syntax"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/text"
)

// Why a match is not ticked. The empty string means nothing speaks against it.
const (
	ReasonInside   = "inside"   // in the middle of a sentence
	ReasonExists   = "exists"   // its number already has its own chapter
	ReasonContents = "contents" // one of several matches close together
	ReasonOrder    = "order"    // no number, or a number that does not fit between its neighbours
	ReasonText     = "text"     // the sentence goes on after the number ("Chương 4 của cuốn sách này...")
)

const (
	maxPatternLen  = 200
	maxNumberDigit = 9
	// maxMatches bounds the work and the answer for a pattern that matches nearly everything.
	maxMatches = 50_000
	// Matches closer together than contentsGap characters, contentsRun or more in a row, are a list of titles.
	contentsGap = 200
	contentsRun = 3
	// snippetLen is how much text around a cut a match carries, in characters.
	snippetLen = 60
)

// ScanMatch is a place in a chapter where a new chapter could start. Positions count characters (Unicode
// code points) in the paragraph's text.
type ScanMatch struct {
	Paragraph  int    `json:"paragraph"`
	Offset     int    `json:"offset"`
	HeadingEnd int    `json:"headingEnd"` // where the proposed heading ends
	Number     int    `json:"number"`     // 0 when the match has no number
	Text       string `json:"text"`       // the matched text
	Title      string `json:"title"`      // the title the proposed heading gives
	Before     string `json:"before"`     // the text just before the cut
	After      string `json:"after"`      // the text just after the proposed heading
	Hash       string `json:"hash"`       // identifies the whole text of the paragraph (see paragraphHash)
	Ticked     bool   `json:"ticked"`
	Reason     string `json:"reason,omitempty"`
}

// ChapterScan lists the matches inside one chapter.
type ChapterScan struct {
	ID      string      `json:"id"`
	Matches []ScanMatch `json:"matches"`
}

// FirstChapter tells how the first chapter of a book starts.
type FirstChapter struct {
	ID string `json:"id"`
	// Heading is the title of the heading the chapter opens with; empty when it opens with other text.
	Heading string `json:"heading"`
}

// ScanResult is the outcome of looking through a whole book for headings.
type ScanResult struct {
	Chapters []ChapterScan `json:"chapters"`
	First    FirstChapter  `json:"first"`
	// Front is what the pages before the first numbered chapter hold (spec 025).
	Front FrontPages `json:"front"`
}

// headingPattern is an author's pattern in the two forms the search needs.
type headingPattern struct {
	start  *regexp.Regexp // as written, for the start of a sentence
	inside *regexp.Regexp // without its "start of text" conditions, for the middle; nil when that matches nothing useful
}

// compileHeadingPattern compiles an author's pattern (Go syntax, case-insensitive).
func compileHeadingPattern(pattern string) (headingPattern, error) {
	if pattern == "" || len(pattern) > maxPatternLen {
		return headingPattern{}, fmt.Errorf("%w: pattern must be 1 to %d characters", ErrInvalid, maxPatternLen)
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return headingPattern{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if re.MatchString("") {
		return headingPattern{}, fmt.Errorf("%w: pattern matches empty text", ErrInvalid)
	}
	hp := headingPattern{start: re}
	if tree, err := syntax.Parse("(?i)"+pattern, syntax.Perl); err == nil {
		dropAnchors(tree)
		if in, err := regexp.Compile(tree.String()); err == nil && !in.MatchString("") {
			hp.inside = in
		}
	}
	return hp, nil
}

func dropAnchors(re *syntax.Regexp) {
	if re.Op == syntax.OpBeginText || re.Op == syntax.OpBeginLine {
		re.Op = syntax.OpEmptyMatch
	}
	for _, sub := range re.Sub {
		dropAnchors(sub)
	}
}

var digits = regexp.MustCompile(`\d+`)

// matchNumber reads a chapter number from a match in s: the first capture group when it took part,
// otherwise the first run of digits in the matched text.
func matchNumber(s string, loc []int) int {
	src := s[loc[0]:loc[1]]
	if len(loc) > 3 && loc[2] >= 0 && loc[3] > loc[2] {
		src = s[loc[2]:loc[3]]
	}
	d := digits.FindString(src)
	if d == "" || len(d) > maxNumberDigit {
		return 0
	}
	n, _ := strconv.Atoi(d)
	return n
}

// titleNumber is the number a chapter title has under the pattern, or 0.
func (hp headingPattern) titleNumber(title string) int {
	if loc := hp.start.FindStringSubmatchIndex(title); loc != nil {
		return matchNumber(title, loc)
	}
	return 0
}

// foundMatch is a match with what is needed to judge it against the rest of the book.
type foundMatch struct {
	ScanMatch
	inside  bool // not at the start of a sentence
	mention bool // running text that only names a chapter
	opening bool // the heading the chapter opens with, never a place to cut
	likely  int  // how much the paragraph looks like a heading; decides between equal numbers
	from    int  // where the matched text starts and ends, in characters from the start of the chapter
	to      int
}

// chapterFacts is what the judgement needs to know about one chapter.
type chapterFacts struct {
	id          string
	titleNumber int
	matches     []foundMatch
}

// find lists every match in a chapter, in order, without judging them.
func (hp headingPattern) find(title string, c ChapterContent) chapterFacts {
	facts := chapterFacts{id: c.ID, titleNumber: hp.titleNumber(title)}
	base := 0     // characters before this paragraph
	lead := true  // only headings without a number so far, such as the title above "Chapter 5"
	first := true // no text before this paragraph; a scene break is not text
	for pi, p := range c.Paragraphs {
		if p.Kind == KindBreak {
			continue // no text to look in
		}
		at := 0 // characters before this sentence in the paragraph
		var runes []rune
		hash := ""
		for si, s := range p.Sentences {
			length := utf8.RuneCountInString(s.Text)
			add := func(loc []int, inside bool) {
				if runes == nil {
					runes = []rune(p.Text())
					hash = paragraphHash(string(runes))
				}
				from := at + utf8.RuneCountInString(s.Text[:loc[0]])
				to := from + utf8.RuneCountInString(s.Text[loc[0]:loc[1]])
				m := foundMatch{inside: inside, from: base + from, to: base + to}
				end := headingEnd(p, runes, from, to, at+length)
				m.ScanMatch = ScanMatch{
					Paragraph: pi, Offset: from, HeadingEnd: end, Number: matchNumber(s.Text, loc), Hash: hash,
					Text: strings.Clone(s.Text[loc[0]:loc[1]]), Title: titleOf(runes, from, end),
					Before: textBefore(c.Paragraphs, pi, runes, from), After: textAfter(c.Paragraphs, pi, runes, end),
				}
				switch {
				case from > 0:
				case p.Kind == KindHeading:
					m.likely = 3
				case len(runes) <= maxSplitTitle:
					m.likely = 2
				default:
					m.likely = 1
				}
				m.mention = !inside && m.likely < 2 && goesOn(runes, to)
				m.opening = from == 0 && (first || lead && m.likely > 1 && m.Number > 0 &&
					(facts.titleNumber == 0 || facts.titleNumber == m.Number))
				facts.matches = append(facts.matches, m)
			}
			if loc := hp.start.FindStringSubmatchIndex(s.Text); loc != nil && loc[0] == 0 {
				add(loc, false)
			}
			// Only a number can make a match inside a sentence worth listing, so most sentences are done here.
			if hp.inside != nil && strings.ContainsAny(s.Text, "0123456789") {
				for _, loc := range hp.inside.FindAllStringSubmatchIndex(s.Text, -1) {
					if loc[0] > 0 && startsWord(s.Text, loc[0]) && matchNumber(s.Text, loc) > 0 {
						add(loc, true)
					}
				}
			}
			at += length
			if si < len(p.Sentences)-1 {
				at++ // the space that joins sentences
			}
		}
		base += at + 1
		lead = lead && p.Kind == KindHeading && len(facts.matches) == 0
		first = false
	}
	return facts
}

// paragraphHash identifies the text of a paragraph, so that a cut chosen on it is not made on another text.
func paragraphHash(s string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return strconv.FormatUint(h.Sum64(), 16)
}

// goesOn reports whether the text after a match that ends at to continues the sentence: a small letter, with
// no punctuation in between. A title starts with a capital.
func goesOn(runes []rune, to int) bool {
	next := to
	for next < len(runes) && runes[next] == ' ' {
		next++
	}
	return next > to && next < len(runes) && unicode.IsLower(runes[next]) && wordRune(runes[to-1])
}

// startsWord reports whether a word starts at byte i of s. A capital right after a small letter counts: a
// lost line break leaves headings glued to the text before them ("ngủ ngonChương 6").
func startsWord(s string, i int) bool {
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	if !wordRune(before) {
		return true
	}
	first, _ := utf8.DecodeRuneInString(s[i:])
	return unicode.IsUpper(first) && !unicode.IsUpper(before)
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// headingEnd proposes where a heading ends that starts at from with matched text up to to, in a sentence that
// ends at sentenceEnd. A heading alone in its paragraph takes the paragraph, a short sentence is a heading as
// a whole, and of anything longer only the matched part is certain.
func headingEnd(p Paragraph, runes []rune, from, to, sentenceEnd int) int {
	if from == 0 {
		if p.Kind == KindHeading {
			return len(runes)
		}
		// "Chương 5. Tắm thuốc" is one heading although it reads as two sentences.
		alone := len(p.Sentences) == 1 || (sentenceEnd < len(runes) && matchedEnd(runes, to) >= sentenceEnd)
		if alone && len(runes) <= maxSplitTitle {
			return len(runes)
		}
	}
	if sentenceEnd-from <= maxSplitTitle {
		return sentenceEnd
	}
	return matchedEnd(runes, to)
}

// matchedEnd moves the end of a matched part over the rest of its last word and the punctuation after it,
// so that "Chương 5: Tắm thuốc" is cut after the colon.
func matchedEnd(runes []rune, end int) int {
	const closing = ":.,;!?…)]-–—"
	for end < len(runes) && wordRune(runes[end]) && end > 0 && wordRune(runes[end-1]) {
		end++
	}
	for end < len(runes) && strings.ContainsRune(closing, runes[end]) {
		end++
	}
	if end+2 < len(runes) && runes[end] == ' ' && strings.ContainsRune(":-–—", runes[end+1]) && runes[end+2] == ' ' {
		end += 2
	}
	return end
}

// titleOf is the title given by a heading between two positions of a paragraph. A whole paragraph is titled
// like any Split; a part of one loses the punctuation that separated it from the rest.
func titleOf(runes []rune, from, to int) string {
	raw := string(runes[from:to])
	if from > 0 || to < len(runes) {
		if t := strings.TrimRight(raw, " :;,-–—"); t != "" {
			raw = t
		}
		if strings.HasSuffix(raw, ".") && !strings.HasSuffix(raw, "..") && len(raw) > 1 {
			raw = raw[:len(raw)-1]
		}
	}
	return splitTitle(raw)
}

func textBefore(paras []Paragraph, pi int, runes []rune, from int) string {
	part := strings.TrimSpace(string(runes[max(0, from-snippetLen):from]))
	if part == "" && pi > 0 {
		prev := []rune(paras[pi-1].Text())
		part = strings.TrimSpace(string(prev[max(0, len(prev)-snippetLen):]))
	}
	return part
}

func textAfter(paras []Paragraph, pi int, runes []rune, end int) string {
	part := strings.TrimSpace(string(runes[end:min(len(runes), end+snippetLen)]))
	if part == "" && pi+1 < len(paras) {
		next := []rune(paras[pi+1].Text())
		part = strings.TrimSpace(string(next[:min(len(next), snippetLen)]))
	}
	return part
}

// judge decides which matches are listed and ticked, and why the others are not. It sees the whole book, in
// order. The rules are those of spec 024, part C.
func judge(book []chapterFacts) ScanResult {
	res := ScanResult{Chapters: []ChapterScan{}}
	contents := make([][]bool, len(book))
	own := make([]int, len(book)) // the number each chapter already has, 0 for none
	exists := map[int]bool{}
	for i, c := range book {
		contents[i] = contentsLists(c.matches)
		own[i] = c.titleNumber
		opens := 0
		if len(c.matches) > 0 && c.matches[0].opening && !contents[i][0] && !outshone(c.matches, contents[i]) {
			opens = c.matches[0].Number
			if i == 0 {
				res.First.Heading = c.matches[0].Title
			}
		}
		if own[i] == 0 {
			own[i] = opens
		} else if i == 0 && opens != own[i] && startsParagraph(c.matches, contents[i], own[i]) {
			// Opening pages joined with the chapter whose number they carry: the heading inside is the real one.
			own[i] = 0
		}
		if own[i] > 0 {
			exists[own[i]] = true
		}
	}
	if len(book) > 0 {
		res.First.ID = book[0].id
	}

	// Chapters without a number belong to the numbered one before them: together they fill the same gap.
	for start := 0; start < len(book); {
		end := start + 1
		for end < len(book) && own[end] == 0 {
			end++
		}
		low, high := own[start], math.MaxInt
		if end < len(book) {
			high = own[end]
		}
		judgeSegment(book[start:end], contents[start:end], low, high, exists)
		start = end
	}

	for _, c := range book {
		var listed []ScanMatch
		for _, m := range c.matches {
			if m.Ticked || m.Reason != "" {
				listed = append(listed, m.ScanMatch)
			}
		}
		if len(listed) > 0 {
			res.Chapters = append(res.Chapters, ChapterScan{ID: c.id, Matches: listed})
		}
	}
	return res
}

func startsParagraph(matches []foundMatch, contents []bool, number int) bool {
	for i, m := range matches {
		if m.Number == number && m.Offset == 0 && !m.opening && !contents[i] {
			return true
		}
	}
	return false
}

// outshone reports whether a chapter opens with running text that only mentions a number ("Chương 2 là chương
// tôi thích nhất...") while a heading of its own further down has that number.
func outshone(matches []foundMatch, contents []bool) bool {
	for i, m := range matches {
		if i > 0 && m.Number == matches[0].Number && m.likely > 1 && matches[0].likely == 1 && !contents[i] {
			return true
		}
	}
	return false
}

// contentsLists marks the matches that stand in a list of titles: contentsRun or more with little text
// between them. A list is often followed at once by the first real chapter, so a run whose numbers start
// over near its end stops there.
func contentsLists(matches []foundMatch) []bool {
	out := make([]bool, len(matches))
	for start := 0; start < len(matches); {
		next := start + 1
		for next < len(matches) && matches[next].from-matches[next-1].to < contentsGap {
			next++
		}
		end := next
		for i := next - 1; i > start && next-i < contentsRun; i-- {
			if matches[i].Number < matches[i-1].Number {
				end = i
				break
			}
		}
		if end-start >= contentsRun {
			for i := start; i < end; i++ {
				out[i] = true
			}
		}
		start = next
	}
	return out
}

// judgeSegment sets Ticked and Reason for the matches between two numbered chapters. A match inside a
// sentence that is not worth listing gets neither.
func judgeSegment(segment []chapterFacts, contents [][]bool, low, high int, exists map[int]bool) {
	var all []*foundMatch
	var listed []bool // whether the match stands in a contents list
	for i := range segment {
		for j := range segment[i].matches {
			if m := &segment[i].matches[j]; !m.opening {
				all = append(all, m)
				listed = append(listed, contents[i][j])
			}
		}
	}
	fits := func(m *foundMatch) bool { return m.Number > low && m.Number < high }
	var candidates []*foundMatch
	for i, m := range all {
		if !m.inside && !m.mention && !listed[i] && m.Number > 0 && !exists[m.Number] && fits(m) {
			candidates = append(candidates, m)
		}
	}
	for _, m := range longestRising(candidates) {
		m.Ticked = true
	}

	// The ticked number after each match, so one inside a sentence can be held against both neighbours.
	after := make([]int, len(all))
	next := high
	for i := len(all) - 1; i >= 0; i-- {
		after[i] = next
		if all[i].Ticked {
			next = all[i].Number
		}
	}
	before := low
	for i, m := range all {
		switch {
		case m.Ticked:
			before = m.Number
		case m.inside:
			if exists[m.Number] || m.Number <= before || m.Number >= after[i] {
				continue
			}
			m.Reason = ReasonInside
			if listed[i] {
				m.Reason = ReasonContents
			}
		case exists[m.Number] && listed[i]:
			m.Reason = ReasonContents
		case exists[m.Number]:
			m.Reason = ReasonExists
		case listed[i] && m.Number > 0 && fits(m):
			m.Reason = ReasonContents
		case m.mention && m.Number > 0 && fits(m):
			m.Reason = ReasonText
		default:
			m.Reason = ReasonOrder
		}
	}
}

// longestRising picks the matches whose numbers rise from one to the next, as many as possible, so that one
// stray number ("Chương 900 ...") cannot push the real headings out of order. Between equally long choices
// it takes the ones that look most like headings, then the earliest.
func longestRising(ms []*foundMatch) []*foundMatch {
	if len(ms) == 0 {
		return nil
	}
	numbers := make([]int, len(ms))
	for i, m := range ms {
		numbers[i] = m.Number
	}
	sort.Ints(numbers)
	// best is a Fenwick tree over the sorted numbers: the best chain that ends at a number up to that one.
	type chain struct {
		weight int64
		last   int // index into ms, -1 for none
	}
	best := make([]chain, len(ms)+1)
	for i := range best {
		best[i].last = -1
	}
	previous := make([]int, len(ms))
	top := chain{last: -1}
	for i, m := range ms {
		rank := sort.SearchInts(numbers, m.Number) // numbers smaller than this one
		found := chain{last: -1}
		for k := rank; k > 0; k -= k & -k {
			if best[k].weight > found.weight {
				found = best[k]
			}
		}
		previous[i] = found.last
		own := chain{weight: found.weight + 1<<24 + int64(m.likely), last: i}
		for k := rank + 1; k <= len(ms); k += k & -k {
			if own.weight > best[k].weight {
				best[k] = own
			}
		}
		if own.weight > top.weight {
			top = own
		}
	}
	var out []*foundMatch
	for i := top.last; i >= 0; i = previous[i] {
		out = append(out, ms[i])
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// resplit cuts text into sentences, but only when joining them gives the same text again.
func resplit(s string) []Sentence {
	parts := text.SplitSentences(s, "")
	if strings.Join(parts, " ") != s {
		return []Sentence{{Text: s}}
	}
	out := make([]Sentence, len(parts))
	for i, p := range parts {
		out[i] = Sentence{Text: p}
	}
	return out
}
