// Package text turns raw book text into clean paragraphs and sentences.
package text

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	footnoteMarker = regexp.MustCompile(`\[\d{1,3}\]`)
	spaces         = regexp.MustCompile(`[ \t\f\v]+`)
)

// Clean normalizes one block of text: NFC, odd spaces, soft hyphens, footnote markers like [12]
// and runs of whitespace. Newlines inside the block become single spaces.
func Clean(s string) string {
	s = norm.NFC.String(s)
	s = strings.Map(cleanRune, s)
	s = footnoteMarker.ReplaceAllString(s, "")
	s = spaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// cleanRune is what Clean makes of one code point; a negative one is removed.
func cleanRune(r rune) rune {
	switch r {
	case '\u00ad', '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff': // soft hyphen, zero-width
		return -1
	case '\u00a0', '\u2007', '\u202f', '\u2009', '\u200a', '\u2002', '\u2003': // non-breaking and thin spaces
		return ' '
	case '\n', '\r':
		return ' '
	}
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

// isRunSpace reports the spaces of which Clean makes one out of a run.
func isRunSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\f' || r == '\v' }
