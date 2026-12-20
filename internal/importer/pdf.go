package importer

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

const (
	maxPDFPages = 3000
	// Decoded page content: per page and over the whole file (pages can share a stream).
	maxPageStream  = 4 << 20
	maxTotalStream = 48 << 20
	maxLines       = 400000
	pdfDeadline    = 90 * time.Second
	// A heading is at least this much larger than the body text.
	headingRatio = 1.2
	// Lines this much smaller than the body text near the bottom of a page are footnotes.
	footnoteRatio = 0.85
)

// pdfLine is one line of text on a page.
type pdfLine struct {
	page   int
	y      float64 // baseline, points from the bottom
	x      float64 // left edge
	right  float64 // right edge
	size   float64
	text   string
	band   float64 // height on the page: 0 at the bottom edge, 1 at the top; -1 for rotated pages
	remove bool
}

// importPDF reads the text layer of a PDF. Scanned PDFs have none and are refused.
func importPDF(data []byte, fallbackTitle string) (book.NewBook, error) {
	type result struct {
		nb  book.NewBook
		err error
	}
	done := make(chan result, 1)
	go func() {
		// The parser is written for hostile files, but a panic here must never take the server down.
		defer func() {
			if r := recover(); r != nil {
				done <- result{err: invalid("the PDF could not be read")}
			}
		}()
		nb, err := parsePDF(data, fallbackTitle)
		done <- result{nb, err}
	}()
	// The parser cannot be cancelled; an import that takes too long is abandoned so it frees its slot.
	select {
	case res := <-done:
		return res.nb, res.err
	case <-time.After(pdfDeadline):
		return book.NewBook{}, invalid("the PDF took too long to read")
	}
}

func parsePDF(data []byte, fallbackTitle string) (nb book.NewBook, err error) {

	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		switch msg := strings.ToLower(err.Error()); {
		case errors.Is(err, pdf.ErrInvalidPassword):
			return book.NewBook{}, invalid("the PDF is password-protected; remove the password and try again")
		case strings.Contains(msg, "encrypt"):
			return book.NewBook{}, invalid("the PDF uses an encryption method that is not supported; print it to a new PDF and try again")
		}
		return book.NewBook{}, invalid("not a readable PDF")
	}
	pages := r.NumPage()
	if pages == 0 {
		return book.NewBook{}, invalid("the PDF has no pages")
	}
	if pages > maxPDFPages {
		return book.NewBook{}, invalid("the PDF has %d pages; the limit is %d", pages, maxPDFPages)
	}

	var lines []pdfLine
	var budget int64 = maxTotalStream
	failed := 0
	for p := 1; p <= pages; p++ {
		pl, err := safePageLines(r, p, &budget)
		switch {
		case errors.Is(err, errTooMuch):
			return book.NewBook{}, invalid("the PDF holds too much page content to import")
		case err != nil:
			failed++ // one damaged page does not lose the book
			continue
		}
		lines = append(lines, pl...)
		if len(lines) > maxLines {
			return book.NewBook{}, invalid("the PDF holds too much text to import")
		}
	}
	if len(lines) == 0 && failed == pages {
		return book.NewBook{}, invalid("the PDF could not be read")
	}
	if len(lines) == 0 {
		return book.NewBook{}, invalid("the PDF has no text layer (a scanned document?); text recognition is not supported")
	}

	body := bodySize(lines)
	removeRunning(lines, pages, body)
	removeFootnotes(lines, body)
	kept := lines[:0:0]
	for _, l := range lines {
		if !l.remove {
			kept = append(kept, l)
		}
	}
	if len(kept) == 0 {
		return book.NewBook{}, invalid("the PDF has no readable body text")
	}

	marks := outlineTitles(r)
	blocks := toBlocks(kept, body, marks)
	nb.Chapters = splitChapters(blocks, marks, fallbackTitle)

	info := r.Trailer().Key("Info")
	nb.Title = strings.TrimSpace(text.Clean(info.Key("Title").Text()))
	nb.Author = strings.TrimSpace(text.Clean(info.Key("Author").Text()))
	return nb, nil
}

var errTooMuch = errors.New("too much page content")

// safePageLines reads one page, turning a parser panic on a damaged page into an error and refusing
// pages whose decoded content is huge.
func safePageLines(r *pdf.Reader, num int, budget *int64) (lines []pdfLine, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			lines, err = nil, fmt.Errorf("page %d unreadable", num)
		}
	}()
	pg := r.Page(num)
	if pg.V.IsNull() {
		return nil, nil
	}
	n, err := contentSize(pg.V.Key("Contents"))
	if err != nil {
		return nil, err
	}
	if n > maxPageStream {
		return nil, errTooMuch
	}
	if *budget -= n; *budget < 0 {
		return nil, errTooMuch
	}
	return pageLines(pg, num), nil
}

