package narrate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func longParagraph(t *testing.T, store *book.Store, bk book.Manifest) []book.ReflowChoice {
	t.Helper()
	cid := bk.Chapters[0].ID
	c, err := store.Open(bk.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(strings.Repeat("“Xong chưa?” Lan hỏi nhỏ. Trời bên ngoài đã tối hẳn từ lâu rồi. ", 12))
	if _, err := store.SaveText(bk.ID, cid, book.TextSave{Base: c.Version, Title: c.Title, Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: text}}}); err != nil {
		t.Fatal(err)
	}
	found, err := store.PreviewReflow(context.Background(), bk.ID, []string{cid})
	if err != nil || len(found) != 1 {
		t.Fatalf("preview = %+v %v", found, err)
	}
	return []book.ReflowChoice{{Chapter: cid, Version: found[0].Version, Breaks: found[0].Breaks}}
}

// A Reflow makes the audio Outdated, Undo makes it valid again, unless the Chapter was narrated anew.
func TestReflowAndItsUndoOnAudio(t *testing.T) {
	store, bk := newBook(t)
	choice := longParagraph(t, store, bk)
	cid := choice[0].Chapter
	m := NewManager(store, &fakeSynth{}, &fakeEncoder{})
	narrated := func() {
		t.Helper()
		if err := m.Start(bk.ID, []string{cid}); err != nil {
			t.Fatal(err)
		}
		waitDone(t, m, bk.ID)
	}
	state := func() string {
		t.Helper()
		all, err := m.Chapters(bk.ID)
		if err != nil {
			t.Fatal(err)
		}
		return all[0].State
	}
	narrated()
	if _, err := store.Reflow(bk.ID, choice); err != nil || state() != StateStale {
		t.Fatalf("after the Reflow: %s %v", state(), err)
	}
	if restored, _, err := store.UndoReflow(bk.ID); err != nil || restored != 1 || state() != StateReady {
		t.Fatalf("after Undo: %s %v", state(), err)
	}

	choice = longParagraph(t, store, bk)
	if _, err := store.Reflow(bk.ID, choice); err != nil {
		t.Fatal(err)
	}
	narrated()
	restored, skipped, err := store.UndoReflow(bk.ID)
	if err != nil || restored != 0 || skipped != 1 || state() != StateReady {
		t.Fatalf("narrated anew: %d %d %s %v", restored, skipped, state(), err)
	}
}

// Every break is a pause in the narration that follows.
func TestReflowAddsAPauseAtEveryBreak(t *testing.T) {
	store, bk := newBook(t)
	choice := longParagraph(t, store, bk)
	if _, err := store.Reflow(bk.ID, choice); err != nil {
		t.Fatal(err)
	}
	c, err := store.ChapterContent(bk.ID, choice[0].Chapter)
	if err != nil {
		t.Fatal(err)
	}
	var ends []int
	for _, chunk := range ChunkChapter(c.Paragraphs) {
		if chunk.ParagraphEnd {
			ends = append(ends, chunk.Sentences[len(chunk.Sentences)-1])
		}
	}
	if len(choice[0].Breaks) == 0 {
		t.Fatal("no breaks")
	}
	for _, at := range choice[0].Breaks {
		if !slices.Contains(ends, at-1) {
			t.Fatalf("no pause before Sentence %d: %v", at, ends)
		}
	}
}

// While a change runs no job starts, and while a job runs no change does.
func TestWhileIdle(t *testing.T) {
	store, bk := newBook(t)
	syn := &fakeSynth{gate: make(chan struct{})}
	m := NewManager(store, syn, &fakeEncoder{})
	started := make(chan error, 1)
	ran := false
	if err := m.WhileIdle(bk.ID, func() error {
		ran = true
		go func() { started <- m.Start(bk.ID, nil) }()
		select {
		case <-started:
			return errors.New("a job started during the change")
		default:
		}
		if m.mu.TryLock() {
			m.mu.Unlock()
			return errors.New("the manager is not held")
		}
		return nil
	}); err != nil || !ran {
		t.Fatal(err)
	}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if err := m.WhileIdle(bk.ID, func() error { t.Fatal("ran beside a job"); return nil }); !errors.Is(err, ErrBusy) {
		t.Fatalf("while narrating: %v", err)
	}
	m.Cancel()
	waitDone(t, m, bk.ID)
}
