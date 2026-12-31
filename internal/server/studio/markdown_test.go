package studio

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
)

func TestMarkdownEndpoints(t *testing.T) {
	store, m := longBook(t)
	log := activity.New(activity.Secrets{})
	mux := http.NewServeMux()
	registerStudioBooks(mux, store, studioJobs{}, log)
	baseURL := "/api/studio/books/" + m.ID + "/chapters/" + m.Chapters[0].ID + "/markdown"

	// Export
	rec := call(t, mux, http.MethodGet, baseURL, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d %s", rec.Code, rec.Body)
	}
	var exported struct {
		Version  string `json:"version"`
		Markdown string `json:"markdown"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &exported); err != nil || exported.Version == "" || exported.Markdown == "" {
		t.Fatalf("exported = %+v, err = %v", exported, err)
	}

	// Missing chapter returns 404.
	if rec := call(t, mux, http.MethodGet, "/api/studio/books/"+m.ID+"/chapters/aaaaaaaaaaaa/markdown", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing export = %d", rec.Code)
	}

	// Preview unchanged
	prevBody, _ := json.Marshal(map[string]string{"markdown": exported.Markdown})
	rec = call(t, mux, http.MethodPost, baseURL+"/preview", string(prevBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	var prev book.MarkdownPreview
	if err := json.Unmarshal(rec.Body.Bytes(), &prev); err != nil || prev.Summary.Changed {
		t.Fatalf("preview = %+v, err = %v", prev, err)
	}

	// Preview invalid JSON / empty markdown -> 400
	for _, body := range []string{`{`, `{"markdown":""}`, `{"markdown":"   \n  "}`} {
		if rec := call(t, mux, http.MethodPost, baseURL+"/preview", body); rec.Code != http.StatusBadRequest {
			t.Errorf("preview %s = %d %s, want 400", body, rec.Code, rec.Body)
		}
	}

	// Apply invalid JSON / empty markdown -> 400
	for _, body := range []string{`{`, `{"base":"` + exported.Version + `","markdown":""}`} {
		if rec := call(t, mux, http.MethodPost, baseURL+"/apply", body); rec.Code != http.StatusBadRequest {
			t.Errorf("apply %s = %d %s, want 400", body, rec.Code, rec.Body)
		}
	}

	// Apply happy path
	newMD := "## Proofread Heading\n\nProofread **body** text."
	applyBody, _ := json.Marshal(map[string]string{"base": exported.Version, "markdown": newMD})
	rec = call(t, mux, http.MethodPost, baseURL+"/apply", string(applyBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	var updated book.OpenChapter
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil || updated.Version == exported.Version {
		t.Fatalf("updated = %+v, err = %v", updated, err)
	}

	// Console log contains KindMarkdownApplied entry.
	entries := log.Entries()
	found := false
	for _, e := range entries {
		if e.Kind == KindMarkdownApplied && e.BookID == m.ID && e.ChapterID == m.Chapters[0].ID && e.State == "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected %q Console entry, got %+v", KindMarkdownApplied, entries)
	}

	// Stale base with different content returns 409 with current OpenChapter.
	staleBody, _ := json.Marshal(map[string]string{"base": exported.Version, "markdown": "## Proofread Heading\n\nConflicting **body** text."})
	rec = call(t, mux, http.MethodPost, baseURL+"/apply", string(staleBody))
	var conflict struct {
		Error   string           `json:"error"`
		Current book.OpenChapter `json:"current"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil || rec.Code != http.StatusConflict || conflict.Current.Version != updated.Version {
		t.Fatalf("conflict = %d %s, err = %v", rec.Code, rec.Body, err)
	}
}

func TestMarkdownApplyWaitsForJobs(t *testing.T) {
	store, m := longBook(t)
	url := "/api/studio/books/" + m.ID + "/chapters/" + m.Chapters[0].ID + "/markdown/apply"
	busy := func(err error) func(string, func() error) error {
		return func(string, func() error) error { return err }
	}
	yes := func(string) bool { return true }
	for name, jobs := range map[string]studioJobs{
		"narrating":       {narrating: yes},
		"publishing":      {publishing: yes},
		"narration holds": {narrationIdle: busy(narrate.ErrBusy)},
		"publish holds":   {publishIdle: busy(publish.ErrBusy)},
	} {
		mux := http.NewServeMux()
		registerStudioBooks(mux, store, jobs, activity.New(activity.Secrets{}))
		rec := call(t, mux, http.MethodPost, url, `{"base":"x.y","markdown":"New text."}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "is running") {
			t.Errorf("%s = %d %s, want 409 busy", name, rec.Code, rec.Body)
		}
	}
}
