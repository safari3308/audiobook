package studio

import (
	"errors"
	"net/http"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/server/web"
)

func (h *studioBooks) registerMarkdown(mux router) {
	const chapter = "/api/studio/books/{id}/chapters/{cid}/markdown"
	mux.HandleFunc("GET "+chapter, h.exportMarkdown)
	mux.HandleFunc("POST "+chapter+"/preview", h.previewMarkdown)
	mux.HandleFunc("POST "+chapter+"/apply", h.applyMarkdown)
}

func (h *studioBooks) exportMarkdown(w http.ResponseWriter, r *http.Request) {
	md, version, err := h.store.ExportMarkdown(r.PathValue("id"), r.PathValue("cid"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]string{
		"version":  version,
		"markdown": md,
	})
}

func (h *studioBooks) previewMarkdown(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Markdown string `json:"markdown"`
	}
	if !decodeText(w, r, &in) {
		return
	}
	preview, err := h.store.PreviewMarkdown(r.PathValue("id"), r.PathValue("cid"), in.Markdown)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, preview)
}

func (h *studioBooks) applyMarkdown(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base     string `json:"base"`
		Markdown string `json:"markdown"`
	}
	if !decodeText(w, r, &in) {
		return
	}
	id, cid := r.PathValue("id"), r.PathValue("cid")
	entry := h.textEntry(KindMarkdownApplied, id, cid)
	var updated book.OpenChapter
	err := h.whileIdle(id, func() (err error) {
		updated, err = h.store.ApplyMarkdown(id, cid, in.Base, in.Markdown)
		return err
	})
	h.reportText(w, entry, err)
	switch {
	case errors.Is(err, errNarrating), errors.Is(err, errPublishing):
		web.WriteError(w, http.StatusConflict, err.Error())
	default:
		writeChapter(w, updated, err)
	}
}
