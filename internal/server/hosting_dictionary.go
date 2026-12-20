package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/safari3308/audiobook/internal/dictionary"
)

// Dictionary looks words up; *dictionary.Service implements it.
type Dictionary interface {
	Lookup(ctx context.Context, lang, word string) (dictionary.Entry, error)
}

// registerHostingDictionary adds the word lookup route for signed-in Listeners.
func registerHostingDictionary(mux *http.ServeMux, dict Dictionary, guard guardFunc) {
	mux.HandleFunc("GET /api/dictionary", guard(func(w http.ResponseWriter, r *http.Request, _ string) {
		q := r.URL.Query()
		e, err := dict.Lookup(r.Context(), q.Get("lang"), q.Get("word"))
		switch {
		case errors.Is(err, dictionary.ErrInvalid):
			writeError(w, http.StatusBadRequest, "invalid word")
		case errors.Is(err, dictionary.ErrNotFound):
			w.Header().Set("Cache-Control", "private, max-age=3600")
			writeError(w, http.StatusNotFound, "no definition found")
		case errors.Is(err, dictionary.ErrBusy):
			w.Header().Set("Retry-After", "2")
			writeError(w, http.StatusTooManyRequests, "too many lookups; try again shortly")
		case err != nil:
			writeError(w, http.StatusBadGateway, "the dictionary is not available")
		default:
			w.Header().Set("Cache-Control", "private, max-age=86400")
			writeJSON(w, http.StatusOK, map[string]any{"entry": e})
		}
	}))
}
