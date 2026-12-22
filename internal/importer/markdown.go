package importer

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	// mdAddress is an address written out. The marks that end it are not part of it: they may close a format.
	mdAddress   = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s<>]*[^\s<>*_.,;:!?)\]]`)
	mdImage     = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdStrong    = regexp.MustCompile("(\\*\\*|__|~~|`)")
	mdOpenEm    = regexp.MustCompile(`(^|[\s(\[])[*_]+(\S)`)
	mdCloseEm   = regexp.MustCompile(`(\S)[*_]+($|[\s).,;:!?\]])`)
	mdHTMLTag   = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	mdCodeSpan  = regexp.MustCompile("`[^`]*`")
	mdSetext1   = regexp.MustCompile(`^\s*=+\s*$`)
	mdSetext2   = regexp.MustCompile(`^\s*-+\s*$`)
	mdListStart = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+`)
	mdQuote     = regexp.MustCompile(`^\s*(?:>\s?)+`)
	mdRule      = regexp.MustCompile(`^\s*(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
)

func importMarkdown(data []byte, fallbackTitle string) (book.NewBook, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return book.NewBook{}, invalid("the Markdown file is not valid UTF-8; convert it to UTF-8 and try again")
	}
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n"), "\n")

	lines = normalizeMarkdownLines(lines)

	// Chapters start at level-1 headings, or level-2 when the file has none.
	chapterLevel := 2
	inFence := false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := mdHeading.FindStringSubmatch(l); m != nil && len(m[1]) == 1 {
			chapterLevel = 1
			break
		}
	}

	var chapters []book.NewChapter
	cur := book.NewChapter{Title: fallbackTitle}
	var para mdParagraph
	flushPara := func() {
		if p, ok := para.take(); ok {
			cur.Paragraphs = append(cur.Paragraphs, p)
		}
	}
	flushChapter := func() {
		flushPara()
		if hasText(cur.Paragraphs) {
			chapters = append(chapters, cur)
		}
	}

	inFence = false
	for _, raw := range lines {
		if strings.HasPrefix(strings.TrimSpace(raw), "```") {
			inFence = !inFence
			flushPara()
			continue
		}
		if inFence {
			continue
		}
		prefix := mdQuote.FindString(raw)
		line, quoted := raw[len(prefix):], prefix != ""
		// A quote starts a paragraph; a line without ">" right after it still belongs to it.
		if quoted && !para.quote {
			flushPara()
		}
		if strings.TrimSpace(line) == "" {
			flushPara()
			continue
		}
		if mdRule.MatchString(line) || isSceneBreak(line) {
			flushPara()
			cur.Paragraphs = append(cur.Paragraphs, sceneBreak())
			continue
		}
		if m := mdHeading.FindStringSubmatch(line); m != nil {
			flushPara()
			title := stripMarkdown(m[2])
			if title == "" {
				continue
			}
			heading := book.RawParagraph{Kind: book.KindHeading, Text: title}
			// A heading inside a quote is a heading, but starts no Chapter.
			if len(m[1]) <= chapterLevel && !quoted {
				flushChapter()
				cur = book.NewChapter{Title: title, Paragraphs: []book.RawParagraph{heading}}
			} else {
				cur.Paragraphs = append(cur.Paragraphs, heading)
			}
			continue
		}
		if mdListStart.MatchString(line) {
			flushPara()
			line = mdListStart.ReplaceAllString(line, "")
		}
		if len(para.lines) == 0 {
			para.quote = quoted
		}
		para.add(line)
	}
	flushChapter()
	return book.NewBook{Title: fallbackTitle, Chapters: chapters}, nil
}

// What stripping the Markdown makes of each byte of a line.
const (
	byteKept = iota
	byteDropped
	byteMark // a "*" or "_" that was taken for emphasis
)

// strip finds the bytes of a line that are Markdown and not text.
func strip(line string) []uint8 {
	state := make([]uint8, len(line))
	code := mdCodeSpan.FindAllStringIndex(line, -1)
	inCode := func(i int) bool {
		return slices.ContainsFunc(code, func(c []int) bool { return i > c[0] && i < c[1]-1 })
	}
	addresses := mdAddress.FindAllStringIndex(line, -1)
	inAddress := func(i int) bool {
		return slices.ContainsFunc(addresses, func(a []int) bool { return i >= a[0] && i < a[1] })
	}
	// remove deletes what each match of re holds outside the groups that stay, from the text that is left.
	remove := func(re *regexp.Regexp, groups ...int) {
		var left []byte
		var at []int
		for i := range len(line) {
			if state[i] == byteKept {
				left, at = append(left, line[i]), append(at, i)
			}
		}
		for _, m := range re.FindAllSubmatchIndex(left, -1) {
			for j := m[0]; j < m[1]; j++ {
				if slices.ContainsFunc(groups, func(g int) bool { return j >= m[2*g] && j < m[2*g+1] }) {
					continue
				}
				state[at[j]] = byteDropped
				// Only the passes for emphasis find it: what a link address, a picture or a tag holds is none.
				emphasizes := re == mdStrong || re == mdOpenEm || re == mdCloseEm
				if (left[j] == '*' || left[j] == '_') && emphasizes && !inCode(at[j]) && !inAddress(at[j]) {
					state[at[j]] = byteMark
				}
			}
		}
	}
	remove(mdImage)
	remove(mdLink, 1)
	remove(mdHTMLTag)
	remove(mdStrong)
	remove(mdOpenEm, 1, 2)
	remove(mdCloseEm, 1, 2)
	return state
}

