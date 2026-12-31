package backup

import (
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestRestoreKeepsTextOnly(t *testing.T) {
	a := newComputer(t)
	id := a.add("First")
	s := a.store()
	m, err := s.Get(id)
	must(t, err)
	err = s.SetChoice(id, []string{m.Chapters[0].ID}, book.TextOnly)
	must(t, err)
	must(t, s.Close())

	b := newComputer(t)
	b.restore(a.backup(), false)
	got := b.readManifest(id)
	if choice := got.Chapters[0].Choice(); choice != book.TextOnly {
		t.Errorf("choice = %s", choice)
	}
}
