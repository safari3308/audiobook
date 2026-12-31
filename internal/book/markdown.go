package book

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/text"
)

const (
	mdFlagBold uint8 = 1 << iota
	mdFlagItalic
)

var (
	mdATXHeading     = regexp.MustCompile(`^(#{1,6})\s+(.*?)(?:\s+#+)?\s*$`)
	mdQuotePrefix    = regexp.MustCompile(`^\s*>\s?(.*)$`)
	mdBreakLine      = regexp.MustCompile(`^\s*(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,}|⁂)\s*$`)
	mdOpenFence      = regexp.MustCompile(`^` + "```" + `(?i:markdown|md)?\s*$`)
	mdCloseFence     = regexp.MustCompile(`^` + "```" + `\s*$`)
	mdURLPattern     = regexp.MustCompile(`(?i)(?:https?://|www\.)[^\s<>]*[^\s<>*_.,;:!?)\]]`)
	mdOrderedStart   = regexp.MustCompile(`^\d+([.)])\s`)
	mdTrailingHashes = regexp.MustCompile(`(\s+)(#+)$`)
)

// ExportMarkdown serializes a Chapter's body Paragraphs into lossless Markdown suitable for external
// proofreading. Chapter.Title is not included.
func ExportMarkdown(paragraphs []Paragraph) string {
	parts := make([]string, 0, len(paragraphs))
	for _, p := range paragraphs {
		if s := exportParagraph(p); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

func exportParagraph(p Paragraph) string {
	switch p.Kind {
	case KindBreak:
		return "---"
	case KindHeading:
		return "## " + exportHeading(p.Text())
	case KindQuote:
		return exportMarkedParagraph(p, "> ")
	default:
		return exportMarkedParagraph(p, "")
	}
}

func exportMarkedParagraph(p Paragraph, linePrefix string) string {
	raw, marks := p.Marked()
	if raw == "" {
		return ""
	}
	runes := []rune(raw)
	n := len(runes)

	var breaks []int
	var inline []Mark
	for _, m := range marks {
		if m.T == text.MarkBreak {
			if m.S >= 0 && m.S < n && runes[m.S] == ' ' {
				breaks = append(breaks, m.S)
			}
			continue
		}
		inline = append(inline, m)
	}
	slices.Sort(breaks)
	breaks = slices.Compact(breaks)

	var b strings.Builder
	start := 0
	for bi := 0; bi <= len(breaks); bi++ {
		end := n
		if bi < len(breaks) {
			end = breaks[bi]
		}
		if bi > 0 {
			b.WriteString("\\\n")
		}
		b.WriteString(linePrefix)
		lineMarks := sliceInlineMarks(inline, start, end)
		b.WriteString(exportLine(runes[start:end], lineMarks))
		start = end + 1
	}
	return b.String()
}

func sliceInlineMarks(marks []Mark, start, end int) []Mark {
	var out []Mark
	for _, m := range marks {
		s := max(m.S, start)
		e := min(m.E, end)
		if s < e {
			out = append(out, Mark{T: m.T, S: s - start, E: e - start})
		}
	}
	return out
}

func exportHeading(text string) string {
	cleaned := strings.TrimSpace(strings.ReplaceAll(text, "\n", " "))
	if cleaned == "" {
		return ""
	}
	runes := []rune(cleaned)
	urlMask := findURLMask(cleaned, len(runes))
	var b strings.Builder
	for i := range runes {
		b.WriteString(escapePlainRune(runes, i, urlMask[i]))
	}
	out := b.String()
	// Escape the leading '#' of a trailing whitespace-separated '#' run so mdATXHeading does not strip it.
	if loc := mdTrailingHashes.FindStringSubmatchIndex(out); loc != nil {
		out = out[:loc[4]] + `\` + out[loc[4]:]
	}
	return out
}

func findURLMask(s string, runeLen int) []bool {
	mask := make([]bool, runeLen)
	urls := mdURLPattern.FindAllStringIndex(s, -1)
	if len(urls) == 0 {
		return mask
	}
	byteToRune := make([]int, len(s)+1)
	ri := 0
	for bi := range s {
		byteToRune[bi] = ri
		ri++
	}
	byteToRune[len(s)] = ri
	for _, u := range urls {
		for k := byteToRune[u[0]]; k < byteToRune[u[1]]; k++ {
			mask[k] = true
		}
	}
	return mask
}

func escapePlainRune(runes []rune, i int, inURL bool) string {
	r := runes[i]
	if inURL {
		return string(r)
	}
	switch r {
	case '\\':
		return `\\`
	case '*':
		return `\*`
	case '_':
		if isIntraWordUnderscore(runes, i) {
			return "_"
		}
		return `\_`
	default:
		return string(r)
	}
}

func exportLine(runes []rune, marks []Mark) string {
	n := len(runes)
	if n == 0 {
		return ""
	}
	flags := make([]uint8, n)
	for _, m := range marks {
		var bit uint8
		switch m.T {
		case text.MarkBold:
			bit = mdFlagBold
		case text.MarkItalic:
			bit = mdFlagItalic
		default:
			continue
		}
		for i := max(m.S, 0); i < min(m.E, n); i++ {
			flags[i] |= bit
		}
	}

	lineStr := string(runes)
	urlRuneMask := findURLMask(lineStr, n)

	escapeRune := func(i int) string {
		return escapePlainRune(runes, i, urlRuneMask[i])
	}

	// Build a prefix escape if the unformatted line start could trigger a block rule.
	leadingEsc := ""
	leadingSkip := 0
	if flags[0] == 0 {
		switch {
		case mdBreakLine.MatchString(lineStr):
			// Escape the first non-space character unless it is already escaped as \* or \_.
			for i, r := range runes {
				if !unicode.IsSpace(r) {
					if r == '-' || r == '⁂' {
						leadingEsc = string(runes[:i]) + `\` + string(r)
						leadingSkip = i + 1
					}
					break
				}
			}
		case runes[0] == '#':
			leadingEsc = `\#`
			leadingSkip = 1
		case runes[0] == '>':
			leadingEsc = `\>`
			leadingSkip = 1
		case len(runes) >= 2 && (runes[0] == '-' || runes[0] == '+') && unicode.IsSpace(runes[1]):
			leadingEsc = `\` + string(runes[0])
			leadingSkip = 1
		case mdOrderedStart.MatchString(lineStr):
			loc := mdOrderedStart.FindStringSubmatchIndex(lineStr)
			punctIdx := utf8.RuneCountInString(lineStr[:loc[2]])
			allPlain := true
			for k := 0; k <= punctIdx; k++ {
				if flags[k] != 0 {
					allPlain = false
					break
				}
			}
			if allPlain {
				leadingEsc = string(runes[:punctIdx]) + `\` + string(runes[punctIdx])
				leadingSkip = punctIdx + 1
			}
		}
	}

	// Split line into tokens so crossing overlaps stay unambiguous, while nested spans stay readable.
	var b strings.Builder
	b.WriteString(leadingEsc)

	i := leadingSkip
	if i >= n {
		return b.String()
	}

	// Format each maximal non-zero formatted region using nesting stack when cleanly nested,
	// or flat constant-flag spans when bold and italic cross-overlap.
	for i < n {
		if flags[i] == 0 {
			b.WriteString(escapeRune(i))
			i++
			continue
		}
		start := i
		end := i
		for end < n && flags[end] != 0 {
			end++
		}
		if isCleanlyNested(flags[start:end]) {
			emitNested(flags[start:end], start, escapeRune, &b)
		} else {
			emitFlat(flags[start:end], start, escapeRune, &b)
		}
		i = end
	}
	return b.String()
}

// isCleanlyNested reports whether bold and italic transitions within regionFlags never cross-overlap
// (one mark opened before the other must close after it).
func isCleanlyNested(regionFlags []uint8) bool {
	var stack []uint8
	prev := uint8(0)
	for _, f := range regionFlags {
		if f == prev {
			continue
		}
		// Close marks that dropped.
		dropped := prev &^ f
		if dropped != 0 {
			for len(stack) > 0 && dropped&stack[len(stack)-1] != 0 {
				dropped &^= stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
			if dropped != 0 {
				return false
			}
		}
		// Open marks that started.
		added := f &^ prev
		for _, bit := range []uint8{mdFlagBold, mdFlagItalic} {
			if added&bit != 0 {
				stack = append(stack, bit)
			}
		}
		prev = f
	}
	return true
}

func emitNested(regionFlags []uint8, offset int, escapeRune func(int) string, b *strings.Builder) {
	var stack []uint8
	prev := uint8(0)
	delim := func(bit uint8) string {
		if bit == mdFlagBold {
			return "**"
		}
		return "*"
	}
	for k, f := range regionFlags {
		if f != prev {
			dropped := prev &^ f
			for len(stack) > 0 && dropped&stack[len(stack)-1] != 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				b.WriteString(delim(top))
			}
			added := f &^ prev
			for _, bit := range []uint8{mdFlagBold, mdFlagItalic} {
				if added&bit != 0 {
					stack = append(stack, bit)
					b.WriteString(delim(bit))
				}
			}
			prev = f
		}
		b.WriteString(escapeRune(offset + k))
	}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		b.WriteString(delim(top))
	}
}

func emitFlat(regionFlags []uint8, offset int, escapeRune func(int) string, b *strings.Builder) {
	marker := func(f uint8) string {
		switch f {
		case mdFlagBold | mdFlagItalic:
			return "***"
		case mdFlagBold:
			return "**"
		case mdFlagItalic:
			return "*"
		default:
			return ""
		}
	}
	for k := 0; k < len(regionFlags); {
		f := regionFlags[k]
		end := k
		for end < len(regionFlags) && regionFlags[end] == f {
			end++
		}
		// Keep leading/trailing spaces outside delimiters so closing markers are always valid.
		innerStart := k
		innerEnd := end
		for innerStart < innerEnd && escapeRune(offset+innerStart) == " " {
			b.WriteByte(' ')
			innerStart++
		}
		trailStart := innerEnd
		for trailStart > innerStart && escapeRune(offset+trailStart-1) == " " {
			trailStart--
		}
		if innerStart < trailStart {
			m := marker(f)
			b.WriteString(m)
			for j := innerStart; j < trailStart; j++ {
				b.WriteString(escapeRune(offset + j))
			}
			b.WriteString(m)
		}
		for j := trailStart; j < innerEnd; j++ {
			b.WriteByte(' ')
		}
		k = end
	}
}

func isIntraWordUnderscore(runes []rune, i int) bool {
	if i <= 0 || i+1 >= len(runes) {
		return false
	}
	return isWordRune(runes[i-1]) && isWordRune(runes[i+1])
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// ParseMarkdown parses Chapter body Markdown back into RawParagraphs. It strips a UTF-8 BOM,
// normalizes CRLF to LF, unwraps a single outer fenced code block, preserves hard line breaks,
// parses emphasis (ignoring intra-word '_' and URLs), unescapes backslash-escaped characters,
// and normalizes Marks via text.Normalize. Returns ErrInvalid if no paragraphs are produced.
func ParseMarkdown(input string) ([]RawParagraph, error) {
	input = strings.TrimPrefix(input, "\xef\xbb\xbf")
	if !utf8.ValidString(input) {
		return nil, fmt.Errorf("%w: markdown is not valid UTF-8", ErrInvalid)
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(input, "\r\n", "\n"), "\r", "\n")
	normalized = unwrapOuterFence(normalized)
	lines := strings.Split(normalized, "\n")

	var out []RawParagraph
	var cur []string
	curQuote := false

	flush := func() {
		if len(cur) == 0 {
			return
		}
		if p, ok := buildMarkdownParagraph(cur, curQuote); ok {
			out = append(out, p)
		}
		cur = nil
		curQuote = false
	}

	for _, raw := range lines {
		qm := mdQuotePrefix.FindStringSubmatch(raw)
		quoted := qm != nil
		line := raw
		if quoted {
			line = qm[1]
		}
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if quoted != curQuote && len(cur) > 0 {
			flush()
		}
		if mdBreakLine.MatchString(line) {
			flush()
			out = append(out, RawParagraph{Kind: KindBreak})
			continue
		}
		if hm := mdATXHeading.FindStringSubmatch(line); hm != nil {
			flush()
			headingText, _ := parseMarkdownInline([]string{hm[2]})
			headingText = strings.TrimSpace(headingText)
			if headingText != "" {
				out = append(out, RawParagraph{Kind: KindHeading, Text: headingText})
			}
			continue
		}
		curQuote = quoted
		cur = append(cur, line)
	}
	flush()

	if len(out) == 0 {
		return nil, fmt.Errorf("%w: markdown has no paragraphs", ErrInvalid)
	}
	return out, nil
}

// unwrapOuterFence strips a single outer fenced code block (```markdown, ```md, or ```) when the
// entire trimmed input is enclosed in one block.
func unwrapOuterFence(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return s
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 {
		return s
	}
	if !mdOpenFence.MatchString(lines[0]) || !mdCloseFence.MatchString(lines[len(lines)-1]) {
		return s
	}
	// Ensure the opening fence does not close before the final line.
	for i := 1; i < len(lines)-1; i++ {
		if mdCloseFence.MatchString(lines[i]) {
			return s
		}
	}
	return strings.Join(lines[1:len(lines)-1], "\n")
}

func buildMarkdownParagraph(lines []string, quote bool) (RawParagraph, bool) {
	body, marks := parseMarkdownInline(lines)
	if body == "" {
		return RawParagraph{}, false
	}
	kind := KindText
	if quote {
		kind = KindQuote
	}
	return RawParagraph{
		Kind:  kind,
		Text:  body,
		Marks: text.Normalize(body, marks),
	}, true
}

type mdDelim struct {
	at            int
	char          rune
	n             int
	opens, closes bool
}

func isEscapable(r rune) bool {
	switch r {
	case '\\', '*', '_', '#', '>', '-', '+', '.', ')', '⁂':
		return true
	}
	return false
}

// parseMarkdownInline joins paragraph lines, handling hard breaks (trailing odd '\' or two trailing spaces),
// URL preservation, backslash unescaping, and CommonMark-style '*'/'_' emphasis pairing.
func parseMarkdownInline(lines []string) (string, []Mark) {
	var out []rune
	var marks []Mark
	var delims []mdDelim
	pendingBreak := false

	for idx, line := range lines {
		last := idx == len(lines)-1
		hard := false
		trimmed := line
		if !last && strings.HasSuffix(trimmed, "  ") {
			hard = true
			trimmed = strings.TrimRight(trimmed, " \t")
		} else {
			rtrimmed := strings.TrimRight(trimmed, " \t")
			slashes := len(rtrimmed) - len(strings.TrimRight(rtrimmed, `\`))
			if !last && slashes%2 == 1 {
				hard = true
				trimmed = strings.TrimSuffix(rtrimmed, `\`)
			} else {
				trimmed = rtrimmed
			}
		}
		trimmed = strings.TrimLeft(trimmed, " \t")
		if trimmed == "" {
			pendingBreak = pendingBreak || hard
			continue
		}

		if len(out) > 0 {
			if pendingBreak {
				marks = append(marks, Mark{T: text.MarkBreak, S: len(out)})
			}
			out = append(out, ' ')
		}

		lineRunes := []rune(trimmed)
		urlMask := make([]bool, len(lineRunes))
		if urls := mdURLPattern.FindAllStringIndex(trimmed, -1); len(urls) > 0 {
			byteToRune := make([]int, len(trimmed)+1)
			ri := 0
			for bi := range trimmed {
				byteToRune[bi] = ri
				ri++
			}
			byteToRune[len(trimmed)] = ri
			for _, u := range urls {
				for k := byteToRune[u[0]]; k < byteToRune[u[1]]; k++ {
					urlMask[k] = true
				}
			}
		}

		for i := 0; i < len(lineRunes); {
			r := lineRunes[i]
			if urlMask[i] {
				out = append(out, r)
				i++
				continue
			}
			if r == '\\' && i+1 < len(lineRunes) && isEscapable(lineRunes[i+1]) {
				out = append(out, lineRunes[i+1])
				i += 2
				continue
			}
			if r == '*' || r == '_' {
				from := i
				for i < len(lineRunes) && lineRunes[i] == r && !urlMask[i] {
					i++
				}
				n := i - from
				hasBefore := from > 0
				hasAfter := i < len(lineRunes)
				var before, after rune
				if hasBefore {
					before = lineRunes[from-1]
				}
				if hasAfter {
					after = lineRunes[i]
				}
				opens := hasAfter && !unicode.IsSpace(after)
				closes := hasBefore && !unicode.IsSpace(before)
				// Ignore '_' inside words.
				if r == '_' && hasBefore && hasAfter && isWordRune(before) && isWordRune(after) {
					opens, closes = false, false
				}
				if !opens && !closes {
					for range n {
						out = append(out, r)
					}
					continue
				}
				delims = append(delims, mdDelim{
					at:     len(out),
					char:   r,
					n:      n,
					opens:  opens,
					closes: closes,
				})
				continue
			}
			out = append(out, r)
			i++
		}
		pendingBreak = hard
	}

	if len(out) == 0 {
		return "", nil
	}

	pairedMarks, leftovers := pairDelimiters(delims)
	marks = append(marks, pairedMarks...)
	if len(leftovers) > 0 {
		out, marks = restoreLeftovers(out, marks, leftovers)
	}
	return string(out), marks
}

type mdLeftover struct {
	at   int
	char rune
	n    int
}

const maxOpenMDDelims = 64

func pairDelimiters(delims []mdDelim) ([]Mark, []mdLeftover) {
	var marks []Mark
	var open []mdDelim
	var leftovers []mdLeftover

	pushLeftover := func(d mdDelim) {
		if d.n > 0 {
			leftovers = append(leftovers, mdLeftover{at: d.at, char: d.char, n: d.n})
		}
	}

	for _, d := range delims {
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
				marks = append(marks, Mark{T: t, S: o.at, E: d.at})
			}
			// Drop any unclosed delimiters strictly inside the matched pair back as literal text.
			for j := i + 1; j < len(open); j++ {
				pushLeftover(open[j])
			}
			open = open[:i]
			o.n -= use
			d.n -= use
			if o.n > 0 {
				open = append(open, o)
			}
		}
		if d.opens && d.n > 0 {
			if len(open) == maxOpenMDDelims {
				pushLeftover(open[0])
				open = open[1:]
			}
			open = append(open, d)
		} else if d.n > 0 {
			pushLeftover(d)
		}
	}
	for _, o := range open {
		pushLeftover(o)
	}
	return marks, leftovers
}

// restoreLeftovers re-inserts unmatched '*'/'_' delimiter runs back into out and shifts Mark indices.
// Mark.S and MarkBreak.S shift past leftovers inserted at that boundary; Mark.E stays before them so
// trailing unmatched delimiters are never absorbed into a preceding mark.
func restoreLeftovers(out []rune, marks []Mark, leftovers []mdLeftover) ([]rune, []Mark) {
	slices.SortStableFunc(leftovers, func(a, b mdLeftover) int { return a.at - b.at })
	shiftBefore := make([]int, len(out)+1)
	shiftAfter := make([]int, len(out)+1)
	var rebuilt []rune
	pos := 0
	li := 0
	for pos <= len(out) {
		shiftBefore[pos] = len(rebuilt)
		for li < len(leftovers) && leftovers[li].at == pos {
			for range leftovers[li].n {
				rebuilt = append(rebuilt, leftovers[li].char)
			}
			li++
		}
		shiftAfter[pos] = len(rebuilt)
		if pos < len(out) {
			rebuilt = append(rebuilt, out[pos])
		}
		pos++
	}
	for i := range marks {
		if marks[i].T == text.MarkBreak {
			if marks[i].S >= 0 && marks[i].S < len(shiftAfter) {
				marks[i].S = shiftAfter[marks[i].S]
			}
			continue
		}
		if marks[i].S >= 0 && marks[i].S < len(shiftAfter) {
			marks[i].S = shiftAfter[marks[i].S]
		}
		if marks[i].E >= 0 && marks[i].E < len(shiftBefore) {
			marks[i].E = shiftBefore[marks[i].E]
		}
	}
	return rebuilt, marks
}
