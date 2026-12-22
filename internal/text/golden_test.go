package text

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

type goldenCase struct {
	Text  string `json:"text"`
	Marks []Mark `json:"marks"`
	Clean string `json:"clean"`
	Want  []Mark `json:"want"`
}

type goldenSentence struct {
	Text  string `json:"text"`
	Marks []Mark `json:"marks"`
}

type goldenJoin struct {
	Sentences []goldenSentence `json:"sentences"`
	Text      string           `json:"text"`
	Want      []Mark           `json:"want"`
}

type golden struct {
	Clean []goldenCase `json:"clean"`
	Join  []goldenJoin `json:"join"`
}

// lines writes one case per line, which keeps the file short and its changes readable.
func lines[T any](t *testing.T, cases []T) string {
	t.Helper()
	out := make([]string, len(cases))
	for i, c := range cases {
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(data)
	}
	return "[\n" + strings.Join(out, ",\n") + "\n]"
}

// The page has its own copy of these rules (web/src/lib/marks.ts). Both read marks.golden.json beside it: this test
// keeps it true to the Go code. Run with UPDATE_GOLDEN=1 to write it anew.
func TestGoldenCases(t *testing.T) {
	words := []string{"a", "Tie\u0302\u0301ng", "việt", "👍", "👨‍👩‍👧", "[12]", "[x]", "한\u1100\u1161", "e\u0301", "\u00ad", "\u200b", "."}
	gaps := []string{" ", "  ", "\u00a0", "", " ", " \u2009 ", "\n"}
	r := rand.New(rand.NewPCG(21, 23))
	var cases []goldenCase
	for range 300 {
		var b strings.Builder
		for range r.IntN(9) {
			b.WriteString(gaps[r.IntN(len(gaps))] + words[r.IntN(len(words))])
		}
		if r.IntN(4) == 0 {
			b.WriteString(" ")
		}
		s := b.String()
		n := len([]rune(s))
		marks := []Mark{}
		for range r.IntN(5) {
			if n == 0 {
				break
			}
			from := r.IntN(n)
			switch r.IntN(3) {
			case 0:
				marks = append(marks, Mark{T: MarkBreak, S: from})
			default:
				marks = append(marks, Mark{T: []string{MarkBold, MarkItalic}[r.IntN(2)], S: from, E: from + 1 + r.IntN(n-from)})
			}
		}
		// Marks that do not fit: outside the text, empty, of an unknown type, a line break on a letter or with an end.
		if r.IntN(3) == 0 {
			bad := []Mark{{T: MarkBold, S: -1, E: 2}, {T: MarkItalic, S: 1, E: n + 3}, {T: MarkBold, S: 2, E: 2}, {T: "u", S: 0, E: 1}, {T: MarkBreak, S: n + 2}, {T: MarkBreak, S: -1}, {T: MarkBreak, S: 1}, {T: MarkBreak, S: 0, E: 1}}
			marks = append(marks, bad[r.IntN(len(bad))], bad[r.IntN(len(bad))])
		}
		clean, want := CleanMarked(s, marks)
		if clean != Clean(s) {
			t.Fatalf("%q: %q, Clean gives %q", s, clean, Clean(s))
		}
		if want == nil {
			want = []Mark{}
		}
		cases = append(cases, goldenCase{s, marks, clean, want})
	}
	// The Sentences of a paragraph, with marks that fit them or not, joined as JoinMarks does.
	var joins []goldenJoin
	sentences := []string{"Một.", "👍 hai!", "abc def.", ""}
	for range 200 {
		var j goldenJoin
		var texts []string
		var marks [][]Mark
		for range 1 + r.IntN(3) {
			s := sentences[r.IntN(len(sentences))]
			n := len([]rune(s))
			var own []Mark
			for range r.IntN(4) {
				switch r.IntN(3) {
				case 0:
					own = append(own, Mark{T: MarkBreak, S: r.IntN(n+4) - 1})
				default:
					own = append(own, Mark{T: []string{MarkBold, MarkItalic, "u"}[r.IntN(3)], S: r.IntN(n+4) - 1, E: r.IntN(n + 6)})
				}
			}
			texts, marks = append(texts, s), append(marks, own)
			j.Sentences = append(j.Sentences, goldenSentence{s, own})
		}
		j.Text, j.Want = JoinMarks(texts, marks)
		if j.Want == nil {
			j.Want = []Mark{}
		}
		joins = append(joins, j)
	}
	got := []byte("{\n\"clean\": " + lines(t, cases) + ",\n\"join\": " + lines(t, joins) + "\n}\n")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile("../../web/src/lib/marks.golden.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("../../web/src/lib/marks.golden.json")
	if err != nil || string(want) != string(got) {
		t.Fatalf("../../web/src/lib/marks.golden.json is not what the code gives (%v)", err)
	}
}
