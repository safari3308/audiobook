package text

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Formatting is stored beside the plain text, never in it (ADR-0009). Positions count Unicode code points.
const (
	MarkBold   = "b"
	MarkItalic = "i"
	MarkBreak  = "br"
)

// Mark formats the text from S up to E. A line break has only S: the space at that place shows as a new line,
// or, when S is the length of a Sentence, the space after it.
type Mark struct {
	T string `json:"t"`
	S int    `json:"s"`
	E int    `json:"e,omitempty"`
}

// The formats of one code point.
const (
	flagBold uint8 = 1 << iota
	flagItalic
	flagBreak
)

var runFlags = []struct {
	t    string
	flag uint8
}{{MarkBold, flagBold}, {MarkItalic, flagItalic}}

// flagsOf spreads marks over the code points of a text of length n. The extra last place holds a line break after
// the text. Marks outside the text or of an unknown type are ignored.
func flagsOf(n int, marks []Mark) []uint8 {
	out := make([]uint8, n+1)
	for _, m := range marks {
		if m.T == MarkBreak {
			if m.S >= 0 && m.S <= n && m.E == 0 {
				out[m.S] |= flagBreak
			}
			continue
		}
		for _, r := range runFlags {
			if m.T == r.t && m.S >= 0 && m.S < m.E && m.E <= n {
				for i := m.S; i < m.E; i++ {
					out[i] |= r.flag
				}
			}
		}
	}
	return out
}

// marksOf is the one normal form of the formats of a text. Formatting never starts or ends on a space, and runs
// with only spaces between them are one run: a space shows no bold, and the space between two Sentences belongs
// to neither. endBreak allows a line break after the text.
func marksOf(runes []rune, flags []uint8, endBreak bool) []Mark {
	var out []Mark
	for _, kind := range runFlags {
		start, end := -1, -1
		onlySpaces := true
		closeRun := func() {
			if start >= 0 {
				out = append(out, Mark{T: kind.t, S: start, E: end})
				start = -1
			}
		}
		for i, r := range runes {
			switch {
			case r == ' ':
			case flags[i]&kind.flag == 0:
				onlySpaces = false
			default:
				if start >= 0 && !onlySpaces {
					closeRun()
				}
				if start < 0 {
					start = i
				}
				end, onlySpaces = i+1, true
			}
		}
		closeRun()
	}
	for i := range flags {
		if flags[i]&flagBreak != 0 && (i < len(runes) && runes[i] == ' ' || i == len(runes) && endBreak) {
			out = append(out, Mark{T: MarkBreak, S: i})
		}
	}
	slices.SortFunc(out, func(a, b Mark) int { return cmp.Or(cmp.Compare(a.S, b.S), cmp.Compare(a.T, b.T)) })
	return out
}

// Normalize puts the marks of a paragraph into the normal form.
func Normalize(s string, marks []Mark) []Mark {
	if len(marks) == 0 {
		return nil
	}
	runes := []rune(s)
	return marksOf(runes, flagsOf(len(runes), marks), false)
}

// NormalizeSentence is Normalize for a Sentence, which may end in a line break.
func NormalizeSentence(s string, marks []Mark) []Mark {
	if len(marks) == 0 {
		return nil
	}
	runes := []rune(s)
	return marksOf(runes, flagsOf(len(runes), marks), true)
}

// CheckMarks reports a mark that does not fit its text: the Studio API refuses those.
func CheckMarks(s string, marks []Mark) error {
	n := utf8.RuneCountInString(s)
	for _, m := range marks {
		switch {
		case m.T == MarkBreak && m.S >= 0 && m.S <= n && m.E == 0:
		case (m.T == MarkBold || m.T == MarkItalic) && m.S >= 0 && m.S < m.E && m.E <= n:
		default:
			return fmt.Errorf("a format %q from %d to %d does not fit its text", m.T, m.S, m.E)
		}
	}
	return nil
}

// flagged is a text with the formats of each of its code points.
type flagged struct {
	runes []rune
	flags []uint8
}

func (f *flagged) add(r rune, flags uint8) {
	f.runes = append(f.runes, r)
	f.flags = append(f.flags, flags)
}

