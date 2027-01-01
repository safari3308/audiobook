package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/spellcheck"
)

func spellJSON(t *testing.T, h http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Host = "127.0.0.1:9393"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSpellcheckAndDictionaryRoutes(t *testing.T) {
	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	m, err := store.Create(book.NewBook{
		Title:    "Vietnamese Novel",
		Language: "vi",
		Chapters: []book.NewChapter{
			{
				Title:      "Ch 1",
				Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Một ngườii sử lý Kaelor và Vocadock cùng API."}},
			},
			{
				Title:      "Skipped",
				Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "trưòmg"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid1, cid2 := m.Chapters[0].ID, m.Chapters[1].ID
	leaveOut := book.LeaveOut
	if _, err := store.UpdateChapter(m.ID, cid2, nil, &leaveOut); err != nil {
		t.Fatal(err)
	}

	h := New(studiocfg.Config{}, nil, "test", Deps{Books: store})

	// Whole-book scan skips Leave out chapters by default.
	rec := spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/spellcheck", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("spellcheck book = %d %s", rec.Code, rec.Body)
	}
	var sum spellcheck.BookSpellSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Chapters) != 1 || sum.Chapters[0].ChapterID != cid1 {
		t.Fatalf("expected only cid1 in summary, got %+v", sum.Chapters)
	}

	// includeExcluded=true includes Leave out chapters.
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/spellcheck?includeExcluded=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("spellcheck includeExcluded = %d %s", rec.Code, rec.Body)
	}
	sum = spellcheck.BookSpellSummary{}
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Chapters) != 2 {
		t.Fatalf("expected 2 chapters with includeExcluded=true, got %+v", sum.Chapters)
	}

	// Book dictionary add + studio dictionary add clear flagged names.
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/dictionary", map[string]any{"word": "Kaelor"})
	if rec.Code != http.StatusOK {
		t.Fatalf("add book dict = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/dictionary", map[string]any{"word": "Vocadock"})
	if rec.Code != http.StatusOK {
		t.Fatalf("add studio dict = %d %s", rec.Code, rec.Body)
	}

	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/chapters/"+cid1+"/spellcheck", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("spellcheck chapter = %d %s", rec.Code, rec.Body)
	}
	var chRes spellcheck.CheckResult
	if err := json.Unmarshal(rec.Body.Bytes(), &chRes); err != nil {
		t.Fatal(err)
	}
	var origs []string
	for _, iss := range chRes.Issues {
		origs = append(origs, iss.Original)
	}
	if !slices.Equal(origs, []string{"ngườii", "sử lý"}) {
		t.Fatalf("chapter issues after dict = %v, want [ngườii sử lý]", origs)
	}

	// Disable allowEnglish -> API is now flagged.
	allowFalse := false
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/dictionary", map[string]any{"allowEnglish": &allowFalse})
	if rec.Code != http.StatusOK {
		t.Fatalf("disable allowEnglish = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/chapters/"+cid1+"/spellcheck", map[string]any{
		"paragraphs": []string{"Dùng API mới."},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("draft spellcheck = %d %s", rec.Code, rec.Body)
	}
	chRes = spellcheck.CheckResult{}
	if err := json.Unmarshal(rec.Body.Bytes(), &chRes); err != nil {
		t.Fatal(err)
	}
	if len(chRes.Issues) != 1 || chRes.Issues[0].Original != "API" {
		t.Fatalf("expected API flagged when allowEnglish=false, got %+v", chRes.Issues)
	}

	// GET & DELETE book and studio dictionaries.
	if rec := spellJSON(t, h, http.MethodGet, "/api/studio/books/"+m.ID+"/dictionary", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET book dict = %d %s", rec.Code, rec.Body)
	}
	if rec := spellJSON(t, h, http.MethodDelete, "/api/studio/books/"+m.ID+"/dictionary?word="+url.QueryEscape("Kaelor"), nil); rec.Code != http.StatusOK {
		t.Fatalf("DELETE book dict = %d %s", rec.Code, rec.Body)
	}
	if rec := spellJSON(t, h, http.MethodGet, "/api/studio/dictionary", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET studio dict = %d %s", rec.Code, rec.Body)
	}
	if rec := spellJSON(t, h, http.MethodDelete, "/api/studio/dictionary", map[string]string{"word": "Vocadock"}); rec.Code != http.StatusOK {
		t.Fatalf("DELETE studio dict = %d %s", rec.Code, rec.Body)
	}
	if rec := spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/dictionary", map[string]any{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty POST book dict = %d, want 400", rec.Code)
	}
	if rec := spellJSON(t, h, http.MethodDelete, "/api/studio/dictionary", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty DELETE studio dict = %d, want 400", rec.Code)
	}

	// Apply-all on saved chapter.
	open, err := store.Open(m.ID, cid1)
	if err != nil {
		t.Fatal(err)
	}
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/chapters/"+cid1+"/spellcheck", nil)
	chRes = spellcheck.CheckResult{}
	if err := json.Unmarshal(rec.Body.Bytes(), &chRes); err != nil {
		t.Fatal(err)
	}
	var reps []book.SpellReplacement
	for _, iss := range chRes.Issues {
		if len(iss.Suggestions) > 0 {
			reps = append(reps, book.SpellReplacement{
				ParagraphIndex: iss.ParagraphIndex,
				Start:          iss.Start,
				End:            iss.End,
				Original:       iss.Original,
				Replacement:    iss.Suggestions[0],
			})
		}
	}
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/chapters/"+cid1+"/spellcheck/apply-all", map[string]any{
		"base":         open.Version,
		"replacements": reps,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply-all = %d %s", rec.Code, rec.Body)
	}
	var appliedResp struct {
		Chapter book.OpenChapter `json:"chapter"`
		Applied int              `json:"applied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &appliedResp); err != nil {
		t.Fatal(err)
	}
	if appliedResp.Applied < 2 {
		t.Fatalf("expected >= 2 replacements applied, got %d", appliedResp.Applied)
	}

	// Stale base returns 409 Conflict with current chapter.
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/books/"+m.ID+"/chapters/"+cid1+"/spellcheck/apply-all", map[string]any{
		"base":         open.Version,
		"replacements": reps,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale apply-all = %d %s, want 409", rec.Code, rec.Body)
	}

	// Busy narration job returns 409 Conflict.
	busyH := New(studiocfg.Config{}, nil, "test", Deps{Books: store})
	_ = busyH
	sb := &studioBooks{
		store:      store,
		studioJobs: studioJobs{narrating: func(string) bool { return true }},
	}
	mux := http.NewServeMux()
	sb.registerSpellcheck(mux)
	busyRec := spellJSON(t, mux, http.MethodPost, "/api/studio/books/"+m.ID+"/chapters/"+cid1+"/spellcheck/apply-all", map[string]any{
		"base":         appliedResp.Chapter.Version,
		"replacements": nil,
	})
	if busyRec.Code != http.StatusConflict {
		t.Fatalf("busy apply-all = %d %s, want 409", busyRec.Code, busyRec.Body)
	}
}
