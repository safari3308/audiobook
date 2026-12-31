package book

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTextHashAndChapterStats(t *testing.T) {
	a := []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "x-0", Text: "Hello."}, {ID: "y-1", Text: "World!"}}}}
	b := []Paragraph{
		{Kind: KindText, Sentences: []Sentence{{ID: "x-0", Text: "Hello."}}},
		{Kind: KindText, Sentences: []Sentence{{ID: "y-1", Text: "World!"}}},
	}
	withBreak := []Paragraph{
		{Kind: KindText, Sentences: []Sentence{{ID: "x-0", Text: "Hello."}}},
		{Kind: KindBreak, Sentences: []Sentence{}},
		{Kind: KindText, Sentences: []Sentence{{ID: "y-1", Text: "World!"}}},
	}

	if TextHash(a) == TextHash(b) {
		t.Fatal("paragraph boundaries must change TextHash")
	}
	if TextHash(withBreak) != TextHash(b) {
		t.Fatal("scene breaks must not change TextHash")
	}

	longPara := Paragraph{
		Kind: KindText,
		Sentences: []Sentence{
			{ID: "l-0", Text: strings.Repeat("word ", 80) + "end."},
			{ID: "l-1", Text: strings.Repeat("more ", 80) + "done."},
		},
	}
	st := computeChapterStats("", []Paragraph{longPara, {Kind: KindBreak}})
	if st.paragraphs != 2 || st.characters != len(longPara.Sentences[0].Text)+len(longPara.Sentences[1].Text) || st.long != 1 {
		t.Fatalf("unexpected stats: %+v", st)
	}
	if st.textHash != TextHash([]Paragraph{longPara, {Kind: KindBreak}}) {
		t.Fatalf("textHash mismatch")
	}

	intro := computeChapterStats(KindIntroduction, []Paragraph{longPara})
	if intro.long != 0 {
		t.Fatalf("introduction must have 0 long paragraphs, got %d", intro.long)
	}
}

func TestMarshalChapter(t *testing.T) {
	c := ChapterContent{
		ID:         "0123456789ab",
		Paragraphs: []Paragraph{{Kind: KindText, Sentences: []Sentence{{ID: "s-0", Text: "Hi."}}}},
	}
	data, err := MarshalChapter(c)
	if err != nil {
		t.Fatalf("MarshalChapter: %v", err)
	}
	want, _ := json.MarshalIndent(c, "", "  ")
	if string(data) != string(want) {
		t.Fatalf("got %s, want %s", data, want)
	}
}
