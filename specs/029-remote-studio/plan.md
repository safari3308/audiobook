# Plan 029

1. **Settings (tests first).** `internal/config/signin.go`: the names in the file and the environment, the environment first. `auth.LoadStudioConfig` turns them into a sign-in or names what is missing.
2. **Sessions.** `internal/auth` serves Studio with its own application, cookie names, cookie purposes and session id. Admin only. Sign-out ends the session in the process.
3. **The gate.** `internal/server/studio_signin.go` wraps the Studio mux: a request passes only if the pattern the mux picks for it is in `openRoutes` or it carries a session. Spec 028's check holds with the public name in place of loopback.
4. **Streams and Console.** The event stream ends with its session. The client secret and the session key join the values the Console strips.
5. **Setup.** One more question, the secret without echo, the session key, "Sign everyone out".
6. **Web app.** A sign-in page; a notice over the unchanged page when a session ends; savers keep trying; the event stream is opened again; Sign out; the message for a proxy's 413.
7. Guide, README, AGENTS.md, roadmap. Gates. Real check with a stand-in identity provider and a stand-in tunnel.

## Decisions

- **One gate around the mux, asking the mux which pattern matches.** A new route is protected without anyone thinking of it, and a path written in an odd way cannot be judged as one route and served as another. Rejected: a wrapper per route.
- **Sign-in is on when any setting that only sign-in needs is present.** A half setup then stops the start. The email lists do not turn it on: Hosting's variables may be in the shell. Rejected: a separate on/off setting, which could be off with everything else filled in.
- **Studio's cookies are `__Host-ab_studio` and `__Host-ab_studio_login`, sealed for purposes of their own.** A Hosting cookie fails on Studio and the other way round, also with the same key and issuer, and a sibling subdomain cannot plant one.
- **Sign-out is also remembered in the process**, so it ends open event streams and a renewal in flight cannot bring the session back.
- **Protected answers carry `Cache-Control: private, no-cache`**, so a caching proxy keeps nothing.
- **A loopback visit is redirected to the public address** (path only) for pages, and refused with 403 for the API.
- **The web app watches `fetch` in one place** for `401 signin_required`. Rejected: a helper every call has to remember.
- **The page is not reloaded when a session ends.** Signing in happens in another tab. Rejected: a redirect to the provider, which would lose typed text.
- **The app's own name and mode (`/api/info`) are not public.** The app takes its 401 for "show the sign-in page".
- **The role claim and role names stay environment-only**, as on Hosting. Setup does not ask for the email list; it saves one found in the environment.

## Decided in review

- **Sign out closes the page while it runs:** everything else is `inert`. Covering it and taking the focus was not enough; in the browser, text still went into the editor, where the selection had stayed.
- **Sign out asks about unsaved Book details** first, drops unsaved text only when the author said so, and stays on the page when text got in after the last save.
- **A sign-out counts only with the server's 204**, on Hosting too.
- **A 404 ends a Chapter's saving only when it is Studio's own answer.**
- **Answers are matched to the session they were asked in,** so a late 401 does not bring the notice back.
- Declined: returning to the page that was asked for after signing in. It changes the sign-in state Hosting shares and adds a redirect target to guard, while a session that ends on an open page already keeps that page.

## Risks

- A copy of a cookie taken before sign-out works again after a restart, until it expires. "Sign everyone out" ends it.
- A role taken away works until the session ends (spec, section D).
- Signing out of Studio does not sign out of the identity provider.
- A proxy that rewrites `Host` is refused. The guide says not to set that.
- An `AUDIOBOOK_OIDC_*` variable left in a shell now stops a Studio that had no sign-in. It fails closed and says why.
- The client secret is in `config.json` (0600), beside the tokens already there.
