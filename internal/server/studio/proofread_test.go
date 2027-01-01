package studio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/spellcheck"
)

func waitForEntry(t *testing.T, log *activity.Log, kind string) activity.Entry {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, e := range log.Entries() {
			if e.Kind == kind {
				return e
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for activity entry %q; got %+v", kind, log.Entries())
	return activity.Entry{}
}

func TestLLMSettingsAndCheckRoutes(t *testing.T) {
	var seenAuth atomic.Value
	seenAuth.Store("")
	var refuse atomic.Bool
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		if refuse.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "OK"}}},
		})
	}))
	defer mockLLM.Close()

	settingsFile := filepath.Join(t.TempDir(), "config.json")
	cfg := studiocfg.Config{SettingsFile: settingsFile}
	log := NewActivity(cfg)
	h := New(cfg, nil, "test", Deps{Activity: log})

	// Initially unconfigured.
	rec := spellJSON(t, h, http.MethodGet, "/api/studio/llm/settings", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("initial get = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/llm/check", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "llm_not_configured") {
		t.Fatalf("unconfigured check = %d %s", rec.Code, rec.Body)
	}

	// Reject invalid settings without echoing secret.
	rec = spellJSON(t, h, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":   "http://user:tok-secret@host",
		"llmModel": "m",
	})
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "tok-secret") {
		t.Fatalf("bad url put = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":   mockLLM.URL,
		"llmModel": "bad\nmodel",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad model put = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":   mockLLM.URL,
		"llmModel": "qwen",
		"llmToken": "bad\ntok",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad token put = %d %s", rec.Code, rec.Body)
	}

	// Save valid settings; token is never returned and file mode is 0600.
	rec = spellJSON(t, h, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":   mockLLM.URL + "/",
		"llmModel": "qwen2.5:7b",
		"llmToken": "llm-secret-XYZ",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put settings = %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "llm-secret-XYZ") || !strings.Contains(rec.Body.String(), `"hasToken":true`) {
		t.Fatalf("unexpected put response: %s", rec.Body)
	}
	info, err := os.Stat(settingsFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("settings perm = %v err=%v", info.Mode().Perm(), err)
	}

	// Check uses saved token when hitting same URL.
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/llm/check", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	if got := seenAuth.Load().(string); got != "Bearer llm-secret-XYZ" {
		t.Fatalf("expected saved token sent, got %q", got)
	}

	// Check with a DIFFERENT URL must NOT send saved token!
	otherLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "OK"}}},
		})
	}))
	defer otherLLM.Close()
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/llm/check", map[string]any{
		"llmUrl":   otherLLM.URL,
		"llmModel": "other-model",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("check other url = %d %s (saved token may have leaked!)", rec.Code, rec.Body)
	}

	// Refused token returns 502 without leaking secret.
	refuse.Store(true)
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/llm/check", nil)
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "llm-secret-XYZ") {
		t.Fatalf("refused check = %d %s", rec.Code, rec.Body)
	}

	// checkLLM validates llmToken control characters with 400.
	rec = spellJSON(t, h, http.MethodPost, "/api/studio/llm/check", map[string]any{
		"llmUrl":   mockLLM.URL,
		"llmModel": "qwen2.5:7b",
		"llmToken": "bad\ntok",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad check token = %d %s", rec.Code, rec.Body)
	}

	// Updating llmModel when token came from env must NOT persist the env token to config.json.
	envCfgPath := filepath.Join(t.TempDir(), "env-config.json")
	envCfg := studiocfg.Config{
		SettingsFile:    envCfgPath,
		LLMURL:          mockLLM.URL,
		LLMModel:        "model-1",
		LLMToken:        "env-only-secret",
		LLMTokenFromEnv: true,
	}
	hEnv := New(envCfg, nil, "test", Deps{Activity: NewActivity(envCfg)})
	rec = spellJSON(t, hEnv, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":   mockLLM.URL,
		"llmModel": "model-2",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasToken":true`) {
		t.Fatalf("env token put = %d %s", rec.Code, rec.Body)
	}
	savedBytes, err := os.ReadFile(envCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(savedBytes), "env-only-secret") || strings.Contains(string(savedBytes), `"llmToken"`) {
		t.Fatalf("env token was persisted to config.json: %s", savedBytes)
	}

	// Changing URL without new token drops saved token.
	rec = spellJSON(t, h, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":   otherLLM.URL,
		"llmModel": "other-model",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasToken":false`) {
		t.Fatalf("expected token dropped on url change, got %d %s", rec.Code, rec.Body)
	}

	// Explicit clearToken works too.
	rec = spellJSON(t, h, http.MethodPut, "/api/studio/llm/settings", map[string]any{
		"llmUrl":     otherLLM.URL,
		"llmModel":   "other-model",
		"clearToken": true,
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasToken":false`) {
		t.Fatalf("clearToken = %d %s", rec.Code, rec.Body)
	}

	// Open routes must not include any LLM route.
	for _, pat := range []string{
		"GET /api/studio/llm/settings",
		"PUT /api/studio/llm/settings",
		"POST /api/studio/llm/check",
		"GET /api/studio/books/{id}/chapters/{cid}/proofread",
		"POST /api/studio/books/{id}/chapters/{cid}/proofread",
		"DELETE /api/studio/books/{id}/chapters/{cid}/proofread",
		"POST /api/studio/books/{id}/chapters/{cid}/proofread/dismiss",
	} {
		if openRoutes[pat] {
			t.Errorf("%q must never be in openRoutes", pat)
		}
	}
}

func TestProofreadRunCacheDismissAndCancel(t *testing.T) {
	var hits atomic.Int32
	block := make(chan struct{})
	var shouldBlock atomic.Bool
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldBlock.Load() {
			select {
			case <-block:
			case <-r.Context().Done():
				return
			}
		}
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{
				"role":    "assistant",
				"content": `{"issues":[{"paragraphIndex":0,"original":"sử lý","suggestions":["xử lý"],"reason":"ctx","kind":"confusion"}]}`,
			}}},
		})
	}))
	defer mockLLM.Close()
	defer close(block)

	store, err := book.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	m, err := store.Create(book.NewBook{
		Title:    "VI Book",
		Language: "vi",
		Chapters: []book.NewChapter{{
			Title:      "Ch 1",
			Paragraphs: []book.RawParagraph{{Kind: book.KindText, Text: "Cần sử lý việc này."}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cid := m.Chapters[0].ID

	cfg := studiocfg.Config{LLMURL: mockLLM.URL, LLMModel: "qwen2.5:7b"}
	log := NewActivity(cfg)
	h := New(cfg, nil, "test", Deps{Books: store, Activity: log})

	base := "/api/studio/books/" + m.ID + "/chapters/" + cid + "/proofread"

	// GET initially returns empty issues.
	rec := spellJSON(t, h, http.MethodGet, base, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"issues":[]`) {
		t.Fatalf("initial get = %d %s", rec.Code, rec.Body)
	}

	// Start proofread run.
	rec = spellJSON(t, h, http.MethodPost, base, map[string]any{"force": false})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start proofread = %d %s", rec.Code, rec.Body)
	}
	waitForEntry(t, log, KindProofreadDone)

	// Cached GET returns the verified LLM issue.
	rec = spellJSON(t, h, http.MethodGet, base, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cached get = %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Issues []spellcheck.SpellIssue `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Issues) != 1 || got.Issues[0].Source != spellcheck.SourceLLM || got.Issues[0].Original != "sử lý" {
		t.Fatalf("unexpected issues: %+v", got.Issues)
	}
	issueID := got.Issues[0].ID

	// Dismiss missing -> 404; empty -> 400; valid -> 200.
	if rec = spellJSON(t, h, http.MethodPost, base+"/dismiss", map[string]any{"issueId": ""}); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty dismiss = %d", rec.Code)
	}
	if rec = spellJSON(t, h, http.MethodPost, base+"/dismiss", map[string]any{"issueId": "nope"}); rec.Code != http.StatusNotFound {
		t.Fatalf("missing dismiss = %d", rec.Code)
	}
	if rec = spellJSON(t, h, http.MethodPost, base+"/dismiss", map[string]any{"issueId": issueID}); rec.Code != http.StatusOK {
		t.Fatalf("valid dismiss = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodGet, base, nil)
	if !strings.Contains(rec.Body.String(), `"issues":[]`) {
		t.Fatalf("expected dismissed issue hidden, got %s", rec.Body)
	}

	// Starting a blocked run returns 409 on duplicate start and cancels cleanly via DELETE.
	shouldBlock.Store(true)
	rec = spellJSON(t, h, http.MethodPost, base, map[string]any{"force": true})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("blocked start = %d %s", rec.Code, rec.Body)
	}
	rec = spellJSON(t, h, http.MethodPost, base, map[string]any{"force": true})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate start = %d, want 409", rec.Code)
	}
	rec = spellJSON(t, h, http.MethodDelete, base, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cancelled":true`) {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body)
	}
	waitForEntry(t, log, KindProofreadCancelled)

	// Cancelling when idle returns cancelled:false.
	rec = spellJSON(t, h, http.MethodDelete, base, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cancelled":false`) {
		t.Fatalf("idle cancel = %d %s", rec.Code, rec.Body)
	}

	// Ensure chapter text is never written to Console entries.
	for _, e := range log.Entries() {
		if strings.Contains(e.Text, "Cần sử lý việc này.") || strings.Contains(e.Error, "Cần sử lý việc này.") {
			t.Fatalf("chapter text leaked into Console entry: %+v", e)
		}
	}
}
