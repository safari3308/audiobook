package text

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// pieces are what real book text is made of: decomposed Vietnamese, emoji, footnote marks, odd spaces.
var pieces = []string{
	"a", "b", "C", ".", "!", "?", " ", " ", " ", "  ", "\n", "\t", "\u00a0", "\u200b", "\u00ad",
	"e\u0302\u0301", "o\u031b\u0300", "đ", "ệ", "a\u0306\u0323", "👍", "👨\u200d👩\u200d👧", "[12]", "[", "1", "]",
	"<script>", "&", "\"", "’", "가", "\u1100\u1161", "\u3000", "\u0301",
}

func randomText(r *rand.Rand) string {
	var b strings.Builder
	for range r.IntN(30) {
		b.WriteString(pieces[r.IntN(len(pieces))])
	}
	return b.String()
}

func randomMarks(r *rand.Rand, s string) []Mark {
	n := len([]rune(s))
	var out []Mark
	for range r.IntN(5) {
		switch t := []string{MarkBold, MarkItalic, MarkBreak}[r.IntN(3)]; {
		case t == MarkBreak:
			out = append(out, Mark{T: t, S: r.IntN(n + 1)})
		case n > 0:
			from := r.IntN(n)
			out = append(out, Mark{T: t, S: from, E: from + 1 + r.IntN(n-from)})
		}
	}
	return out
}

// formatted lists the code points that a mark of one type covers, spaces left out, in the order of the text.
func formatted(s string, marks []Mark, t string) string {
	runes := []rune(s)
	var b []rune
	for _, m := range marks {
		if m.T == t && t != MarkBreak {
			for _, r := range runes[m.S:m.E] {
				if !unicode.IsSpace(r) {
					b = append(b, r)
				}
			}
		}
	}
	return string(b)
}

func TestCleanMarkedGivesTheTextOfClean(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 50_000 {
		s := randomText(r)
		marks := randomMarks(r, s)
		got, moved := CleanMarked(s, marks)
		if got != Clean(s) {
			t.Fatalf("CleanMarked(%q, %v) = %q, Clean = %q", s, marks, got, Clean(s))
		}
		if err := CheckMarks(got, moved); err != nil {
			t.Fatalf("%q %v -> %q %v: %v", s, marks, got, moved, err)
		}
		if again := Normalize(got, moved); !slices.Equal(again, moved) {
			t.Fatalf("not in normal form: %q %v -> %v", got, moved, again)
		}
	}
}

// A marked word keeps its format on its own letters, whatever Clean does to the text around it.
func TestCleanMarkedKeepsTheFormatOnTheRightLetters(t *testing.T) {
	words := []string{"tie\u0302\u0301ng", "Vie\u0323\u0302t", "👍🏽", "word", "đường", "o\u031b\u0300i", "n\u0303"}
	gaps := []string{" ", "  ", " [3] ", "\n", "\u00a0", " \u200b", "[12] ", " \u00ad "}
	r := rand.New(rand.NewPCG(3, 4))
	for range 20_000 {
		var s strings.Builder
		var marks []Mark
		var bold, italic []string
		at := 0
		write := func(part string) {
			s.WriteString(part)
			at += len([]rune(part))
		}
		if r.IntN(2) == 0 {
			write(gaps[r.IntN(len(gaps))])
		}
		for range 1 + r.IntN(6) {
			word := words[r.IntN(len(words))]
			from := at
			write(word)
			if r.IntN(3) == 0 {
				marks, bold = append(marks, Mark{T: MarkBold, S: from, E: at}), append(bold, norm.NFC.String(word))
			}
			if r.IntN(3) == 0 {
				marks, italic = append(marks, Mark{T: MarkItalic, S: from, E: at}), append(italic, norm.NFC.String(word))
			}
			if r.IntN(2) == 0 {
				write("[7]") // a footnote mark glued to the word goes, the word keeps its format
			}
			write(gaps[r.IntN(len(gaps))])
		}
		got, moved := CleanMarked(s.String(), marks)
		if a, b := formatted(got, moved, MarkBold), strings.Join(bold, ""); a != b {
			t.Fatalf("%q %v -> %q %v: bold %q, want %q", s.String(), marks, got, moved, a, b)
		}
		if a, b := formatted(got, moved, MarkItalic), strings.Join(italic, ""); a != b {
			t.Fatalf("%q %v -> %q %v: italic %q, want %q", s.String(), marks, got, moved, a, b)
		}
	}
}

