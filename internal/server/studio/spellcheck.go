package studio

import (
	"errors"
	"net/http"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/server/web"
	"github.com/safari3308/audiobook/internal/spellcheck"
)

const defaultMaxSpellBookIssues = 2000

func (h *studioBooks) registerSpellcheck(mux router) {
	mux.HandleFunc("POST /api/studio/books/{id}/spellcheck", h.spellcheckBook)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/spellcheck", h.spellcheckChapter)
	mux.HandleFunc("POST /api/studio/books/{id}/chapters/{cid}/spellcheck/apply-all", h.applySpellAll)

	mux.HandleFunc("GET /api/studio/books/{id}/dictionary", h.getBookDictionary)
	mux.HandleFunc("POST /api/studio/books/{id}/dictionary", h.updateBookDictionary)
	mux.HandleFunc("DELETE /api/studio/books/{id}/dictionary", h.deleteBookDictionaryWord)

	mux.HandleFunc("GET /api/studio/dictionary", h.getStudioDictionary)
	mux.HandleFunc("POST /api/studio/dictionary", h.addStudioDictionaryWord)
	mux.HandleFunc("DELETE /api/studio/dictionary", h.deleteStudioDictionaryWord)
}

func (h *studioBooks) spellcheckOptions(bookID, lang string) (spellcheck.CheckOptions, error) {
	bd, err := h.store.BookDictionary(bookID)
	if err != nil {
		return spellcheck.CheckOptions{}, err
	}
	sd, err := h.store.StudioDictionary()
	if err != nil {
		return spellcheck.CheckOptions{}, err
	}
	return spellcheck.CheckOptions{
		Language:     lang,
		AllowEnglish: bd.AllowEnglish,
		BookDict:     spellcheck.DictSet(bd.Words),
		StudioDict:   spellcheck.DictSet(sd),
	}, nil
}

func (h *studioBooks) spellcheckBook(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		IncludeExcluded bool `json:"includeExcluded"`
		MaxIssues       int  `json:"maxIssues"`
	}
	if r.ContentLength != 0 && !web.DecodeJSON(w, r, &in) {
		return
	}
	if q := r.URL.Query().Get("includeExcluded"); q == "true" || q == "1" {
		in.IncludeExcluded = true
	}
	limit := in.MaxIssues
	if limit <= 0 || limit > 10000 {
		limit = defaultMaxSpellBookIssues
	}

	m, err := h.store.Get(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	opts, err := h.spellcheckOptions(id, m.Language)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	chk, err := spellcheck.DefaultChecker()
	if err != nil {
		writeStoreError(w, err)
		return
	}

	summary := spellcheck.BookSpellSummary{
		BookID:       id,
		Language:     m.Language,
		AllowEnglish: opts.AllowEnglish,
		Chapters:     []spellcheck.ChapterIssueCount{},
		Issues:       []spellcheck.SpellIssue{},
	}
	for _, cm := range m.Chapters {
		if !in.IncludeExcluded && cm.Choice() == book.LeaveOut {
			continue
		}
		remaining := limit - len(summary.Issues)
		if remaining <= 0 {
			summary.Truncated = true
			break
		}
		content, err := h.store.ChapterContent(id, cm.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		paras := make([]string, len(content.Paragraphs))
		for i, p := range content.Paragraphs {
			paras[i] = p.Text()
		}
		chOpts := opts
		chOpts.ChapterID = cm.ID
		chOpts.MaxIssues = remaining
		res := chk.CheckParagraphs(paras, chOpts)
		if res.Total > 0 {
			summary.Chapters = append(summary.Chapters, spellcheck.ChapterIssueCount{
				ChapterID: cm.ID,
				Title:     cm.Title,
				Count:     res.Total,
			})
			summary.Issues = append(summary.Issues, res.Issues...)
		}
		if res.Truncated {
			summary.Truncated = true
			break
		}
	}
	summary.Total = len(summary.Issues)
	web.WriteJSON(w, http.StatusOK, summary)
}

func (h *studioBooks) spellcheckChapter(w http.ResponseWriter, r *http.Request) {
	id, cid := r.PathValue("id"), r.PathValue("cid")
	var in struct {
		Paragraphs []string `json:"paragraphs"`
	}
	if r.ContentLength != 0 && !decodeText(w, r, &in) {
		return
	}

	m, err := h.store.Get(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	opts, err := h.spellcheckOptions(id, m.Language)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	opts.ChapterID = cid

	paras := in.Paragraphs
	if paras == nil {
		_, content, err := h.store.Chapter(id, cid)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		paras = make([]string, len(content.Paragraphs))
		for i, p := range content.Paragraphs {
			paras[i] = p.Text()
		}
	}

	chk, err := spellcheck.DefaultChecker()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	res := chk.CheckParagraphs(paras, opts)
	web.WriteJSON(w, http.StatusOK, res)
}

func (h *studioBooks) applySpellAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base         string                  `json:"base"`
		Replacements []book.SpellReplacement `json:"replacements"`
	}
	if !decodeText(w, r, &in) {
		return
	}
	id, cid := r.PathValue("id"), r.PathValue("cid")
	entry := h.textEntry(KindSpellApplied, id, cid)
	var (
		updated book.OpenChapter
		applied int
	)
	err := h.whileIdle(id, func() (err error) {
		updated, applied, err = h.store.ApplySpellReplacements(id, cid, in.Base, in.Replacements)
		return err
	})
	entry.Count = applied
	h.reportText(w, entry, err)
	switch {
	case errors.Is(err, errNarrating), errors.Is(err, errPublishing):
		web.WriteError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeChapter(w, updated, err)
	default:
		web.WriteJSON(w, http.StatusOK, map[string]any{
			"chapter": updated,
			"applied": applied,
		})
	}
}

