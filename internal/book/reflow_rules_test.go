package book

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// reflowed cuts a text into Sentences as an import does and returns the paragraphs the rules make of it.
func reflowed(t *testing.T, raw string, marks ...Mark) []string {
	t.Helper()
	p, ok := buildParagraph(KindText, raw, "vi", marks...)
	if !ok {
		t.Fatalf("no paragraph from %q", raw)
	}
	var out []string
	start := 0
	for _, b := range append(reflowBreaks(p.Sentences), len(p.Sentences)) {
		out = append(out, Paragraph{Sentences: p.Sentences[start:b]}.Text())
		start = b
	}
	return out
}

// filler is narration of n Sentences, each 50 characters long with its space.
func filler(word string, n int) string {
	s := word + " " + strings.Repeat("a", 47-utf8.RuneCountInString(word)) + "."
	return strings.TrimSpace(strings.Repeat(s+" ", n))
}

// long puts a text after enough narration to make the paragraph long, and returns what comes after the narration.
func long(t *testing.T, raw string) []string {
	t.Helper()
	lead := filler("Trời", 12)
	got := reflowed(t, lead+" "+raw)
	all := strings.Join(got, " ")
	if all != lead+" "+raw {
		t.Fatalf("words changed: %q", all)
	}
	for i, p := range got {
		if at := strings.Index(p, strings.Fields(raw)[0]); at >= 0 {
			return append([]string{p[at:]}, got[i+1:]...)
		}
	}
	t.Fatalf("text not found in %q", got)
	return nil
}

