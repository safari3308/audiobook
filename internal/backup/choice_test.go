package backup

import (
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestRestoreKeepsTextOnly(t *testing.T) {
	a := newComputer(t)
	id := a.add("First")
	m, err := a.store().Get(id)
	must(t, err)
	must(t, a.store().SetChoice(id, []string{m.Chapters[0].ID}, book.TextOnly))

	b := newComputer(t)
	b.restore(a.backup(), false)
	got, err := b.store().Get(id)
	must(t, err)
	if choice := got.Chapters[0].Choice(); choice != book.TextOnly {
		t.Errorf("choice = %s", choice)
	}
}
