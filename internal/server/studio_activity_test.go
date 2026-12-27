package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
)

func consoleStudio(t *testing.T) (http.Handler, *book.Store, *activity.Log, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := book.NewStore(filepath.Join(dir, "books"))
	if err != nil {
		t.Fatal(err)
	}
	log := activity.New(activity.Secrets{Dirs: []string{dir}})
	return New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{Books: store, Activity: log}), store, log, filepath.Join(dir, "books")
}

// reported is what was added to the Console since the mark.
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

func only(t *testing.T, log *activity.Log, since *int64) activity.Entry {
	t.Helper()
	got := reported(log, since)
	if len(got) != 1 {
		t.Fatalf("want one entry, got %+v", got)
	}
	return got[0]
}

func TestImportIsReported(t *testing.T) {
	h, _, log, _ := consoleStudio(t)
	var mark int64
	rec := upload(t, h, "story.txt", story)
	var sum bookSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &sum)
	got := reported(log, &mark)
	if len(got) != 2 || got[0].Kind != KindImportStarted || got[0].Name != "story.txt" || got[0].BookID != "" || got[0].Source != activity.SourceImport {
		t.Fatalf("%+v", got)
	}
	done := got[1]
	if done.Kind != KindImportDone || done.BookID != sum.ID || done.Count != sum.ChapterCount || done.Count == 0 || done.Level != activity.Info {
		t.Fatalf("%+v", done)
	}

	upload(t, h, "story.doc", "x")
	got = reported(log, &mark)
	if len(got) != 2 || got[1].Kind != KindImportFailed || got[1].Level != activity.Error || got[1].BookID != "" || !strings.Contains(got[1].Error, "unsupported file type") || strings.HasPrefix(got[1].Error, "invalid") {
		t.Fatalf("%+v", got)
	}

	upload(t, h, "", "")
	if e := only(t, log, &mark); e.Kind != KindImportFailed || e.Error == "" {
		t.Fatalf("%+v", e)
	}

	// Two imports run already.
	importSlots <- struct{}{}
	importSlots <- struct{}{}
	upload(t, h, "story.txt", story)
	<-importSlots
	<-importSlots
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("a refusal because an import runs is not news: %+v", got)
	}
}

// halfUpload is a browser that goes away in the middle of the file.
func halfUpload(t *testing.T, h http.Handler, stop error) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "long.txt")
	_, _ = fw.Write([]byte(strings.Repeat("Một câu. ", 10000)))
	req := localRequest(http.MethodPost, "/api/studio/books", io.MultiReader(bytes.NewReader(body.Bytes()[:body.Len()/2]), errReader{stop}))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	h.ServeHTTP(httptest.NewRecorder(), req)
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestImportThatStopsHalfWayIsReported(t *testing.T) {
	h, _, log, _ := consoleStudio(t)
	var mark int64
	halfUpload(t, h, io.ErrUnexpectedEOF)
	got := reported(log, &mark)
	if len(got) != 2 || got[0].Kind != KindImportStarted || got[1].Kind != KindImportCancelled || got[1].Name != "long.txt" {
		t.Fatalf("%+v", got)
	}
	halfUpload(t, h, errors.New("broken disk"))
	if got := reported(log, &mark); len(got) != 2 || got[1].Kind != KindImportFailed {
		t.Fatalf("%+v", got)
	}
}

