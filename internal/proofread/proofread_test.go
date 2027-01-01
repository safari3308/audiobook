package proofread

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/safari3308/audiobook/internal/spellcheck"
	"github.com/safari3308/audiobook/internal/studiodb"
)

func openTestCache(t *testing.T) *Cache {
	t.Helper()
	db, err := studiodb.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	stmts := []string{
		`INSERT INTO books (id, title, author, language, source_format, source_file_name, cover, contributors_json, credits, voice, speed, voice_name, created_at, updated_at)
		 VALUES ('b1', 'Test', 'Author', 'vi', 'epub', 'test.epub', '', '[]', '', '', 1.0, '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		`INSERT INTO chapters (book_id, id, ord, title, excluded, text_only, opening_pages, kind, edited, paragraph_count, character_count, long_paragraph_count, text_hash)
		 VALUES ('b1', 'c1', 0, 'Ch 1', 0, 0, 0, '', 0, 2, 40, 0, 'h1')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return NewCache(db)
}

func sliceByUTF16(s string, start, end int) string {
	u := utf16.Encode([]rune(s))
	if start < 0 || end > len(u) || start > end {
		return ""
	}
	return string(utf16.Decode(u[start:end]))
}

func TestChatCompletionsURLAndNewClient(t *testing.T) {
	if _, err := NewClient(Config{URL: "", Model: "m"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
	if _, err := NewClient(Config{URL: "http://x", Model: ""}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
	cases := map[string]string{
		"http://127.0.0.1:11434":                                   "http://127.0.0.1:11434/v1/chat/completions",
		"http://127.0.0.1:11434/":                                  "http://127.0.0.1:11434/v1/chat/completions",
		"http://127.0.0.1:11434/v1":                                "http://127.0.0.1:11434/v1/chat/completions",
		"https://api.example.com/v1/":                              "https://api.example.com/v1/chat/completions",
		"https://generativelanguage.googleapis.com/v1beta/openai":  "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		"https://generativelanguage.googleapis.com/v1beta/openai/": "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		"https://open.bigmodel.cn/api/paas/v4":                     "https://open.bigmodel.cn/api/paas/v4/chat/completions",
		"https://api.example.com/chat/completions":                 "https://api.example.com/chat/completions",
		"https://api.example.com/v1/chat/completions":              "https://api.example.com/v1/chat/completions",
	}
	for in, want := range cases {
		if got := ChatCompletionsURL(in); got != want {
			t.Errorf("ChatCompletionsURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildBatchesAndPrompts(t *testing.T) {
	paras := NewParagraphs([]string{
		"First short.",
		"   ",
		strings.Repeat("a", 3000),
		"Tail paragraph.",
		"Another short.",
	})
	batches := BuildBatches(paras, 2500)
	if len(batches) != 3 {
		t.Fatalf("got %d batches, want 3", len(batches))
	}
	if batches[0].Paragraphs[0].Index != 0 || batches[1].Paragraphs[0].Index != 2 || len(batches[2].Paragraphs) != 2 {
		t.Fatalf("unexpected batch grouping: %+v", batches)
	}
	if got := SystemPrompt("vi"); !strings.Contains(got, "Vietnamese") || !strings.Contains(got, "hòa/hoà") {
		t.Fatalf("unexpected vi prompt: %s", got)
	}
	if got := SystemPrompt("en"); !strings.Contains(got, "English") {
		t.Fatalf("unexpected en prompt: %s", got)
	}
	if got := UserPrompt(batches[0]); !strings.Contains(got, `"index":0`) || !strings.Contains(got, "First short.") {
		t.Fatalf("unexpected user prompt: %s", got)
	}
}

func TestVerifyIssuesStrictGuardrailsAndUTF16(t *testing.T) {
	para0 := "😀 Anh ấy sử lý công việc và viết truyện cười, rất hay.."
	para1 := "The the cat saw a rnouse and spoke well."
	batch := Batch{Paragraphs: NewParagraphs([]string{para0, para1})}

	raw := []RawIssue{
		// Valid Vietnamese confusion after surrogate-pair emoji (UTF-16 offset!).
		{ParagraphIndex: 0, Original: "sử lý", Suggestions: []string{"xử lý", "xử lý", "sử lý"}, Reason: "Đúng chính tả", Kind: "confusion"},
		// Valid punctuation deletion.
		{ParagraphIndex: 0, Original: "..", Suggestions: []string{".", ""}, Kind: "punctuation"},
		// Hallucinated original (not in paragraph).
		{ParagraphIndex: 0, Original: "không tồn tại", Suggestions: []string{"có"}, Kind: "spelling"},
		// Out-of-range paragraph index.
		{ParagraphIndex: 99, Original: "sử lý", Suggestions: []string{"xử lý"}},
		// Style rewrite violating length delta bounds.
		{ParagraphIndex: 0, Original: "viết truyện cười", Suggestions: []string{"sáng tác ra một câu chuyện hài hước cực kỳ thú vị để mọi người cùng nghe"}},
		// Empty replacement for non-punctuation/non-duplicate word.
		{ParagraphIndex: 0, Original: "công việc", Suggestions: []string{""}, Kind: "spelling"},
		// Too-long original span.
		{ParagraphIndex: 0, Original: strings.Repeat("a", maxOriginalRunes+1), Suggestions: []string{"b"}},
		// Duplicate word deletion allowed via empty suggestion in schema array.
		{ParagraphIndex: 1, Original: "The the", Suggestions: []string{""}, Kind: "spelling"},
		// Valid OCR confusion via singular "suggestion" fallback field.
		{ParagraphIndex: 1, Original: "rnouse", Suggestion: "mouse", Kind: "ocr"},
		// Duplicate overlapping span ignored.
		{ParagraphIndex: 1, Original: "rnouse", Suggestions: []string{"house"}, Kind: "ocr"},
		// Unknown kind normalized to spelling.
		{ParagraphIndex: 1, Original: "spoke", Suggestions: []string{"talked"}, Kind: "weird"},
	}

	got := VerifyIssues("c1", batch, raw)
	if len(got[0]) != 2 {
		t.Fatalf("para0 issues = %+v, want 2", got[0])
	}
	first := got[0][0]
	if first.Source != spellcheck.SourceLLM || first.Kind != spellcheck.KindConfusion {
		t.Fatalf("unexpected source/kind: %+v", first)
	}
	if sliceByUTF16(para0, first.Start, first.End) != "sử lý" {
		t.Fatalf("UTF-16 slice mismatch: start=%d end=%d got=%q", first.Start, first.End, sliceByUTF16(para0, first.Start, first.End))
	}
	if len(first.Suggestions) != 1 || first.Suggestions[0] != "xử lý" {
		t.Fatalf("expected deduplicated suggestions, got %+v", first.Suggestions)
	}

	if len(got[1]) != 3 {
		t.Fatalf("para1 issues = %+v, want 3", got[1])
	}
	if got[1][0].Original != "The the" || got[1][0].Suggestions[0] != "" {
		t.Fatalf("duplicate deletion failed: %+v", got[1][0])
	}
	if got[1][2].Kind != spellcheck.KindSpelling {
		t.Fatalf("unknown kind should normalize to spelling: %+v", got[1][2])
	}

	// Word-boundary check: never match inside unrelated words.
	enBoundary := "The cat ate a apple."
	viBoundary := "Mở trang sách ra."
	boundaryBatch := Batch{Paragraphs: NewParagraphs([]string{enBoundary, viBoundary})}
	boundaryGot := VerifyIssues("c1", boundaryBatch, []RawIssue{
		{ParagraphIndex: 0, Original: "a", Suggestions: []string{"an"}, Kind: "spelling"},
		{ParagraphIndex: 1, Original: "ra", Suggestions: []string{"vào"}, Kind: "confusion"},
	})
	if len(boundaryGot[0]) != 1 || sliceByUTF16(enBoundary, boundaryGot[0][0].Start, boundaryGot[0][0].End) != "a" || boundaryGot[0][0].Start != 12 {
		t.Fatalf("expected standalone 'a' at offset 12 (not inside 'cat'), got %+v", boundaryGot[0])
	}
	if len(boundaryGot[1]) != 1 || sliceByUTF16(viBoundary, boundaryGot[1][0].Start, boundaryGot[1][0].End) != "ra" || boundaryGot[1][0].Start != 14 {
		t.Fatalf("expected standalone 'ra' at offset 14 (not inside 'trang'), got %+v", boundaryGot[1])
	}
}

func TestClientCheckProofreadFencesAndErrors(t *testing.T) {
	var sawAuth string
	var call atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		n := call.Add(1)
		switch {
		case r.URL.Path != "/v1/chat/completions":
			w.WriteHeader(http.StatusNotFound)
		case n == 1: // Check()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "OK"}}},
			})
		case n == 2: // First ProofreadBatch with code-fenced JSON
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{
					"role":    "assistant",
					"content": "```json\n{\"issues\":[{\"paragraphIndex\":0,\"original\":\"sử lý\",\"suggestions\":[\"xử lý\"],\"kind\":\"confusion\"}]}\n```",
				}}},
			})
		case n == 3 || n == 4: // Reject response_format with 400 -> client retries without it
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["response_format"] != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "unsupported response_format"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{
					"role":    "assistant",
					"content": `[{"paragraphIndex":0,"original":"rnouse","suggestions":["mouse"],"kind":"ocr"}]`,
				}}},
			})
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	client, err := NewClient(Config{URL: srv.URL, Token: "super-secret-tok", Model: "local-qwen"})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Check(context.Background()); err != nil {
		t.Fatalf("Check: %v", err)
	}
	if sawAuth != "Bearer super-secret-tok" {
		t.Fatalf("Authorization = %q", sawAuth)
	}

	raw, err := client.ProofreadBatch(context.Background(), "vi", Batch{Paragraphs: NewParagraphs([]string{"Anh sử lý."})})
	if err != nil || len(raw) != 1 || raw[0].Original != "sử lý" {
		t.Fatalf("fenced batch = (%+v, %v)", raw, err)
	}

	// Retry on 400 (response_format unsupported) succeeds and parses bare array.
	raw, err = client.ProofreadBatch(context.Background(), "en", Batch{Paragraphs: NewParagraphs([]string{"A rnouse."})})
	if err != nil || len(raw) != 1 || raw[0].Original != "rnouse" {
		t.Fatalf("retry array batch = (%+v, %v)", raw, err)
	}

	// 401 returns ErrRefused without leaking token.
	if err := client.Check(context.Background()); !errors.Is(err, ErrRefused) || strings.Contains(err.Error(), "super-secret-tok") {
		t.Fatalf("expected ErrRefused, got %v", err)
	}

	// Unauthenticated client sends no Authorization header and handles error redaction.
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" && !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer tok-leak") {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad key tok-leak-123"}})
	}))
	defer errSrv.Close()
	c2, err := NewClient(Config{URL: errSrv.URL, Token: "tok-leak-123", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	err = c2.Check(context.Background())
	if err == nil || strings.Contains(err.Error(), "tok-leak-123") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("expected redacted error, got %v", err)
	}

	// Multi-byte UTF-8 error truncation preserves valid UTF-8.
	utf8ErrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": strings.Repeat("ệ", 250)}})
	}))
	defer utf8ErrSrv.Close()
	c3, err := NewClient(Config{URL: utf8ErrSrv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	err = c3.Check(context.Background())
	if err == nil || !utf8.ValidString(err.Error()) {
		t.Fatalf("expected valid UTF-8 truncated error, got %v", err)
	}

	// Parse errors.
	for _, bad := range []string{"", "not json", "{bad}", "[bad]"} {
		if _, err := parseRawIssues(bad); !errors.Is(err, ErrBadResponse) {
			t.Errorf("parseRawIssues(%q) = %v, want ErrBadResponse", bad, err)
		}
	}
	if got, err := parseRawIssues(`{}`); err != nil || len(got) != 0 {
		t.Fatalf("empty object = (%+v, %v)", got, err)
	}
}

func TestRunChapterCacheForceDismissAndCancel(t *testing.T) {
	cache := openTestCache(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		content := `{"issues":[]}`
		if strings.Contains(req.Messages[1].Content, "sử lý") {
			content = `{"issues":[{"paragraphIndex":0,"original":"sử lý","suggestions":["xử lý"],"kind":"confusion","reason":"ctx"}]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
		})
	}))
	defer srv.Close()

	client, err := NewClient(Config{URL: srv.URL, Model: "model-a"})
	if err != nil {
		t.Fatal(err)
	}

	paras := NewParagraphs([]string{"Cần sử lý ngay.", "Đoạn văn sạch hoàn toàn."})
	var progress []ProgressEvent
	res, err := RunChapter(context.Background(), client, cache, RunInput{
		BookID: "b1", ChapterID: "c1", Language: "vi", Model: "model-a", Paragraphs: paras,
	}, func(ev ProgressEvent) { progress = append(progress, ev) })
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if hits.Load() != 1 || len(res.Issues) != 1 || len(progress) != 1 {
		t.Fatalf("hits=%d issues=%d progress=%d", hits.Load(), len(res.Issues), len(progress))
	}

	// Second run on unchanged chapter hits cache with 0 LLM calls.
	res2, err := RunChapter(context.Background(), client, cache, RunInput{
		BookID: "b1", ChapterID: "c1", Language: "vi", Model: "model-a", Paragraphs: paras,
	}, nil)
	if err != nil {
		t.Fatalf("cached run: %v", err)
	}
	if hits.Load() != 1 || res2.CachedParagraphs != 2 || len(res2.Issues) != 1 {
		t.Fatalf("expected cache hit: hits=%d res=%+v", hits.Load(), res2)
	}

	// Force re-check bypasses cache and hits LLM again.
	if _, err := RunChapter(context.Background(), client, cache, RunInput{
		BookID: "b1", ChapterID: "c1", Language: "vi", Model: "model-a", Paragraphs: paras, Force: true,
	}, nil); err != nil {
		t.Fatalf("force run: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected force call, hits=%d", hits.Load())
	}

	// Edit only paragraph 1 -> only paragraph 1 is sent; paragraph 0 issue loads from cache.
	parasEdited := NewParagraphs([]string{"Cần sử lý ngay.", "Đoạn văn mới đã sửa."})
	res3, err := RunChapter(context.Background(), client, cache, RunInput{
		BookID: "b1", ChapterID: "c1", Language: "vi", Model: "model-a", Paragraphs: parasEdited,
	}, nil)
	if err != nil {
		t.Fatalf("partial run: %v", err)
	}
	if hits.Load() != 3 || res3.CachedParagraphs != 1 || res3.CheckedParagraphs != 1 || len(res3.Issues) != 1 {
		t.Fatalf("partial mismatch: hits=%d res=%+v", hits.Load(), res3)
	}

	// Duplicate identical paragraphs emit distinct IDs and distinct ParagraphIndex values.
	dupParas := NewParagraphs([]string{"Cần sử lý ngay.", "Đoạn văn mới đã sửa.", "Cần sử lý ngay."})
	resDup, err := RunChapter(context.Background(), client, cache, RunInput{
		BookID: "b1", ChapterID: "c1", Language: "vi", Model: "model-a", Paragraphs: dupParas,
	}, nil)
	if err != nil {
		t.Fatalf("dup run: %v", err)
	}
	if len(resDup.Issues) != 2 {
		t.Fatalf("expected 2 issues for duplicate paragraphs, got %+v", resDup.Issues)
	}
	if resDup.Issues[0].ID == resDup.Issues[1].ID {
		t.Fatalf("duplicate SpellIssue.ID emitted: %s", resDup.Issues[0].ID)
	}
	if resDup.Issues[0].ParagraphIndex != 0 || resDup.Issues[1].ParagraphIndex != 2 {
		t.Fatalf("unexpected paragraph indices: %+v", resDup.Issues)
	}

	// Dismiss using an expanded ID hides the issue on subsequent cache reads.
	issueID := resDup.Issues[1].ID
	ok, err := cache.Dismiss(context.Background(), "b1", "c1", "model-a", issueID)
	if err != nil || !ok {
		t.Fatalf("Dismiss = (%v, %v)", ok, err)
	}
	if ok, err := cache.Dismiss(context.Background(), "b1", "c1", "model-a", "missing"); err != nil || ok {
		t.Fatalf("Dismiss missing = (%v, %v)", ok, err)
	}
	active, err := cache.CachedIssues(context.Background(), "b1", "c1", "model-a", dupParas)
	if err != nil || len(active) != 0 {
		t.Fatalf("expected 0 active after dismiss, got (%+v, %v)", active, err)
	}

	// Cancelled context stops immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunChapter(ctx, client, cache, RunInput{
		BookID: "b1", ChapterID: "c1", Language: "vi", Model: "model-a", Paragraphs: parasEdited, Force: true,
	}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
