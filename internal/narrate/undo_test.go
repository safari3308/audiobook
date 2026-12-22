package narrate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

// splitFirst splits the first Chapter of the Book at its second paragraph.
func splitFirst(t *testing.T, store *book.Store, bk book.Manifest) book.ChapterMeta {
	t.Helper()
	c, err := store.Open(bk.ID, bk.Chapters[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	made, err := store.SplitAt(bk.ID, c.ID, book.SplitPlace{Base: c.Version, Paragraph: 2, Text: c.Paragraphs[2].Text()})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func TestUndoSplitAtWaitsForAJobAndIsForgottenByAPausedOne(t *testing.T) {
	store, bk := newBook(t)
	made := splitFirst(t, store, bk)
	syn := &fakeSynth{gate: make(chan struct{})}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.UndoSplitAt(bk.ID, made.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("while narrating: %v", err)
	}
	m.Cancel()
	waitDone(t, m, bk.ID)
	m.mu.Lock()
	m.job.Plan = []string{bk.Chapters[0].ID, made.ID}
	m.job.Finished = []string{made.ID}
	m.job.Failures = []ChapterFailure{{ChapterID: made.ID}, {ChapterID: bk.Chapters[0].ID}}
	m.mu.Unlock()
	if err := m.UndoSplitAt(bk.ID, made.ID); err != nil {
		t.Fatal(err)
	}
	job := m.Job(bk.ID)
	if slices.Contains(job.Plan, made.ID) || len(job.Finished) != 0 || len(job.Failures) != 1 {
		t.Fatalf("job = %+v", job)
	}
	if err := m.UndoSplitAt(bk.ID, made.ID); !errors.Is(err, book.ErrNotFound) {
		t.Fatalf("again: %v", err)
	}
}

// A small change of a narrated Chapter costs one request, not the whole Chapter again.
func TestNarratingAfterASmallEditReusesTheFinishedPassages(t *testing.T) {
	store, bk := newBook(t)
	long := func(word string) []book.RawParagraph {
		var out []book.RawParagraph
		for range 4 {
			out = append(out, book.RawParagraph{Kind: book.KindText, Text: strings.Repeat(word+" một câu dài để đủ một đoạn riêng. ", 6)})
		}
		return out
	}
	cid := bk.Chapters[0].ID
	c, err := store.Open(bk.ID, cid)
	if err != nil {
		t.Fatal(err)
	}
	paras := long("Đây")
	for i := range paras {
		paras[i].Text = fmt.Sprintf("Đoạn số %d. %s", i, paras[i].Text)
	}
	if _, err := store.SaveText(bk.ID, cid, book.TextSave{Base: c.Version, Title: c.Title, Paragraphs: paras}); err != nil {
		t.Fatal(err)
	}
	syn := &fakeSynth{}
	m := NewManager(store, syn, &fakeEncoder{})
	if err := m.Start(bk.ID, []string{cid}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	all := syn.calls.Load()
	if err := editParagraph(store, bk.ID, cid, 3, paras[3].Text+" Thêm."); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(bk.ID, []string{cid}); err != nil {
		t.Fatal(err)
	}
	waitDone(t, m, bk.ID)
	if more := syn.calls.Load() - all; all < 4 || more < 1 || more >= all {
		t.Fatalf("first %d requests, after one change %d", all, more)
	}
}
