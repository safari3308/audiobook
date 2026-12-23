package book

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// The property test of spec 021. It writes random paragraphs of which it knows what every Sentence is, and
// checks the breaks against that knowledge and the rules as the spec states them, never against the code that
// makes them.

// The lengths of the spec, written here again so that a changed constant is noticed.
const (
	specLong, specFull, specMost, specTag, specSpeech = 600, 300, 500, 100, 1500
)

type unitKind int

const (
	narration    unitKind = iota // plain narration, or who speaks when it follows a speech
	speechStart                  // the first Sentence of a quoted speech
	speechRest                   // a further Sentence of it
	dashLine                     // a line of dialogue with a dash
	speechInside                 // narration in which a speech opens
	quotedStart                  // narration that begins and ends with quoted words
)

type unit struct {
	text string
	kind unitKind
	// ends is set on the Sentence that ends a speech.
	ends bool
	// open is set on a speech whose closing mark is missing.
	open bool
	// closes is set on the Sentence to which the splitter gave the closing mark of the speech before.
	closes bool
}

// sentenceOf is one Sentence of the length asked, give or take a word.
func sentenceOf(r *rand.Rand, length int) string {
	words := []string{"trời", "mưa", "gió", "he", "said", "đi", "xa", "lâu"}
	s := []string{"Trời", "Gió", "He"}[r.IntN(3)]
	for utf8.RuneCountInString(s) < length-1 {
		s += " " + words[r.IntN(len(words))]
	}
	return s + "."
}

func anyLength(r *rand.Rand) int {
	return []int{8, 40, 60, 95, 140, 260, 620}[r.IntN(7)]
}

// How a speech may begin after its mark. A dash, an ellipsis or a bracket must not make the mark look closing.
var speechLeads = []string{"", "", "", "...", "…", "—", "(", "'"}

var speechMarks = [][2]string{{`"`, `"`}, {`“`, `”`}, {`«`, `»`}}

// randomDialogue writes a speech, a line with a dash, or narration that holds quotation marks.
func randomDialogue(r *rand.Rand) []unit {
	mark := speechMarks[r.IntN(3)]
	lead := speechLeads[r.IntN(len(speechLeads))]
	switch r.IntN(6) {
	case 0:
		return []unit{{text: "- " + sentenceOf(r, anyLength(r)/2+10), kind: dashLine, ends: true}}
	case 1:
		// Quoted words, with the full stop outside the mark.
		word := func() string { return mark[0] + "Gió" + mark[1] }
		if r.IntN(2) == 0 {
			return []unit{{text: "Người ta gọi hắn là " + word() + "."}}
		}
		return []unit{{text: word() + " không phải " + word() + ".", kind: quotedStart}}
	}
	var units []unit
	count := []int{1, 2, 3, 40}[r.IntN(4)]
	inside := r.IntN(4) == 0
	for i := range count {
		u := unit{text: sentenceOf(r, anyLength(r)/2+10), kind: speechRest}
		if i == 0 {
			if inside {
				u.kind, u.text = speechInside, "Hắn nói: "+mark[0]+lead+u.text
			} else {
				u.kind, u.text = speechStart, mark[0]+lead+u.text
			}
		}
		if i == count-1 {
			u.ends, u.text = true, u.text+mark[1]
		}
		units = append(units, u)
	}
	// The closing mark of a speech may be left at the start of the next Sentence.
	if last := &units[len(units)-1]; mark[1] == `"` && r.IntN(5) == 0 {
		last.ends, last.text = false, strings.TrimSuffix(last.text, `"`)
		units = append(units, unit{text: `" ` + sentenceOf(r, 30), kind: speechRest, closes: true})
	}
	return units
}

