package narrate

import (
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/text"
)

// Adding and removing formats, in every combination, leaves narrated audio valid and asks the TTS service for
// nothing.
func TestFormattingLeavesTheAudioValid(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	calls := syn.calls.Load()
	cid := bk.Chapters[0].ID
	_, before, err := store.Chapter(bk.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	chunks := ChunkChapter(before.Paragraphs)

	for combination := range 1 << 6 {
		cur, err := store.Open(bk.ID, cid)
		if err != nil {
			t.Fatal(err)
		}
		has := func(bit int) bool { return combination&(1<<bit) != 0 }
		body := []book.RawParagraph{{Kind: book.KindText, Text: "Tôi đi học. Trời mưa."}, {Kind: book.KindText, Text: "Hết."}}
		if has(0) {
			body[0].Marks = append(body[0].Marks, book.Mark{T: text.MarkBold, S: 0, E: 15})
		}
		if has(1) {
			body[0].Marks = append(body[0].Marks, book.Mark{T: text.MarkItalic, S: 4, E: 21})
		}
		if has(2) {
			body[0].Marks = append(body[0].Marks, book.Mark{T: text.MarkBreak, S: 11})
		}
		if has(3) {
			body[0].Kind = book.KindQuote
		}
		if has(4) {
			body = []book.RawParagraph{body[0], {Kind: book.KindBreak}, body[1]}
		}
		if has(5) {
			body = append([]book.RawParagraph{{Kind: book.KindBreak}}, append(body, book.RawParagraph{Kind: book.KindBreak})...)
		}
		body = append([]book.RawParagraph{{Kind: book.KindHeading, Text: "Chương một"}}, body...)
		saved, err := store.SaveText(bk.ID, cid, book.TextSave{Base: cur.Version, Title: cur.Title, Formatted: true, Paragraphs: body})
		if err != nil {
			t.Fatal(err)
		}
		status, err := m.Chapters(bk.ID)
		if err != nil || status[0].State != StateReady {
			t.Fatalf("combination %06b: %+v %v", combination, status, err)
		}
		now := ChunkChapter(saved.Paragraphs)
		if len(now) != len(chunks) {
			t.Fatalf("combination %06b: %d chunks, want %d", combination, len(now), len(chunks))
		}
		for i := range now {
			if now[i].Text != chunks[i].Text || PauseAfter(now[i]) != PauseAfter(chunks[i]) {
				t.Fatalf("combination %06b: chunk %d is %+v, want %+v", combination, i, now[i], chunks[i])
			}
		}
	}
	// No job was started and nothing was synthesized: the passages are those of before, checked above.
	if job := m.Job(bk.ID); job.State != JobDone || job.ChunksTotal != 4 {
		t.Fatalf("job = %+v", job)
	}
	if got := syn.calls.Load(); got != calls {
		t.Fatalf("formatting caused %d TTS requests", got-calls)
	}
}

// A record written before there were scene breaks still matches the same text with them.
func TestTextHashLeavesOutSceneBreaks(t *testing.T) {
	plain := []book.Paragraph{para(book.KindText, "A."), para(book.KindText, "B.")}
	with := []book.Paragraph{plain[0], {Kind: book.KindBreak, Sentences: []book.Sentence{}}, plain[1]}
	if TextHash(with) != TextHash(plain) {
		t.Fatal("a scene break changed the hash")
	}
}
