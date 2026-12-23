package book

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/text"
)

// The rules of a Reflow (spec 021 B). Lengths count characters (Unicode code points) and are not settings.
const (
	// longParagraph is the length above which a text paragraph is reflowed.
	longParagraph = 600
	// narrationFull ends a paragraph of narration once it is this long, and narrationMax before a Sentence that
	// would take it over.
	narrationFull = 300
	narrationMax  = 500
	// speechTagMax is the longest Sentence that stays with the speech before it, as who speaks.
	speechTagMax = 100
	// speechMax ends the effect of a speech whose closing mark is missing.
	speechMax = 1500
)

// quotes is which quotation marks are open.
type quotes struct {
	curly, angle int
	straight     bool
}

func (q quotes) open() bool { return q.curly > 0 || q.angle > 0 || q.straight }

// read follows the quotation marks of a Sentence.
func (q *quotes) read(s []rune) {
	for i, r := range s {
		switch r {
		case '“':
			q.curly++
		case '”':
			q.curly = max(q.curly-1, 0)
		case '«':
			q.angle++
		case '»':
			q.angle = max(q.angle-1, 0)
		case '"':
			// A straight mark does not say whether it opens or closes, so its neighbours do.
			before := i == 0 || unicode.IsSpace(s[i-1]) || strings.ContainsRune("([{—–-", s[i-1])
			after := i+1 == len(s) || unicode.IsSpace(s[i+1]) || unicode.IsPunct(s[i+1])
			switch {
			case before && !after:
				q.straight = true
			case after && !before:
				q.straight = false
			default:
				q.straight = !q.straight
			}
		}
	}
}

// startsQuote and startsDash tell whether a Sentence begins a line of dialogue.
func startsQuote(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '"' || r == '“' || r == '«'
}

func startsDash(s string) bool {
	for _, dash := range []string{"- ", "– ", "— ", "― "} {
		if strings.HasPrefix(s, dash) {
			return true
		}
	}
	return false
}

// endsWithClosing reports whether a Sentence ends with a closing mark, punctuation aside.
func endsWithClosing(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimRight(s, ".,;:!?…)] "))
	return r == '"' || r == '”' || r == '»'
}

// endsWithBreak reports whether a Sentence has a line break after it.
func endsWithBreak(s Sentence) bool {
	return slices.Contains(s.Marks, Mark{T: text.MarkBreak, S: utf8.RuneCountInString(s.Text)})
}

// reflowBreaks returns, for the Sentences of one text paragraph, the indexes of those that start a new
// paragraph. A short paragraph has none. It never puts a break after a line break: the line break would have to
// go, and formatting does not change (spec 021).
func reflowBreaks(sentences []Sentence) []int {
	total := len(sentences) - 1
	for _, s := range sentences {
		total += utf8.RuneCountInString(s.Text)
	}
	if total <= longParagraph {
		return nil
	}
	var (
		breaks []int
		open   quotes
		// length is that of the paragraph being built, speech that of the open speech.
		length, speech int
		// What the Sentence before was: the end of a speech (quoted, or a line with a dash), or who spoke.
		closed, dashed, tagged bool
	)
	for i, s := range sentences {
		n := utf8.RuneCountInString(s.Text)
		quote, dash := startsQuote(s.Text), startsDash(s.Text)
		tag := n <= speechTagMax && !quote && !dash && (closed || dashed)
		if i > 0 {
			var split bool
			switch {
			case endsWithBreak(sentences[i-1]) || open.open():
			case tag:
			// Dialogue starts a paragraph, and so does what follows a speech and who spoke it.
			case quote || dash || tagged || closed || dashed:
				split = true
			default:
				split = length >= narrationFull || length+1+n > narrationMax
			}
			if split {
				breaks = append(breaks, i)
				length = 0
			} else {
				length++
			}
		}
		length += n

		tagged = tag
		was := open.open()
		open.read([]rune(s.Text))
		if was || quote || open.open() {
			speech += n + 1
		}
		closed = (was || quote || strings.ContainsAny(s.Text, `"“«`)) && !open.open() && endsWithClosing(s.Text)
		if !open.open() {
			speech = 0
		} else if speech > speechMax {
			open, speech = quotes{}, 0
		}
		// A line with a dash has no closing mark: the Sentence is the speech.
		dashed = dash && !open.open()
	}
	return breaks
}
