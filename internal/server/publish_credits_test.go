package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/web"
)

func (e *e2e) publishedChapter(t *testing.T, cid string) book.ChapterContent {
	t.Helper()
	rc, err := e.lib.Open(e.bookID, "chapters/"+cid+".json")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var c book.ChapterContent
	if err := json.NewDecoder(rc).Decode(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

// A Listener's place is a Chapter id and a Sentence id. Publishing again with an Introduction must change
// neither, and must send nothing of the Chapters that were there.
func TestRepublishingWithAnIntroductionKeepsTheListenersPlace(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	before, _ := e.lib.Get(e.bookID)
	place := e.publishedChapter(t, e.chapter[1]).Paragraphs[0].Sentences[0]
	e.resetPuts()

	intro, err := e.store.AddIntroduction(e.bookID, "")
	if err != nil {
		t.Fatal(err)
	}
	e.narrate(t)
	if j := e.publish(t, true); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	for _, p := range e.resetPuts() {
		if !strings.Contains(p, intro.ID) {
			t.Errorf("uploaded again: %s", p)
		}
	}
	after, _ := e.lib.Get(e.bookID)
	if len(after.Manifest.Chapters) != 3 || after.Manifest.Chapters[0].ID != intro.ID || after.Manifest.Chapters[0].Title != "Giới thiệu" {
		t.Fatalf("chapters = %+v", after.Manifest.Chapters)
	}
	for i, c := range before.Manifest.Chapters {
		got := after.Manifest.Chapters[i+1]
		if got.ID != c.ID || got.DurationSeconds != c.DurationSeconds || got.Parts[0].FirstSentence != c.Parts[0].FirstSentence {
			t.Errorf("chapter %d changed: %+v", i, got)
		}
	}
	if now := e.publishedChapter(t, e.chapter[1]).Paragraphs[0].Sentences[0]; now.ID != place.ID || now.Text != place.Text {
		t.Fatalf("sentence = %+v, was %+v", now, place)
	}
}

func TestCreditsArePublishedWithoutAudio(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	e.publish(t, false)
	e.resetPuts()
	if st := statusOf(t, e); st.State != "published" {
		t.Fatalf("status = %+v", st)
	}
	info, _ := e.lib.Get(e.bookID)
	if data, _ := json.Marshal(info.Manifest); bytes.Contains(data, []byte("contributors")) || bytes.Contains(data, []byte("credits")) {
		t.Fatalf("a Book without them publishes the same manifest as before: %s", data)
	}

	contributors, credits := []book.Contributor{{Name: "Lê Thử", Role: "trl"}}, "Dòng một\n<b>hai</b> https://example.com"
	if _, err := e.store.Update(e.bookID, book.MetadataUpdate{Title: "Dế Mèn", Author: "Tô Hoài", Language: "vi", Contributors: &contributors, Credits: &credits}); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, e); st.State != "changed" {
		t.Fatalf("status = %+v", st)
	}
	if j := e.publish(t, true); j.State != publish.JobDone || j.FilesTotal != 0 {
		t.Fatalf("job = %+v", j)
	}
	if got := e.resetPuts(); len(got) != 0 {
		t.Fatalf("uploaded %v", got)
	}
	info, _ = e.lib.Get(e.bookID)
	if len(info.Manifest.Contributors) != 1 || info.Manifest.Contributors[0] != contributors[0] || info.Manifest.Credits != credits {
		t.Fatalf("manifest = %+v", info.Manifest)
	}
	series, seriesIndex := "Chronicles", 0.5
	if _, err := e.store.Update(e.bookID, book.MetadataUpdate{Title: "Dế Mèn", Author: "Tô Hoài", Language: "vi", Series: &series, SeriesIndex: &seriesIndex}); err != nil {
		t.Fatal(err)
	}
	if j := e.publish(t, true); j.State != publish.JobDone {
		t.Fatalf("publish series job = %+v", j)
	}
	info, _ = e.lib.Get(e.bookID)
	if info.Manifest.Series != "Chronicles" || info.Manifest.SeriesIndex != 0.5 {
		t.Fatalf("published series = (%q, %v)", info.Manifest.Series, info.Manifest.SeriesIndex)
	}
}

// The Hosting before this version decodes commits strictly, so it calls a manifest with the new fields invalid.
func TestPublishSaysAnOlderHostingNeedsAnUpdate(t *testing.T) {
	e := newE2E(t, testToken)
	newer := e.hosting.Config.Handler
	e.hosting.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/commit") {
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte(`"credits"`)) {
				web.WriteError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		newer.ServeHTTP(w, r)
	})
	e.narrate(t)
	// A Book without the new fields still publishes to it.
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	credits := "Nguồn: example.com"
	if _, err := e.store.Update(e.bookID, book.MetadataUpdate{Title: "Dế Mèn", Language: "vi", Credits: &credits}); err != nil {
		t.Fatal(err)
	}
	j := e.publish(t, true)
	if j.State != publish.JobFailed || j.Code != publish.CodeHostingOutdated || !strings.Contains(j.Error, "needs an update") || strings.Contains(j.Error, "JSON") {
		t.Fatalf("job = %+v", j)
	}
}

