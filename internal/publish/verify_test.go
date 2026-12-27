package publish

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/safari3308/audiobook/internal/library"
)

// What changes while the files are hashed is found before anything is sent.
func TestHashAndVerifyFindAMixedChapter(t *testing.T) {
	const id = "0123456789ab"
	dir := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkg := func() *Package {
		write("chapters/"+id+".json", "text")
		write("audio/"+id+".json", "record")
		sha, _, _, err := hashFile(filepath.Join(dir, "chapters", id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		p := &Package{dir: dir, paths: map[string]string{}, mtimes: map[string]int64{},
			audio: []audioSource{{chapterID: id, record: []byte("record"), text: sha}}}
		if _, err := p.add(dir, "chapters/"+id+".json"); err != nil {
			t.Fatal(err)
		}
		return p
	}
	verify := func(p *Package) error {
		if err := p.HashFiles(context.Background()); err != nil {
			return err
		}
		return p.Verify()
	}

	if err := verify(pkg()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(){
		"another narration": func() { write("audio/"+id+".json", "record of another") },
		"a narration going": func() { _ = os.Remove(filepath.Join(dir, "audio", id+".json")) },
		"other text":        func() { write("chapters/"+id+".json", "else") },
		"other size":        func() { write("chapters/"+id+".json", "longer text") },
		"file gone":         func() { _ = os.Remove(filepath.Join(dir, "chapters", id+".json")) },
	} {
		p := pkg()
		change()
		if err := verify(p); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p := pkg()
	_ = p.HashFiles(context.Background())
	f := p.Files[0]
	if !p.unchanged(f) {
		t.Error("unchanged file")
	}
	write("chapters/"+id+".json", "else")
	if p.unchanged(f) || p.unchanged(library.File{Path: "gone"}) {
		t.Error("changed file")
	}
}
