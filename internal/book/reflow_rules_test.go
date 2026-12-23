package book

import (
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
		// The end punctuation stands after the mark: these are words, not a speech.
		{"a quoted word at the end of a Sentence is narration",
			`Người ta gọi hắn là "kẻ điên". Hắn chẳng để tâm. ` + after,
			[]string{`Người ta gọi hắn là "kẻ điên". Hắn chẳng để tâm. ` + after}},
		{"a quoted word at the end, curly and angle",
			`Người ta gọi hắn là “kẻ điên”! Hắn là «ma đầu»? ` + after,
			[]string{`Người ta gọi hắn là “kẻ điên”! Hắn là «ma đầu»? ` + after}},
		{"a speech opened inside a Sentence ends as a speech",
			`Hắn bảo: “Đi đi!” Lan nhớ. ` + after,
			[]string{`Hắn bảo: “Đi đi!” Lan nhớ.`, after}},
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

// A speech with its closing mark stays whole, however long it is, and so does who spoke it.
func TestReflowClosedSpeechStaysWhole(t *testing.T) {
	inner := filler("Gió", 36)
	for _, m := range [][2]string{{`"`, `"`}, {`“`, `”`}, {`«`, `»`}} {
		speech := m[0] + inner + ` ` + inner + m[1] + ` Hắn dứt lời.`
		if utf8.RuneCountInString(speech) <= 2*speechMax {
			t.Fatal("the speech is not long enough")
		}
		got := long(t, speech+` Trời đã tối.`)
		if !slices.Equal(got, []string{speech, `Trời đã tối.`}) {
			t.Errorf("%s: %d paragraphs, the first of %d characters", m[0], len(got), utf8.RuneCountInString(got[0]))
		}
	}
}

// Nested marks pair from the inside out; the outer speech stays whole.
func TestReflowNestedSpeech(t *testing.T) {
	speech := `“Nó nói «đi đi. Mau lên.» rồi khóc. ` + filler("Gió", 8) + `” Hắn dứt lời.`
	got := long(t, speech+` Trời đã tối.`)
	if !slices.Equal(got, []string{speech, `Trời đã tối.`}) {
		t.Fatalf("got %q", got)
	}
}

// A straight mark before a dash, an ellipsis, a bracket or another mark opens a speech. After a speech whose
// closing mark is missing it must not be read as the end of that one, which would hold back every break between.
func TestReflowStraightMarkOpensBeforePunctuation(t *testing.T) {
	long := filler("Trời", 40)
	for _, open := range []string{`"...`, `"…`, `"—`, `"(`, `"'`, `"“`, `"... `, `"?" "`} {
		got := reflowed(t, `"Tôi định nói là... `+long+` `+open+`Gió thôi. Gió đi."`)
		last := got[len(got)-1]
		if !strings.HasPrefix(last, strings.TrimSpace(open)) && !strings.HasPrefix(last, `"Gió`) {
			t.Errorf("%s: the speech does not start a paragraph: %q", open, last)
		}
		if !strings.HasSuffix(last, `Gió đi."`) || !strings.Contains(last, "Gió thôi.") {
			t.Errorf("%s: the speech was cut: %q", open, last)
		}
		if n := utf8.RuneCountInString(got[0]); n > speechMax+50 {
			t.Errorf("%s: the missing mark held %d characters", open, n)
		}
	}
}

// Punctuation that closes off a Sentence after its mark does not open a speech.
func TestReflowStrayClosingMarkHoldsNothing(t *testing.T) {
	for _, stray := range []string{`".`, `",`} {
		got := reflowed(t, stray+` `+filler("Trời", 30))
		if n := utf8.RuneCountInString(got[0]); n > narrationMax {
			t.Errorf("%s: %d characters were held together", stray, n)
		}
	}
}

// A closing mark written twice still ends the speech: who speaks stays, and a paragraph follows.
func TestReflowDoubledClosingMarkStillEndsTheSpeech(t *testing.T) {
	got := reflowed(t, filler("Trời", 12)+` "Đi đi!"" Hắn hét. `+filler("Gió", 3))
	if !slices.ContainsFunc(got, func(p string) bool { return strings.HasSuffix(p, `"Đi đi!"" Hắn hét.`) }) {
		t.Errorf("no break after who speaks: %q", got)
	}
}

// Of two straight marks side by side, the first closes the speech before and the second opens the next.
func TestReflowDoubledStraightMarkClosesFirst(t *testing.T) {
	got := reflowed(t, `"Đi đi. ""Gì?" `+filler("Trời", 30))
	if n := utf8.RuneCountInString(got[0]); n > narrationMax {
		t.Errorf("%d characters were held together", n)
	}
}

// The last closing mark of a Sentence says whether it ends a speech: quoted words after quoted words do not.
func TestReflowQuotedWordsDoNotMakeATag(t *testing.T) {
	got := reflowed(t, filler("Trời", 12)+` "Đạo" không phải "ma". Hắn đi. `+filler("Gió", 3))
	if p := got[len(got)-1]; !strings.Contains(p, `"ma". Hắn đi. Gió`) {
		t.Errorf("a break followed the quoted words: %q", got)
	}
}
