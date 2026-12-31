package hosting

import (
	"net/http"

	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/server/web"
)

// registerHostingAdminLibrary adds the Admin routes of the Library: the Storages (when StorageAdmin is not
// registered), the published Books, and the unpublish of one (spec 037, FR-25).
func registerHostingAdminLibrary(mux *http.ServeMux, lib library.Storage, admin adminFunc, includeStorages bool, events *AdminEvents) {
	route := func(pattern string, fn http.HandlerFunc) {
		mux.HandleFunc(pattern, admin(func(w http.ResponseWriter, r *http.Request, _ string) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r)
		}))
	}
	if includeStorages {
		route("GET "+adminBase+"/storages", func(w http.ResponseWriter, r *http.Request) {
			if sr, ok := lib.(stateReporter); ok {
				if err := sr.NotReadyErr(); err != nil {
					writeLibraryError(w, err)
					return
				}
			}
			web.WriteJSON(w, http.StatusOK, map[string]any{"storages": lib.AdminStorages(r.Context())})
		})
	}
	route("GET "+adminBase+"/storages/freeing", func(w http.ResponseWriter, _ *http.Request) {
		if sr, ok := lib.(stateReporter); ok {
			if err := sr.NotReadyErr(); err != nil {
				writeLibraryError(w, err)
				return
			}
		}
		web.WriteJSON(w, http.StatusOK, map[string]any{"freeing": lib.Freeing()})
	})
	route("GET "+adminBase+"/books", func(w http.ResponseWriter, _ *http.Request) {
		books, err := lib.AdminBooks()
		if err != nil {
			writeLibraryError(w, err)
			return
		}
		web.WriteJSON(w, http.StatusOK, map[string]any{"books": books})
	})
	route("DELETE "+adminBase+"/books/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := lib.Delete(r.PathValue("id")); err != nil {
			writeLibraryError(w, err)
			return
		}
		events.EmitInvalidation(EventBooks)
		if events != nil {
			events.EmitFreeing(lib.Freeing())
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
