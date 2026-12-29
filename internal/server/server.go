// Package server builds the HTTP handler for either run mode.
package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/book"
	"github.com/safari3308/audiobook/internal/bookmark"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/library"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/progress"
	"github.com/safari3308/audiobook/internal/publish"
)

// Deps are the services the handlers use. A nil Books disables the Studio book routes.
type Deps struct {
	Books *book.Store
	// Narration is optional; without it the narration routes are not registered.
	Narration *Narration
	// Library enables Hosting's publish-receive routes. They accept PublishToken, when it is set, or the token
	// of a paired Studio. Publish enables Studio publishing; nil leaves those routes off.
	Publish *publish.Manager
	Library library.Storage
	// Moves enables the routes of Move Audio. It is set with several Storages only.
	Moves        AudioMoves
	PublishToken string
	// Connection pairs Studio with a Hosting; nil leaves those routes off.
	Connection *publish.Connection
	// Pairing connects Studios to Hosting; nil leaves its routes off.
	Pairing *HostingPairing
	// Auth is the sign-in. Hosting's is nil when it is not configured. Studio's is used only when cfg says
	// sign-in is on, and is made from cfg when it is nil.
	Auth *auth.Service
	// Progress keeps each Listener's place in each Book; nil leaves the Progress routes off.
	Progress *progress.Store
	// Bookmarks keeps the words each Listener has marked; nil leaves the Bookmark routes off.
	Bookmarks *bookmark.Store
	// Dictionary answers word lookups; nil leaves the route off.
	Dictionary Dictionary
	// Activity is Studio's Console; nil makes one from the configuration.
	Activity *activity.Log
}

// New returns the HTTP handler for cfg.Mode. Routes of the other mode are not registered, so they
// answer 404. webFS is the embedded React build; a nil webFS serves API routes only.
func New(cfg config.Config, webFS fs.FS, version string, deps Deps) http.Handler {
	h, _ := newHandler(cfg, webFS, version, deps)
	return h
}

// router is what the Studio routes are registered on.
type router interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// recordingMux remembers its patterns, so that a test can ask for every route.
type recordingMux struct {
	*http.ServeMux
	patterns []string
}

func (m *recordingMux) Handle(pattern string, handler http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, handler)
}

func (m *recordingMux) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	m.Handle(pattern, http.HandlerFunc(handler))
}

// newHandler puts the two halves together. Everything that answers requests is built by routeHandler, so that
// guarded is the one place around it; a test pins both functions.
func newHandler(cfg config.Config, webFS fs.FS, version string, deps Deps) (http.Handler, []string) {
	mux := &recordingMux{ServeMux: http.NewServeMux()}
	if cfg.Mode == config.ModeStudio {
		deps.Auth = studioSignInService(cfg, deps)
	}
	return guarded(cfg, mux, deps.Auth, routeHandler(mux, cfg, webFS, version, deps)), mux.patterns
}

// guarded applies what holds for every request.
func guarded(cfg config.Config, mux *recordingMux, signIn *auth.Service, h http.Handler) http.Handler {
	if cfg.Mode == config.ModeStudio {
		check := newStudioCheck(cfg.AllowInsecureLAN)
		if cfg.SignInOn() {
			h = requireSession(mux, signIn, h)
			if signIn != nil {
				check.public = newPublicSite(signIn.PublicURL())
			}
		}
		// Outermost, so that no route misses it and a refused request reaches nothing else.
		h = check.wrap(h)
	}
	return securityHeaders(h)
}