// contentSize is the decoded size of a page's content, counted up to a little over the page limit.
func contentSize(c pdf.Value) (int64, error) {
	var total int64
	count := func(v pdf.Value) error {
		if v.Kind() != pdf.Stream {
			return nil
		}
		rc := v.Reader()
		defer rc.Close()
		n, err := io.Copy(io.Discard, io.LimitReader(rc, maxPageStream+1-total))
		total += n
		return err
	}
	if c.Kind() == pdf.Array {
		for i := 0; i < c.Len() && total <= maxPageStream; i++ {
			if err := count(c.Index(i)); err != nil {
				return 0, err
			}
		}
		return total, nil
	}
	return total, count(c)
}

// inheritedBox finds the MediaBox of a page or of the nearest ancestor that has one.
func inheritedBox(pg pdf.Value) (low, high float64) {
	v := pg
	for depth := 0; depth < 16 && !v.IsNull(); depth++ {
		if mb := v.Key("MediaBox"); mb.Len() == 4 {
			a, b := mb.Index(1).Float64(), mb.Index(3).Float64()
			if a > b {
				a, b = b, a
			}
			if b-a > 0 {
				return a, b
			}
		}
		v = v.Key("Parent")
	}
	return 0, 792
}

// pageLines groups the pieces of text on a page into lines, top to bottom.
func pageLines(pg pdf.Page, num int) []pdfLine {
	low, high := inheritedBox(pg.V)
	height := high - low
	rotated := pg.V.Key("Rotate").Int64()%180 != 0
	items := pg.Content().Text
	if len(items) == 0 {
		return nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		if math.Abs(items[i].Y-items[j].Y) > 0.4*math.Max(items[i].FontSize, 1) {
			return items[i].Y > items[j].Y
		}
		return items[i].X < items[j].X
	})

	var out []pdfLine
	var cur *pdfLine
	var sizes map[float64]int // characters per font size on the current line
	flush := func() {
		if cur != nil {
			// A drop cap or a superscript digit does not set the size of its line.
			best, bestN := cur.size, 0
			for sz, n := range sizes {
				if n >= 3 && (n > bestN || (n == bestN && sz > best)) {
					best, bestN = sz, n
				}
			}
			if bestN > 0 {
				cur.size = best
			}
			cur.text = strings.TrimSpace(cur.text)
			if cur.text != "" {
				out = append(out, *cur)
			}
		}
		cur = nil
	}
	for _, it := range items {
		if strings.TrimSpace(it.S) == "" && cur == nil {
			continue
		}
		size := it.FontSize
		if size <= 0 {
			size = 10
		}
		if cur != nil && math.Abs(it.Y-cur.y) > 0.4*math.Max(size, cur.size) {
			flush()
		}
		if cur == nil {
			cur = &pdfLine{page: num, y: it.Y, x: it.X, right: it.X + it.W, size: size}
			cur.band = (it.Y - low) / height
			if rotated {
				cur.band = -1
			}
			sizes = map[float64]int{}
		} else if gap := it.X - cur.right; gap > 0.15*size && !strings.HasSuffix(cur.text, " ") && !strings.HasPrefix(it.S, " ") {
			cur.text += " "
		}
		cur.text += it.S
		sizes[size] += utf8.RuneCountInString(it.S)
		if end := it.X + it.W; end > cur.right {
			cur.right = end
		}
		if size > cur.size {
			cur.size = size
		}
	}
	flush()
	return out
}

