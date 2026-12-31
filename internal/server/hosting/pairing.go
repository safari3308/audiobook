package hosting

import (
	"context"
	"encoding/json"
	"log"
	"mime"
	"net/http"
	"time"

	"github.com/safari3308/audiobook/internal/auth"
	hostingcfg "github.com/safari3308/audiobook/internal/config/hosting"
	"github.com/safari3308/audiobook/internal/pairing"
	"github.com/safari3308/audiobook/internal/server/web"
)

// HostingPairing is what connecting a Studio needs (ADR-0010).
type HostingPairing struct {
	Codes  *pairing.Codes
	Tokens *pairing.Store
}

const (
	adminBase   = "/api/admin"
	maxPairBody = 4 << 10
	// invalidCodeMessage is the one answer to every code that is not taken.
	invalidCodeMessage = "This code is not valid. Create a new one on Hosting."
)

// adminFunc wraps a handler that only an Admin may use; it gets the Admin's name.
type adminFunc func(func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc

type sessionEndKey struct{}

// sessionEnd carries the metadata a long-lived stream needs to stop with its Admin session.
type sessionEnd struct {
	left    time.Duration
	over    func() bool
	signOut <-chan struct{}
}

// adminGuard protects the Admin routes like hostingGuard protects the Listener routes, with the same-origin
// rule for reading too:
//   - with sign-in configured, a signed-in Admin is required;
//   - otherwise with AUDIOBOOK_DEV_NO_AUTH on loopback, this site on a loopback Host counts as Admin;
//   - otherwise every route answers 401, so no Pairing Code can be created.
func adminGuard(cfg hostingcfg.Config, svc *auth.Service) adminFunc {
	switch {
	case svc != nil:
		return func(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
			return svc.RequireSameOrigin(auth.RoleAdmin, func(w http.ResponseWriter, r *http.Request, sess auth.Session) {
				var signOut <-chan struct{}
				if sess.ID != "" {
					signOut = svc.Ended(sess.ID)
				}
				end := sessionEnd{
					left:    svc.Left(sess),
					over:    func() bool { return svc.Left(sess) <= 0 },
					signOut: signOut,
				}
				next(w, r.WithContext(context.WithValue(r.Context(), sessionEndKey{}, end)), firstOf(sess.Name, sess.Email, sess.Subject))
			})
		}
	case cfg.DevNoAuth:
		return func(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				// A request with a token is a program, such as a Studio, not the Admin's page.
				if !loopbackHost(r.Host) || web.FromAnotherSite(r) || r.Header.Get("Authorization") != "" {
					web.WriteError(w, http.StatusForbidden, "this request is not allowed while sign-in is off")
					return
				}
				next(w, r, "Developer")
			}
		}
	default:
		return func(func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) {
				web.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign-in is not set up yet", "code": "signin_unavailable"})
			}
		}
	}
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// registerHostingPairing adds the public exchange of a code for a token, and the Admin routes. shared says
// that a shared publish token is accepted too.
func registerHostingPairing(mux *http.ServeMux, p HostingPairing, shared bool, admin adminFunc, events *AdminEvents) {
	h := &hostingPairing{HostingPairing: p, shared: shared, events: events}
	mux.HandleFunc("POST "+publishBase+"/pair", h.pair)
	route := func(pattern string, fn func(http.ResponseWriter, *http.Request, string)) {
		mux.HandleFunc(pattern, admin(func(w http.ResponseWriter, r *http.Request, name string) {
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r, name)
		}))
	}
	route("GET "+adminBase+"/studios", h.list)
	route("POST "+adminBase+"/pairing-code", h.createCode)
	route("DELETE "+adminBase+"/studios/{sid}", h.revoke)
}

type hostingPairing struct {
	HostingPairing
	shared bool
	events *AdminEvents
}

// pair takes a Pairing Code and answers with a new Studio Token. It is open to anyone who reaches Hosting, so
// every code that is not taken gets the same answer.
func (h *hostingPairing) pair(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	refuse := func() {
		web.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": invalidCodeMessage, "code": "invalid_code"})
	}
	// Only JSON: a form of another site cannot send it without asking the browser first.
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		refuse()
		return
	}
	var in struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPairBody)).Decode(&in); err != nil {
		refuse()
		return
	}
	before := h.Codes.State()
	by, ok := h.Codes.Redeem(in.Code)
	if !ok {
		if before.State == pairing.CodeActive && h.Codes.State().State != pairing.CodeActive {
			h.events.EmitInvalidation(EventStudios)
		}
		refuse()
		return
	}
	token, err := h.Tokens.Issue(r.Context(), in.Name, by)
	if err != nil {
		h.events.EmitInvalidation(EventStudios)
		log.Printf("hosting pairing: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.events.EmitInvalidation(EventStudios)
	web.WriteJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (h *hostingPairing) list(w http.ResponseWriter, r *http.Request, _ string) {
	studios, err := h.Tokens.List(r.Context())
	if err != nil {
		log.Printf("hosting pairing: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"studios": studios, "code": h.Codes.State(), "sharedToken": h.shared})
}

// createCode is the only answer that holds a Pairing Code.
func (h *hostingPairing) createCode(w http.ResponseWriter, _ *http.Request, name string) {
	code, state, err := h.Codes.Create(name)
	if err != nil {
		log.Printf("hosting pairing: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h.events.EmitInvalidation(EventStudios)
	web.WriteJSON(w, http.StatusOK, map[string]any{"code": code, "id": state.ID, "secondsLeft": state.SecondsLeft})
}

func (h *hostingPairing) revoke(w http.ResponseWriter, r *http.Request, _ string) {
	found, err := h.Tokens.Revoke(r.Context(), r.PathValue("sid"))
	switch {
	case err != nil:
		log.Printf("hosting pairing: %v", err)
		web.WriteError(w, http.StatusInternalServerError, "internal error")
	case !found:
		web.WriteError(w, http.StatusNotFound, "not found")
	default:
		h.events.EmitInvalidation(EventStudios)
		w.WriteHeader(http.StatusNoContent)
	}
}
