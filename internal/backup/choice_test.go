package backup

import (
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

func TestRestoreKeepsTextOnly(t *testing.T) {
	a := newComputer(t)
	id := a.add("First")
	m := a.readManifest(id)
	m.Chapters[0].Excluded, m.Chapters[0].TextOnly = true, true
	a.writeManifest(id, m)

	b := newComputer(t)
	b.restore(a.backup(), false)
	got := b.readManifest(id)
	if choice := got.Chapters[0].Choice(); choice != book.TextOnly {
		t.Errorf("choice = %s", choice)
	}
}
