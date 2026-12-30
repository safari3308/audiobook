package studio

import (
	"errors"
	"mime"
	"net/http"

	"github.com/safari3308/audiobook/internal/publish"
	"github.com/safari3308/audiobook/internal/server/web"
)

// registerStudioPairing adds the routes that connect Studio to a Hosting (spec 027). The request check already
// refuses other sites; these also want a loopback name when Studio is opened to a home network, because
// connecting decides where the Books are sent. With sign-in the check lets only the public name through, and a
// session is needed (spec 029).
func registerStudioPairing(mux router, c *publish.Connection, signIn bool) {
	h := &studioPairing{c: c}
	route := func(pattern string, fn http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if name, _, ok := web.SplitAuthority(r.Host); !signIn && (!ok || !web.IsLoopbackName(name)) {
				// A code of its own: the drawer then says where connecting works.
				web.WriteJSON(w, http.StatusForbidden, map[string]string{"error": refusedHost, "code": "loopback-only"})
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			fn(w, r)
		})
	}
	route("GET /api/studio/pairing", h.state)
	route("POST /api/studio/pairing", h.connect)
	route("DELETE /api/studio/pairing", h.disconnect)
}

type studioPairing struct{ c *publish.Connection }

func (h *studioPairing) state(w http.ResponseWriter, r *http.Request) {
	web.WriteJSON(w, http.StatusOK, h.c.State(r.Context()))
}

func (h *studioPairing) connect(w http.ResponseWriter, r *http.Request) {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		web.WriteError(w, http.StatusUnsupportedMediaType, "send JSON")
		return
	}
	var in struct {
		Address string `json:"address"`
		Code    string `json:"code"`
		Name    string `json:"name"`
	}
	if !web.DecodeJSON(w, r, &in) {
		return
	}
	if err := h.c.Connect(r.Context(), in.Address, in.Code, in.Name); err != nil {
		writePairingError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *studioPairing) disconnect(w http.ResponseWriter, r *http.Request) {
	revoked, err := h.c.Disconnect(r.Context())
	if err != nil {
		writePairingError(w, err)
		return
	}
	web.WriteJSON(w, http.StatusOK, map[string]bool{"revoked": revoked})
}

// pairingErrors gives each failure its status and the code the web app has words for.
var pairingErrors = []struct {
	err    error
	status int
	code   string
}{
	{publish.ErrInvalidCode, http.StatusBadRequest, "invalid-code"},
	{publish.ErrBadAddress, http.StatusBadRequest, "bad-address"},
	{publish.ErrTooOld, http.StatusBadGateway, "too-old"},
	{publish.ErrNotHosting, http.StatusBadGateway, "not-hosting"},
	{publish.ErrUnreachable, http.StatusBadGateway, "unreachable"},
	{publish.ErrRedirected, http.StatusBadGateway, "redirected"},
	{publish.ErrBadAnswer, http.StatusBadGateway, "bad-answer"},
	{publish.ErrBusy, http.StatusConflict, "publishing"},
	{publish.ErrSwitching, http.StatusConflict, "switching"},
	{publish.ErrEnvironment, http.StatusConflict, "environment"},
	// Not a 500: the answer says enough, and the Console must not get the request.
	{publish.ErrNotSaved, http.StatusConflict, "not-saved"},
}

func writePairingError(w http.ResponseWriter, err error) {
	for _, e := range pairingErrors {
		if errors.Is(err, e.err) {
			web.WriteJSON(w, e.status, map[string]string{"error": e.err.Error(), "code": e.code})
			return
		}
	}
	web.WriteError(w, http.StatusBadGateway, "could not connect")
}
