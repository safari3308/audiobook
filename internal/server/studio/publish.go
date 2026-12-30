package studio

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/web"
)

func registerStudioPublish(mux router, m *publish.Manager) {
	h := &studioPublish{m: m}
	mux.HandleFunc("GET /api/studio/publish", h.config)
	// The job alone, for pages that only need to know whether a publish runs. It answers without a Hosting too.
	mux.HandleFunc("GET /api/studio/books/{id}/publish/job", h.job)
	if m == nil {
		return
	}
	mux.HandleFunc("GET /api/studio/books/{id}/publish", h.status)
	mux.HandleFunc("GET /api/studio/books/{id}/publish/readiness", h.readiness)
	mux.HandleFunc("GET /api/studio/books/{id}/publish/storages", h.storages)
	mux.HandleFunc("GET /api/studio/books/{id}/publish/frees", h.frees)
	mux.HandleFunc("POST /api/studio/books/{id}/publish", h.start)
	mux.HandleFunc("DELETE /api/studio/books/{id}/publish", h.unpublish)
	mux.HandleFunc("DELETE /api/studio/books/{id}/publish/job", h.cancel)
}

type studioPublish struct{ m *publish.Manager }

func (h *studioPublish) config(w http.ResponseWriter, _ *http.Request) {
	target := ""
	if h.m != nil {
		target = h.m.Target()
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"configured": target != "", "target": target})
}

// job says what the publish job of a Book is doing. Unlike status it reads nothing from disk, where comparing a
// published Book with the last publish reads every Chapter.
func (h *studioPublish) job(w http.ResponseWriter, r *http.Request) {
	var job *publish.Job
	if h.m != nil {
		job = h.m.Job(r.PathValue("id"))
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"job": job})
}

func (h *studioPublish) status(w http.ResponseWriter, r *http.Request) {
	st, err := h.m.Status(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, st)
}

// readiness says what Publish would send and which Chapters would lose their audio.
func (h *studioPublish) readiness(w http.ResponseWriter, r *http.Request) {
	rd, err := h.m.Readiness(r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, rd)
}

// storages says where the audio of the Book can go; it asks Hosting.
func (h *studioPublish) storages(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	places, err := h.m.Places(ctx, r.PathValue("id"))
	switch {
	case errors.Is(err, publish.ErrRefused):
		web.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": publish.CodeConnectionRefused})
	case err != nil:
		if !writeStoreErrorIfKnown(w, err) {
			web.WriteError(w, http.StatusBadGateway, "Hosting could not be asked where the audio can go")
		}
	default:
		web.WriteJSON(w, http.StatusOK, places)
	}
}

// frees says how much space an unpublish of the Book gives back; it asks Hosting.
func (h *studioPublish) frees(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	frees, err := h.m.Frees(ctx, r.PathValue("id"))
	switch {
	case errors.Is(err, publish.ErrRefused):
		web.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": publish.CodeConnectionRefused})
	case err != nil:
		if !writeStoreErrorIfKnown(w, err) {
			web.WriteError(w, http.StatusBadGateway, "Hosting could not be asked how much space the book takes")
		}
	default:
		web.WriteJSON(w, http.StatusOK, map[string]any{"frees": frees})
	}
}

func (h *studioPublish) start(w http.ResponseWriter, r *http.Request) {
	var in publish.Options
	if r.ContentLength != 0 && !web.DecodeJSON(w, r, &in) {
		return
	}
	switch err := h.m.Start(r.PathValue("id"), in); {
	case errors.Is(err, publish.ErrConfirmText):
		noteReported(w)
		web.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": publish.CodeConfirmText})
	case errors.Is(err, publish.ErrChanged):
		noteReported(w)
		web.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "code": publish.CodeChanged})
	case errors.Is(err, publish.ErrBusy):
		web.WriteError(w, http.StatusConflict, "a publish job is already running")
	case errors.Is(err, publish.ErrNotConnected), errors.Is(err, publish.ErrSwitching):
		noteReported(w)
		web.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, publish.ErrNotReady):
		web.WriteError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), publish.ErrNotReady.Error()+": "))
	case err != nil:
		noteReported(w) // the Manager put it into the Console
		writeStoreError(w, err)
	default:
		id := 0
		if j := h.m.Job(r.PathValue("id")); j != nil {
			id = j.ID
		}
		web.WriteJSON(w, http.StatusAccepted, map[string]any{"started": true, "job": id})
	}
}

func (h *studioPublish) unpublish(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := h.m.Unpublish(ctx, r.PathValue("id")); err != nil {
		if errors.Is(err, publish.ErrBusy) {
			web.WriteError(w, http.StatusConflict, "a publish job is running for this book")
		} else if errors.Is(err, publish.ErrNotConnected) || errors.Is(err, publish.ErrRefused) {
			web.WriteError(w, http.StatusConflict, err.Error())
		} else if !writeStoreErrorIfKnown(w, err) {
			web.WriteError(w, http.StatusBadGateway, "could not unpublish: Hosting did not accept the request")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioPublish) cancel(w http.ResponseWriter, r *http.Request) {
	h.m.Cancel(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}
