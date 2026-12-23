# Plan 028

1. **The check (Go, tests first).** `internal/server/studio_check.go`: Host, other site, forwarded. It wraps the whole Studio handler, outside the Console's failure observer.
2. **Configuration.** `config.Config.AllowInsecureLAN` carries the development override to the check.
3. **Route list.** Studio routes are registered on a `router` that remembers its patterns, so a test can ask for every one. A second test keeps the package to one `ServeMux`.
4. **Existing tests** name a loopback Host; `httptest` names `example.com`.
5. README, gates, real-browser check.

## Decisions

- **Framing is forbidden by headers** (`X-Frame-Options` and `frame-ancestors`), set by the check, so refusals carry them too.
- **Outermost wrapper, not per route.** A route cannot be registered without it, and a refused request reaches no handler and no Console observer.
- **`Sec-Fetch-Site` before `Origin`.** The development proxy rewrites `Host` and keeps `Origin`; the fetch header still says `same-origin`. `same-site` (another port of `localhost`) is refused.
- **The name is a function on the check** (`hostAllowed`), so spec 029 can allow one more name.
- Rejected: Go's `http.CrossOriginProtection`. It lets `GET` through, and spec 028 refuses reading too.
- Rejected: reading the route patterns from the source for the test. Patterns are built from constants and helpers.

## Decided while building

- `*.localhost` counts as a loopback name (RFC 6761).
- `0.0.0.0` and `[::]` are not loopback names; they work only with `AUDIOBOOK_ALLOW_INSECURE_LAN=true`.
- A proxy header counts even when it is empty.
- A refusal prints the method, the path and the reason. The query and all header values, `Host` included, are left out.
- Refusals are not Console entries.

## Risks

- A browser without `Sec-Fetch-Site` (Safari before 16.4, or any browser on a plain-http LAN address) is judged by `Origin`. With Studio opened by a loopback name, a page on another loopback port gets through there: cross-origin reads stay blocked by the browser, writes do not. The development server needs it.
- The development server serves the page itself and does not forbid framing it.
- A proxy that keeps a loopback `Host` and adds none of the three headers cannot be told from the author. Spec 029 adds sign-in.
