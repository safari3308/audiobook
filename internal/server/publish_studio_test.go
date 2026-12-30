package server_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/publish"
)

func reported(log *activity.Log, since *int64) []activity.Entry {
	var out []activity.Entry
	for _, e := range log.Entries() {
		if e.Seq > *since {
			out = append(out, e)
			*since = e.Seq
		}
	}
	return out
}

func publishEntries(log *activity.Log, since *int64) (kinds []string, all []activity.Entry) {
	for _, e := range reported(log, since) {
		if e.Source == activity.SourcePublish {
			kinds, all = append(kinds, e.Kind), append(all, e)
		}
	}
	return kinds, all
}

func TestPublishIsReported(t *testing.T) {
	e := newE2E(t, testToken)
	log := e.narr.Log()
	base := "/api/studio/books/" + e.bookID + "/publish"
	var mark int64

	of := func(want ...string) []activity.Entry {
		t.Helper()
		kinds, all := publishEntries(log, &mark)
		if !slices.Equal(kinds, want) {
			t.Fatalf("kinds %v, want %v: %+v", kinds, want, all)
		}
		for _, entry := range all {
			if entry.BookID != e.bookID {
				t.Fatalf("wrong Book: %+v", entry)
			}
		}
		return all
	}

	call(t, e.studio, http.MethodPost, base, "")
	if got := of(publish.KindFailed); !strings.Contains(got[0].Error, "narrate at least one chapter") || got[0].Level != activity.Error {
		t.Fatalf("%+v", got)
	}
	e.narrate(t)
	e.publish(t, false)
	got := of(publish.KindStarted, publish.KindChecked, publish.KindFiles, publish.KindDone)
	if got[1].Count != 7 || got[2].Count != 7 || got[2].Skipped != 0 || got[3].Count != 7 || got[3].Total != 7 || got[3].Bytes == 0 || got[3].Bytes != got[1].Bytes {
		t.Fatalf("%+v", got)
	}
	// A Studio that no longer knows what it published asks before it replaces.
	dir, err := e.store.Dir(e.bookID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "publish.json")); err != nil {
		t.Fatal(err)
	}
	e.publish(t, false)
	if got := of(publish.KindStarted, publish.KindChecked, publish.KindConflict); got[2].Level != activity.Warning {
		t.Fatalf("%+v", got)
	}
	e.publish(t, true)
	if got := of(publish.KindStarted, publish.KindChecked, publish.KindFiles, publish.KindDone); got[2].Count != 0 || got[2].Skipped != 7 {
		t.Fatalf("files already there: %+v", got[2])
	}
	call(t, e.studio, http.MethodDelete, base, "")
	of(publish.KindUnpublished)

	// Hosting goes away.
	e.hosting.Close()
	call(t, e.studio, http.MethodDelete, base, "")
	of(publish.KindUnpublishFailed)
	e.publish(t, false)
	got = of(publish.KindStarted, publish.KindChecked, publish.KindRetry, publish.KindRetry, publish.KindFailed)
	if got[2].Attempt != 2 || got[3].Attempt != 3 || got[2].Level != activity.Warning || got[4].Error == "" {
		t.Fatalf("%+v", got)
	}
}

func TestACancelledPublishIsReported(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.hosting.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		e.mgr.Cancel(e.bookID)
		<-r.Context().Done()
	})
	var mark int64
	reported(e.narr.Log(), &mark)
	if j := e.publish(t, false); j.State != publish.JobCancelled {
		t.Fatalf("%+v", j)
	}
	kinds, all := publishEntries(e.narr.Log(), &mark)
	if !slices.Equal(kinds, []string{publish.KindStarted, publish.KindChecked, publish.KindCancelled}) || all[2].BookID != e.bookID {
		t.Fatalf("%v", kinds)
	}
}

// Versions stay in the Studio: a published package and an export hold only the present text.
func TestVersionsAreNeverPublishedOrExported(t *testing.T) {
	e := newE2E(t, testToken)
	url := "/api/studio/books/" + e.bookID + "/chapters/" + e.chapter[0]
	first := getChapter(t, e.studio, url)
	save := book.TextSave{Base: first.Version, Title: first.Title, Paragraphs: []book.RawParagraph{{Kind: "text", Text: "Bản mới."}}}
	if rec := call(t, e.studio, http.MethodPut, url+"/text", textBody(t, save)); rec.Code != 200 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	if v, err := e.store.Versions(e.bookID, e.chapter[0]); err != nil || len(v) != 1 {
		t.Fatalf("versions = %v %v", v, err)
	}
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	info, err := e.lib.Get(e.bookID)
	if err != nil || len(info.Files) != 7 {
		t.Fatalf("hosting has %+v %v", info, err)
	}
	for _, f := range info.Files {
		if strings.Contains(f.Path, "history") {
			t.Errorf("published %s", f.Path)
		}
	}
	rec := call(t, e.studio, http.MethodGet, "/api/studio/books/"+e.bookID+"/export.epub", "")
	archive, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("export = %d %v", rec.Code, err)
	}
	for _, f := range archive.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		if bytes.Contains(data, []byte("Trời mưa")) {
			t.Errorf("%s holds the old text", f.Name)
		}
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
