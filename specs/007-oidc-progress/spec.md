# Spec 007: Sign-in, Progress, Sleep Timer (slice 6, issue #7)

Slice 6 ships in two pull requests: **6a** sign-in (this part, done first) and **6b** per-Listener Progress, Sleep Timer, Unattended Cap and the resume banner.

## 6a. Sign-in with OpenID Connect

Hosting authenticates Listeners through an OpenID Connect provider (Zitadel). Authorization code flow with PKCE (S256), a confidential client, discovery from the issuer. The provider is contacted on the first sign-in, not at start-up, so Hosting still starts when the provider is down.

### Configuration (environment only; secrets never logged or returned)

| Variable | Meaning |
| :-- | :-- |
| `AUDIOBOOK_OIDC_ISSUER` | Issuer URL (https; plain http only for localhost). Unset = sign-in not configured |
| `AUDIOBOOK_OIDC_CLIENT_ID`, `AUDIOBOOK_OIDC_CLIENT_SECRET` | Client credentials |
| `AUDIOBOOK_PUBLIC_URL` | Address Listeners use, no path (`https://books.example.com`). The redirect URI is `<url>/auth/callback` |
| `AUDIOBOOK_SESSION_KEY` | At least 32 characters; signs cookies |
| `AUDIOBOOK_OIDC_ROLE_CLAIM` | ID token claim with roles. Default `urn:zitadel:iam:org:project:roles` |
| `AUDIOBOOK_OIDC_ADMIN_ROLE`, `AUDIOBOOK_OIDC_BASIC_ROLE` | Role names. Defaults `admin` and `listener` |
| `AUDIOBOOK_ADMIN_EMAILS`, `AUDIOBOOK_ALLOWED_EMAILS` | Comma separated; used only when the token has no role claim |

With an issuer set, all of client id, secret, public URL and a long enough key are required, or Hosting refuses to start.

### Authorization (fail closed)

- Token has the role claim, whatever its value (object keyed by role as Zitadel sends it, a list, a string; an empty or odd value too): the admin role gives Admin, the basic role gives Basic, anything else is denied. An email list never widens a token that has the claim, so removing every role in the provider locks the Listener out.
- Token has no role claim (key missing or null): the verified email is matched, case-insensitively, against the admin list (Admin) then the allowed list (Basic). Unverified email is denied.
- Otherwise denied (403, nothing stored).
- With the default claim name the app also requests the scope `urn:zitadel:iam:org:project:roles`. In Zitadel also enable "Assert Roles on Authentication" and "User roles inside ID Token" for the project, or use the email lists.

### Session

A signed cookie `ab_session` (HMAC-SHA256, purpose-bound), `HttpOnly`, `SameSite=Lax`, `Secure` unless the public URL is plain http on localhost. Lifetime 7 days without use, renewed when less than half is left, and never longer than 30 days after sign-in. The role is decided at sign-in, so a role change takes effect at the next sign-in or at the 30 day limit at the latest. There is no revocation list; changing `AUDIOBOOK_SESSION_KEY` ends every session at once. Cross-site checks compare `Origin` with `AUDIOBOOK_PUBLIC_URL`, so a proxy that rewrites `Host` is fine. The login request asks the provider to show the account chooser (`prompt=select_account`), and the callback refuses a token with no subject. The login step uses a separate 10 minute single-use cookie holding state, nonce and PKCE verifier.

### Routes

- `GET /auth/login` redirects to the provider. `GET /auth/callback` finishes sign-in and redirects to `/`.
- `POST /auth/logout` clears the session (same-origin only).
- `GET /api/me` returns `{sub, email, name, role}` or 401 with `code` `signin_required` (sign-in configured) or `signin_unavailable` (not configured).
- Library routes (`/api/library/...`) need a signed-in Listener. Unsafe methods must pass an Origin / Sec-Fetch-Site check.
- `AUDIOBOOK_DEV_NO_AUTH=true` (Hosting on loopback only) still works when no issuer is set; every Listener is then a development Admin and non-loopback Host names are refused. If an issuer is set the flag is ignored.
- The Studio publish API keeps its own bearer token and is unaffected.

### UI

The Hosting shell asks `/api/me`: signed out shows a Sign in button; not set up shows the closed message; unreachable server (offline) opens the app so downloaded Chapters stay playable. Settings shows the account with a Sign out button.

### Not in 6a

Progress, Sleep Timer, Unattended Cap, resume banner (6b); an Admin screen listing Listeners; session revocation.

## 6b. Progress, Sleep Timer, Unattended Cap, resume banner

Specified when 6b starts (see ADR-0004 for the revisioned Progress rules).
