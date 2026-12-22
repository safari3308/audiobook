package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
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
	mux.HandleFunc("GET "+chapter+"/versions", h.versions)
	mux.HandleFunc("POST "+chapter+"/versions", h.keepVersion)
	mux.HandleFunc("GET "+chapter+"/versions/{n}", h.version)
	mux.HandleFunc("POST "+chapter+"/versions/{n}/restore", h.restore)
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

func (h *studioBooks) versions(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.Versions(r.PathValue("id"), r.PathValue("cid"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// versionNumber reads {n}; anything but a number names no Version, which the store answers with "not found".
func versionNumber(r *http.Request) int {
	n, _ := strconv.Atoi(r.PathValue("n"))
	return n
}

func (h *studioBooks) version(w http.ResponseWriter, r *http.Request) {
	v, err := h.store.Version(r.PathValue("id"), r.PathValue("cid"), versionNumber(r))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// keepVersion keeps a text the author gave up for the one saved meanwhile.
func (h *studioBooks) keepVersion(w http.ResponseWriter, r *http.Request) {
	var in book.TextSave
	if !decodeUpTo(w, r, &in, maxTextBody) {
		return
	}
	if err := h.store.KeepVersion(r.PathValue("id"), r.PathValue("cid"), in); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioBooks) restore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base string `json:"base"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	c, err := h.store.Restore(r.PathValue("id"), r.PathValue("cid"), versionNumber(r), in.Base)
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
