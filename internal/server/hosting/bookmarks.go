package hosting

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/safari3308/audiobook/internal/bookmark"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/server/web"
)

const maxBookmarkBody = 64 << 10

type bookmarkAnswer struct {
	Bookmarks []bookmark.Bookmark `json:"bookmarks"`
	// Refused are the additions over the limit of a Book.
	Refused []bookmark.Key `json:"refused,omitempty"`
}

// registerHostingBookmarks adds the Listener's Bookmark routes. Both are scoped to the signed-in Listener, as
// those of Progress are. A Bookmark holds words of a Book: nothing of a request or an answer is logged.
func registerHostingBookmarks(mux *http.ServeMux, store *bookmark.Store, guard guardFunc) {
	mux.HandleFunc("GET /api/bookmarks/{book}", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		book := r.PathValue("book")
		if !progress.ValidID(book) {
			web.WriteError(w, http.StatusBadRequest, "invalid book id")
			return
		}
		list, err := store.List(r.Context(), listener, book)
		if err != nil {
			web.WriteError(w, http.StatusInternalServerError, "could not read bookmarks")
			return
		}
		noStore(w)
		web.WriteJSON(w, http.StatusOK, bookmarkAnswer{Bookmarks: list})
	}))
	mux.HandleFunc("POST /api/bookmarks/{book}", guard(func(w http.ResponseWriter, r *http.Request, listener string) {
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			web.WriteError(w, http.StatusUnsupportedMediaType, "send application/json")
			return
		}
		var in bookmark.Changes
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBookmarkBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil || dec.Decode(&struct{}{}) != io.EOF {
			web.WriteError(w, http.StatusBadRequest, "invalid bookmarks")
			return
		}
		list, refused, err := store.Apply(r.Context(), listener, r.PathValue("book"), in)
		switch {
		case errors.Is(err, bookmark.ErrInvalid):
			web.WriteError(w, http.StatusBadRequest, "invalid bookmarks")
		case err != nil:
			web.WriteError(w, http.StatusInternalServerError, "could not save bookmarks")
		default:
			noStore(w)
			web.WriteJSON(w, http.StatusOK, bookmarkAnswer{Bookmarks: list, Refused: refused})
		}
	}))
}
