package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
)

// maxTextBody bounds a saved Chapter. It is far above any real one, because a Chapter that cannot be saved
// would keep the author's text on the page only.
const maxTextBody = 32 << 20

func (h *studioBooks) registerEditor(mux *http.ServeMux) {
	const chapter = "/api/studio/books/{id}/chapters/{cid}"
	mux.HandleFunc("GET "+chapter, h.chapter)
	mux.HandleFunc("PUT "+chapter+"/text", h.saveText)
	mux.HandleFunc("POST "+chapter+"/split-at", h.splitAt)
	mux.HandleFunc("POST "+chapter+"/split-at/undo", h.undoSplitAt)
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
	if !decodeText(w, r, &in) {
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
	if !decodeText(w, r, &in) {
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
	entry := h.textEntry(KindRestored, r.PathValue("id"), r.PathValue("cid"))
	entry.Count = versionNumber(r)
	c, err := h.store.Restore(r.PathValue("id"), r.PathValue("cid"), versionNumber(r), in.Base)
	h.reportText(entry, err)
	writeChapter(w, c, err)
}

// splitAt starts a new Chapter at the cursor.
func (h *studioBooks) splitAt(w http.ResponseWriter, r *http.Request) {
	var in book.SplitPlace
	if !decodeText(w, r, &in) {
		return
	}
	entry := h.textEntry(KindSplit, r.PathValue("id"), r.PathValue("cid"))
	meta, err := h.store.SplitAt(r.PathValue("id"), r.PathValue("cid"), in)
	if err == nil {
		// The entry leads to the Chapter that was made.
		entry.ChapterID, entry.ChapterTitle, entry.Count = meta.ID, meta.Title, 1
	}
	h.reportText(entry, err)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

// undoSplitAt takes back the split that made this Chapter. It removes the Chapter with its audio, so it waits
// for a Narration Job and a Publish like Delete does.
func (h *studioBooks) undoSplitAt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.busy(w, id) {
		return
	}
	if h.publishing != nil && h.publishing(id) {
		writeError(w, http.StatusConflict, "a publish of this book is running; wait for it to finish")
		return
	}
	undo := h.takeBackSplit
	if undo == nil {
		undo = h.store.UndoSplitAt
	}
	entry := h.textEntry(KindSplitUndone, id, r.PathValue("cid"))
	err := undo(id, r.PathValue("cid"))
	h.reportText(entry, err)
	switch {
	case errors.Is(err, narrate.ErrBusy):
		writeError(w, http.StatusConflict, "a narration job is running for this book; wait for it to finish")
		return
	case err != nil:
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
	err := decodeBody(w, r, v, limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
	}
	return err == nil
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// decodeText reads the text of a Chapter, and says so when it is the size that is refused.
func decodeText(w http.ResponseWriter, r *http.Request, v any) bool {
	err := decodeBody(w, r, v, maxTextBody)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, "the text is too large to save")
	case err != nil:
		writeError(w, http.StatusBadRequest, "invalid JSON body")
	}
	return err == nil
}