// shape replaces digits so "Page 12" and "Page 13" compare equal.
func shape(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.IsDigit(r):
			if !strings.HasSuffix(b.String(), "#") {
				b.WriteByte('#')
			}
		case unicode.IsSpace(r):
			if !strings.HasSuffix(b.String(), " ") {
				b.WriteByte(' ')
			}
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var roman = regexp.MustCompile(`^(?:m{0,3}(?:cm|cd|d?c{0,3})(?:xc|xl|l?x{0,3})(?:ix|iv|v?i{0,3}))$`)

func isPageNumber(s string) bool {
	s = strings.ToLower(strings.Trim(strings.TrimSpace(s), "-–— ."))
	if s == "" {
		return false
	}
	for _, p := range []string{"page ", "trang ", "p. ", "p.", "tr. "} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 12 {
		return false
	}
	digits := true
	for _, r := range s {
		if !unicode.IsDigit(r) && r != '/' && r != ' ' {
			digits = false
		}
	}
	return digits || roman.MatchString(s)
}

// removeRunning marks page numbers and running headers and footers: the first and last two lines of a
// page whose text (ignoring digits) repeats on at least a third of the pages.
func removeRunning(lines []pdfLine, pages int, body float64) {
	byPage := map[int][]int{}
	for i, l := range lines {
		byPage[l.page] = append(byPage[l.page], i)
	}
	var candidates []int
	for _, idx := range byPage {
		n := len(idx)
		for k := 0; k < 2 && k < n; k++ {
			candidates = append(candidates, idx[k], idx[n-1-k])
		}
	}
	counts := map[string]map[int]bool{}
	for _, i := range candidates {
		s := shape(lines[i].text)
		if counts[s] == nil {
			counts[s] = map[int]bool{}
		}
		counts[s][lines[i].page] = true
	}
	// Chapter headings repeat their shape ("Chapter 3") without being running text; they are set larger.
	need := pages / 3
	if need < 3 {
		need = 3
	}
	for _, i := range candidates {
		s := shape(lines[i].text)
		if lines[i].size >= body*headingRatio {
			continue
		}
		edge := lines[i].band < 0.12 || lines[i].band > 0.88
		if (isPageNumber(lines[i].text) && edge) || (pages >= 3 && len(counts[s]) >= need) {
			lines[i].remove = true
		}
	}
}

// bodySize is the most common font size, weighted by characters.
func bodySize(lines []pdfLine) float64 {
	w := map[float64]int{}
	for _, l := range lines {
		if !l.remove {
			w[math.Round(l.size*2)/2] += utf8.RuneCountInString(l.text)
		}
	}
	best, bestN := 10.0, -1
	for s, n := range w {
		if n > bestN || (n == bestN && s > best) {
			best, bestN = s, n
		}
	}
	return best
}

// removeFootnotes marks small text in the lower part of a page.
func removeFootnotes(lines []pdfLine, body float64) {
	for i, l := range lines {
		if l.size < body*footnoteRatio && l.band >= 0 && l.band < 0.3 {
			lines[i].remove = true
		}
	}
}

// block is a heading or a paragraph.
type block struct {
	heading bool
	size    float64
	text    string
}

func endsSentence(s string) bool {
	s = strings.TrimRight(s, "\"'”’)]»* ")
	r, _ := utf8.DecodeLastRuneInString(s)
	return strings.ContainsRune(".!?…:;", r)
}

// toBlocks turns lines into paragraphs and headings.
func toBlocks(lines []pdfLine, body float64, bookmarks []string) []block {
	marked := map[string]bool{}
	if len(bookmarks) >= 2 {
		for _, t := range bookmarks {
			marked[normTitle(t)] = true
		}
	}
	// The usual distance between lines and the left and right edges of the text.
	var pitches []float64
	for i, l := range lines {
		if i > 0 && lines[i-1].page == l.page {
			if d := lines[i-1].y - l.y; d > 0 {
				pitches = append(pitches, d)
			}
		}
	}
	// Margins differ between facing pages, so the text edges are found page by page.
	lefts, rights := pageEdges(lines, body)
	pitch := body * 1.3
	if len(pitches) > 0 {
		sort.Float64s(pitches)
		pitch = pitches[len(pitches)*3/10] // lines of a paragraph; the gaps between paragraphs are larger
	}

	var blocks []block
	var cur *block
	var prev *pdfLine
	flush := func() {
		if cur != nil {
			cur.text = strings.TrimSpace(cur.text)
			if cur.text != "" {
				blocks = append(blocks, *cur)
			}
		}
		cur = nil
	}
	for i := range lines {
		l := &lines[i]
		left, width := lefts[l.page], rights[l.page]-lefts[l.page]
		heading := l.size >= body*headingRatio && utf8.RuneCountInString(l.text) <= maxHeadingLen
		if !heading && marked[normTitle(l.text)] {
			heading = true // a bookmark names this line
		}
		if !heading && utf8.RuneCountInString(l.text) <= maxHeadingLen && chapterLine.MatchString(l.text) &&
			(prev == nil || prev.page != l.page || prev.y-l.y > pitch*1.4) {
			heading = true
		}
		switch {
		case heading:
			if cur != nil && cur.heading && prev != nil && prev.page == l.page && prev.y-l.y < pitch*2.2 {
				cur.text += " " + l.text // a title over two lines, or "Chapter 1" above its name
			} else {
				flush()
				cur = &block{heading: true, size: l.size, text: l.text}
			}
		case cur == nil || cur.heading:
			flush()
			cur = &block{text: l.text}
		default:
			newPara := false
			if prev != nil && prev.page == l.page {
				newPara = prev.y-l.y > pitch*1.5
				if !newPara && endsSentence(prev.text) {
					indented := l.x-left > body*0.8
					shortPrev := width > 0 && prev.right-left < width*0.75
					newPara = indented || shortPrev
				}
			} else if prev != nil && endsSentence(prev.text) {
				// A new page: text that stopped at a full stop ends the paragraph; otherwise it carries on.
				newPara = true
			}
			if newPara {
				flush()
				cur = &block{text: l.text}
			} else {
				cur.text = joinLines(cur.text, l.text)
			}
		}
		prev = l
	}
	flush()
	return blocks
}

// pageEdges finds, for each page, the left edge of its body text (10th percentile of line starts) and
// the right edge (90th percentile of line ends).
func pageEdges(lines []pdfLine, body float64) (lefts, rights map[int]float64) {
	xs, ends := map[int][]float64{}, map[int][]float64{}
	for _, l := range lines {
		if l.size >= body*0.95 && l.size <= body*1.05 {
			xs[l.page] = append(xs[l.page], l.x)
			ends[l.page] = append(ends[l.page], l.right)
		}
	}
	lefts, rights = map[int]float64{}, map[int]float64{}
	for p, v := range xs {
		sort.Float64s(v)
		sort.Float64s(ends[p])
		lefts[p] = v[len(v)/10]
		rights[p] = ends[p][len(ends[p])*9/10]
	}
	return lefts, rights
}

// joinLines joins two lines of one paragraph, undoing a hyphen at the line end.
func joinLines(a, b string) string {
	if strings.HasSuffix(a, "\u00ad") {
		return strings.TrimSuffix(a, "\u00ad") + b
	}
	if strings.HasSuffix(a, "-") && len(a) > 1 {
		before, _ := utf8.DecodeLastRuneInString(strings.TrimSuffix(a, "-"))
		after, _ := utf8.DecodeRuneInString(b)
		if unicode.IsLetter(before) && unicode.IsLower(after) {
			return strings.TrimSuffix(a, "-") + b
		}
	}
	return a + " " + b
}

// outlineTitles lists the top-level entries of the PDF outline (bookmarks), normalized.
func outlineTitles(r *pdf.Reader) []string {
	var out []string
	for _, c := range r.Outline().Child {
		if t := strings.TrimSpace(text.Clean(c.Title)); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func normTitle(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(ligatures.Replace(text.Clean(s))), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// splitChapters starts a Chapter at each heading. When the PDF has bookmarks and at least two of them
// match a line of text, those lines are the chapter starts; otherwise chapter lines ("Chapter 3",
// "Chương 4") and headings in a larger font are.
func splitChapters(blocks []block, bookmarks []string, fallbackTitle string) []book.NewChapter {
	starts := map[int]string{}
	if len(bookmarks) >= 2 {
		// Bookmarks are matched in reading order; one with no matching line (a cover, an image page) is skipped.
		next := 0
		for i, b := range blocks {
			n := normTitle(b.text)
			for k := next; k < len(bookmarks); k++ {
				if n != "" && n == normTitle(bookmarks[k]) {
					starts[i] = bookmarks[k]
					next = k + 1
					break
				}
			}
		}
		if len(starts) < 2 {
			starts = map[int]string{}
		}
	}
	if len(starts) == 0 {
		var chapterLines, headings []int
		for i, b := range blocks {
			if !b.heading {
				continue
			}
			headings = append(headings, i)
			if chapterLine.MatchString(b.text) {
				chapterLines = append(chapterLines, i)
			}
		}
		pick := headings
		if len(chapterLines) >= 2 {
			pick = chapterLines
		}
		if len(pick) >= 2 {
			for _, i := range pick {
				starts[i] = ligatures.Replace(text.Clean(blocks[i].text))
			}
		}
	}

	var chapters []book.NewChapter
	cur := book.NewChapter{Title: fallbackTitle}
	add := func() {
		if len(cur.Paragraphs) > 0 {
			chapters = append(chapters, cur)
		}
	}
	for i, b := range blocks {
		if title, ok := starts[i]; ok {
			add()
			cur = book.NewChapter{Title: title}
		}
		kind := book.KindText
		if b.heading {
			kind = book.KindHeading
		}
		cur.Paragraphs = append(cur.Paragraphs, book.RawParagraph{Kind: kind, Text: ligatures.Replace(b.text)})
	}
	add()
	// Text before the first heading is kept unless it is only a title page.
	if _, first := starts[0]; len(chapters) > 1 && len(starts) > 0 && !first && chars(chapters[0]) < 40 {
		chapters = chapters[1:]
	}
	return chapters
}

func chars(c book.NewChapter) int {
	n := 0
	for _, p := range c.Paragraphs {
		n += utf8.RuneCountInString(p.Text)
	}
	return n
}

var ligatures = strings.NewReplacer("ﬁ", "fi", "ﬂ", "fl", "ﬀ", "ff", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st")
