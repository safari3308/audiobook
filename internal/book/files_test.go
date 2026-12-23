package book

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAManifestCannotPointOutsideTheBook(t *testing.T) {
	root := t.TempDir()
	s, err := NewStore(filepath.Join(root, "books"))
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	craft := func() string {
		m, err := s.Create(NewBook{Title: "Crafted", Language: "en", Chapters: []NewChapter{{Paragraphs: []RawParagraph{{Text: "Words."}}}}})
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, "books", m.ID)
		m.Cover = "../../secret.txt"
		if err := writeJSON(filepath.Join(dir, manifest), m); err != nil {
			t.Fatal(err)
		}
		return m.ID
	}

	id := craft()
	if p, err := s.CoverPath(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("CoverPath = %q, %v", p, err)
	}
	if err := s.SetCover(id, jpegBytes(t, 20, 30)); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveCover(craft()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error("a file outside the Book was removed:", err)
	}
}

func TestTheFolderAndTheFileNameWinOverTheIdsInside(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Create(NewBook{Title: "A", Language: "en", Chapters: []NewChapter{{Paragraphs: []RawParagraph{{Text: "Words."}}}}})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID
	dir := filepath.Join(s.dir, m.ID)
	if err := writeJSON(filepath.Join(dir, chapters, cid+".json"), ChapterContent{ID: "../../x"}); err != nil {
		t.Fatal(err)
	}
	wrong := m
	wrong.ID = "../x"
	if err := writeJSON(filepath.Join(dir, manifest), wrong); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(m.ID)
	if err != nil || got.ID != m.ID {
		t.Errorf("manifest id = %q, %v", got.ID, err)
	}
	c, err := s.ChapterContent(m.ID, cid)
	if err != nil || c.ID != cid {
		t.Errorf("chapter id = %q, %v", c.ID, err)
	}
}