func TestLineBreaksFollowTheirSpace(t *testing.T) {
	cases := []struct {
		in    string
		at    int
		want  string
		marks []Mark
	}{
		{"one two", 3, "one two", []Mark{{T: MarkBreak, S: 3}}},
		{"one \n two", 4, "one two", []Mark{{T: MarkBreak, S: 3}}},
		{"one[1] two", 6, "one two", []Mark{{T: MarkBreak, S: 3}}},
		{" one", 0, "one", nil},
		{"one ", 3, "one", nil},
		{"one", 1, "one", nil},
	}
	for _, c := range cases {
		got, marks := CleanMarked(c.in, []Mark{{T: MarkBreak, S: c.at}})
		if got != c.want || !slices.Equal(marks, c.marks) {
			t.Errorf("%q break at %d: %q %v, want %q %v", c.in, c.at, got, marks, c.want, c.marks)
		}
	}
}

func TestNormalForm(t *testing.T) {
	s := "ab cd ef"
	cases := []struct{ in, want []Mark }{
		{[]Mark{{T: "b", S: 0, E: 3}}, []Mark{{T: "b", S: 0, E: 2}}},
		{[]Mark{{T: "b", S: 3, E: 5}, {T: "b", S: 0, E: 2}}, []Mark{{T: "b", S: 0, E: 5}}},
		{[]Mark{{T: "b", S: 0, E: 1}, {T: "b", S: 1, E: 2}}, []Mark{{T: "b", S: 0, E: 2}}},
		{[]Mark{{T: "i", S: 2, E: 3}}, nil},
		{[]Mark{{T: "i", S: 0, E: 8}, {T: "b", S: 0, E: 8}}, []Mark{{T: "b", S: 0, E: 8}, {T: "i", S: 0, E: 8}}},
		{[]Mark{{T: "u", S: 0, E: 2}, {T: "b", S: -1, E: 2}, {T: "b", S: 2, E: 2}, {T: "b", S: 0, E: 9}, {T: "br", S: 9}, {T: "br", S: 8}, {T: "br", S: 1}}, nil},
	}
	for _, c := range cases {
		if got := Normalize(s, c.in); !slices.Equal(got, c.want) {
			t.Errorf("Normalize(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	for _, bad := range []Mark{{T: "u", S: 0, E: 1}, {T: "b", S: 0, E: 9}, {T: "b", S: 1, E: 1}, {T: "br", S: 9}, {T: "br", S: 1, E: 2}, {T: "i", S: -1, E: 1}} {
		if CheckMarks(s, []Mark{bad}) == nil {
			t.Errorf("CheckMarks accepted %v", bad)
		}
	}
	if got := NormalizeSentence(s, []Mark{{T: "br", S: 8}}); len(got) != 1 {
		t.Errorf("a Sentence may end in a line break, got %v", got)
	}
}

// Splitting into Sentences and joining them again gives the marks of the paragraph.
func TestSplitAndJoinMarks(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	words := []string{"Ab", "cd.", "Ef!", "tiếng", "👍.", "“Gh”?"}
	for range 20_000 {
		var parts []string
		for range 1 + r.IntN(12) {
			parts = append(parts, words[r.IntN(len(words))])
		}
		s := strings.Join(parts, " ")
		marks := Normalize(s, randomMarks(r, s))
		sentences := SplitSentences(s, "")
		split := SplitMarks(s, marks, sentences)
		for i := range split {
			if err := CheckMarks(sentences[i], split[i]); err != nil {
				t.Fatal(err)
			}
		}
		got, joined := JoinMarks(sentences, split)
		if got != s || !slices.Equal(joined, marks) {
			t.Fatalf("%q %v: joined %q %v", s, marks, got, joined)
		}
	}
}
