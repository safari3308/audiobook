package studio

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/config"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/proofread"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/spellcheck"
)

const llmCheckTimeout = 15 * time.Second

type llmConfig struct {
	url          string
	token        string
	model        string
	tokenFromEnv bool
}

func (c llmConfig) configured() bool {
	return strings.TrimSpace(c.url) != "" && strings.TrimSpace(c.model) != ""
}

type studioProofread struct {
	store        *book.Store
	log          *activity.Log
	settingsFile string
	cache        *proofread.Cache
	batchChars   int // overridden in tests

	mu     sync.Mutex
	llm    llmConfig
	active map[string]context.CancelFunc
}

func registerStudioProofread(mux router, cfg studiocfg.Config, store *book.Store, log *activity.Log) {
	h := &studioProofread{
		store:        store,
		log:          log,
		settingsFile: cfg.SettingsFile,
		llm: llmConfig{
			url:          cfg.LLMURL,
			token:        cfg.LLMToken,
			model:        cfg.LLMModel,
			tokenFromEnv: cfg.LLMTokenFromEnv,
		},
		active: make(map[string]context.CancelFunc),
	}
	if store != nil && store.DB() != nil {
		h.cache = proofread.NewCache(store.DB())
	}

	mux.HandleFunc("GET /api/studio/llm/settings", h.getSettings)
	mux.HandleFunc("PUT /api/studio/llm/settings", h.putSettings)
	mux.HandleFunc("POST /api/studio/llm/check", h.checkLLM)
	if store != nil {
		mux.HandleFunc("GET /api/studio/books/{id}/chapters/{cid}/proofread", h.getCached)
		mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/proofread", h.start)
		mux.HandleFunc("DELETE /api/studio/books/{id}/chapters/{cid}/proofread", h.cancel)
		mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/proofread/dismiss", h.dismiss)
	}
}

func (h *studioProofread) currentLLM() llmConfig {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.llm
}

func (h *studioProofread) isRunning(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.active[key]
	return ok
}

func runKey(bookID, chapterID string) string {
	return bookID + "\x00" + chapterID
}

func (h *studioProofread) getSettings(w http.ResponseWriter, _ *http.Request) {
	cur := h.currentLLM()
	web.WriteJSON(w, http.StatusOK, map[string]any{
		"configured": cur.configured(),
		"llmUrl":     cur.url,
		"llmModel":   cur.model,
		"hasToken":   cur.token != "",
	})
}

