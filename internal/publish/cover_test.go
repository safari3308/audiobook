package publish

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
)

type noNarration struct{}

func (noNarration) Narrating(string) string { return "" }

func (noNarration) SameVoice(recorded, voice string) bool { return recorded == voice }

func TestACoverOutsideTheBookIsNotPublished(t *testing.T) {
	root := t.TempDir()
	books, err := book.NewStore(filepath.Join(root, "books"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := books.Create(book.NewBook{Title: "Crafted", Language: "en",
		Chapters: []book.NewChapter{{Paragraphs: []book.RawParagraph{{Text: "Words."}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.jpg"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"` + m.ID + `","title":"Crafted","language":"en","cover":"../../secret.jpg"}`
	if err := os.WriteFile(filepath.Join(root, "books", m.ID, "book.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := newOutline(books, noNarration{}, "", m.ID)
	if err != nil || o.manifest.Cover != "" {
		t.Errorf("cover = %q, %v", o.manifest.Cover, err)
	}
}
