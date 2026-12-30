package studio

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/safari3308/audiobook/internal/auth"
	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/server/web"
)

// With sign-in (spec 029) Studio is opened at one public address, through a proxy or tunnel that ends TLS, and
// only by an Admin. Two things keep it so: studioCheck lets only that name reach the routes, and requireSession
// wants a session for every route that is not listed in openRoutes. The machine itself is no exception: a
// tunnel's requests come from it too.

// refusedNotPublic never names the address: whoever asks another name has no claim to it.
const refusedNotPublic = "Studio only answers at its public address."

// openRoutes are the only patterns that answer without a session: the health check, the sign-in and the files of
// the web app. A route that is not here is closed, so nothing needs to be remembered when one is added.
var openRoutes = map[string]bool{
	"GET /healthz":       true,
	"GET /auth/login":    true,
	"GET /auth/callback": true,
	"POST /auth/logout":  true,
	"GET /api/me":        true, // answers 401 itself
	webAppRoute:          true, // for reading only
}

// webAppRoute is the pattern of the files of the web app.
const webAppRoute = "/"

// studioSignInService is the sign-in of this Studio, nil when it is off or cannot be made.
func studioSignInService(cfg config.Config, deps Deps) *auth.Service {
	if cfg.Mode != config.ModeStudio || !cfg.SignInOn() {
		return nil
	}
	if deps.Auth != nil {
		return deps.Auth
	}
	c, err := auth.LoadStudioConfig(cfg.SignInValue)
	if err != nil {
		return nil // requireSession and the check then refuse everything but what is open
	}
	return auth.New(*c)
}

type sessionEndKey struct{}

// sessionEnd is what a long answer, the event stream, needs to stop with its session.
type sessionEnd struct {
	left    time.Duration
	over    func() bool
	signOut <-chan struct{}
}

// requireSession refuses every request without a session whose pattern is not open. The pattern is asked from
// the mux that will serve the request, so no other way of writing a path gets round it.
func requireSession(mux *recordingMux, svc *auth.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		if openRoutes[pattern] && (pattern != webAppRoute || r.Method == http.MethodGet || r.Method == http.MethodHead) {
			next.ServeHTTP(w, r)
			return
		}
		var sess auth.Session
		ok := false
		if svc != nil {
			sess, ok = svc.Session(w, r)
		}
		if !ok {
			w.Header().Set("Cache-Control", "no-store")
			web.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in required", "code": "signin_required"})
			return
		}
		// The proxy in front may cache; what needs a session must never be kept there.
		w.Header().Set("Cache-Control", "private, no-cache")
		end := sessionEnd{left: svc.Left(sess), over: func() bool { return svc.Left(sess) <= 0 }, signOut: svc.Ended(sess.ID)}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionEndKey{}, end)))
	})
}

// publicSite is the one public address of a Studio with sign-in.
type publicSite struct {
	address    string // "https://name" or "https://name:port"
	name, port string
}

func newPublicSite(address string) *publicSite {
	u, err := url.Parse(address)
	if err != nil {
		return &publicSite{}
	}
	name, port, ok := web.SplitAuthority(u.Host)
	if !ok {
		return &publicSite{}
	}
	if port == "" {
		port = "443"
	}
	return &publicSite{address: address, name: name, port: port}
}

func (p *publicSite) isHost(name, port string) bool {
	if port == "" {
		port = "443"
	}
	return p.name != "" && name == p.name && port == p.port
}

// isOrigin reports whether origin is the public address. Nothing else counts, loopback included.
func (p *publicSite) isOrigin(origin, _ string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	name, port, ok := web.SplitAuthority(u.Host)
	return ok && p.isHost(name, port)
}

// leadTo sends a browser that opened Studio on this machine to the public address. Only the path is taken from
// the request, behind the configured address, so it cannot lead anywhere else. The API is never redirected.
func (p *publicSite) leadTo(w http.ResponseWriter, r *http.Request, name string) bool {
	if p.address == "" || !web.IsLoopbackName(name) || isAPIPath(r.URL.Path) || !strings.HasPrefix(r.URL.Path, "/") ||
		(r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, p.address+(&url.URL{Path: r.URL.Path}).EscapedPath(), http.StatusFound)
	return true
}
