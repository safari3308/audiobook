package importer

import (
	"io"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/safari3308/audiobook/internal/book"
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

var noteTypes = []string{"noteref", "footnote", "endnote", "rearnote"}

func isHeading(a atom.Atom) bool {
	return a == atom.H1 || a == atom.H2 || a == atom.H3 || a == atom.H4 || a == atom.H5 || a == atom.H6
}

// htmlParagraphs converts an XHTML/HTML document into raw paragraphs and returns the text of its
// first heading, which serves as a chapter title when the table of contents has none.
func htmlParagraphs(r io.Reader) ([]book.RawParagraph, string, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, "", err
	}
	var (
		out     []book.RawParagraph
		buf     strings.Builder
		heading string
		inHead  int // depth of heading elements
	)
	flush := func() {
		t := strings.TrimSpace(buf.String())
		buf.Reset()
		if t == "" {
			return
		}
		kind := book.KindText
		if inHead > 0 {
			kind = book.KindHeading
			if heading == "" {
				heading = t
			}
		}
		out = append(out, book.RawParagraph{Kind: kind, Text: t})
	}

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			buf.WriteString(n.Data)
			return
		case html.ElementNode:
			if skipTags[n.DataAtom] || isNoteElement(n) {
				return
			}
			if n.DataAtom == atom.Sup && isNoteMarker(n) {
				return
			}
			if n.DataAtom == atom.Br {
				buf.WriteByte(' ')
				return
			}
			block := blockTags[n.DataAtom]
			if block {
				flush()
				if isHeading(n.DataAtom) {
					inHead++
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			if block {
				flush()
				if isHeading(n.DataAtom) {
					inHead--
				}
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
