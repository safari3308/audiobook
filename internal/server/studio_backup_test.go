package server

import (
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Restore tells from the files of a Book whether it changed (spec 030), so looking at a Book in Studio must
// not write any of them.
func TestLookingAtABookChangesNoFile(t *testing.T) {
	h, store, _ := narrationHandler(t, &fakeTTS{}, true)
	m := newNarrationBook(t, store)
	dir, err := store.Dir(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	files := func() map[string]string {
		out := map[string]string{}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			info, _ := d.Info()
			out[p] = string(data) + info.ModTime().String()
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := files()
	book := "/api/studio/books/" + m.ID
	chapter := book + "/chapters/" + m.Chapters[0].ID
	for _, target := range []string{
		"/api/studio/books", book, book + "/narration", book + "/narration/storage", book + "/export/check",
		book + "/export.epub", chapter, chapter + "/versions", chapter + "/preview", chapter + "/narration/storage",
	} {
		if rec := call(t, h, http.MethodGet, target, ""); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d %s", target, rec.Code, rec.Body)
		}
	}
	if !maps.Equal(files(), before) {
		t.Error("a file of the Book was written")
	}
}
