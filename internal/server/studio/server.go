// Package studio builds the HTTP handler for Studio.
package studio

import (
	"io/fs"
	"net/http"
	"time"

	"github.com/safari3308/audiobook/internal/activity"
	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/book"
	studiocfg "github.com/safari3308/audiobook/internal/config/studio"
	"github.com/safari3308/audiobook/internal/narrate"
	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/web"
)

// Deps are the services the Studio handlers use. A nil Books disables the Studio book routes.
type Deps struct {
	Books *book.Store
	// Narration is optional; without it the narration routes are not registered.
	Narration *Narration
	// Publish enables Studio publishing; nil leaves those routes off.
	Publish *publish.Manager
	// Connection pairs Studio with a Hosting; nil leaves those routes off.
	Connection *publish.Connection
	// Auth is used only when cfg says sign-in is on, and is made from cfg when it is nil.
	Auth *auth.Service
	// Activity is Studio's Console; nil makes one from the configuration.
	Activity *activity.Log
}

// New returns the HTTP handler for Studio. webFS is the embedded React build; a nil webFS serves API routes only.
func New(cfg studiocfg.Config, webFS fs.FS, version string, deps Deps) http.Handler {
	h, _ := newHandler(cfg, webFS, version, deps)
	return h
}

// router is what the Studio routes are registered on.
type router = web.Router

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
func newHandler(cfg studiocfg.Config, webFS fs.FS, version string, deps Deps) (http.Handler, []string) {
	mux := &recordingMux{ServeMux: http.NewServeMux()}
	deps.Auth = studioSignInService(cfg, deps)
	return guarded(cfg, mux, deps.Auth, routeHandler(mux, cfg, webFS, version, deps)), mux.patterns
}

// guarded applies what holds for every request.
func guarded(cfg studiocfg.Config, mux *recordingMux, signIn *auth.Service, h http.Handler) http.Handler {
	check := newStudioCheck(cfg.AllowInsecureLAN)
	if cfg.SignInOn() {
		h = requireSession(mux, signIn, h)
		if signIn != nil {
			check.public = newPublicSite(signIn.PublicURL())
		}
	}
	// Outermost, so that no route misses it and a refused request reaches nothing else.
	h = check.wrap(h)
	return web.SecurityHeaders(h)
}

// routeHandler registers the Studio routes on mux.
func routeHandler(mux *recordingMux, cfg studiocfg.Config, webFS fs.FS, version string, deps Deps) http.Handler {
	var extra map[string]any
	if cfg.SignInOn() {
		extra = map[string]any{"signIn": true}
	}
	web.RegisterCommon(mux, version, "studio", extra)

	console := deps.Activity
	if console == nil {
		console = NewActivity(cfg)
	}
	useActivity(console, deps)
	registerStudioEvents(mux, console)
	registerStudioProofread(mux, cfg, deps.Books, console)
	if deps.Auth != nil {
		deps.Auth.Routes(mux)
	}
	mux.HandleFunc("GET /api/studio/status", func(w http.ResponseWriter, _ *http.Request) {
		web.WriteJSON(w, http.StatusOK, map[string]any{"ready": true})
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

	web.RegisterFallback(mux, webFS)

	var handler http.Handler = mux
	if console != nil {
		handler = (&failures{log: console, seen: map[string]time.Time{}}).observe(handler, deps.Books)
	}
	return handler
}