func (h *studioProofread) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LLMURL     string `json:"llmUrl"`
		LLMToken   string `json:"llmToken"`
		LLMModel   string `json:"llmModel"`
		ClearToken bool   `json:"clearToken"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	nextURL := strings.TrimRight(strings.TrimSpace(in.LLMURL), "/")
	nextModel := strings.TrimSpace(in.LLMModel)
	if nextURL != "" {
		if err := studiocfg.ValidateLLMURL(nextURL); err != nil {
			web.WriteError(w, http.StatusBadRequest, "llmUrl "+err.Error())
			return
		}
	}
	if nextModel != "" {
		if err := studiocfg.ValidateLLMModel(nextModel); err != nil {
			web.WriteError(w, http.StatusBadRequest, "llmModel "+err.Error())
			return
		}
	}
	if in.LLMToken != "" {
		if err := config.ValidateToken(in.LLMToken); err != nil {
			web.WriteError(w, http.StatusBadRequest, "llmToken "+err.Error())
			return
		}
	}

	cur := h.currentLLM()
	nextToken := cur.token
	nextTokenFromEnv := cur.tokenFromEnv
	writeToken := true
	switch {
	case in.ClearToken:
		nextToken = ""
		nextTokenFromEnv = false
	case in.LLMToken != "":
		nextToken = in.LLMToken
		nextTokenFromEnv = false
	case nextURL == "" || cur.url == "" || !studiocfg.SameAddress(nextURL, cur.url):
		// Never carry a saved token across to a different LLM endpoint.
		nextToken = ""
		nextTokenFromEnv = false
	case cur.tokenFromEnv:
		// Keep env-only tokens off disk when updating URL/model on the same endpoint.
		writeToken = false
	}

	if h.settingsFile != "" {
		changes := map[string]string{
			studiocfg.SettingLLMURL:   nextURL,
			studiocfg.SettingLLMModel: nextModel,
		}
		if writeToken {
			changes[studiocfg.SettingLLMToken] = nextToken
		}
		if err := studiocfg.UpdateSettings(h.settingsFile, changes); err != nil {
			var file *studiocfg.FileError
			if errors.As(err, &file) {
				web.WriteError(w, http.StatusUnprocessableEntity, file.Error())
				return
			}
			noteFailure(w, err)
			web.WriteError(w, http.StatusInternalServerError, "could not save LLM settings")
			return
		}
	}

	if nextToken != "" {
		h.log.AddSecret(nextToken)
	}
	h.mu.Lock()
	h.llm = llmConfig{url: nextURL, token: nextToken, model: nextModel, tokenFromEnv: nextTokenFromEnv}
	h.mu.Unlock()

	web.WriteJSON(w, http.StatusOK, map[string]any{
		"configured": nextURL != "" && nextModel != "",
		"llmUrl":     nextURL,
		"llmModel":   nextModel,
		"hasToken":   nextToken != "",
	})
}

func (h *studioProofread) checkLLM(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LLMURL   string `json:"llmUrl"`
		LLMToken string `json:"llmToken"`
		LLMModel string `json:"llmModel"`
	}
	if r.ContentLength != 0 && !web.DecodeJSON(w, r, &in) {
		return
	}
	cur := h.currentLLM()
	target := cur
	if u := strings.TrimRight(strings.TrimSpace(in.LLMURL), "/"); u != "" {
		if err := studiocfg.ValidateLLMURL(u); err != nil {
			web.WriteError(w, http.StatusBadRequest, "llmUrl "+err.Error())
			return
		}
		target.url = u
		// Only reuse the saved token when probing the same configured address.
		if in.LLMToken == "" && (cur.url == "" || !studiocfg.SameAddress(u, cur.url)) {
			target.token = ""
		}
	}
	if m := strings.TrimSpace(in.LLMModel); m != "" {
		if err := studiocfg.ValidateLLMModel(m); err != nil {
			web.WriteError(w, http.StatusBadRequest, "llmModel "+err.Error())
			return
		}
		target.model = m
	}
	if in.LLMToken != "" {
		if err := config.ValidateToken(in.LLMToken); err != nil {
			web.WriteError(w, http.StatusBadRequest, "llmToken "+err.Error())
			return
		}
		target.token = in.LLMToken
		h.log.AddSecret(in.LLMToken)
	}
	if !target.configured() {
		web.WriteJSON(w, http.StatusBadRequest, map[string]string{
			"error": "configure llmUrl and llmModel in Studio Settings first",
			"code":  "llm_not_configured",
		})
		return
	}

	client, err := proofread.NewClient(proofread.Config{
		URL:     target.url,
		Token:   target.token,
		Model:   target.model,
		Timeout: llmCheckTimeout,
	})
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), llmCheckTimeout)
	defer cancel()
	if err := client.Check(ctx); err != nil {
		status := http.StatusBadGateway
		msg := err.Error()
		if errors.Is(err, proofread.ErrRefused) {
			msg = proofread.ErrRefused.Error()
		}
		web.WriteError(w, status, msg)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":    true,
		"model": target.model,
	})
}

func (h *studioProofread) chapterParagraphs(bookID, chapterID string) (string, string, []proofread.Paragraph, error) {
	m, err := h.store.Get(bookID)
	if err != nil {
		return "", "", nil, err
	}
	meta, content, err := h.store.Chapter(bookID, chapterID)
	if err != nil {
		return "", "", nil, err
	}
	texts := make([]string, len(content.Paragraphs))
	for i, p := range content.Paragraphs {
		texts[i] = p.Text()
	}
	return m.Language, meta.Title, proofread.NewParagraphs(texts), nil
}

func (h *studioProofread) getCached(w http.ResponseWriter, r *http.Request) {
	bookID, chapterID := r.PathValue("id"), r.PathValue("cid")
	_, _, paras, err := h.chapterParagraphs(bookID, chapterID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	cur := h.currentLLM()
	issues := []spellcheck.SpellIssue{}
	if cur.model != "" && h.cache != nil {
		loaded, err := h.cache.CachedIssues(r.Context(), bookID, chapterID, cur.model, paras)
		if err != nil {
			noteFailure(w, err)
			web.WriteError(w, http.StatusInternalServerError, "could not read proofread cache")
			return
		}
		issues = loaded
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{
		"chapterId":  chapterID,
		"model":      cur.model,
		"configured": cur.configured(),
		"running":    h.isRunning(runKey(bookID, chapterID)),
		"issues":     issues,
	})
}

func (h *studioProofread) start(w http.ResponseWriter, r *http.Request) {
	bookID, chapterID := r.PathValue("id"), r.PathValue("cid")
	var in struct {
		Force bool `json:"force"`
	}
	if r.ContentLength != 0 && !web.DecodeJSON(w, r, &in) {
		return
	}
	cur := h.currentLLM()
	if !cur.configured() {
		web.WriteJSON(w, http.StatusBadRequest, map[string]string{
			"error": "configure llmUrl and llmModel in Studio Settings first",
			"code":  "llm_not_configured",
		})
		return
	}
	lang, title, paras, err := h.chapterParagraphs(bookID, chapterID)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	client, err := proofread.NewClient(proofread.Config{
		URL:   cur.url,
		Token: cur.token,
		Model: cur.model,
	})
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	key := runKey(bookID, chapterID)
	runCtx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	if _, exists := h.active[key]; exists {
		h.mu.Unlock()
		cancel()
		web.WriteError(w, http.StatusConflict, "context proofread is already running for this chapter")
		return
	}
	h.active[key] = cancel
	h.mu.Unlock()

	h.log.Report(activity.Entry{
		Source:       activity.SourceText,
		Kind:         KindProofreadStarted,
		BookID:       bookID,
		ChapterID:    chapterID,
		ChapterTitle: title,
		Name:         cur.model,
	})

	go func() {
		defer func() {
			cancel()
			h.mu.Lock()
			delete(h.active, key)
			h.mu.Unlock()
		}()
		res, err := proofread.RunChapter(runCtx, client, h.cache, proofread.RunInput{
			BookID:     bookID,
			ChapterID:  chapterID,
			Language:   lang,
			Model:      cur.model,
			Paragraphs: paras,
			Force:      in.Force,
			BatchChars: h.batchChars,
		}, func(ev proofread.ProgressEvent) {
			h.log.Report(activity.Entry{
				Source:       activity.SourceText,
				Kind:         KindProofreadBatch,
				Quota:        activity.QuotaChapter,
				BookID:       bookID,
				ChapterID:    chapterID,
				ChapterTitle: title,
				Chunk:        ev.BatchIndex,
				Chunks:       ev.TotalBatches,
				Skipped:      ev.CachedParagraphs,
				Count:        ev.NewIssues,
				Total:        ev.TotalIssues,
				Name:         cur.model,
			})
		})
		switch {
		case errors.Is(err, context.Canceled):
			h.log.Report(activity.Entry{
				Source:       activity.SourceText,
				Kind:         KindProofreadCancelled,
				Level:        activity.Info,
				State:        "cancelled",
				BookID:       bookID,
				ChapterID:    chapterID,
				ChapterTitle: title,
				Chunk:        res.CompletedBatches,
				Chunks:       res.TotalBatches,
				Name:         cur.model,
			})
		case err != nil:
			h.log.Report(activity.Entry{
				Source:       activity.SourceText,
				Kind:         KindProofreadFailed,
				Level:        activity.Error,
				State:        stateFailed,
				BookID:       bookID,
				ChapterID:    chapterID,
				ChapterTitle: title,
				Error:        err.Error(),
				Name:         cur.model,
			})
		default:
			h.log.Report(activity.Entry{
				Source:       activity.SourceText,
				Kind:         KindProofreadDone,
				BookID:       bookID,
				ChapterID:    chapterID,
				ChapterTitle: title,
				Chunks:       res.TotalBatches,
				Skipped:      res.CachedParagraphs,
				Count:        res.NewIssues,
				Total:        len(res.Issues),
				Name:         cur.model,
			})
		}
	}()

	web.WriteJSON(w, http.StatusAccepted, map[string]any{
		"chapterId": chapterID,
		"model":     cur.model,
		"started":   true,
	})
}

func (h *studioProofread) cancel(w http.ResponseWriter, r *http.Request) {
	key := runKey(r.PathValue("id"), r.PathValue("cid"))
	h.mu.Lock()
	cancelFn, ok := h.active[key]
	h.mu.Unlock()
	if ok {
		cancelFn()
	}
	web.WriteJSON(w, http.StatusOK, map[string]bool{"cancelled": ok})
}

func (h *studioProofread) dismiss(w http.ResponseWriter, r *http.Request) {
	bookID, chapterID := r.PathValue("id"), r.PathValue("cid")
	var in struct {
		IssueID string `json:"issueId"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	issueID := strings.TrimSpace(in.IssueID)
	if issueID == "" {
		web.WriteError(w, http.StatusBadRequest, "issueId is required")
		return
	}
	cur := h.currentLLM()
	if cur.model == "" || h.cache == nil {
		web.WriteError(w, http.StatusNotFound, "cached issue not found")
		return
	}
	ok, err := h.cache.Dismiss(r.Context(), bookID, chapterID, cur.model, issueID)
	if err != nil {
		noteFailure(w, err)
		web.WriteError(w, http.StatusInternalServerError, "could not update proofread cache")
		return
	}
	if !ok {
		web.WriteError(w, http.StatusNotFound, "cached issue not found")
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]bool{"dismissed": true})
}