func TestReflowRules(t *testing.T) {
	after := "Trời đã tối."
	tail := filler("Gió", 7)
	cases := []struct {
		name, text string
		want       []string
	}{
		{"straight speech, who speaks, then narration",
			`"Anh về rồi à?" Lan hỏi nhỏ. ` + after,
			[]string{`"Anh về rồi à?" Lan hỏi nhỏ.`, after}},
		{"curly speech in English",
			`“Are you home?” Lan asked. It was dark outside.`,
			[]string{`“Are you home?” Lan asked.`, `It was dark outside.`}},
		{"angle quotes",
			`«Anh về rồi à?» Lan hỏi nhỏ. ` + after,
			[]string{`«Anh về rồi à?» Lan hỏi nhỏ.`, after}},
		{"a speech of several Sentences stays whole",
			`"Đi đi. Đừng quay lại. Mau lên!" Hắn gắt. ` + after,
			[]string{`"Đi đi. Đừng quay lại. Mau lên!" Hắn gắt.`, after}},
		{"each speech starts a paragraph",
			`“Đi đi.” “Không.” “Sao lại không?”`,
			[]string{`“Đi đi.”`, `“Không.”`, `“Sao lại không?”`}},
		{"a long Sentence after a speech is not who speaks",
			`“Go.” ` + `And ` + strings.Repeat("then ", 22) + `he left. ` + after,
			[]string{`“Go.”`, `And ` + strings.Repeat("then ", 22) + `he left. ` + after}},
		{"a speech inside a Sentence does not start a paragraph",
			`Hắn bảo: "Đi đi. Mau lên." Rồi quay lưng. ` + after,
			[]string{`Hắn bảo: "Đi đi. Mau lên." Rồi quay lưng.`, after}},
		{"a quoted word inside a Sentence changes nothing",
			`Hắn gọi đó là "đạo" và cười. Không ai đáp. ` + after,
			[]string{`Hắn gọi đó là "đạo" và cười. Không ai đáp. ` + after}},
		{"dash dialogue",
			`- Anh về rồi à? Lan hỏi nhỏ. ` + after + ` – Vâng. — Muộn thế.`,
			[]string{`- Anh về rồi à? Lan hỏi nhỏ.`, after, `– Vâng.`, `— Muộn thế.`}},
		{"a dash without a space is not dialogue",
			`Gió -lạnh thổi. -5 độ ngoài kia.`,
			[]string{`Gió -lạnh thổi. -5 độ ngoài kia.`}},
		{"a speech longer than narration stays whole",
			`“` + tail + ` ` + tail + `” Hắn dứt lời. ` + after,
			[]string{`“` + tail + ` ` + tail + `” Hắn dứt lời.`, after}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Each case starts after a full paragraph of narration.
			got := long(t, c.text)
			if strings.HasPrefix(c.name, "a quoted word") {
				got = []string{strings.Join(got, " ")}
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestReflowNarrationByLength(t *testing.T) {
	// Twenty Sentences of 49 characters: a paragraph ends once it has 300.
	got := reflowed(t, filler("Trời", 20))
	for i, p := range got[:len(got)-1] {
		if n := utf8.RuneCountInString(p); n < narrationFull || n > narrationMax {
			t.Errorf("paragraph %d has %d characters", i, n)
		}
	}
	if len(got) != 3 {
		t.Fatalf("got %d paragraphs", len(got))
	}
	// A Sentence that would take a paragraph over 500 starts the next; a single longer one stays whole.
	big := "B" + strings.Repeat("b", 700) + "."
	got = reflowed(t, filler("Trời", 2)+" "+big+" "+filler("Gió", 2))
	want := []string{filler("Trời", 2), big, filler("Gió", 2)}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestReflowShortParagraphStays(t *testing.T) {
	// 600 characters exactly is not long.
	s := `"Đi." ` + strings.Repeat("a", 593) + "."
	if n := utf8.RuneCountInString(s); n != longParagraph {
		t.Fatalf("test text has %d characters", n)
	}
	if got := reflowed(t, s); len(got) != 1 {
		t.Fatalf("got %d paragraphs", len(got))
	}
	if got := reflowed(t, s+" B."); len(got) == 1 {
		t.Fatal("601 characters and more are long")
	}
}

func TestReflowMissingClosingMarkEnds(t *testing.T) {
	for _, mark := range []string{`"`, `“`, `«`} {
		got := reflowed(t, mark+filler("Trời", 60))
		if len(got) < 3 {
			t.Fatalf("%s holds everything back: %d paragraphs", mark, len(got))
		}
		if n := utf8.RuneCountInString(got[0]); n < speechMax-50 || n > speechMax+50 {
			t.Errorf("%s: the speech ended after %d characters", mark, n)
		}
		if n := utf8.RuneCountInString(got[1]); n > narrationMax {
			t.Errorf("%s: then %d characters", mark, n)
		}
	}
}

// A speech may open in the middle of a Sentence; that Sentence counts towards its limit too.
func TestReflowSpeechOpenedInsideASentence(t *testing.T) {
	lead := "Lan nói “" + strings.Repeat("rất dài ", 90) + "lắm. "
	got := reflowed(t, lead+filler("Trời", 60))
	if n := utf8.RuneCountInString(got[0]); n > speechMax+50 {
		t.Errorf("the speech ended after %d characters", n)
	}
}

func TestReflowNeverBreaksAfterALineBreak(t *testing.T) {
	lead := filler("Trời", 12)
	raw := lead + ` "Đi." "Không."`
	// The line breaks stand after the narration and after the first speech.
	first := utf8.RuneCountInString(lead)
	got := reflowed(t, raw, Mark{T: "br", S: first}, Mark{T: "br", S: first + 6})
	last := got[len(got)-1]
	if !strings.HasSuffix(last, `"Không."`) || !strings.Contains(last, `"Đi."`) || last == `"Không."` {
		t.Fatalf("a break was put after a line break: %q", got)
	}
}

// Random texts: nothing is lost or moved, and the breaks follow the rules.
func TestReflowProperties(t *testing.T) {
	pieces := []string{"Trời", "mưa", "he", "said", ".", ".", "!", "?", " ", " ", " ", `"`, "“", "”", "«", "»", "- ", "– ", "Đi", "A", ",", "…"}
	r := rand.New(rand.NewPCG(1, 2))
	for n := range 3000 {
		var b strings.Builder
		for b.Len() < 200+r.IntN(4000) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		p, ok := buildParagraph(KindText, b.String(), "vi")
		if !ok {
			continue
		}
		before := slices.Clone(p.Sentences)
		breaks := reflowBreaks(p.Sentences)
		if !slices.EqualFunc(before, p.Sentences, func(a, b Sentence) bool { return a.Text == b.Text }) {
			t.Fatalf("case %d: the Sentences changed", n)
		}
		if !slices.Equal(breaks, reflowBreaks(p.Sentences)) || !slices.IsSorted(breaks) || len(slices.Compact(slices.Clone(breaks))) != len(breaks) {
			t.Fatalf("case %d: breaks %v", n, breaks)
		}
		if utf8.RuneCountInString(p.Text()) <= longParagraph && len(breaks) > 0 {
			t.Fatalf("case %d: a short paragraph was reflowed", n)
		}
		for _, at := range breaks {
			if at <= 0 || at >= len(p.Sentences) {
				t.Fatalf("case %d: break at %d of %d", n, at, len(p.Sentences))
			}
		}
		// Without a quotation mark or a dash there is only the length.
		if !strings.ContainsAny(p.Text(), `"“«-–`) {
			start := 0
			for _, at := range append(breaks, len(p.Sentences)) {
				part := p.Sentences[start:at]
				if l := utf8.RuneCountInString(Paragraph{Sentences: part}.Text()); l > narrationMax && len(part) > 1 {
					t.Fatalf("case %d: narration paragraph of %d characters", n, l)
				}
				start = at
			}
		}
	}
}
