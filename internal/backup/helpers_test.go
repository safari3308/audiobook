package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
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
	s := c.store()
	defer func() { _ = s.Close() }()
	m, err := s.Get(id)
	must(c.t, err)
	return m
}

func tinyJPEG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	must(t, jpeg.Encode(&buf, img, nil))
	return buf.Bytes()
}

// add creates a v2 SQLite Book with cover, audio, narration record, timing, publish state, and Chunk cache.
func (c *computer) add(title string) string {
	c.t.Helper()
	s := c.store()
	m, err := s.Create(book.NewBook{Title: title, Language: "en", SourceFormat: "txt",
		Chapters: []book.NewChapter{{Title: "One", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "A made up sentence about " + title + "."}}}}})
	must(c.t, err)
	cid := m.Chapters[0].ID
	must(c.t, s.SetCover(m.ID, tinyJPEG(c.t)))
	rec := narrate.Record{
		Voice:     "voice-1",
		Language:  "en",
		Speed:     1.0,
		TextHash:  "hash-" + title,
		CreatedAt: now(),
		Parts: []narrate.PartInfo{{
			Index: 1, File: cid + "-01.m4a", DurationSeconds: 1.5,
			FirstSentence: "s1", LastSentence: "s1", Size: int64(len("audio of " + title)),
		}},
	}
	timingBytes, err := json.Marshal(narrate.Timing{Part: 1, DurationSeconds: 1.5})
	must(c.t, err)
	timings := map[int][]byte{1: timingBytes}
	must(c.t, narrate.SaveRecord(s.DB(), m.ID, cid, rec, timings))
	must(c.t, s.Close())
	c.write(m.ID, "audio/"+cid+"-01.m4a", "audio of "+title)
	c.write(m.ID, "publish.json", `{"target":"https://books.example"}`)
	c.write(m.ID, "cache/tts/"+cid+"/abc.wav", "cached "+title)
	return m.ID
}

// addTextOnly creates a Book in studio.db with no disk media folder at all.
func (c *computer) addTextOnly(title string) string {
	c.t.Helper()
	s := c.store()
	m, err := s.Create(book.NewBook{Title: title, Language: "en", SourceFormat: "txt",
		Chapters: []book.NewChapter{{Title: "One", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Text only " + title + "."}}}}})
	must(c.t, err)
	must(c.t, s.Close())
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

// edit changes the metadata of a Book in studio.db the way an author does.
func (c *computer) edit(id, title string) {
	c.t.Helper()
	s := c.store()
	defer func() { _ = s.Close() }()
	_, err := s.UpdateMetadata(id, title, "Somebody", "en")
	must(c.t, err)
}

func (c *computer) title(id string) string {
	c.t.Helper()
	return c.readManifest(id).Title
}

func (c *computer) dbTitle(dir string) string {
	c.t.Helper()
	db, err := openReadOnlyDB(filepath.Join(dir, dbName))
	must(c.t, err)
	defer func() { _ = db.Close() }()
	var title string
	must(c.t, db.QueryRow(`SELECT title FROM books LIMIT 1`).Scan(&title))
	return title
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

// createLegacyV1Archive builds a valid version 1 backup zip containing book.json, chapters, history, undo,
// narration record, timing, cover, audio, publish.json and cache.
func createLegacyV1Archive(t *testing.T, id, title string, withCache bool) string {
	t.Helper()
	cid := "aaaaaaaaaaaa"
	m := book.Manifest{
		ID: id, Title: title, Author: "Legacy Author", Language: "en",
		SourceFormat: "txt", Cover: "cover.jpg",
		CreatedAt: now(), UpdatedAt: now(),
		Chapters: []book.ChapterMeta{{ID: cid, Title: "Ch One"}},
	}
	mBytes, err := json.Marshal(m)
	must(t, err)
	ch := book.ChapterContent{
		ID: cid,
		Paragraphs: []book.Paragraph{{
			Kind:      book.KindText,
			Sentences: []book.Sentence{{ID: "s1", Text: "Legacy sentence from " + title + "."}},
		}},
	}
	chBytes, err := book.MarshalChapter(ch)
	must(t, err)
	ver := book.Version{
		N: 1, Time: now(), Title: "Old One",
		Paragraphs: []book.Paragraph{{
			Kind:      book.KindText,
			Sentences: []book.Sentence{{ID: "s1", Text: "Previous version."}},
		}},
	}
	verBytes, err := json.Marshal(ver)
	must(t, err)
	audioBytes := []byte("legacy audio " + title)
	recJSON := `{"voice":"v1","language":"en","speed":1,"textHash":"th1","createdAt":"2030-01-01T00:00:00Z","parts":[{"index":1,"file":"` + cid + `-01.m4a","durationSeconds":2.5,"firstSentence":"s1","lastSentence":"s1","size":` + jsonNumber(len(audioBytes)) + `}]}`
	timingJSON := `{"part":1,"durationSeconds":2.5,"sentences":[{"id":"s1","start":0,"end":2.5}]}`

	raw := map[string]string{
		"book.json":                       string(mBytes),
		"chapters/" + cid + ".json":       string(chBytes),
		"history/" + cid + "/000001.json": string(verBytes),
		"audio/" + cid + ".json":          recJSON,
		"audio/" + cid + "-01.m4a":        string(audioBytes),
		"timing/" + cid + "-01.json":      timingJSON,
		"cover.jpg":                       "legacy cover " + title,
		"publish.json":                    `{"target":"https://legacy.example"}`,
	}
	if withCache {
		raw["cache/tts/"+cid+"/old.wav"] = "legacy cache"
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var files []file
	modTime := now()
	for rel, content := range raw {
		sumBytes := sha256.Sum256([]byte(content))
		fl := file{Path: rel, Size: int64(len(content)), SHA256: hex.EncodeToString(sumBytes[:]), ModTime: modTime.UnixNano()}
		files = append(files, fl)
		w, err := zw.CreateHeader(&zip.FileHeader{Name: bookPrefix + id + "/" + rel, Method: zip.Store, Modified: modTime})
		must(t, err)
		_, err = io.WriteString(w, content)
		must(t, err)
	}
	mf := manifest{
		Format: formatName, Version: 1, BookFormat: book.FormatVersion, CreatedAt: modTime,
		Books: []bookList{{ID: id, Title: short(title), Digest: digest(files), Files: files}},
	}
	mfBytes, err := json.Marshal(mf)
	must(t, err)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate, Modified: modTime})
	must(t, err)
	_, err = w.Write(mfBytes)
	must(t, err)
	must(t, zw.Close())
	out := filepath.Join(t.TempDir(), "legacy-v1.zip")
	must(t, os.WriteFile(out, buf.Bytes(), 0o600))
	return out
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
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