func TestTextChangesAreReported(t *testing.T) {
	h, store, log, _ := consoleStudio(t)
	d := uploadStory(t, h)
	base := "/api/studio/books/" + d.ID
	one, two := d.Chapters[0], d.Chapters[1]
	var mark int64
	reported(log, &mark)

	want := func(kind, chapterID string) activity.Entry {
		t.Helper()
		e := only(t, log, &mark)
		if e.Source != activity.SourceText || e.Kind != kind || e.BookID != d.ID || e.ChapterID != chapterID {
			t.Fatalf("want %s of %q: %+v", kind, chapterID, e)
		}
		return e
	}
	ok := func(kind, chapterID string) activity.Entry {
		t.Helper()
		e := want(kind, chapterID)
		if e.State != "" || e.Level != activity.Info || e.Error != "" {
			t.Fatalf("%+v", e)
		}
		return e
	}
	failed := func(kind, chapterID string) {
		t.Helper()
		e := want(kind, chapterID)
		if e.State != "failed" || e.Level != activity.Error || e.Error == "" {
			t.Fatalf("%+v", e)
		}
	}

	call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/split-many", `{"paragraphs":[99]}`)
	failed(KindSplit, one.ID)
	rec := call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/split-many", `{"paragraphs":[1]}`)
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	if e := ok(KindSplit, one.ID); e.Count != 1 || e.ChapterTitle != one.Title {
		t.Fatalf("%+v", e)
	}
	if rec := call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/merge-next", ""); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	ok(KindMerge, one.ID)
	call(t, h, http.MethodPost, base+"/chapters/"+two.ID+"/merge-next", "")
	failed(KindMerge, two.ID)

	// At the cursor, and back.
	open, err := store.Open(d.ID, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/split-at", `{"base":"old","paragraph":1}`)
	failed(KindSplit, one.ID)
	place, _ := json.Marshal(book.SplitPlace{Base: open.Version, Paragraph: 1, Text: open.Paragraphs[1].Text()})
	rec = call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/split-at", string(place))
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	var made book.ChapterMeta
	_ = json.Unmarshal(rec.Body.Bytes(), &made)
	if e := ok(KindSplit, made.ID); e.ChapterTitle != made.Title {
		t.Fatalf("%+v", e)
	}
	if rec := call(t, h, http.MethodPost, base+"/chapters/"+made.ID+"/split-at/undo", ""); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	if e := ok(KindSplitUndone, made.ID); e.ChapterTitle != made.Title {
		t.Fatalf("the title of the Chapter that is gone: %+v", e)
	}
	call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/split-at/undo", "")
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("there was nothing to undo: %+v", got)
	}

	call(t, h, http.MethodPost, base+"/split-bulk", `{"cuts":[{"chapter":"`+one.ID+`","paragraphs":[99]}]}`)
	failed(KindBulkSplit, "")
	if rec := call(t, h, http.MethodPost, base+"/split-bulk", `{"cuts":[{"chapter":"`+one.ID+`","paragraphs":[1]}]}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if e := ok(KindBulkSplit, ""); e.Count != 1 {
		t.Fatalf("%+v", e)
	}
	if rec := call(t, h, http.MethodPost, base+"/split-bulk/undo", ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if e := ok(KindBulkUndone, ""); e.Count == 0 {
		t.Fatalf("%+v", e)
	}

	// Versions.
	if err := editParagraph(store, d.ID, one.ID, 0, "Một câu đã sửa."); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/versions/99/restore", `{"base":""}`); rec.Code != http.StatusNotFound {
		t.Fatal(rec.Body)
	}
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("nothing was tried: %+v", got)
	}
	versions, err := store.Versions(d.ID, one.ID)
	if err != nil || len(versions) == 0 {
		t.Fatalf("no version to restore: %v", err)
	}
	open, _ = store.Open(d.ID, one.ID)
	n := itoa(versions[0].N)
	call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/versions/"+n+"/restore", `{"base":"old"}`)
	failed(KindRestored, one.ID)
	if rec := call(t, h, http.MethodPost, base+"/chapters/"+one.ID+"/versions/"+n+"/restore", `{"base":"`+open.Version+`"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if e := ok(KindRestored, one.ID); e.Count != versions[0].N {
		t.Fatalf("%+v", e)
	}

	if rec := call(t, h, http.MethodDelete, base+"/chapters/"+two.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	if e := ok(KindChapterDeleted, two.ID); e.ChapterTitle != two.Title {
		t.Fatalf("%+v", e)
	}
	call(t, h, http.MethodDelete, base+"/chapters/"+one.ID, "")
	failed(KindChapterDeleted, one.ID) // a Book needs a Chapter

	// The Introduction follows the Book details.
	if rec := call(t, h, http.MethodPost, base+"/introduction", ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("a new Introduction is not a rewritten one: %+v", got)
	}
	call(t, h, http.MethodPut, base, `{"title":"Tên mới","author":"Ai","language":"vi"}`)
	e := only(t, log, &mark)
	if e.Kind != KindIntroduction || e.BookID != d.ID || e.ChapterID == "" || e.ChapterTitle == "" || e.Source != activity.SourceText {
		t.Fatalf("%+v", e)
	}
	call(t, h, http.MethodPut, base, `{"title":"Tên mới","author":"Ai","language":"vi"}`)
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("unchanged: %+v", got)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestReflowIsReported(t *testing.T) {
	h, store, log, _ := consoleStudio(t)
	long := strings.Repeat("Một câu khá dài để đoạn này vượt quá giới hạn của một đoạn văn. ", 40)
	m, err := store.Create(book.NewBook{Title: "T", Language: "vi", Chapters: []book.NewChapter{
		{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: long}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/studio/books/" + m.ID + "/reflow"
	var mark int64
	var preview struct {
		Chapters []book.ReflowChapter `json:"chapters"`
	}
	_ = json.Unmarshal(call(t, h, http.MethodPost, base+"/preview", "").Body.Bytes(), &preview)
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("a preview changes nothing: %+v", got)
	}
	call(t, h, http.MethodPost, base, `{"chapters":[{"chapter":"`+m.Chapters[0].ID+`","version":"old","breaks":[1]}]}`)
	if e := only(t, log, &mark); e.Kind != KindReflow || e.State != "failed" || e.BookID != m.ID || e.ChapterID != m.Chapters[0].ID {
		t.Fatalf("%+v", e)
	}
	choices, _ := json.Marshal(map[string]any{"chapters": choicesOf(preview.Chapters)})
	if rec := call(t, h, http.MethodPost, base, string(choices)); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if e := only(t, log, &mark); e.Kind != KindReflow || e.State != "" || e.Count != 1 {
		t.Fatalf("%+v", e)
	}
	if rec := call(t, h, http.MethodDelete, base, ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if e := only(t, log, &mark); e.Kind != KindReflowUndone || e.Count != 1 || e.BookID != m.ID {
		t.Fatalf("%+v", e)
	}
}

func choicesOf(found []book.ReflowChapter) []book.ReflowChoice {
	var out []book.ReflowChoice
	for _, c := range found {
		out = append(out, book.ReflowChoice{Chapter: c.Chapter, Version: c.Version, Breaks: c.Breaks})
	}
	return out
}

// goneWriter is a browser that stopped the download.
type goneWriter struct{ header http.Header }

func (w *goneWriter) Header() http.Header       { return w.header }
func (w *goneWriter) WriteHeader(int)           {}
func (w *goneWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestExportIsReported(t *testing.T) {
	h, _, log, dir := consoleStudio(t)
	d := uploadStory(t, h)
	target := "/api/studio/books/" + d.ID + "/export.epub"
	var mark int64
	reported(log, &mark)

	rec := call(t, h, http.MethodGet, target, "")
	if e := only(t, log, &mark); e.Kind != KindExportDone || e.Source != activity.SourceExport || e.BookID != d.ID || e.Bytes != int64(rec.Body.Len()) || e.Count != 2 {
		t.Fatalf("%+v (%d bytes sent)", e, rec.Body.Len())
	}
	call(t, h, http.MethodGet, "/api/studio/books/"+d.ID+"/export/check", "")
	call(t, h, http.MethodHead, target, "")
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("%+v", got)
	}

	abort := func(serve func()) {
		defer func() {
			if p := recover(); p != http.ErrAbortHandler {
				t.Fatalf("panic = %v", p)
			}
		}()
		serve()
	}
	abort(func() {
		h.ServeHTTP(&goneWriter{header: http.Header{}}, localRequest(http.MethodGet, target, nil))
	})
	if e := only(t, log, &mark); e.Kind != KindExportCancelled || e.BookID != d.ID {
		t.Fatalf("%+v", e)
	}

	if err := os.Remove(filepath.Join(dir, d.ID, "chapters", d.Chapters[1].ID+".json")); err != nil {
		t.Fatal(err)
	}
	abort(func() { call(t, h, http.MethodGet, target, "") })
	if e := only(t, log, &mark); e.Kind != KindExportFailed || e.BookID != d.ID || e.Level != activity.Error || e.Error == "" || strings.Contains(e.Error+e.Details, dir) {
		t.Fatalf("%+v", e)
	}

	call(t, h, http.MethodPatch, "/api/studio/books/"+d.ID+"/chapters", `{"ids":["`+d.Chapters[0].ID+`","`+d.Chapters[1].ID+`"],"choice":"leaveOut"}`)
	call(t, h, http.MethodGet, target, "")
	if e := only(t, log, &mark); e.Kind != KindExportFailed || e.BookID != d.ID {
		t.Fatalf("%+v", e)
	}
}

func TestARequestThatFailsInsideTheServerIsReportedOnce(t *testing.T) {
	h, _, log, dir := consoleStudio(t)
	d := uploadStory(t, h)
	cid := d.Chapters[0].ID
	var mark int64
	reported(log, &mark)

	call(t, h, http.MethodGet, "/api/studio/books/0000000000000000", "")
	if got := reported(log, &mark); len(got) != 0 {
		t.Fatalf("not found is not a failure of the server: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, d.ID, "chapters", cid+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if rec := call(t, h, http.MethodGet, "/api/studio/books/"+d.ID+"/chapters/"+cid+"?token=abc", ""); rec.Code != 500 {
			t.Fatal(rec.Code, rec.Body)
		}
	}
	e := only(t, log, &mark)
	if e.Kind != KindRequestFailed || e.Source != activity.SourceStudio || e.Level != activity.Error || e.BookID != d.ID || e.ChapterID != cid || e.ChapterTitle != d.Chapters[0].Title ||
		e.Name != "GET /api/studio/books/{id}/chapters/{cid}" || e.Error == "" || strings.Contains(e.Name+e.Error+e.Details, "abc") {
		t.Fatalf("%+v", e)
	}
}

func TestAPanicInAHandlerIsReportedAndStillEndsTheRequest(t *testing.T) {
	log := activity.New(activity.Secrets{})
	f := &failures{log: log, seen: map[string]time.Time{}}
	h := f.observe(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }), nil)
	func() {
		defer func() {
			if recover() != "boom" {
				t.Fatal("the panic did not go on")
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), localRequest(http.MethodGet, "/x", nil))
	}()
	if got := log.Entries(); len(got) != 1 || got[0].Kind != KindRequestFailed || got[0].Error != "panic: boom" {
		t.Fatalf("%+v", got)
	}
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

// Every failure that can quote a secret is forced, then the list and the stream are searched.
func TestNoSecretReachesTheListOrTheStream(t *testing.T) {
	const ttsToken, publishToken, password = "tts-secret-token-42", "publish-secret-token-43", "hunter2-password"
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		body, _ := io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "rejected " + r.Header.Get("Authorization") + " " + r.URL.String() + " " + string(body) + " " + ttsToken + " " + publishToken})
	})
	service := httptest.NewServer(echo)
	defer service.Close()
	ttsURL := strings.Replace(service.URL, "://", "://studio:"+password+"@", 1) + "/?sig=" + password
	cfg := config.Config{Mode: config.ModeStudio, TTSURL: ttsURL, TTSToken: ttsToken, PublishURL: service.URL, PublishToken: publishToken, DataDir: t.TempDir()}
	log := NewActivity(cfg)
	log.Report(activity.Entry{Kind: "x", Error: "GET " + ttsURL + " with " + ttsToken, Details: "Authorization: Bearer " + publishToken})

	h, _, mgr := narrationHandler(t, &fakeTTS{synthErr: errors.New("boom Bearer " + ttsToken + " " + ttsURL + " " + publishToken)}, true)
	mgr.UseLog(log)
	d := uploadStory(t, h)
	if err := mgr.Start(d.ID, nil); err == nil {
		t.Fatal("no voice yet")
	}
	call(t, h, http.MethodPut, "/api/studio/books/"+d.ID+"/voice", `{"voice":"a","speed":1}`)
	if err := mgr.Start(d.ID, nil); err != nil {
		t.Fatal(err)
	}
	mgr.Wait()
	client := publish.NewClient(service.URL, publishToken)
	err := client.Unpublish(context.Background(), d.ID)
	log.Report(activity.Entry{Kind: "y", Error: err.Error()})

	list, _ := json.Marshal(log.Entries())
	rec := httptest.NewRecorder()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	(&studioEvents{log: log}).stream(rec, localRequest(http.MethodGet, "/api/studio/events", nil).WithContext(ctx))
	for _, where := range []string{string(list), rec.Body.String()} {
		if !strings.Contains(where, "boom") || !strings.Contains(where, "rejected") {
			t.Fatalf("the failures were not reported: %s", where)
		}
		for _, secret := range []string{ttsToken, publishToken, password, "studio:"} {
			if strings.Contains(where, secret) {
				t.Errorf("%q is in %s", secret, where)
			}
		}
	}
}

func TestARefusedTextChangeIsAWarning(t *testing.T) {
	_, store, log, _ := consoleStudio(t)
	m, err := store.Create(book.NewBook{Title: "T", Language: "vi", Chapters: []book.NewChapter{
		{Title: "Một", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "a"}}},
		{Title: "Hai", Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "b"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[1].ID
	routes := []struct{ method, path, body, kind, chapter string }{
		{http.MethodDelete, "/chapters/" + cid, "", KindChapterDeleted, cid},
		{http.MethodPost, "/split-bulk", `{"cuts":[]}`, KindBulkSplit, ""},
		{http.MethodPost, "/split-bulk/undo", "", KindBulkUndone, ""},
		{http.MethodPost, "/chapters/" + cid + "/split-at/undo", "", KindSplitUndone, cid},
	}
	var mark int64
	for name, jobs := range map[string]studioJobs{
		"narration": {narrating: func(string) bool { return true }},
		"publish":   {publishing: func(string) bool { return true }},
	} {
		mux := http.NewServeMux()
		registerStudioBooks(mux, store, jobs, log)
		for _, r := range routes {
			if name == "publish" && strings.HasPrefix(r.path, "/split-bulk") {
				continue // these wait only for narration
			}
			rec := call(t, mux, r.method, "/api/studio/books/"+m.ID+r.path, r.body)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), name) {
				t.Fatalf("%s %s: %d %s", name, r.path, rec.Code, rec.Body)
			}
			e := only(t, log, &mark)
			if e.Kind != r.kind || e.BookID != m.ID || e.ChapterID != r.chapter || e.Level != activity.Warning || e.State != "failed" || !strings.Contains(e.Error, name) {
				t.Fatalf("%s %s: %+v", name, r.path, e)
			}
		}
	}
}

// readOnly makes a folder refuse changes for the rest of the test.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}

func TestOneFailureGivesOneEntry(t *testing.T) {
	t.Run("import and text change", func(t *testing.T) {
		h, _, log, dir := consoleStudio(t)
		d := uploadStory(t, h)
		var mark int64
		reported(log, &mark)
		readOnly(t, dir)
		readOnly(t, filepath.Join(dir, d.ID))
		if rec := upload(t, h, "story.txt", story); rec.Code != http.StatusInternalServerError {
			t.Fatal(rec.Code)
		}
		if got := reported(log, &mark); len(got) != 2 || got[1].Kind != KindImportFailed {
			t.Fatalf("%+v", got)
		}
		if rec := call(t, h, http.MethodDelete, "/api/studio/books/"+d.ID+"/chapters/"+d.Chapters[1].ID, ""); rec.Code != http.StatusInternalServerError {
			t.Fatal(rec.Code, rec.Body)
		}
		if e := only(t, log, &mark); e.Kind != KindChapterDeleted {
			t.Fatalf("%+v", e)
		}
	})
	t.Run("publish", func(t *testing.T) {
		_, store, log, _ := consoleStudio(t)
		m := newNarrationBook(t, store)
		dir, err := store.Dir(m.ID)
		if err != nil {
			t.Fatal(err)
		}
		// A record that cannot be read: a folder under its name.
		if err := os.MkdirAll(filepath.Join(dir, "audio", m.Chapters[0].ID+".json"), 0o700); err != nil {
			t.Fatal(err)
		}
		manager := publish.NewManager(store, narrate.NewManager(store, &fakeTTS{}, copyEncoder{}), publish.NewClient("http://127.0.0.1:1", "t"))
		manager.UseReporter(log)
		mux := http.NewServeMux()
		registerStudioPublish(mux, manager)
		h := (&failures{log: log, seen: map[string]time.Time{}}).observe(mux, store)
		var mark int64
		reported(log, &mark)
		if rec := call(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/publish", ""); rec.Code != http.StatusInternalServerError {
			t.Fatal(rec.Code, rec.Body)
		}
		if e := only(t, log, &mark); e.Kind != publish.KindFailed || e.BookID != m.ID {
			t.Fatalf("%+v", e)
		}
	})
	t.Run("clear audio", func(t *testing.T) {
		store, err := book.NewStore(filepath.Join(t.TempDir(), "books"))
		if err != nil {
			t.Fatal(err)
		}
		log := NewActivity(config.Config{})
		mgr := narrate.NewManager(store, &fakeTTS{}, copyEncoder{})
		h := New(config.Config{Mode: config.ModeStudio}, nil, "x", Deps{Books: store, Activity: log,
			Narration: &Narration{TTS: &fakeTTS{}, Manager: mgr, FFmpegAvailable: func() bool { return true }}})
		d := uploadStory(t, h)
		dir, err := store.Dir(d.ID)
		if err != nil {
			t.Fatal(err)
		}
		cache := filepath.Join(dir, "cache", "tts", d.Chapters[0].ID)
		if err := os.MkdirAll(cache, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cache, "x.wav"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		readOnly(t, cache)
		var mark int64
		reported(log, &mark)
		for path, kind := range map[string]string{"/narration/audio": narrate.EventAudioClearFailed, "/narration/cache": narrate.EventCacheClearFailed} {
			if rec := call(t, h, http.MethodDelete, "/api/studio/books/"+d.ID+path, ""); rec.Code != http.StatusInternalServerError {
				t.Fatal(path, rec.Code, rec.Body)
			}
			if e := only(t, log, &mark); e.Kind != kind || e.BookID != d.ID || e.Level != activity.Error {
				t.Fatalf("%+v", e)
			}
		}
	})
}