// CleanMarked is Clean for a text with formatting: it gives the same text as Clean, and moves the marks along
// with the code points they format.
func CleanMarked(s string, marks []Mark) (string, []Mark) {
	if len(marks) == 0 {
		return Clean(s), nil
	}
	in := flagsOf(utf8.RuneCountInString(s), marks)

	// NFC, one segment at a time: what a segment composes to has the formats of all of it.
	var composed flagged
	at := 0
	for rest := s; rest != ""; {
		n := norm.NFC.NextBoundaryInString(rest, true)
		if n <= 0 {
			n = len(rest)
		}
		var flags uint8
		for range rest[:n] {
			flags |= in[at]
			at++
		}
		for _, r := range norm.NFC.String(rest[:n]) {
			composed.add(r, flags)
		}
		rest = rest[n:]
	}

	var mapped flagged
	for i, r := range composed.runes {
		if r = cleanRune(r); r >= 0 {
			mapped.add(r, composed.flags[i])
		}
	}

	// Footnote markers go with their formats.
	joined := string(mapped.runes)
	var unmarked flagged
	from, rune0 := 0, 0
	keep := func(to int) {
		for range joined[from:to] {
			unmarked.add(mapped.runes[rune0], mapped.flags[rune0])
			rune0++
		}
	}
	for _, loc := range footnoteMarker.FindAllStringIndex(joined, -1) {
		keep(loc[0])
		rune0 += utf8.RuneCountInString(joined[loc[0]:loc[1]])
		from = loc[1]
	}
	keep(len(joined))

	// A run of spaces becomes one, with the formats of all of it, so a line break in the run stays.
	var out flagged
	for i := 0; i < len(unmarked.runes); i++ {
		r, flags := unmarked.runes[i], unmarked.flags[i]
		if isRunSpace(r) {
			for i+1 < len(unmarked.runes) && isRunSpace(unmarked.runes[i+1]) {
				i++
				flags |= unmarked.flags[i]
			}
			r = ' '
		}
		out.add(r, flags)
	}

	start, end := 0, len(out.runes)
	for start < end && unicode.IsSpace(out.runes[start]) {
		start++
	}
	for end > start && unicode.IsSpace(out.runes[end-1]) {
		end--
	}
	runes := out.runes[start:end]
	flags := append(slices.Clone(out.flags[start:end]), 0)
	return string(runes), marksOf(runes, flags, false)
}

// SplitMarks hands the marks of a paragraph to its Sentences, which are its text in order without the spaces
// between them.
func SplitMarks(paragraph string, marks []Mark, sentences []string) [][]Mark {
	out := make([][]Mark, len(sentences))
	if len(marks) == 0 {
		return out
	}
	runes := []rune(paragraph)
	flags := flagsOf(len(runes), marks)
	at := 0
	for i, sentence := range sentences {
		for at < len(runes) && unicode.IsSpace(runes[at]) {
			at++
		}
		end := min(at+utf8.RuneCountInString(sentence), len(runes))
		out[i] = marksOf(runes[at:end], flags[at:end+1], true)
		at = end
	}
	return out
}

// JoinMarks is the text and the marks of a paragraph from those of its Sentences.
func JoinMarks(sentences []string, marks [][]Mark) (string, []Mark) {
	joined := strings.Join(sentences, " ")
	if !slices.ContainsFunc(marks, func(m []Mark) bool { return len(m) > 0 }) {
		return joined, nil
	}
	var all []Mark
	at := 0
	for i, sentence := range sentences {
		n := utf8.RuneCountInString(sentence)
		for _, m := range NormalizeSentence(sentence, marks[i]) {
			m.S += at
			if m.T != MarkBreak {
				m.E += at
			}
			all = append(all, m)
		}
		at += n + 1
	}
	return joined, Normalize(joined, all)
}

// CutMarks are the marks of the code points of s from one position up to another.
func CutMarks(s string, marks []Mark, from, to int) []Mark {
	if len(marks) == 0 {
		return nil
	}
	runes := []rune(s)
	flags := flagsOf(len(runes), marks)
	return marksOf(runes[from:to], flags[from:to+1], true)
}
