package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/publish"
)

func (e *e2e) setChoice(t *testing.T, choice book.Choice, ids ...string) {
	t.Helper()
	if err := e.store.SetChoice(e.bookID, ids, choice); err != nil {
		t.Fatal(err)
	}
}

func (e *e2e) readiness(t *testing.T) publish.Readiness {
	t.Helper()
	rec := call(t, e.studio, http.MethodGet, "/api/studio/books/"+e.bookID+"/publish/readiness", "")
	var r publish.Readiness
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("readiness = %d %s: %v", rec.Code, rec.Body, err)
	}
	return r
}

// A Text only Chapter between two narrated ones, which still has its audio on disk.
func TestPublishSendsTextOnlyChaptersWithoutAudio(t *testing.T) {
	e := newE2E(t, testToken)
	intro, err := e.store.AddIntroduction(e.bookID, "")
	if err != nil {
		t.Fatal(err)
	}
	e.narrate(t)
	middle := e.chapter[0]
	e.setChoice(t, book.TextOnly, middle)

	r := e.readiness(t)
	if r.Included != 2 || r.Ready != 2 || r.TextOnly != 1 || r.NarratedText != 1 || len(r.NotReady) != 0 {
		t.Fatalf("readiness = %+v", r)
	}
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	info, err := e.lib.Get(e.bookID)
	if err != nil {
		t.Fatal(err)
	}
	got := info.Manifest.Chapters
	if len(got) != 3 || got[0].ID != intro.ID || got[1].ID != middle || got[1].NoAudio != library.AudioNever || len(got[1].Parts) != 0 ||
		len(got[0].Parts) == 0 || len(got[2].Parts) == 0 || got[0].NoAudio != "" {
		t.Fatalf("chapters = %+v", got)
	}
	if want := got[0].DurationSeconds + got[2].DurationSeconds; info.Manifest.DurationSeconds != want {
		t.Errorf("duration = %v, want %v", info.Manifest.DurationSeconds, want)
	}
	var files []string
	for _, f := range info.Files {
		if strings.Contains(f.Path, middle) {
			files = append(files, f.Path)
		}
	}
	if want := []string{"chapters/" + middle + ".json"}; !slices.Equal(files, want) {
		t.Errorf("files of the Text only Chapter = %v", files)
	}
	if e.publishedChapter(t, middle).Paragraphs == nil {
		t.Error("the text is missing")
	}
	if st := statusOf(t, e); st.State != "published" {
		t.Errorf("status = %+v", st)
	}
	// The choice is part of what was published.
	e.setChoice(t, book.LeaveOut, middle)
	if st := statusOf(t, e); st.State != "changed" {
		t.Errorf("status = %+v", st)
	}
}

func TestPublishNeedsAChapterOfTheTextWithAudio(t *testing.T) {
	e := newE2E(t, testToken)
	if _, err := e.store.AddIntroduction(e.bookID, ""); err != nil {
		t.Fatal(err)
	}
	e.narrate(t)
	for _, choice := range []book.Choice{book.TextOnly, book.LeaveOut} {
		e.setChoice(t, choice, e.chapter...)
		if r := e.readiness(t); r.NarratedText != 0 {
			t.Errorf("%s: readiness = %+v", choice, r)
		}
		rec := call(t, e.studio, http.MethodPost, "/api/studio/books/"+e.bookID+"/publish", "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Narrate") {
			t.Errorf("%s: publish = %d %s", choice, rec.Code, rec.Body)
		}
	}
}

// A Text only Chapter needs no audio, while every Chapter to narrate still does.
func TestPublishWaitsForTheChaptersToNarrateOnly(t *testing.T) {
	e := newE2E(t, testToken)
	e.setChoice(t, book.TextOnly, e.chapter[1])
	if r := e.readiness(t); r.Included != 1 || r.TextOnly != 1 || len(r.NotReady) != 1 || r.NotReady[0].ID != e.chapter[0] || r.Files != 5 {
		t.Fatalf("readiness = %+v", r)
	}
	if err := e.narr.Start(e.bookID, nil); err != nil {
		t.Fatal(err)
	}
	e.narr.Wait()
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
}

func TestPublishSaysAnOlderHostingCannotTakeTextOnly(t *testing.T) {
	e := newE2E(t, testToken)
	newer := e.hosting.Config.Handler
	e.hosting.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/commit") {
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte(`"noAudio"`)) {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		newer.ServeHTTP(w, r)
	})
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	e.setChoice(t, book.TextOnly, e.chapter[1])
	j := e.publish(t, true)
	if j.State != publish.JobFailed || j.Code != publish.CodeHostingOutdated || !strings.Contains(j.Error, "update Hosting") {
		t.Fatalf("job = %+v", j)
	}
	if info, err := e.lib.Get(e.bookID); err != nil || len(info.Manifest.Chapters[1].Parts) == 0 {
		t.Errorf("Hosting no longer has the Book as it was: %+v %v", info.Manifest, err)
	}
}

func TestChoiceRoutes(t *testing.T) {
	e := newE2E(t, testToken)
	base := "/api/studio/books/" + e.bookID
	ids := `"ids":["` + e.chapter[0] + `","` + e.chapter[1] + `"]`
	if rec := call(t, e.studio, http.MethodPatch, base+"/chapters", `{`+ids+`,"choice":"text"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("many = %d %s", rec.Code, rec.Body)
	}
	rec := call(t, e.studio, http.MethodGet, base+"/chapters/"+e.chapter[0], "")
	if !strings.Contains(rec.Body.String(), `"textOnly":true`) || !strings.Contains(rec.Body.String(), `"excluded":true`) {
		t.Fatalf("chapter = %s", rec.Body)
	}
	if rec = call(t, e.studio, http.MethodPatch, base+"/chapters/"+e.chapter[0], `{"choice":"narrate"}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "textOnly") {
		t.Fatalf("one = %d %s", rec.Code, rec.Body)
	}
	for name, body := range map[string]string{
		"unknown choice":      `{` + ids + `,"choice":"include"}`,
		"no choice":           `{` + ids + `}`,
		"front page narrated": `{` + ids + `,"choice":"narrate","openingPages":true}`,
	} {
		if rec = call(t, e.studio, http.MethodPatch, base+"/chapters", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec = call(t, e.studio, http.MethodPatch, base+"/chapters/"+e.chapter[0], `{"choice":"include"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("one with an unknown choice = %d", rec.Code)
	}
}