// randomUnits writes one paragraph. narrationOnly leaves dialogue out; missing lets one speech lack its mark.
func randomUnits(r *rand.Rand, narrationOnly, missing bool) []unit {
	var units []unit
	write := func(n int) {
		for ; n > 0; n-- {
			if narrationOnly || r.IntN(2) == 0 {
				units = append(units, unit{text: sentenceOf(r, anyLength(r))})
			} else {
				units = append(units, randomDialogue(r)...)
			}
		}
	}
	write(r.IntN(30) + 1)
	if missing {
		// A speech loses its closing mark. Narration and further dialogue follow it.
		mark := speechMarks[r.IntN(3)][0]
		units = append(units, unit{text: mark + speechLeads[r.IntN(len(speechLeads))] + sentenceOf(r, 60), kind: speechStart, open: true})
		if r.IntN(2) == 0 {
			for range r.IntN(60) {
				units = append(units, unit{text: sentenceOf(r, 50)})
			}
		}
		write(r.IntN(20))
	}
	return units
}

// randomMarks gives a text bold, italic and line breaks. A line break stands at the end of a Sentence or on the
// space inside it.
func randomMarks(r *rand.Rand, units []unit) (raw string, marks []Mark) {
	at := 0
	for i, u := range units {
		if i > 0 {
			raw += " "
			at++
		}
		n := utf8.RuneCountInString(u.text)
		if r.IntN(5) == 0 {
			marks = append(marks, Mark{T: []string{"b", "i"}[r.IntN(2)], S: at, E: at + 3})
		}
		if r.IntN(12) == 0 {
			marks = append(marks, Mark{T: "br", S: at + n})
		}
		raw += u.text
		at += n
	}
	return raw, marks
}

func TestReflowProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	// How often each rule was put to the test.
	seen := map[string]int{}
	for n := range 4000 {
		onlyNarration, missing := n%4 == 0, n%4 == 1
		var c ChapterContent
		var written [][]unit
		for range r.IntN(4) + 1 {
			units := randomUnits(r, onlyNarration, missing)
			raw, marks := randomMarks(r, units)
			p, ok := buildParagraph(KindText, raw, "vi", marks...)
			if !ok || len(p.Sentences) != len(units) {
				t.Fatalf("case %d: %d Sentences were split into %d", n, len(units), len(p.Sentences))
			}
			for i, u := range units {
				if p.Sentences[i].Text != u.text {
					t.Fatalf("case %d: Sentence %q, wrote %q", n, p.Sentences[i].Text, u.text)
				}
			}
			c.Paragraphs = append(c.Paragraphs, p)
			written = append(written, units)
		}

		all, _ := reflowsIn(c)
		paras, err := withBreaks(c.Paragraphs, all)
		if err != nil {
			t.Fatalf("case %d: %v", n, err)
		}
		// Sentences and formatting are identical and in the same order, and every old break is still there.
		if !sameSentences(flat(c), flat(ChapterContent{Paragraphs: paras})) {
			t.Fatalf("case %d: the Sentences changed", n)
		}
		starts := func(ps []Paragraph) (at []int) {
			total := 0
			for _, p := range ps {
				at = append(at, total)
				total += len(p.Sentences)
			}
			return at
		}
		for _, old := range starts(c.Paragraphs) {
			if !slices.Contains(starts(paras), old) {
				t.Fatalf("case %d: the paragraph break at %d is gone", n, old)
			}
		}
		for _, units := range written {
			after := false
			for _, u := range units {
				if u.kind == speechInside {
					seen["speech inside a Sentence"]++
				}
				if u.kind == quotedStart {
					seen["quoted words"]++
				}
				if u.closes {
					seen["closing mark moved"]++
				}
				if after && u.kind == speechStart && slices.ContainsFunc(speechLeads[3:], func(l string) bool { return strings.HasPrefix(u.text[1:], l) }) {
					seen["speech after a missing mark"]++
				}
				after = after || u.open
			}
		}
		if len(c.Paragraphs) > 1 {
			seen["old breaks"]++
		}

		for pi, p := range c.Paragraphs {
			checkRules(t, n, written[pi], p.Sentences, reflowBreaks(p.Sentences), seen)
		}
	}
	for _, rule := range []string{
		"old breaks", "short paragraph", "line break", "rule 1 quote", "rule 1 dash", "rule 2", "rule 2 over 1500",
		"rule 2 missing", "rule 2 missing ends", "speech inside a Sentence", "quoted words", "closing mark moved",
		"speech after a missing mark", "rule 3 tag", "rule 3 after the tag", "rule 4 max", "rule 4 full",
	} {
		if seen[rule] < 200 {
			t.Errorf("%s was tested %d times only", rule, seen[rule])
		}
	}
}

