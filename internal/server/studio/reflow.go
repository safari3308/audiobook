package studio

import (
	"errors"
	"net/http"

	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/web"
)

func (h *studioBooks) registerReflow(mux router) {
	mux.HandleFunc("POST /api/studio/books/{id}/reflow/preview", h.previewReflow)
	mux.HandleFunc("POST /api/studio/books/{id}/reflow", h.reflow)
	mux.HandleFunc("DELETE /api/studio/books/{id}/reflow", h.undoReflow)
}

// previewReflow says what a Reflow would change. It writes nothing, so it also answers while jobs run.
func (h *studioBooks) previewReflow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chapters []string `json:"chapters"`
	}
	// An empty body asks for every Chapter, like a body that names none.
	if r.ContentLength != 0 && !decodeText(w, r, &in) {
		return
	}
	found, err := h.store.PreviewReflow(r.Context(), r.PathValue("id"), in.Chapters)
	if err != nil {
		if r.Context().Err() == nil {
			writeStoreError(w, err)
		}
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"chapters": found})
}

func (h *studioBooks) reflow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chapters []book.ReflowChoice `json:"chapters"`
	}
	// The breaks of a large Book are far more than the usual body limit.
	if !decodeText(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	var changed int
	err := h.whileIdle(id, func() (err error) {
		changed, err = h.store.Reflow(id, in.Chapters)
		return err
	})
	only := ""
	if len(in.Chapters) == 1 {
		only = in.Chapters[0].Chapter
	}
	entry := h.textEntry(KindReflow, id, only)
	entry.Count = changed
	h.reportText(w, entry, err)
	if !writeIdleError(w, err) {
		web.WriteJSON(w, http.StatusOK, map[string]int{"changed": changed})
	}
}

func (h *studioBooks) undoReflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var restored, skipped int
	err := h.whileIdle(id, func() (err error) {
		restored, skipped, err = h.store.UndoReflow(id)
		return err
	})
	entry := h.textEntry(KindReflowUndone, id, "")
	entry.Count, entry.Skipped = restored, skipped
	h.reportText(w, entry, err)
	if !writeIdleError(w, err) {
		web.WriteJSON(w, http.StatusOK, map[string]int{"restored": restored, "skipped": skipped})
	}
}

var (
	errNarrating  = errors.New("a narration job is running for this book; wait for it to finish")
	errPublishing = errors.New("a publish of this book is running; wait for it to finish")
)

// whileIdle runs a change of Chapter texts only while neither a Narration Job nor a Publish of the Book runs,
// and keeps both from starting until it is done. The publish lock is taken first (see publish.WhileIdle).
func (h *studioBooks) whileIdle(id string, change func() error) error {
	narration := func() error {
		if h.narrationIdle != nil {
			err := h.narrationIdle(id, change)
			if errors.Is(err, narrate.ErrBusy) {
				return errNarrating
			}
			return err
		}
		if h.narrating != nil && h.narrating(id) {
			return errNarrating
		}
		return change()
	}
	if h.publishIdle != nil {
		err := h.publishIdle(id, narration)
		if errors.Is(err, publish.ErrBusy) {
			return errPublishing
		}
		return err
	}
	if h.publishing != nil && h.publishing(id) {
		return errPublishing
	}
	return narration()
}

// writeIdleError answers the error of a change run with whileIdle and reports whether there was one.
func writeIdleError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errNarrating), errors.Is(err, errPublishing):
		web.WriteError(w, http.StatusConflict, err.Error())
	default:
		writeStoreError(w, err)
	}
	return true
}