func TestPublishSeriesToOlderHostingSaysNeedsUpdate(t *testing.T) {
	e := newE2E(t, testToken)
	newer := e.hosting.Config.Handler
	e.hosting.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/commit") {
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte(`"series"`)) {
				web.WriteError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		newer.ServeHTTP(w, r)
	})
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("initial publish job = %+v", j)
	}
	series, idx := "Saga", 1.5
	if _, err := e.store.Update(e.bookID, book.MetadataUpdate{Title: "Dế Mèn", Language: "vi", Series: &series, SeriesIndex: &idx}); err != nil {
		t.Fatal(err)
	}
	j := e.publish(t, true)
	if j.State != publish.JobFailed || j.Code != publish.CodeHostingOutdated || !strings.Contains(j.Error, "needs an update") || strings.Contains(j.Error, "JSON") {
		t.Fatalf("series job = %+v", j)
	}
}

func TestPublishCleansDirtySeriesRow(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	if _, err := e.store.DB().Exec(`UPDATE books SET series = '  Saga  ', series_index = 2.5 WHERE id = ?`, e.bookID); err != nil {
		t.Fatal(err)
	}
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	info, _ := e.lib.Get(e.bookID)
	if info.Manifest.Series != "Saga" || info.Manifest.SeriesIndex != 2.5 {
		t.Fatalf("series = (%q, %v)", info.Manifest.Series, info.Manifest.SeriesIndex)
	}
	if _, err := e.store.DB().Exec(`UPDATE books SET series = '   ', series_index = 9 WHERE id = ?`, e.bookID); err != nil {
		t.Fatal(err)
	}
	if j := e.publish(t, true); j.State != publish.JobDone {
		t.Fatalf("job after dirty empty series = %+v", j)
	}
	info, _ = e.lib.Get(e.bookID)
	if info.Manifest.Series != "" || info.Manifest.SeriesIndex != 0 {
		t.Fatalf("normalized series = (%q, %v)", info.Manifest.Series, info.Manifest.SeriesIndex)
	}
}

func TestHostingChecksCreditsAgain(t *testing.T) {
	h, _ := hostingHandler(t, testToken)
	good := library.Manifest{
		ID: "0123456789ab", Title: "T", Language: "vi",
		Chapters: []library.ChapterRef{{ID: "aaaaaaaaaaaa", Title: "Một", Parts: []library.PartRef{{Index: 1, Audio: "audio/aaaaaaaaaaaa-01.m4a", Timing: "timing/aaaaaaaaaaaa-01.json"}}}},
	}
	many := make([]book.Contributor, book.MaxContributors+1)
	for i := range many {
		many[i] = book.Contributor{Name: "A", Role: "trl"}
	}
	for name, change := range map[string]func(m *library.Manifest){
		"too many":     func(m *library.Manifest) { m.Contributors = many },
		"unknown role": func(m *library.Manifest) { m.Contributors = []book.Contributor{{Name: "A", Role: "admin"}} },
		"no name":      func(m *library.Manifest) { m.Contributors = []book.Contributor{{Name: " ", Role: "trl"}} },
		"long name": func(m *library.Manifest) {
			m.Contributors = []book.Contributor{{Name: strings.Repeat("á", book.MaxContributorName+1), Role: "trl"}}
		},
		"long credits": func(m *library.Manifest) { m.Credits = strings.Repeat("á", book.MaxCreditsRunes+1) },
	} {
		m := good
		change(&m)
		body, _ := json.Marshal(library.CommitRequest{Manifest: m})
		req := httptest.NewRequest(http.MethodPost, publishBase+"/books/"+m.ID+"/commit", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+testToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if err := library.ValidateManifest(m, []library.File{}); err == nil || strings.Contains(err.Error(), "do not match") {
			t.Errorf("%s: not refused for its credits: %v", name, err)
		}
	}
}