func (h *studioBooks) getBookDictionary(w http.ResponseWriter, r *http.Request) {
	bd, err := h.store.BookDictionary(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, bd)
}

func (h *studioBooks) updateBookDictionary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Word         string `json:"word"`
		AllowEnglish *bool  `json:"allowEnglish"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Word) == "" && in.AllowEnglish == nil {
		web.WriteError(w, http.StatusBadRequest, "provide a word or allowEnglish setting")
		return
	}
	var (
		bd  book.BookDictionary
		err error
	)
	if in.AllowEnglish != nil {
		bd, err = h.store.SetAllowEnglish(id, *in.AllowEnglish)
		if err != nil {
			writeStoreError(w, err)
			return
		}
	}
	if strings.TrimSpace(in.Word) != "" {
		bd, err = h.store.AddBookDictionaryWord(id, in.Word)
		if err != nil {
			writeStoreError(w, err)
			return
		}
	}
	web.WriteJSON(w, http.StatusOK, bd)
}

func (h *studioBooks) deleteBookDictionaryWord(w http.ResponseWriter, r *http.Request) {
	word := readWordParam(w, r)
	if word == "" {
		return
	}
	bd, err := h.store.RemoveBookDictionaryWord(r.PathValue("id"), word)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, bd)
}

func (h *studioBooks) getStudioDictionary(w http.ResponseWriter, _ *http.Request) {
	words, err := h.store.StudioDictionary()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string][]string{"words": words})
}

func (h *studioBooks) addStudioDictionaryWord(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Word string `json:"word"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	words, err := h.store.AddStudioDictionaryWord(in.Word)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string][]string{"words": words})
}

func (h *studioBooks) deleteStudioDictionaryWord(w http.ResponseWriter, r *http.Request) {
	word := readWordParam(w, r)
	if word == "" {
		return
	}
	words, err := h.store.RemoveStudioDictionaryWord(word)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string][]string{"words": words})
}

func readWordParam(w http.ResponseWriter, r *http.Request) string {
	if word := strings.TrimSpace(r.URL.Query().Get("word")); word != "" {
		return word
	}
	var in struct {
		Word string `json:"word"`
	}
	if r.ContentLength != 0 {
		if !web.DecodeJSON(w, r, &in) {
			return ""
		}
		if word := strings.TrimSpace(in.Word); word != "" {
			return word
		}
	}
	web.WriteError(w, http.StatusBadRequest, "dictionary word is required")
	return ""
}
