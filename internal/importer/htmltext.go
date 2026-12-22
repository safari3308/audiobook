package importer

import (
	"io"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

var blockTags = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.Li: true, atom.Blockquote: true, atom.Section: true, atom.Article: true,
	atom.Tr: true, atom.Pre: true, atom.Figcaption: true, atom.Dt: true, atom.Dd: true, atom.Ul: true, atom.Ol: true,
	atom.Table: true, atom.Body: true, atom.Td: true, atom.Th: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
}

var skipTags = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Head: true, atom.Noscript: true, atom.Svg: true, atom.Template: true,
}

var (
	boldTags   = map[atom.Atom]bool{atom.B: true, atom.Strong: true}
	italicTags = map[atom.Atom]bool{atom.I: true, atom.Em: true, atom.Cite: true, atom.Dfn: true, atom.Var: true}
	// emptyFormat matches a self-closing formatting element. XHTML ends it there, but an HTML parser would take it
	// for an opening tag and format all that follows.
	emptyFormat = regexp.MustCompile(`(?i)<(?:b|strong|i|em|cite|dfn|var|blockquote)(?:\s[^<>]*)?/>`)
)

// formatted collects the text of one paragraph with the formats of each of its code points.
type formatted struct {
	runes                []rune
	bold, italic, break_ []bool
}

func (f *formatted) add(s string, bold, italic, lineBreak bool) {
	for _, r := range s {
		f.runes = append(f.runes, r)
		f.bold = append(f.bold, bold)
		f.italic = append(f.italic, italic)
		f.break_ = append(f.break_, lineBreak)
	}
}

// take returns the text without the spaces at its ends, and its marks, and starts over.
func (f *formatted) take() (string, []book.Mark) {
	start, end := 0, len(f.runes)
	for start < end && unicode.IsSpace(f.runes[start]) {
		start++
	}
	for end > start && unicode.IsSpace(f.runes[end-1]) {
		end--
	}
	var marks []book.Mark
	for _, format := range []struct {
		t  string
		on []bool
	}{{text.MarkBold, f.bold}, {text.MarkItalic, f.italic}} {
		for i := start; i < end; i++ {
			if !format.on[i] {
				continue
			}
			from := i
			for i < end && format.on[i] {
				i++
			}
			marks = append(marks, book.Mark{T: format.t, S: from - start, E: i - start})
		}
	}
	for i := start; i < end; i++ {
		if f.break_[i] {
			marks = append(marks, book.Mark{T: text.MarkBreak, S: i - start})
		}
	}
	s := string(f.runes[start:end])
	*f = formatted{}
	return s, text.Normalize(s, marks)
}

var noteTypes = []string{"noteref", "footnote", "endnote", "rearnote"}

func isHeading(a atom.Atom) bool {
	return a == atom.H1 || a == atom.H2 || a == atom.H3 || a == atom.H4 || a == atom.H5 || a == atom.H6
}

// htmlParagraphs converts an XHTML/HTML document into raw paragraphs and returns the text of its
// first heading, which serves as a chapter title when the table of contents has none.
func htmlParagraphs(r io.Reader) ([]book.RawParagraph, string, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, "", err
	}
	doc, err := html.Parse(strings.NewReader(emptyFormat.ReplaceAllString(string(data), "$0")))
	if err != nil {
		return nil, "", err
	}
	var (
		out     []book.RawParagraph
		buf     formatted
		heading string
		// How many elements of a kind are open.
		inHead, inQuote, inBold, inItalic int
	)
	flush := func() {
		t, marks := buf.take()
		if t == "" {
			return
		}
		p := book.RawParagraph{Kind: book.KindText, Text: t, Marks: marks}
		switch {
		case inHead > 0:
			p.Kind, p.Marks = book.KindHeading, nil
			if heading == "" {
				heading = t
			}
		case isSceneBreak(t):
			p = sceneBreak()
		case inQuote > 0:
			p.Kind = book.KindQuote
		}
		out = append(out, p)
	}

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			buf.add(n.Data, inBold > 0, inItalic > 0, false)
			return
		case html.ElementNode:
			if skipTags[n.DataAtom] || isNoteElement(n) {
				return
			}
			if n.DataAtom == atom.Sup && isNoteMarker(n) {
				return
			}
			switch n.DataAtom {
			case atom.Br:
				buf.add(" ", inBold > 0, inItalic > 0, true)
				return
			case atom.Hr:
				flush()
				if inHead == 0 {
					out = append(out, sceneBreak())
				}
				return
			}
			var depth *int
			switch {
			case isHeading(n.DataAtom):
				depth = &inHead
			case n.DataAtom == atom.Blockquote:
				depth = &inQuote
			case boldTags[n.DataAtom]:
				depth = &inBold
			case italicTags[n.DataAtom]:
				depth = &inItalic
			}
			block := blockTags[n.DataAtom]
			if block {
				flush()
			}
			if depth != nil {
				*depth++
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			if block {
				flush()
			}
			if depth != nil {
				*depth--
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	flush()
	return out, heading, nil
}

func isNoteElement(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "epub:type" || a.Key == "type" {
			for _, tok := range strings.Fields(a.Val) {
				for _, t := range noteTypes {
					if tok == t {
						return true
					}
				}
			}
		}
	}
	return false
}

// isNoteMarker reports whether a superscript is a footnote marker: it holds a link, or only symbols
// such as 12, * or a dagger. Superscripts with letters like "21st" or "m2" are real text and are kept.
func isNoteMarker(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.DataAtom == atom.A {
			return true
		}
	}
	t := strings.TrimSpace(nodeText(n))
	return t != "" && len([]rune(t)) <= 4 && strings.Trim(t, "0123456789[]*†‡§¶") == ""
}
