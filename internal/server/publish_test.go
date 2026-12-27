package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
)

const testToken = "publish-secret"

func hostingHandler(t *testing.T, token string) (http.Handler, *library.Store) {
	t.Helper()
	lib, err := library.NewStore(filepath.Join(t.TempDir(), "library"))
	if err != nil {
		t.Fatal(err)
	}
	return New(config.Config{Mode: config.ModeHosting}, nil, "x", Deps{Library: lib, PublishToken: token}), lib
}

func hcall(h http.Handler, method, target, token string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	req := localRequest(method, target, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func shaHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestHostingPublishAuth(t *testing.T) {
	h, _ := hostingHandler(t, testToken)
	for _, tok := range []string{"", "wrong", testToken + "x", "Bearer"} {
		rec := hcall(h, http.MethodGet, publishBase+"/books", tok, nil, nil)
		if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("token %q = %d", tok, rec.Code)
		}
	}
	req := localRequest(http.MethodGet, publishBase+"/books", nil)
	req.Header.Set("Authorization", "Basic abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("basic auth = %d", rec.Code)
	}
	rec = hcall(h, http.MethodGet, publishBase+"/books", testToken, nil, nil)
	if rec.Code != 200 || rec.Body.String() != "[]\n" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list = %d %q", rec.Code, rec.Body)
	}
}

func TestHostingPublishNeedsSomeToken(t *testing.T) {
	h, _ := hostingHandler(t, "")
	// The routes are there for paired Studios, but without a shared token or a Studio Token they let nobody in.
	for _, tok := range []string{"", "anything"} {
		if rec := hcall(h, http.MethodGet, publishBase+"/books", tok, nil, nil); rec.Code != 401 {
			t.Fatalf("no token configured, %q = %d", tok, rec.Code)
		}
	}
}

func TestModesDoNotExposeEachOthersRoutes(t *testing.T) {
	hosting, _ := hostingHandler(t, testToken)
	if rec := hcall(hosting, http.MethodGet, "/api/studio/publish", "", nil, nil); rec.Code != 404 {
		t.Fatalf("hosting exposes studio publish: %d", rec.Code)
	}
	studio, _ := studioHandler(t)
	if rec := hcall(studio, http.MethodGet, publishBase+"/books", testToken, nil, nil); rec.Code != 404 {
		t.Fatalf("studio exposes publish-receive: %d", rec.Code)
	}
}