func stripMarkdown(s string) string {
	state := strip(s)
	var b strings.Builder
	for i := range len(s) {
		if state[i] == byteKept {
			b.WriteByte(s[i])
		}
	}
	return strings.TrimSpace(b.String())
}

// delimiter is a run of one emphasis character, at a place of the stripped text.
type delimiter struct {
	at            int // in code points
	char          byte
	n             int
	opens, closes bool
}

type mdParagraph struct {
	lines []string
	quote bool
}

func (p *mdParagraph) add(line string) { p.lines = append(p.lines, line) }

// take builds the paragraph from its lines: the text without the Markdown, and marks for the emphasis and the
// line breaks.
func (p *mdParagraph) take() (book.RawParagraph, bool) {
	lines, quote := p.lines, p.quote
	*p = mdParagraph{}
	var out []rune
	var marks []book.Mark
	var delimiters []delimiter
	pendingBreak := false
	for n, line := range lines {
		// Two spaces or "\" at the end of a line break it, when the paragraph goes on.
		last := n == len(lines)-1
		trimmed := strings.TrimRight(line, " \t")
		hard := !last && strings.HasSuffix(line, "  ")
		if !last && (len(trimmed)-len(strings.TrimRight(trimmed, `\`)))%2 == 1 {
			hard, trimmed = true, strings.TrimSuffix(trimmed, `\`)
		}
		body, found := stripLine(trimmed)
		if len(body) == 0 {
			pendingBreak = pendingBreak || hard
			continue
		}
		if len(out) > 0 {
			if pendingBreak {
				marks = append(marks, book.Mark{T: text.MarkBreak, S: len(out)})
			}
			out = append(out, ' ')
		}
		for _, d := range found {
			d.at += len(out)
			delimiters = append(delimiters, d)
		}
		out = append(out, body...)
		pendingBreak = hard
	}
	if len(out) == 0 {
		return book.RawParagraph{}, false
	}
	s := string(out)
	kind := book.KindText
	if quote {
		kind = book.KindQuote
	}
	return book.RawParagraph{Kind: kind, Text: s, Marks: text.Normalize(s, append(marks, emphasis(delimiters)...))}, true
}

// stripLine is one line without its Markdown and the spaces at its ends, with the emphasis characters found.
func stripLine(line string) ([]rune, []delimiter) {
	state := strip(line)
	var kept []byte
	var found []delimiter
	runeAt := 0 // code points kept so far
	for i := 0; i < len(line); {
		switch state[i] {
		case byteKept:
			if utf8.RuneStart(line[i]) {
				runeAt++
			}
			kept = append(kept, line[i])
			i++
		case byteDropped:
			i++
		default:
			from, char := i, line[i]
			for i < len(line) && state[i] == byteMark && line[i] == char {
				i++
			}
			before, _ := utf8.DecodeLastRuneInString(line[:from])
			after, _ := utf8.DecodeRuneInString(line[i:])
			opens := i < len(line) && !unicode.IsSpace(after)
			closes := from > 0 && !unicode.IsSpace(before)
			// "_" inside a word is part of the word.
			if char == '_' && opens && closes && isWord(before) && isWord(after) {
				opens, closes = false, false
			}
			found = append(found, delimiter{at: runeAt, char: char, n: i - from, opens: opens, closes: closes})
		}
	}
	body := []rune(string(kept))
	start, end := 0, len(body)
	for start < end && unicode.IsSpace(body[start]) {
		start++
	}
	for end > start && unicode.IsSpace(body[end-1]) {
		end--
	}
	for i := range found {
		found[i].at = min(max(found[i].at-start, 0), end-start)
	}
	return body[start:end], found
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

const maxOpenEmphasis = 32

// emphasis pairs the delimiters: two of a kind make bold, one italic.
func emphasis(found []delimiter) []book.Mark {
	var marks []book.Mark
	var open []delimiter
	for _, d := range found {
		for d.closes && d.n > 0 {
			i := len(open) - 1
			for i >= 0 && open[i].char != d.char {
				i--
			}
			if i < 0 {
				break
			}
			o := open[i]
			use, t := 1, text.MarkItalic
			if o.n >= 2 && d.n >= 2 {
				use, t = 2, text.MarkBold
			}
			if o.at < d.at {
				marks = append(marks, book.Mark{T: t, S: o.at, E: d.at})
			}
			o.n -= use
			d.n -= use
			open = open[:i]
			if o.n > 0 {
				open = append(open, o)
			}
		}
		if d.opens && d.n > 0 {
			// A bound on how far back a closing mark looks, so a line of stray marks cannot make this slow.
			if len(open) == maxOpenEmphasis {
				open = open[1:]
			}
			open = append(open, d)
		}
	}
	return marks
}

// normalizeMarkdownLines drops YAML front matter and turns Setext headings ("Title" over "=====" or
// "-----") into ATX headings, so the rest of the importer sees one heading syntax.
func normalizeMarkdownLines(lines []string) []string {
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				lines = lines[i+1:]
				break
			}
		}
	}
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		cur := lines[i]
		if i+1 < len(lines) && strings.TrimSpace(cur) != "" && !mdHeading.MatchString(cur) && !mdListStart.MatchString(cur) && !mdQuote.MatchString(cur) && !isSceneBreak(cur) {
			switch {
			case mdSetext1.MatchString(lines[i+1]):
				out = append(out, "# "+strings.TrimSpace(cur))
				i++
				continue
			case mdSetext2.MatchString(lines[i+1]) && len(strings.TrimSpace(lines[i+1])) >= 2:
				out = append(out, "## "+strings.TrimSpace(cur))
				i++
				continue
			}
		}
		out = append(out, cur)
	}
	return out
}