// routeHandler registers the routes of cfg.Mode on mux.
func routeHandler(mux *recordingMux, cfg config.Config, webFS fs.FS, version string, deps Deps) http.Handler {

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, _ *http.Request) {
		info := map[string]any{
			"name":    "audiobook",
			"version": version,
			"mode":    string(cfg.Mode),
		}
		if cfg.Mode == config.ModeStudio && cfg.SignInOn() {
			info["signIn"] = true
		}
		writeJSON(w, http.StatusOK, info)
	})

	var console *activity.Log
	switch cfg.Mode {
	case config.ModeStudio:
		console = deps.Activity
		if console == nil {
			console = NewActivity(cfg)
		}
		useActivity(console, deps)
		registerStudioEvents(mux, console)
		if deps.Auth != nil {
			deps.Auth.Routes(mux)
		}
		mux.HandleFunc("GET /api/studio/status", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"ready": true})
		})
		if deps.Books != nil {
			jobs := studioJobs{
				narrating: func(id string) bool {
					if deps.Narration == nil {
						return false
					}
					j := deps.Narration.Manager.Job(id)
					return j != nil && j.State == narrate.JobRunning
				},
				publishing: func(id string) bool {
					if deps.Publish == nil {
						return false
					}
					j := deps.Publish.Job(id)
					return j != nil && j.State == publish.JobRunning
				},
			}
			if deps.Narration != nil {
				jobs.deleteChapter = deps.Narration.Manager.DeleteChapter
				jobs.takeBackSplit = deps.Narration.Manager.UndoSplitAt
				jobs.narrationIdle = deps.Narration.Manager.WhileIdle
			}
			if deps.Publish != nil {
				jobs.publishIdle = deps.Publish.WhileIdle
			}
			registerStudioBooks(mux, deps.Books, jobs, console)
			registerStudioPublish(mux, deps.Publish)
			if deps.Connection != nil {
				registerStudioPairing(mux, deps.Connection, cfg.SignInOn())
			}
			registerStudioExport(mux, deps.Books, deps.Narration, console)
			if deps.Narration != nil {
				if deps.Publish != nil && deps.Narration.PublishRunning == nil {
					pub := deps.Publish
					deps.Narration.PublishRunning = func(id string) bool {
						j := pub.Job(id)
						return j != nil && j.State == publish.JobRunning
					}
				}
				registerStudioNarration(mux, deps.Books, deps.Narration)
			}
		}
	case config.ModeHosting:
		if deps.Library != nil {
			guard := hostingGuard(mux.ServeMux, cfg, deps.Auth)
			registerHostingLibrary(mux.ServeMux, deps.Library, guard)
			if deps.Progress != nil {
				registerHostingProgress(mux.ServeMux, deps.Progress, deps.Library, guard)
			}
			if deps.Bookmarks != nil {
				registerHostingBookmarks(mux.ServeMux, deps.Bookmarks, guard)
			}
			if deps.Dictionary != nil {
				registerHostingDictionary(mux.ServeMux, deps.Dictionary, guard)
			}
		}
		if deps.Library != nil {
			var tokens studioTokens
			if deps.Pairing != nil {
				tokens = deps.Pairing.Tokens
				registerHostingPairing(mux.ServeMux, *deps.Pairing, deps.PublishToken != "", adminGuard(cfg, deps.Auth))
			}
			registerHostingPublish(mux.ServeMux, deps.Library, deps.PublishToken, tokens)
			registerHostingAdminLibrary(mux.ServeMux, deps.Library, adminGuard(cfg, deps.Auth))
			if deps.Moves != nil {
				registerHostingAdminMoves(mux.ServeMux, deps.Moves, adminGuard(cfg, deps.Auth))
			}
		}
		mux.HandleFunc("GET /api/hosting/status", func(w http.ResponseWriter, _ *http.Request) {
			body := map[string]any{"ready": true}
			if deps.Library != nil {
				body["storage"] = deps.Library.Stats()
			}
			writeJSON(w, http.StatusOK, body)
		})
	}

	// Unknown API paths never fall through to the single-page app.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	if webFS != nil {
		mux.Handle("/", spaHandler(webFS))
	}

	var handler http.Handler = mux
	if console != nil {
		handler = (&failures{log: console, seen: map[string]time.Time{}}).observe(handler, deps.Books)
	}
	return handler
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// spaHandler serves files from webFS and falls back to index.html for client-side routes.
func spaHandler(webFS fs.FS) http.Handler {
	files := http.FileServerFS(webFS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if info, err := fs.Stat(webFS, name); err == nil && !info.IsDir() {
			switch {
			case name == "sw.js":
				// The browser must always re-check the service worker for updates.
				w.Header().Set("Cache-Control", "no-cache")
			case name == "manifest.webmanifest":
				w.Header().Set("Content-Type", "application/manifest+json")
				w.Header().Set("Cache-Control", "no-cache")
			}
			if strings.HasPrefix(name, "assets/") {
				// Vite fingerprints everything under assets/, so it can be cached for good.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		// A missing file with an extension is a stale asset reference, not a client route.
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(webFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