func TestHostingPublishHTTPValidation(t *testing.T) {
	h, _ := hostingHandler(t, testToken)
	id := "aaaaaaaaaaaa"
	body := []byte("hello")
	good := map[string]string{"X-Content-SHA256": shaHex(body)}

	if rec := hcall(h, http.MethodPut, publishBase+"/books/"+id+"/files/cover.png", testToken, body, good); rec.Code != 204 {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]struct {
		path string
		hdr  map[string]string
		code int
	}{
		"bad hash":     {"cover.png", map[string]string{"X-Content-SHA256": shaHex([]byte("x"))}, 400},
		"missing hash": {"cover.png", nil, 400},
		"bad path":     {"notes.txt", good, 400},
		"traversal":    {"..%2f..%2fetc%2fpasswd", good, 400},
		"nested audio": {"audio/sub/bbbbbbbbbbbb-01.m4a", good, 400},
	} {
		if rec := hcall(h, http.MethodPut, publishBase+"/books/"+id+"/files/"+c.path, testToken, body, c.hdr); rec.Code != c.code && rec.Code != 404 {
			t.Errorf("%s = %d", name, rec.Code)
		}
	}
	if rec := hcall(h, http.MethodPut, publishBase+"/books/..%2fx/files/cover.png", testToken, body, good); rec.Code == 204 {
		t.Fatal("bad book id accepted")
	}
	if rec := hcall(h, http.MethodGet, publishBase+"/books/"+id, testToken, nil, nil); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
	if rec := hcall(h, http.MethodPost, publishBase+"/books/"+id+"/plan", testToken, []byte(`{`), nil); rec.Code != 400 {
		t.Fatalf("bad plan json = %d", rec.Code)
	}
	if rec := hcall(h, http.MethodPost, publishBase+"/books/"+id+"/plan", testToken, []byte(`{"files":[]}`), nil); rec.Code != 400 {
		t.Fatalf("empty plan = %d", rec.Code)
	}
	if rec := hcall(h, http.MethodPost, publishBase+"/books/"+id+"/commit", testToken, []byte(`{"manifest":{},"files":[]}`), nil); rec.Code != 400 {
		t.Fatalf("bad commit = %d", rec.Code)
	}
	if rec := hcall(h, http.MethodDelete, publishBase+"/books/"+id, testToken, nil, nil); rec.Code != 404 {
		t.Fatalf("delete unknown = %d", rec.Code)
	}
	big := make([]byte, library.MaxCoverBytes+10)
	if rec := hcall(h, http.MethodPut, publishBase+"/books/"+id+"/files/cover.png", testToken, big, map[string]string{"X-Content-SHA256": shaHex(big)}); rec.Code != 400 {
		t.Fatalf("oversized cover = %d", rec.Code)
	}
	if rec := hcall(h, http.MethodPost, publishBase+"/books/"+id+"/commit", testToken, []byte(`{"manifest":`), nil); rec.Code != 400 {
		t.Fatalf("bad commit json = %d", rec.Code)
	}
}

func TestWriteLibraryErrorMapping(t *testing.T) {
	cases := map[error]int{
		library.ErrNotFound:    404,
		library.ErrInvalid:     400,
		library.ErrConflict:    409,
		&library.ExistsError{}: 409,
		http.ErrBodyNotAllowed: 500,
	}
	for err, want := range cases {
		rec := httptest.NewRecorder()
		writeLibraryError(rec, err)
		if rec.Code != want {
			t.Errorf("%v = %d, want %d", err, rec.Code, want)
		}
	}
}

// --- end to end: Studio client against an in-process Hosting ---

type e2e struct {
	studio  http.Handler
	store   *book.Store
	mgr     *publish.Manager
	narr    *narrate.Manager
	hosting *httptest.Server
	lib     *library.Store
	mu      sync.Mutex
	puts    []string
	bookID  string
	chapter []string
	tts     *fakeTTS
}

