package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
)

// longBook has one Chapter with a long paragraph.
func longBook(t *testing.T) (*book.Store, book.Manifest) {
	t.Helper()
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.Create(book.NewBook{Title: "B", Language: "en", SourceFormat: "txt", SourceFileName: "b.txt", Chapters: []book.NewChapter{
		{Title: "One", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: strings.Repeat("“Is it done?” Ann asked. The night was long and cold. ", 20)}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return store, m
}

func reflowRequest(t *testing.T, h http.Handler, url string) string {
	t.Helper()
	rec := call(t, h, http.MethodPost, url+"/preview", `{}`)
	var got struct {
		Chapters []book.ReflowChapter `json:"chapters"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || len(got.Chapters) != 1 {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	c := got.Chapters[0]
	body, err := json.Marshal(map[string]any{"chapters": []book.ReflowChoice{{Chapter: c.Chapter, Version: c.Version, Breaks: c.Breaks}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestReflowEndpoints(t *testing.T) {
	store, m := longBook(t)
	mux := http.NewServeMux()
	registerStudioBooks(mux, store, studioJobs{}, nil)
	url := "/api/studio/books/" + m.ID + "/reflow"
	detail := func() bookDetail {
		var d bookDetail
		_ = json.Unmarshal(call(t, mux, http.MethodGet, "/api/studio/books/"+m.ID, "").Body.Bytes(), &d)
		return d
	}
	if d := detail(); d.UndoReflow || d.Chapters[0].Long != 1 {
		t.Fatalf("book = %+v", d)
	}
	body := reflowRequest(t, mux, url)
	if rec := call(t, mux, http.MethodPost, url+"/preview", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), m.Chapters[0].ID) {
		t.Fatalf("preview without a body = %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]struct {
		method, url, body string
		status            int
	}{
		"bad preview":     {http.MethodPost, url + "/preview", `{"x":1}`, http.StatusBadRequest},
		"unknown chapter": {http.MethodPost, url + "/preview", `{"chapters":["aaaaaaaaaaaa"]}`, http.StatusBadRequest},
		"unknown book":    {http.MethodPost, "/api/studio/books/aaaaaaaaaaaa/reflow/preview", `{}`, http.StatusNotFound},
		"bad body":        {http.MethodPost, url, `[`, http.StatusBadRequest},
		"bad break":       {http.MethodPost, url, strings.Replace(body, `"breaks":[`, `"breaks":[0,`, 1), http.StatusBadRequest},
		"changed text":    {http.MethodPost, url, strings.Replace(body, `"version":"`, `"version":"0`, 1), http.StatusConflict},
		"nothing to undo": {http.MethodDelete, url, "", http.StatusNotFound},
	} {
		if rec := call(t, mux, c.method, c.url, c.body); rec.Code != c.status {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := call(t, mux, http.MethodPost, url, body)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"changed":1}` {
		t.Fatalf("reflow = %d %s", rec.Code, rec.Body)
	}
	if d := detail(); !d.UndoReflow || d.Chapters[0].Long != 0 {
		t.Fatalf("book = %+v", d)
	}
	rec = call(t, mux, http.MethodDelete, url, "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"restored":1,"skipped":0}` {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body)
	}
}

// Neither a Reflow nor its undo runs beside a Narration Job or a Publish, also one that started after the
// preview.
func TestReflowWaitsForJobs(t *testing.T) {
	store, m := longBook(t)
	url := "/api/studio/books/" + m.ID + "/reflow"
	free := http.NewServeMux()
	registerStudioBooks(free, store, studioJobs{}, nil)
	body := reflowRequest(t, free, url)
	yes := func(string) bool { return true }
	busy := func(err error) func(string, func() error) error {
		return func(string, func() error) error { return err }
	}
	for name, jobs := range map[string]studioJobs{
		"narrating":        {narrating: yes},
		"publishing":       {publishing: yes},
		"narration holds":  {narrationIdle: busy(narrate.ErrBusy)},
		"publish holds":    {publishIdle: busy(publish.ErrBusy)},
		"narration inside": {publishIdle: func(_ string, change func() error) error { return change() }, narrationIdle: busy(narrate.ErrBusy)},
	} {
		mux := http.NewServeMux()
		registerStudioBooks(mux, store, jobs, nil)
		for _, method := range []string{http.MethodPost, http.MethodDelete} {
			if rec := call(t, mux, method, url, body); rec.Code != http.StatusConflict {
				t.Errorf("%s %s = %d %s", name, method, rec.Code, rec.Body)
			}
		}
		// A preview writes nothing, so it still answers.
		if rec := call(t, mux, http.MethodPost, url+"/preview", `{}`); rec.Code != http.StatusOK {
			t.Errorf("%s preview = %d", name, rec.Code)
		}
	}
	if store.HasReflowUndo(m.ID) {
		t.Fatal("something was written")
	}
	// Free managers let both through, in the order publish, narration.
	var held []string
	hold := func(name string) func(string, func() error) error {
		return func(_ string, change func() error) error {
			held = append(held, name)
			return change()
		}
	}
	mux := http.NewServeMux()
	registerStudioBooks(mux, store, studioJobs{publishIdle: hold("publish"), narrationIdle: hold("narration")}, nil)
	if rec := call(t, mux, http.MethodPost, url, body); rec.Code != http.StatusOK || !slices.Equal(held, []string{"publish", "narration"}) {
		t.Fatalf("reflow = %d %v", rec.Code, held)
	}
}

// A Listener's place and Stopped Place are a Chapter id and a Sentence id: publishing a reflowed Book changes
// neither, and nothing of the snapshot reaches Hosting.
func TestRepublishingAReflowedBookKeepsTheListenersPlace(t *testing.T) {
	e := newE2E(t, testToken)
	e.tts.length = 10 * time.Second // long enough for a passage of 300 characters
	cid := e.chapter[0]
	c, err := e.store.Open(e.bookID, cid)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.TrimSpace(strings.Repeat("“Xong chưa?” Lan hỏi nhỏ. Trời bên ngoài đã tối hẳn từ lâu rồi. ", 12))
	if _, err := e.store.SaveText(e.bookID, cid, book.TextSave{Base: c.Version, Title: c.Title, Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: long}}}); err != nil {
		t.Fatal(err)
	}
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	ids := func() (paragraphs int, out []string) {
		published := e.publishedChapter(t, cid)
		for _, p := range published.Paragraphs {
			for _, s := range p.Sentences {
				out = append(out, s.ID+" "+s.Text)
			}
		}
		return len(published.Paragraphs), out
	}
	paragraphs, before := ids()

	found, err := e.store.PreviewReflow(t.Context(), e.bookID, nil)
	if err != nil || len(found) != 1 {
		t.Fatalf("preview = %+v %v", found, err)
	}
	if _, err := e.store.Reflow(e.bookID, []book.ReflowChoice{{Chapter: cid, Version: found[0].Version, Breaks: found[0].Breaks}}); err != nil {
		t.Fatal(err)
	}
	e.narrate(t)
	if j := e.publish(t, true); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	now, after := ids()
	if now <= paragraphs || !slices.Equal(before, after) {
		t.Fatalf("paragraphs %d -> %d, sentences %v", paragraphs, now, after)
	}
	info, err := e.lib.Get(e.bookID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range info.Files {
		if strings.Contains(f.Path, "reflow") {
			t.Fatalf("Hosting has %s", f.Path)
		}
	}
}

// Text typed before or while the command ran is saved on the old version: it is refused, not written over the
// new paragraphs, and the editor keeps it as a conflict.
func TestSavingTextFromBeforeAReflowConflicts(t *testing.T) {
	store, m := longBook(t)
	mux := http.NewServeMux()
	registerStudioBooks(mux, store, studioJobs{}, nil)
	chapter := "/api/studio/books/" + m.ID + "/chapters/" + m.Chapters[0].ID
	old := getChapter(t, mux, chapter)
	url := "/api/studio/books/" + m.ID + "/reflow"
	if rec := call(t, mux, http.MethodPost, url, reflowRequest(t, mux, url)); rec.Code != http.StatusOK {
		t.Fatalf("reflow = %d %s", rec.Code, rec.Body)
	}
	save := book.TextSave{Base: old.Version, Title: old.Title, Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Typed."}}}
	if rec := call(t, mux, http.MethodPut, chapter+"/text", textBody(t, save)); rec.Code != http.StatusConflict {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if now := getChapter(t, mux, chapter); len(now.Paragraphs) < 2 {
		t.Fatalf("chapter = %+v", now.Paragraphs)
	}
}
