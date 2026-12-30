package studio

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
)

func TestIntroductionRoutesAndVoiceName(t *testing.T) {
	h, store, _ := narrationHandler(t, &fakeTTS{}, true)
	bk := newNarrationBook(t, store)
	base := "/api/studio/books/" + bk.ID

	rec := call(t, h, http.MethodPost, base+"/introduction", "")
	var meta book.ChapterMeta
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil || rec.Code != 200 || meta.Kind != book.KindIntroduction || meta.Title != "Giới thiệu" {
		t.Fatalf("add = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodPut, base+"/voice", `{"voice":"xiaoao","speed":1,"voiceName":"Tiểu Áo"}`); rec.Code != 200 {
		t.Fatalf("voice = %d %s", rec.Code, rec.Body)
	}
	if rec = call(t, h, http.MethodGet, base+"/chapters/"+meta.ID, ""); !strings.Contains(rec.Body.String(), "Giọng đọc: Tiểu Áo.") {
		t.Fatalf("text = %s", rec.Body)
	}
	if rec = call(t, h, http.MethodPost, base+"/introduction", `{"voiceName":"Khác"}`); rec.Code != 200 {
		t.Fatalf("again = %d %s", rec.Code, rec.Body)
	}
	if m, _ := store.Get(bk.ID); m.VoiceName != "Khác" || len(m.Chapters) != 2 {
		t.Fatalf("manifest = %+v", m)
	}
	if rec = call(t, h, http.MethodPost, base+"/introduction", `{"bogus":1}`); rec.Code != 400 {
		t.Fatalf("unknown field = %d", rec.Code)
	}
	if rec = call(t, h, http.MethodPost, "/api/studio/books/aaaaaaaaaaaa/introduction", ""); rec.Code != 404 {
		t.Fatalf("unknown book = %d", rec.Code)
	}
}

func TestDeleteChapterRoute(t *testing.T) {
	gate := make(chan struct{})
	h, store, mgr := narrationHandler(t, &fakeTTS{gate: gate}, true)
	bk := newNarrationBook(t, store)
	base := "/api/studio/books/" + bk.ID
	only := base + "/chapters/" + bk.Chapters[0].ID
	if rec := call(t, h, http.MethodDelete, only, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "at least one chapter") {
		t.Fatalf("only chapter = %d %s", rec.Code, rec.Body)
	}
	intro, err := store.AddIntroduction(bk.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// The Introduction does not count: the last Chapter of the text stays, and the Introduction can go.
	if rec := call(t, h, http.MethodDelete, only, ""); rec.Code != 400 || !strings.Contains(rec.Body.String(), "at least one chapter") {
		t.Fatalf("last chapter of the text = %d %s", rec.Code, rec.Body)
	}
	introURL := base + "/chapters/" + intro.ID
	if _, err := store.SetVoice(bk.ID, "v", 1); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Start(bk.ID, nil); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, h, http.MethodDelete, introURL, ""); rec.Code != 409 {
		t.Fatalf("while narrating = %d %s", rec.Code, rec.Body)
	}
	// The manager refuses too, for a job that starts after the route looked.
	if err := mgr.DeleteChapter(bk.ID, intro.ID); !errors.Is(err, narrate.ErrBusy) {
		t.Fatalf("manager while narrating = %v", err)
	}
	mgr.Cancel()
	close(gate)
	mgr.Wait()
	if rec := call(t, h, http.MethodDelete, introURL, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	// A paused job forgets the Chapter.
	if j := mgr.Job(bk.ID); j != nil {
		for _, id := range append(j.Plan, j.Finished...) {
			if id == intro.ID {
				t.Fatalf("job still names it: %+v", j)
			}
		}
	}
	if rec := call(t, h, http.MethodDelete, introURL, ""); rec.Code != 404 {
		t.Fatalf("gone = %d", rec.Code)
	}
}

// Excluding every Chapter of the text leaves nothing to publish, although the Introduction is still included.
func TestTheIntroductionAloneIsNotPublished(t *testing.T) {
	_, store, mgr := narrationHandler(t, &fakeTTS{}, true)
	bk := newNarrationBook(t, store)
	if _, err := store.AddIntroduction(bk.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SetChoice(bk.ID, []string{bk.Chapters[0].ID}, book.LeaveOut); err != nil {
		t.Fatal(err)
	}
	r, err := publish.CheckReadiness(store, mgr, "", bk.ID)
	if err != nil || r.Included != 0 {
		t.Fatalf("readiness = %+v, %v", r, err)
	}
	if _, err := publish.Prepare(store, mgr, "", bk.ID); !errors.Is(err, publish.ErrNotReady) {
		t.Fatalf("prepare = %v", err)
	}
}

func TestDeleteChapterWaitsForAPublish(t *testing.T) {
	_, store := studioHandler(t)
	bk := newNarrationBook(t, store)
	mux := http.NewServeMux()
	registerStudioBooks(mux, store, studioJobs{publishing: func(string) bool { return true }}, nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, localRequest(http.MethodDelete, "/api/studio/books/"+bk.ID+"/chapters/"+bk.Chapters[0].ID, nil))
	if rr.Code != 409 || !strings.Contains(rr.Body.String(), "publish") {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
}

func TestSetFrontPagesRoute(t *testing.T) {
	h, store := studioHandler(t)
	bk := newNarrationBook(t, store)
	url := "/api/studio/books/" + bk.ID + "/chapters"
	if rec := call(t, h, http.MethodPatch, url, `{"ids":["`+bk.Chapters[0].ID+`"],"choice":"leaveOut","openingPages":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	m, _ := store.Get(bk.ID)
	if !m.Chapters[0].Excluded || !m.Chapters[0].OpeningPages {
		t.Fatalf("chapter = %+v", m.Chapters[0])
	}
}

func TestSetFrontPagesRefusesTheIntroduction(t *testing.T) {
	h, store := studioHandler(t)
	bk := newNarrationBook(t, store)
	intro, err := store.AddIntroduction(bk.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"ids":["` + bk.Chapters[0].ID + `","` + intro.ID + `"],"choice":"leaveOut","openingPages":true}`
	if rec := call(t, h, http.MethodPatch, "/api/studio/books/"+bk.ID+"/chapters", body); rec.Code != 400 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	m, _ := store.Get(bk.ID)
	for _, c := range m.Chapters {
		if c.Excluded || c.OpeningPages {
			t.Fatalf("changed: %+v", c)
		}
	}
}