func newE2E(t *testing.T, token string) *e2e {
	t.Helper()
	hh, lib := hostingHandler(t, testToken)
	e := &e2e{lib: lib}
	e.hosting = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			e.mu.Lock()
			e.puts = append(e.puts, strings.TrimPrefix(r.URL.Path, publishBase+"/books/"+e.bookID+"/files/"))
			e.mu.Unlock()
		}
		hh.ServeHTTP(w, r)
	}))
	t.Cleanup(e.hosting.Close)

	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	e.store = store
	ft := &fakeTTS{}
	e.tts = ft
	e.narr = narrate.NewManager(store, ft, copyEncoder{})
	client := publish.NewClient(e.hosting.URL, token)
	client.Sleep = func(context.Context, time.Duration) error { return nil }
	e.mgr = publish.NewManager(store, e.narr, client)
	e.studio = New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{
		Books: store, Publish: e.mgr,
		Narration: &Narration{TTS: ft, Manager: e.narr, FFmpegAvailable: func() bool { return true }},
	})

	bk, err := store.Create(book.NewBook{Title: "Dế Mèn", Author: "Tô Hoài", Language: "vi",
		Cover: &book.Cover{Ext: ".png", Data: []byte("png")},
		Chapters: []book.NewChapter{
			{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Tôi đi học. Trời mưa."}}},
			{Title: "Hai", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Chương hai bắt đầu."}}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	e.bookID = bk.ID
	for _, c := range bk.Chapters {
		e.chapter = append(e.chapter, c.ID)
	}
	_, _ = store.SetVoice(bk.ID, "Hải Đăng", 1)
	return e
}

func (e *e2e) narrate(t *testing.T) {
	t.Helper()
	if err := e.narr.Start(e.bookID, nil); err != nil {
		t.Fatal(err)
	}
	e.narr.Wait()
}

func (e *e2e) publish(t *testing.T, overwrite bool) *publish.Job {
	t.Helper()
	body := `{"overwrite":false}`
	if overwrite {
		body = `{"overwrite":true}`
	}
	rec := call(t, e.studio, http.MethodPost, "/api/studio/books/"+e.bookID+"/publish", body)
	if rec.Code != 202 {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body)
	}
	e.mgr.Wait()
	return e.mgr.Job(e.bookID)
}

func (e *e2e) resetPuts() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.puts
	e.puts = nil
	return p
}

func TestPublishEndToEnd(t *testing.T) {
	e := newE2E(t, testToken)
	base := "/api/studio/books/" + e.bookID + "/publish"

	// Not narrated yet.
	if rec := call(t, e.studio, http.MethodPost, base, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "narrate these chapters first") {
		t.Fatalf("not ready = %d %s", rec.Code, rec.Body)
	}
	rec := call(t, e.studio, http.MethodGet, "/api/studio/publish", "")
	if !strings.Contains(rec.Body.String(), `"configured":true`) || strings.Contains(rec.Body.String(), testToken) {
		t.Fatalf("config = %s", rec.Body)
	}

	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone || j.FilesDone != 7 || j.FilesTotal != 7 || j.BytesDone == 0 {
		t.Fatalf("job = %+v", j)
	}
	if got := e.resetPuts(); len(got) != 7 {
		t.Fatalf("first publish uploaded %d files: %v", len(got), got)
	}
	info, err := e.lib.Get(e.bookID)
	if err != nil || info.Title != "Dế Mèn" || len(info.Files) != 7 {
		t.Fatalf("hosting has %+v %v", info, err)
	}
	st := statusOf(t, e)
	if st.State != "published" || st.PublishedAt == "" {
		t.Fatalf("status = %+v", st)
	}

	// Same book again: conflict, nothing uploaded.
	if j := e.publish(t, false); j.State != publish.JobConflict || j.Existing == nil || j.Existing.Title != "Dế Mèn" {
		t.Fatalf("conflict job = %+v", j)
	}
	if got := e.resetPuts(); len(got) != 0 {
		t.Fatalf("conflict must not upload: %v", got)
	}
	// Confirmed overwrite of an unchanged book uploads nothing either.
	if j := e.publish(t, true); j.State != publish.JobDone || j.FilesTotal != 0 {
		t.Fatalf("overwrite job = %+v", j)
	}
	if got := e.resetPuts(); len(got) != 0 {
		t.Fatalf("unchanged book uploaded %v", got)
	}

	// Edit one chapter and narrate again: Studio sees the change; only that chapter uploads.
	if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai đã đổi."); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, e.studio, http.MethodPost, base, ""); rec.Code != 400 {
		t.Fatalf("stale chapter must block publishing: %d", rec.Code)
	}
	e.narrate(t)
	if st := statusOf(t, e); st.State != "changed" {
		t.Fatalf("status after edit = %+v", st)
	}
	if j := e.publish(t, true); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	got := e.resetPuts()
	for _, p := range got {
		if !strings.Contains(p, e.chapter[1]) {
			t.Errorf("unchanged chapter file uploaded: %s", p)
		}
	}
	if len(got) < 2 || len(got) > 3 {
		t.Fatalf("expected the changed chapter's files only, got %v", got)
	}
	if st := statusOf(t, e); st.State != "published" {
		t.Fatalf("status = %+v", st)
	}

	// Unpublish.
	if rec := call(t, e.studio, http.MethodDelete, base, ""); rec.Code != 204 {
		t.Fatalf("unpublish = %d %s", rec.Code, rec.Body)
	}
	if _, err := e.lib.Get(e.bookID); err == nil {
		t.Fatal("book still on hosting")
	}
	if st := statusOf(t, e); st.State != "none" {
		t.Fatalf("status = %+v", st)
	}
	if rec := call(t, e.studio, http.MethodDelete, base, ""); rec.Code != 204 {
		t.Fatalf("second unpublish = %d", rec.Code)
	}
}

func statusOf(t *testing.T, e *e2e) publish.Status {
	t.Helper()
	rec := call(t, e.studio, http.MethodGet, "/api/studio/books/"+e.bookID+"/publish", "")
	var st publish.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return st
}

func TestPublishJobEndpoint(t *testing.T) {
	e := newE2E(t, testToken)
	job := func(h http.Handler, id string) string {
		rec := call(t, h, http.MethodGet, "/api/studio/books/"+id+"/publish/job", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return strings.TrimSpace(rec.Body.String())
	}
	if got := job(e.studio, e.bookID); got != `{"job":null}` {
		t.Fatalf("before = %s", got)
	}
	e.narrate(t)
	e.publish(t, false)
	if got := job(e.studio, e.bookID); !strings.Contains(got, `"state":"done"`) {
		t.Fatalf("after = %s", got)
	}
	// Without a Hosting there is never a job, and asking is no error.
	h, _ := studioHandler(t)
	if got := job(h, "aaaaaaaaaaaa"); got != `{"job":null}` {
		t.Fatalf("without a target = %s", got)
	}
}

func TestPublishWithWrongTokenFails(t *testing.T) {
	e := newE2E(t, "wrong-token")
	e.narrate(t)
	j := e.publish(t, false)
	if j.State != publish.JobFailed || !strings.Contains(j.Error, "401") || strings.Contains(j.Error, "wrong-token") {
		t.Fatalf("job = %+v", j)
	}
	if _, err := e.lib.Get(e.bookID); err == nil {
		t.Fatal("nothing may be published")
	}
}

func TestPublishBusyCancelAndErrors(t *testing.T) {
	e := newE2E(t, testToken)
	base := "/api/studio/books/" + e.bookID + "/publish"
	e.narrate(t)
	if rec := call(t, e.studio, http.MethodPost, "/api/studio/books/aaaaaaaaaaaa/publish", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
	if rec := call(t, e.studio, http.MethodGet, "/api/studio/books/aaaaaaaaaaaa/publish", ""); rec.Code != 404 {
		t.Fatalf("status unknown = %d", rec.Code)
	}
	if rec := call(t, e.studio, http.MethodPost, base, `{`); rec.Code != 400 {
		t.Fatalf("bad json = %d", rec.Code)
	}
	if rec := call(t, e.studio, http.MethodDelete, base+"/job", ""); rec.Code != 204 {
		t.Fatalf("cancel without job = %d", rec.Code)
	}
	e.hosting.Close()
	j := e.publish(t, false)
	if j.State != publish.JobFailed {
		t.Fatalf("hosting down: %+v", j)
	}
	if rec := call(t, e.studio, http.MethodDelete, base, ""); rec.Code != 502 {
		t.Fatalf("unpublish with hosting down = %d", rec.Code)
	}
	if rec := call(t, e.studio, http.MethodDelete, "/api/studio/books/aaaaaaaaaaaa/publish", ""); rec.Code != 404 {
		t.Fatalf("unpublish unknown = %d", rec.Code)
	}
}

func TestStudioWithoutPublishTarget(t *testing.T) {
	h, _ := studioHandler(t)
	rec := call(t, h, http.MethodGet, "/api/studio/publish", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodPost, "/api/studio/books/aaaaaaaaaaaa/publish", ""); rec.Code != 404 && rec.Code != 405 {
		t.Fatalf("publish without target = %d", rec.Code)
	}
}

func TestPublishCancelStopsUpload(t *testing.T) {
	hh, _ := hostingHandler(t, testToken)
	started := make(chan struct{}, 1)
	hosting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			_, _ = io.Copy(io.Discard, r.Body) // reading the body lets the server notice a closed connection
			started <- struct{}{}
			<-r.Context().Done()
			return
		}
		hh.ServeHTTP(w, r)
	}))
	defer hosting.Close()

	e := newE2E(t, testToken)
	e.mgr = publish.NewManager(e.store, e.narr, publish.NewClient(hosting.URL, testToken))
	e.studio = New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{Books: e.store, Publish: e.mgr,
		Narration: &Narration{TTS: &fakeTTS{}, Manager: e.narr, FFmpegAvailable: func() bool { return true }}})
	e.narrate(t)

	base := "/api/studio/books/" + e.bookID + "/publish"
	if rec := call(t, e.studio, http.MethodPost, base, ""); rec.Code != 202 {
		t.Fatalf("start = %d", rec.Code)
	}
	<-started
	if rec := call(t, e.studio, http.MethodPost, base, ""); rec.Code != 409 {
		t.Fatalf("second job while running = %d", rec.Code)
	}
	if rec := call(t, e.studio, http.MethodDelete, base+"/job", ""); rec.Code != 204 {
		t.Fatalf("cancel = %d", rec.Code)
	}
	e.mgr.Wait()
	if j := e.mgr.Job(e.bookID); j.State != publish.JobCancelled {
		t.Fatalf("job = %+v", j)
	}
}

