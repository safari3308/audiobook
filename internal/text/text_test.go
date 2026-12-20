package text

import (
	"reflect"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	cases := map[string]string{
		"  hello \n\t world  ":    "hello world",
		"a\u00a0b\u200bc\u00ad-d": "a bc-d",
		"Footnote[12] here[3]":    "Footnote here",
		"keep [abc] and [1234]":   "keep [abc] and [1234]",
		"tab\x00ctrl":             "tabctrl",
		"":                        "",
		"Vie\u0302\u0323t":        "Việt", // NFD to NFC
		"line one\r\nline two":    "line one line two",
		"\ufeffbom":               "bom",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectLanguage(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Thoát khỏi cái lồng ẩm thấp của lão Xiến Tóc, tôi lại tiếp tục cuộc hành trình về phương Nam.", "vi"},
		{"The quick brown fox jumps over the lazy dog. Café and naïve are French loanwords.", "en"},
		{"", "en"},
		{"1234 !!!", "en"},
		{"Nguyễn Văn Đức", "vi"},
	}
	for _, c := range cases {
		if got := DetectLanguage(c.in); got != c.want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDetectLanguageUsesOnlyTheSample(t *testing.T) {
	long := strings.Repeat("The quick brown fox. ", 2000) + strings.Repeat("Tiếng Việt đẹp lắm. ", 5000)
	if got := DetectLanguage(long); got != "en" {
		t.Fatalf("got %q, want en (only the first 20000 runes count)", got)
	}
}

func TestSplitSentences(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"simple", "Hello there. How are you? I am fine!", []string{"Hello there.", "How are you?", "I am fine!"}},
		{"vietnamese", "Tôi đi học. Trời mưa rất to! Bạn có đi không?", []string{"Tôi đi học.", "Trời mưa rất to!", "Bạn có đi không?"}},
		{"decimal", "Pi is 3.14 and e is 2.71. Next.", []string{"Pi is 3.14 and e is 2.71.", "Next."}},
		{"abbreviation", "Dr. Smith met Mr. Jones. They talked.", []string{"Dr. Smith met Mr. Jones.", "They talked."}},
		{"vietnamese abbreviation", "TS. Nguyễn Văn A phát biểu. Mọi người vỗ tay.", []string{"TS. Nguyễn Văn A phát biểu.", "Mọi người vỗ tay."}},
		{"initial", "J. R. Tolkien wrote it. It sold.", []string{"J. R. Tolkien wrote it.", "It sold."}},
		{"quotes", `"Go away." He left. 'Why?' she asked.`, []string{`"Go away."`, "He left.", `'Why?' she asked.`}},
		{"ellipsis", "Well... I think so. Maybe…", []string{"Well...", "I think so.", "Maybe…"}},
		{"lowercase continues", "He said no. and then left.", []string{"He said no. and then left."}},
		{"digit starts", "It ended. 3 years later it began.", []string{"It ended.", "3 years later it began."}},
		{"no terminator", "just words", []string{"just words"}},
		{"empty", "   ", nil},
		{"trailing spaces", "One. Two.  ", []string{"One.", "Two."}},
		{"no space after period", "see file.txt now. ok", []string{"see file.txt now. ok"}},
		{"dash dialogue", "Anh nói. — Em đi đâu?", []string{"Anh nói.", "— Em đi đâu?"}},
		{"pronoun I", "Maybe it was I. Nobody knows.", []string{"Maybe it was I.", "Nobody knows."}},
		{"plain no", "He said no. She left.", []string{"He said no.", "She left."}},
		{"combined punctuation", "Really?! Yes.", []string{"Really?!", "Yes."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := SplitSentences(c.in, "en"); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("SplitSentences(%q) = %#v, want %#v", c.in, got, c.want)
			}
		})
	}
}

func TestSentenceID(t *testing.T) {
	a := SentenceID("Hello  world.", 3)
	b := SentenceID("Hello world.", 3)
	if a != b {
		t.Fatalf("ids must ignore whitespace differences: %q vs %q", a, b)
	}
	if !strings.HasSuffix(a, "-3") || len(a) != len("deadbeef-3") {
		t.Fatalf("unexpected id %q", a)
	}
	if SentenceID("Hello world.", 4) == a || SentenceID("Other.", 3) == a {
		t.Fatal("different index or text must change the id")
	}
}
