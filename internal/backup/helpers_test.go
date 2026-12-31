package backup

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
)

var ctx = context.Background()

// computer is a data folder of its own, with a clock that runs.
type computer struct {
	t    *testing.T
	data string
}

var tick = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

func now() time.Time { tick = tick.Add(time.Minute); return tick }

func newComputer(t *testing.T) *computer { return &computer{t: t, data: t.TempDir()} }

func (c *computer) store() *book.Store {
	c.t.Helper()
	s, err := book.NewStore(filepath.Join(c.data, book.BooksDir))
	must(c.t, err)
	return s
}

func (c *computer) readManifest(id string) book.Manifest {
	c.t.Helper()
	data, err := os.ReadFile(c.path(id, "book.json"))
	must(c.t, err)
	var m book.Manifest
	must(c.t, json.Unmarshal(data, &m))
	return m
}

func (c *computer) writeManifest(id string, m book.Manifest) {
	c.t.Helper()
	data, err := json.MarshalIndent(m, "", "  ")
	must(c.t, err)
	c.write(id, "book.json", string(data))
}

// add creates a legacy v1 filesystem Book package with audio, timings, a record, a publish state and a Chunk cache.
// (internal/backup remains format v1 until Spec 043 PR 3.)
func (c *computer) add(title string) string {
	c.t.Helper()
	s := c.store()
	m, err := s.Create(book.NewBook{Title: title, Language: "en", SourceFormat: "txt",
		Chapters: []book.NewChapter{{Title: "One", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "A made up sentence about " + title + "."}}}}})
	must(c.t, err)
	cid := m.Chapters[0].ID
	content, err := s.ChapterContent(m.ID, cid)
	must(c.t, err)
	_ = s.Close()
	m.Cover = "cover.jpg"
	c.writeManifest(m.ID, m)
	chData, err := book.MarshalChapter(content)
	must(c.t, err)
	c.write(m.ID, "chapters/"+cid+".json", string(chData))
	c.write(m.ID, "cover.jpg", "not really a picture of "+title)
	c.write(m.ID, "audio/"+cid+"-01.m4a", "audio of "+title)
	c.write(m.ID, "audio/"+cid+".json", `{"parts":[]}`)
	c.write(m.ID, "timing/"+cid+"-01.json", `{}`)
	c.write(m.ID, "publish.json", `{"target":"https://books.example"}`)
	c.write(m.ID, "cache/tts/"+cid+"/abc.wav", "cached "+title)
	// Remove studio.db so backup snapshots reflect pure v1 filesystem packages.
	_ = os.RemoveAll(filepath.Join(c.data, "studio.db"))
	_ = os.RemoveAll(filepath.Join(c.data, "studio.db-wal"))
	_ = os.RemoveAll(filepath.Join(c.data, "studio.db-shm"))
	return m.ID
}

func (c *computer) path(id, rel string) string {
	return filepath.Join(c.data, book.BooksDir, id, filepath.FromSlash(rel))
}

func (c *computer) write(id, rel, content string) {
	c.t.Helper()
	p := c.path(id, rel)
	must(c.t, os.MkdirAll(filepath.Dir(p), 0o700))
	must(c.t, os.WriteFile(p, []byte(content), 0o600))
}

// edit changes the text of a legacy v1 Book package the way an author does.
func (c *computer) edit(id, title string) {
	c.t.Helper()
	m := c.readManifest(id)
	m.Title, m.Author, m.UpdatedAt = title, "Somebody", now()
	c.writeManifest(id, m)
}

func (c *computer) title(id string) string {
	c.t.Helper()
	return c.readManifest(id).Title
}

// backup writes a Backup of this computer and returns the file.
func (c *computer) backup(o ...func(*Options)) string {
	c.t.Helper()
	opts := Options{DataDir: c.data, File: filepath.Join(c.t.TempDir(), "books.zip"), Now: now}
	for _, f := range o {
		f(&opts)
	}
	_, err := Write(ctx, opts)
	must(c.t, err)
	return opts.File
}

func (c *computer) plan(file string) *Restore {
	c.t.Helper()
	a, err := Open(ctx, file)
	must(c.t, err)
	c.t.Cleanup(func() { _ = a.Close() })
	r, err := Plan(ctx, a, c.data)
	must(c.t, err)
	// The clock of the tests, which is ahead of the real one.
	r.now = func() time.Time { return tick }
	return r
}

// restore applies a Backup, answering take to every question, and returns the actions by Book id.
func (c *computer) restore(file string, take bool) map[string]Action {
	c.t.Helper()
	r := c.plan(file)
	actions := map[string]Action{}
	for i := range r.Items {
		r.Items[i].Take = take
		actions[r.Items[i].ID] = r.Items[i].Action
	}
	_, err := r.Apply(ctx)
	must(c.t, err)
	return actions
}

// snapshot is every file below dir with its content. The Chunk cache is left out unless asked for.
func snapshot(t *testing.T, dir string, withCache bool) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if !withCache && strings.Contains(filepath.ToSlash(rel), "cache/") {
			return nil
		}
		b, err := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	must(t, err)
	return out
}

func (c *computer) books() map[string]string {
	return snapshot(c.t, filepath.Join(c.data, book.BooksDir), true)
}

func (c *computer) book(id string) map[string]string {
	return snapshot(c.t, filepath.Join(c.data, book.BooksDir, id), false)
}

func same(t *testing.T, got, want map[string]string, what string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("%s: got %d files %v, want %d files %v", what, len(got), keys(got), len(want), keys(want))
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range maps.Keys(m) {
		out = append(out, k)
	}
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
