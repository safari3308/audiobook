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
	// speechMax ends the effect of an opening mark that has no closing mark.
	speechMax = 1500
)

// speeches reads the quotation marks of a whole paragraph. held[i] means that no break goes before Sentence i
// because a speech runs across that place; ends[i] that Sentence i ends a speech.
//
// An opening mark that finds its closing mark keeps the speech whole, however long it is. One that does not
// holds back breaks for speechMax characters. Curly and angle marks may be nested; a straight mark does not say
// whether it opens or closes, so its neighbours do, and a second opening means the first was never closed.
func speeches(sentences []Sentence) (held, ends []bool) {
	type opening struct {
		sentence int
		atStart  bool
	}
	n := len(sentences)
	held, ends = make([]bool, n), make([]bool, n)
	spoken := make([]bool, n)
	var curly, angle, straight, unclosed []opening
	closing := func(open *[]opening, i int, inside bool) {
		last := len(*open) - 1
		if last < 0 {
			return
		}
		o := (*open)[last]
		*open = (*open)[:last]
		for k := o.sentence + 1; k <= i; k++ {
			held[k] = true
		}
		// Quoted words in the middle of a Sentence are not a speech: its end punctuation stands after them. The
		// last closing mark of a Sentence decides.
		spoken[i] = o.atStart || o.sentence < i || inside
	}
	for i, sentence := range sentences {
		r := []rune(sentence.Text)
		for j, mark := range r {
			here := opening{sentence: i, atStart: j == 0}
			inside := punctuationBefore(r, j)
			switch mark {
			case '“':
				curly = append(curly, here)
			case '”':
				closing(&curly, i, inside)
			case '«':
				angle = append(angle, here)
			case '»':
				closing(&angle, i, inside)
			case '"':
				before := j == 0 || unicode.IsSpace(r[j-1]) || strings.ContainsRune("([{—–-", r[j-1])
				after := j+1 == len(r) || unicode.IsSpace(r[j+1]) || unicode.IsPunct(r[j+1])
				glued := gluedToNext(r, j)
				// Punctuation that closes off what stands before the mark: `".` and `",`.
				trailing := !glued && j+1 < len(r) && strings.ContainsRune(trailingPunct, r[j+1])
				switch {
				case before && glued:
					unclosed = append(unclosed, straight...)
					straight = append(straight[:0], here)
				case len(straight) > 0:
					closing(&straight, i, inside)
				case after && (!before || trailing):
					// The end of a speech whose opening mark is missing.
					spoken[i] = inside
				default:
					straight = append(straight, here)
				}
			}
		}
	}
	for _, o := range slices.Concat(curly, angle, straight, unclosed) {
		length := 0
		for k := o.sentence; k+1 < n; k++ {
			length += utf8.RuneCountInString(sentences[k].Text) + 1
			if length > speechMax {
				break
			}
			held[k+1] = true
		}
	}
	for i, sentence := range sentences {
		ends[i] = spoken[i] && endsWithClosing(sentence.Text) && (i+1 == n || !held[i+1])
	}
	return held, ends
}

const trailingPunct = ".,;:!?)]}"

// gluedToNext reports whether the straight mark at j stands against what follows it, as an opening mark does:
// a word, a dash, a bracket, another kind of quotation mark, an ellipsis, or punctuation that is the whole of
// what is quoted, as in `"?"`.
func gluedToNext(r []rune, j int) bool {
	k := j + 1
	if k == len(r) || unicode.IsSpace(r[k]) || r[k] == '"' {
		return false
	}
	if r[k] == '…' || r[k] == '.' && k+1 < len(r) && r[k+1] == '.' {
		return true
	}
	for k < len(r) && strings.ContainsRune(trailingPunct, r[k]) {
		k++
	}
	return k < len(r) && !unicode.IsSpace(r[k])
}

// punctuationBefore reports whether end punctuation stands inside the closing mark at j, looking past other
// closing marks, as in `!""`.
func punctuationBefore(r []rune, j int) bool {
	for j--; j >= 0 && strings.ContainsRune(`"'’”»)`, r[j]); j-- {
	}
	return j >= 0 && strings.ContainsRune(".!?…~—–-", r[j])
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
	held, ends := speeches(sentences)
	var (
		breaks []int
		// length is that of the paragraph being built.
		length int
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
			case endsWithBreak(sentences[i-1]) || held[i]:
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

		tagged, closed = tag, ends[i]
		// A line with a dash has no closing mark: the Sentence is the speech.
		dashed = dash && (i+1 == len(sentences) || !held[i+1])
	}
	return breaks
}