func checkRules(t *testing.T, n int, units []unit, sentences []Sentence, breaks []int, seen map[string]int) {
	t.Helper()
	size := func(from, to int) int { // characters of the Sentences from..to-1 as one paragraph
		total := to - from - 1
		for _, s := range sentences[from:to] {
			total += utf8.RuneCountInString(s.Text)
		}
		return total
	}
	if size(0, len(sentences)) <= specLong {
		seen["short paragraph"]++
		if len(breaks) > 0 {
			t.Fatalf("case %d: a short paragraph was reflowed", n)
		}
		return
	}
	brk := func(i int) bool { return slices.Contains(breaks, i) }
	if !slices.IsSorted(breaks) || len(breaks) > 0 && (breaks[0] < 1 || breaks[len(breaks)-1] >= len(sentences)) {
		t.Fatalf("case %d: breaks %v", n, breaks)
	}
	// held are the places inside a speech, as written; free the places where no other rule speaks.
	held := make([]bool, len(units))
	inSpeech, openAt := false, -1
	for i, u := range units {
		if inSpeech {
			held[i] = true
		}
		if openAt >= 0 && i > openAt {
			// Within 1,500 characters of a mark that is never closed nothing is broken; later it is.
			if size(openAt, i) < specSpeech {
				held[i] = true
			}
		}
		switch {
		case u.open:
			openAt = i
		case (u.kind == speechStart || u.kind == speechInside) && !u.ends:
			inSpeech = true
		case u.ends || u.closes:
			inSpeech = false
		}
	}
	isTag := func(i int) bool {
		return i > 0 && (units[i].kind == narration || units[i].kind == speechInside) && units[i-1].ends && !held[i] && utf8.RuneCountInString(units[i].text) <= specTag
	}
	last := 0 // where the paragraph being made started
	for i := 1; i < len(units); i++ {
		u := units[i]
		br := slices.ContainsFunc(sentences[i-1].Marks, func(m Mark) bool { return m.T == "br" && m.S == utf8.RuneCountInString(sentences[i-1].Text) })
		must := func(rule string, want bool) {
			seen[rule]++
			if brk(i) != want {
				t.Fatalf("case %d, %s: a break before Sentence %d is %v\n%v\n%q", n, rule, i, brk(i), breaks, Paragraph{Sentences: sentences}.Text())
			}
		}
		switch {
		case br:
			must("line break", false)
		case held[i]:
			switch {
			case openAt >= 0 && i > openAt:
				must("rule 2 missing", false)
			default:
				from := i
				for held[from] {
					from--
				}
				if size(from, i+1) > specSpeech {
					must("rule 2 over 1500", false)
				} else {
					must("rule 2", false)
				}
			}
		case isTag(i):
			must("rule 3 tag", false)
		case u.kind == speechStart || u.kind == quotedStart || u.closes:
			must("rule 1 quote", true)
		case u.kind == dashLine:
			must("rule 1 dash", true)
		case units[i-1].ends || isTag(i-1):
			// After a speech and who spoke it a new paragraph starts.
			must("rule 3 after the tag", true)
		default:
			switch {
			case size(last, i) >= specFull:
				must("rule 4 full", true)
			case size(last, i+1) > specMost:
				must("rule 4 max", true)
			default:
				must("rule 4 short", false)
			}
		}
		if openAt >= 0 && i > openAt && !held[i] {
			seen["rule 2 missing ends"]++
		}
		if brk(i) {
			last = i
		}
	}
}
