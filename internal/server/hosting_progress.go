package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/safari3308/audiobook/internal/progress"
)

const maxProgressBody = 4 << 10

// registerHostingProgress adds the Listener's Progress routes. Every route is scoped to the signed-in
// Listener; one Listener can never read or write another's Progress.
func registerHostingProgress(mux *http.ServeMux, store *progress.Store, guard guardFunc) {
	mux.HandleFunc("GET /api/progress", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		list, err := store.List(r.Context(), listener)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read progress")
			return
		}
		noStore(w)
		writeJSON(w, http.StatusOK, list)
	}))
	mux.HandleFunc("GET /api/progress/{id}", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		id := r.PathValue("id")
		if !progress.ValidID(id) {
			writeError(w, http.StatusBadRequest, "invalid book id")
			return
		}
		p, err := store.Get(r.Context(), listener, id)
		switch {
		case errors.Is(err, progress.ErrNotFound):
			writeError(w, http.StatusNotFound, "no progress yet")
		case err != nil:
			writeError(w, http.StatusInternalServerError, "could not read progress")
		default:
			noStore(w)
			writeJSON(w, http.StatusOK, p)
		}
	}))
	mux.HandleFunc("PUT /api/progress/{id}", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		// A cross-site page can send a "simple" request with a JSON body; only a real JSON content type
		// forces the browser to ask first.
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "send application/json")
			return
		}
		var in progress.Save
		dec := json.NewDecoder(io.LimitReader(r.Body, maxProgressBody+1))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || dec.Decode(&struct{}{}) != io.EOF {
			writeError(w, http.StatusBadRequest, "invalid progress")
			return
		}
		p, err := store.Put(r.Context(), listener, r.PathValue("id"), in)
		var ce *progress.ConflictError
		switch {
		case errors.As(err, &ce):
			noStore(w)
			writeJSON(w, http.StatusConflict, map[string]any{"error": "progress changed on another device", "current": ce.Current})
		case errors.Is(err, progress.ErrInvalid):
			writeError(w, http.StatusBadRequest, "invalid progress")
		case err != nil:
			writeError(w, http.StatusInternalServerError, "could not save progress")
		default:
			noStore(w)
			writeJSON(w, http.StatusOK, p)
		}
	}))
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }
