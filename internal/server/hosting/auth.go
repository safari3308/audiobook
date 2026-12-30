package hosting

import (
	"net/http"

	"github.com/safari3308/audiobook/internal/auth"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/server/web"
)

// guardFunc wraps a Listener handler so it runs only when the request is allowed. The handler also gets
// the Listener's id (the token subject; "dev" with the development flag).
type guardFunc func(func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc

// hostingGuard picks how Listener routes are protected:
//   - with sign-in configured, a signed-in Listener is required and /auth/* and /api/me exist;
//   - otherwise with AUDIOBOOK_DEV_NO_AUTH on loopback, everyone on a loopback Host is an Admin;
//   - otherwise every Listener route answers 401 and nothing is served.
func hostingGuard(mux *http.ServeMux, cfg hostingcfg.Config, svc *auth.Service) guardFunc {
	switch {
	case svc != nil:
		svc.Routes(mux)
		return func(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
			return svc.Require(auth.RoleBasic, func(w http.ResponseWriter, r *http.Request, sess auth.Session) { next(w, r, sess.Subject) })
		}
	case cfg.DevNoAuth:
		mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
			if !loopbackHost(r.Host) {
				web.WriteError(w, http.StatusForbidden, "this host name is not allowed while sign-in is off")
				return
			}
			web.WriteJSON(w, http.StatusOK, map[string]string{"sub": "dev", "name": "Developer", "role": string(auth.RoleAdmin)})
		})
		return func(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				// Without sign-in the routes are open to whoever can reach them. Only accept loopback
				// host names so a web page cannot reach them through DNS rebinding.
				if !loopbackHost(r.Host) {
					web.WriteError(w, http.StatusForbidden, "this host name is not allowed while sign-in is off")
					return
				}
				next(w, r, "dev")
			}
		}
	default:
		closed := func(w http.ResponseWriter, _ *http.Request) {
			web.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign-in is not set up yet", "code": "signin_unavailable"})
		}
		mux.HandleFunc("GET /api/me", closed)
		return func(func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc { return closed }
	}
}
