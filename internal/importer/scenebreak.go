package importer

import (
	"slices"
	"strings"
	"unicode"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

// breakRunes are the marks of which a line, alone in its paragraph, separates two scenes. Dots are not among
// them: in novels they are a silence.
const breakRunes = "*~-–—•#_="

// isSceneBreak reports whether a paragraph holds marks only: at least three of them, with or without spaces, or a
// single * or ⁂.
func isSceneBreak(s string) bool {
	s = text.Clean(s)
	if s == "*" || s == "⁂" {
		return true
	}
	n := 0
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
		case strings.ContainsRune(breakRunes, r):
			n++
		default:
			return false
		}
	}
	return n >= 3
}

func sceneBreak() book.RawParagraph { return book.RawParagraph{Kind: book.KindBreak} }

// hasText reports whether there is anything to read in the paragraphs; scene breaks alone make no Chapter.
func hasText(paras []book.RawParagraph) bool {
	return slices.ContainsFunc(paras, func(p book.RawParagraph) bool { return p.Kind != book.KindBreak })
}