func TestStatusIgnoresPublishToAnotherHosting(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	if j := e.publish(t, false); j.State != publish.JobDone {
		t.Fatalf("job = %+v", j)
	}
	other := publish.NewManager(e.store, e.narr, publish.NewClient("https://other.example.com", testToken))
	st, err := other.Status(e.bookID)
	if err != nil || st.State != "none" {
		t.Fatalf("status = %+v %v", st, err)
	}
	other.Cancel("wrong") // no job: must not panic
}

func TestHostingStatusReportsStorage(t *testing.T) {
	h, _ := hostingHandler(t, testToken)
	rec := hcall(h, http.MethodGet, "/api/hosting/status", "", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"kind":"fs"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	bare := New(config.Config{Mode: config.ModeHosting}, nil, "x", Deps{})
	if rec := hcall(bare, http.MethodGet, "/api/hosting/status", "", nil, nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "kind") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestPublishReadinessMatchesPublish(t *testing.T) {
	e := newE2E(t, testToken)
	base := "/api/studio/books/" + e.bookID + "/publish"
	readiness := func() publish.Readiness {
		t.Helper()
		rec := call(t, e.studio, http.MethodGet, base+"/readiness", "")
		if rec.Code != 200 {
			t.Fatalf("readiness = %d %s", rec.Code, rec.Body)
		}
		var r publish.Readiness
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	publishCode := func() int { return call(t, e.studio, http.MethodPost, base, "").Code }

	// Nothing narrated: both Chapters are listed in Book order and Publish refuses.
	r := readiness()
	if r.Included != 2 || r.Ready != 0 || len(r.NotReady) != 2 || r.NotReady[0].Title != "Một" || r.NotReady[0].State != "none" || r.NotReady[1].ID != e.chapter[1] {
		t.Fatalf("readiness = %+v", r)
	}
	if publishCode() != 400 {
		t.Fatal("publish must refuse while readiness lists Chapters")
	}

	e.narrate(t)
	if r = readiness(); r.Included != 2 || r.Ready != 2 || len(r.NotReady) != 0 || r.NotReady == nil {
		t.Fatalf("readiness = %+v", r)
	}

	// An edit makes one Chapter stale.
	if err := editParagraph(e.store, e.bookID, e.chapter[1], 0, "Chương hai đã đổi."); err != nil {
		t.Fatal(err)
	}
	if r = readiness(); r.Ready != 1 || len(r.NotReady) != 1 || r.NotReady[0].State != "stale" || r.NotReady[0].Title != "Hai" {
		t.Fatalf("readiness = %+v", r)
	}

	// Excluding the stale Chapter makes the rest ready, and Publish agrees.
	excluded := book.LeaveOut
	if _, err := e.store.UpdateChapter(e.bookID, e.chapter[1], nil, &excluded); err != nil {
		t.Fatal(err)
	}
	if r = readiness(); r.Included != 1 || r.Ready != 1 || len(r.NotReady) != 0 {
		t.Fatalf("readiness = %+v", r)
	}
	if publishCode() != 202 {
		t.Fatal("publish must accept once readiness is clean")
	}
	e.mgr.Wait()

	if rec := call(t, e.studio, http.MethodGet, "/api/studio/books/aaaaaaaaaaaa/publish/readiness", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
}

func TestPublishReadinessNeedsAHostingTarget(t *testing.T) {
	h, _ := studioHandler(t)
	if rec := call(t, h, http.MethodGet, "/api/studio/books/aaaaaaaaaaaa/publish/readiness", ""); rec.Code != 404 {
		t.Fatalf("no target = %d", rec.Code)
	}
}

func TestReadinessListIsCapped(t *testing.T) {
	store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
	if err != nil {
		t.Fatal(err)
	}
	var chapters []book.NewChapter
	for i := 0; i < publish.MaxNotReadyListed+5; i++ {
		chapters = append(chapters, book.NewChapter{Title: "C", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Một câu."}}})
	}
	bk, err := store.Create(book.NewBook{Title: "Dài", Language: "vi", Chapters: chapters})
	if err != nil {
		t.Fatal(err)
	}
	r, err := publish.CheckReadiness(store, narrate.NewManager(store, &fakeTTS{}, copyEncoder{}), bk.ID)
	if err != nil || r.Included != publish.MaxNotReadyListed+5 || r.Ready != 0 || len(r.NotReady) != publish.MaxNotReadyListed {
		t.Fatalf("%+v %v", r.Included, err)
	}
}

func TestReadinessTreatsAMissingRecordAsNotReady(t *testing.T) {
	e := newE2E(t, testToken)
	e.narrate(t)
	dir, _ := e.store.Dir(e.bookID)
	// The state says ready only while the record exists; losing it must read as not ready, as in Prepare.
	if err := os.Remove(filepath.Join(dir, "audio", e.chapter[0]+".json")); err != nil {
		t.Fatal(err)
	}
	r, err := e.mgr.Readiness(e.bookID)
	if err != nil || r.Included != 2 || r.Ready != 1 || len(r.NotReady) != 1 || r.NotReady[0].ID != e.chapter[0] {
		t.Fatalf("%+v %v", r, err)
	}
	if rec := call(t, e.studio, http.MethodPost, "/api/studio/books/"+e.bookID+"/publish", ""); rec.Code != 400 {
		t.Fatalf("publish = %d", rec.Code)
	}
}

// editParagraph changes one paragraph the way the editor does: by saving the whole Chapter.
func editParagraph(store *book.Store, id, cid string, n int, text string) error {
	c, err := store.Open(id, cid)
	if err != nil {
		return err
	}
	save := book.TextSave{Base: c.Version, Title: c.Title, ReadAloud: c.HeadingTitle}
	for i, p := range c.Paragraphs {
		raw := book.RawParagraph{Kind: p.Kind, Text: p.Text()}
		if i == n {
			raw.Text = text
		}
		switch {
		case i > 0 || !c.HeadingTitle:
			save.Paragraphs = append(save.Paragraphs, raw)
		case i == n:
			save.Title = text
		}
	}
	_, err = store.SaveText(id, cid, save)
	return err
}
