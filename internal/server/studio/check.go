package studio

import (
	"log"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/safari3308/audiobook/internal/config"
	"github.com/safari3308/audiobook/internal/server/web"
)

// Without sign-in Studio trusts that only the author can reach it. studioCheck keeps that true when a web
// page in the author's browser, or a proxy on the same machine, sends the request (spec 028). It wraps the whole
// Studio handler, so that no route can be added without it. With sign-in (spec 029, studio_signin.go) it holds
// the same rules for the public address.

// The reasons of a refusal, one sentence each. They never repeat anything the request says.
const (
	signInHint       = " To open Studio under a public name, turn on sign-in with `audiobook setup`."
	refusedHost      = "Studio only answers to a loopback address, such as 127.0.0.1 or localhost." + signInHint
	refusedPublic    = "Studio does not answer to a public name, only to an IP address or a name on your network." + signInHint
	refusedSite      = "Studio only answers its own page, and this request comes from another site or port."
	refusedForwarded = "Studio does not answer requests that come through a proxy or a tunnel." + signInHint
)

// proxyHeaders are added by proxies and tunnels, never by a browser or a program on this machine.
var proxyHeaders = []string{"Forwarded", "X-Forwarded-For", "Cf-Connecting-Ip"}

type studioCheck struct {
	// hostAllowed says whether Studio answers to this name: lower case, without port, brackets or trailing dot.
	hostAllowed func(name string) bool
	hostReason  string
	// public is the one address Studio answers to with sign-in, nil without it.
	public *publicSite

	mu      sync.Mutex
	printed map[string]time.Time // when each reason was last printed
	now     func() time.Time
}

// newStudioCheck returns the check of a Studio. lan is AUDIOBOOK_ALLOW_INSECURE_LAN.
func newStudioCheck(lan bool) *studioCheck {
	c := &studioCheck{hostAllowed: web.IsLoopbackName, hostReason: refusedHost, printed: map[string]time.Time{}, now: time.Now}
	if lan {
		c.hostAllowed, c.hostReason = isLocalName, refusedPublic
	}
	return c
}

func (c *studioCheck) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No page may put Studio in a frame: clicks in the frame are Studio's own requests, which the check
		// cannot tell from the author's.
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		if reason := c.refusal(r); reason != "" {
			if c.public != nil && reason == refusedNotPublic {
				if name, _, ok := web.SplitAuthority(r.Host); ok && c.public.leadTo(w, r, name) {
					return
				}
				c.print(r, reason)
				// The mode, so that setup still sees that a Studio runs here.
				web.WriteJSON(w, http.StatusForbidden, map[string]string{"error": reason, "mode": string(config.ModeStudio)})
				return
			}
			c.print(r, reason)
			web.WriteJSON(w, http.StatusForbidden, map[string]string{"error": reason})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refusal is why the request is refused, or empty when it is not. A program without a browser sends none of the
// headers about the site, so it only has to use an allowed name.
func (c *studioCheck) refusal(r *http.Request) string {
	if r.URL.Path == "/healthz" {
		return ""
	}
	name, port, ok := web.SplitAuthority(r.Host)
	if c.public != nil {
		// With sign-in the public name stands where loopback stood. Proxy headers are expected then, and
		// nothing is decided by them.
		if !ok || !c.public.isHost(name, port) {
			return refusedNotPublic
		}
		if isAPIPath(r.URL.Path) && web.FromAnotherSiteOf(r, c.public.isOrigin) {
			return refusedSite
		}
		return ""
	}
	if !ok || !c.hostAllowed(name) {
		return c.hostReason
	}
	// Reading is refused too, but only of the API: a link to Studio on another page still opens it.
	if isAPIPath(r.URL.Path) && web.FromAnotherSite(r) {
		return refusedSite
	}
	for _, h := range proxyHeaders {
		if len(r.Header.Values(h)) > 0 {
			return refusedForwarded
		}
	}
	return ""
}

// print says that a request was refused, at most once a minute per reason. The query and the headers are left
// out: they can hold anything.
func (c *studioCheck) print(r *http.Request, reason string) {
	c.mu.Lock()
	now := c.now()
	last, again := c.printed[reason]
	if again && now.Sub(last) < repeatAfter {
		c.mu.Unlock()
		return
	}
	c.printed[reason] = now
	c.mu.Unlock()
	log.Printf("studio refused %.10q %.200q: %s", r.Method, r.URL.Path, reason)
}

func isAPIPath(p string) bool {
	clean := path.Clean(p)
	return strings.HasPrefix(p, "/api/") || clean == "/api" || strings.HasPrefix(clean, "/api/")
}

// isLocalName also accepts what a home network uses: an IP address, a name without a dot and a ".local" name.
// Public DNS cannot point such a name at Studio.
func isLocalName(name string) bool {
	if _, err := netip.ParseAddr(name); err == nil {
		return true
	}
	return web.IsLoopbackName(name) || !strings.Contains(name, ".") || strings.HasSuffix(name, ".local")
}
