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
		clean, want := CleanMarked(s, marks)
		if clean != Clean(s) {
			t.Fatalf("%q: %q, Clean gives %q", s, clean, Clean(s))
		}
		if want == nil {
			want = []Mark{}
		}
		cases = append(cases, goldenCase{s, marks, clean, want})
	}
	got, err := json.MarshalIndent(cases, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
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
