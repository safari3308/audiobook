// Package hosting builds the HTTP handler for Hosting.
package hosting

import (
	"io/fs"
	"net/http"

	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/bookmark"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/server/web"
)

// Deps are the services the Hosting handlers use.
type Deps struct {
	// Library enables Hosting's Library and publish-receive routes. They accept PublishToken, when it is set,
	// or the token of a paired Studio.
	Library library.Storage
	// Moves enables the routes of Move Audio. It is set with several Storages only.
	Moves AudioMoves
	// StorageAdmin enables the Admin routes for managing Storages persisted in app.db (spec 039).
	StorageAdmin StorageAdmin
	PublishToken string
	// UploadSigner enables signed upload URLs served by Hosting for drivers without SignedURLs.
	UploadSigner *library.HMACSigner
	// Pairing connects Studios to Hosting; nil leaves its routes off.
	Pairing *HostingPairing
	// Auth is the sign-in; nil when it is not configured.
	Auth *auth.Service
	// Progress keeps each Listener's place in each Book; nil leaves the Progress routes off.
	Progress *progress.Store
	// Bookmarks keeps the words each Listener has marked; nil leaves the Bookmark routes off.
	Bookmarks *bookmark.Store
	// Dictionary answers word lookups; nil leaves the route off.
	Dictionary Dictionary
	// Events streams live Admin updates over SSE (GET /api/admin/events); nil leaves the route off.
	Events *AdminEvents
}

// stateReporter is implemented by managed Libraries that track startup and lock states (spec 039).
type stateReporter interface {
	State() string
	NotReadyErr() error
}

// New returns the HTTP handler for Hosting. webFS is the embedded React build; a nil webFS serves API routes only.
func New(cfg hostingcfg.Config, webFS fs.FS, version string, deps Deps) http.Handler {
	mux := http.NewServeMux()
	web.RegisterCommon(mux, version, "hosting", nil)
	if deps.Library != nil {
		guard := hostingGuard(mux, cfg, deps.Auth)
		registerHostingLibrary(mux, deps.Library, guard)
		if deps.Progress != nil {
			registerHostingProgress(mux, deps.Progress, deps.Library, guard)
		}
		if deps.Bookmarks != nil {
			registerHostingBookmarks(mux, deps.Bookmarks, guard)
		}
		if deps.Dictionary != nil {
			registerHostingDictionary(mux, deps.Dictionary, guard)
		}
	}
	admin := adminGuard(cfg, deps.Auth)
	if deps.Events != nil {
		registerHostingAdminEvents(mux, deps.Events, admin)
	}
	if deps.Library != nil {
		var tokens studioTokens
		if deps.Pairing != nil {
			tokens = deps.Pairing.Tokens
			registerHostingPairing(mux, *deps.Pairing, deps.PublishToken != "", admin, deps.Events)
		}
		registerHostingPublish(mux, deps.Library, deps.PublishToken, tokens, deps.Events)
		registerHostingUpload(mux, deps.Library, deps.UploadSigner)
		registerHostingAdminLibrary(mux, deps.Library, admin, deps.StorageAdmin == nil, deps.Events)
		if deps.Moves != nil {
			var normalizeTo func(string) string
			if deps.StorageAdmin != nil {
				normalizeTo = func(name string) string {
					if name == "" || name == library.MainStorageName() {
						return name
					}
					for _, e := range deps.StorageAdmin.Entries() {
						if e.Main && e.Name == name {
							return library.MainStorageName()
						}
					}
					return name
				}
			}
			registerHostingAdminMoves(mux, deps.Moves, admin, normalizeTo)
		}
	}
	if deps.StorageAdmin != nil {
		registerHostingStorageAdmin(mux, deps.StorageAdmin, deps.Library, admin, deps.Events)
	}
	mux.HandleFunc("GET /api/hosting/status", func(w http.ResponseWriter, _ *http.Request) {
		if sr, ok := deps.Library.(stateReporter); ok {
			st := sr.State()
			body := map[string]any{"ready": st == library.StateReady, "state": st}
			if st == library.StateReady {
				body["storage"] = deps.Library.Stats()
			}
			web.WriteJSON(w, http.StatusOK, body)
			return
		}
		body := map[string]any{"ready": true}
		if deps.Library != nil {
			body["storage"] = deps.Library.Stats()
		}
		web.WriteJSON(w, http.StatusOK, body)
	})
	web.RegisterFallback(mux, webFS)
	return web.SecurityHeaders(mux)
}
