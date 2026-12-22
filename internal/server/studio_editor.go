package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
)

// maxTextBody bounds a saved Chapter. It is far above any real one, because a Chapter that cannot be saved
// would keep the author's text on the page only.
const maxTextBody = 32 << 20

func (h *studioBooks) registerEditor(mux *http.ServeMux) {
	const chapter = "/api/studio/books/{id}/chapters/{cid}"
	mux.HandleFunc("GET "+chapter, h.chapter)
	mux.HandleFunc("PUT "+chapter+"/text", h.saveText)
}

func (h *studioBooks) chapter(w http.ResponseWriter, r *http.Request) {
	c, err := h.store.Open(r.PathValue("id"), r.PathValue("cid"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (h *studioBooks) saveText(w http.ResponseWriter, r *http.Request) {
	var in book.TextSave
	if !decodeUpTo(w, r, &in, maxTextBody) {
		return
	}
	c, err := h.store.SaveText(r.PathValue("id"), r.PathValue("cid"), in)
	writeChapter(w, c, err)
}

// writeChapter answers a change of a Chapter. A conflict carries the present Chapter, so the author can
// choose between the two texts.
func writeChapter(w http.ResponseWriter, c book.OpenChapter, err error) {
	switch {
	case errors.Is(err, book.ErrConflict) && c.Version != "":
		writeJSON(w, http.StatusConflict, map[string]any{"error": strings.TrimPrefix(err.Error(), book.ErrConflict.Error()+": "), "current": c})
	case err != nil:
		writeStoreError(w, err)
	default:
		writeJSON(w, http.StatusOK, c)
	}
}

func decodeUpTo(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}
