package web

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// FromAnotherSite trusts Sec-Fetch-Site when the browser sends it: another port of this machine is then
// "same-site", which is not enough. Browsers leave it out for plain http to another machine, and old ones never
// send it; Origin decides then, when there is one.
//
// "same-origin" is the browser's word for Studio's own page, whatever Origin says: the development proxy
// rewrites Host, and Studio's "Referrer-Policy: no-referrer" turns some own Origins into "null". "none" means
// no page asked, so an Origin that comes with it (an extension sends one) has to be our own.
func FromAnotherSite(r *http.Request) bool { return FromAnotherSiteOf(r, IsOwnOrigin) }

// FromAnotherSiteOf is FromAnotherSite with the Origins that count as the page's own.
func FromAnotherSiteOf(r *http.Request, own func(origin, host string) bool) bool {
	sites := r.Header.Values("Sec-Fetch-Site")
	ownPage := len(sites) > 0
	for _, s := range sites {
		switch s {
		case "same-origin":
		case "none":
			ownPage = false
		default:
			return true
		}
	}
	if ownPage {
		return false
	}
	for _, o := range r.Header.Values("Origin") {
		if !own(o, r.Host) {
			return true
		}
	}
	return false
}

// IsOwnOrigin reports whether origin is the host the request asked for, or both are loopback names. The
// development server is the second case: its proxy rewrites Host and keeps Origin. With a Studio opened by a
// LAN name, a page on some loopback port is another site.
func IsOwnOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return false
	}
	name, port, ok := SplitAuthority(u.Host)
	if !ok {
		return false
	}
	hostName, hostPort, ok := SplitAuthority(host)
	if !ok {
		return false
	}
	if IsLoopbackName(name) && IsLoopbackName(hostName) {
		return true
	}
	// Studio serves plain http, so a Host without a port means port 80.
	if hostPort == "" {
		hostPort = "80"
	}
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return name == hostName && port == hostPort
}

// SplitAuthority takes "name", "name:port", "[v6]" or "[v6]:port" apart. The name comes back in lower case and
// without a trailing dot. Anything else is not ok.
func SplitAuthority(s string) (name, port string, ok bool) {
	if rest, bracketed := strings.CutPrefix(s, "["); bracketed {
		inside, after, closed := strings.Cut(rest, "]")
		if ip, err := netip.ParseAddr(inside); !closed || err != nil || !ip.Is6() {
			return "", "", false
		}
		if after != "" {
			if port, ok = strings.CutPrefix(after, ":"); !ok {
				return "", "", false
			}
		}
		name = inside
	} else {
		name, port, _ = strings.Cut(s, ":")
		name = strings.TrimSuffix(name, ".")
	}
	if name == "" || strings.Trim(port, "0123456789") != "" {
		return "", "", false
	}
	return strings.ToLower(name), port, true
}

// IsLoopbackName reports whether name can only mean this machine.
func IsLoopbackName(name string) bool {
	if name == "localhost" || strings.HasSuffix(name, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(name)
	return err == nil && ip.IsLoopback()
}
