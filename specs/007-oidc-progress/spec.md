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

### Progress (ADR-0004)

Hosting keeps one record per Listener and Book in SQLite (`<data-dir>/app.db`, pure Go driver) with a revision counter.

- A **Place** is `{chapterId, part, offset, sentenceId?, sentenceIndex}`. Progress holds two: the **Stopped Place** (where audio last was) and the **Last Interaction Place** (where the Listener last played, paused, sought or changed Chapter). Audio that goes on to the next Chapter by itself is not something the Listener did (amended by spec 034).
- `GET /api/progress` lists the signed-in Listener's records, `GET /api/progress/{bookId}` returns one (404 when none), `PUT /api/progress/{bookId}` with `{revision, device, stopped?, interaction?}` and `Content-Type: application/json`. A missing place leaves the stored one unchanged. Everything is scoped to the signed-in Listener; the body is limited to 4 KiB with unknown fields refused; ids, offsets and device labels are validated.
- The save succeeds only when `revision` equals the stored one (0 for a Book without Progress); the response carries the new revision. Otherwise `409` with `current` (including `device`) and nothing is stored. The check and the write are one transaction.
- A device that opens a Book takes the server's revision, so it counts as having seen it. A Chapter opened without the banner is the exception: a newer record is asked about first (spec 034). Saves happen every 15 seconds while playing (Stopped only), when audio stops for any reason (Stopped), and on every Listener action (both places). When the next Chapter starts by itself, only its Stopped Place is saved (spec 034).
- Saves of one Book are sent one at a time, each reading the revision when it runs, so a device never conflicts with itself. Opening a Book never lowers the revision the device already holds. A conflict whose record has no place (a server reset), or was written by this device (the answer to a save was lost) while it still remembers a revision of the Book, so not after a sign-out, is resolved silently (spec 034).
- Offline, or when the server answers 401, 408, 429 or 5xx, the newest place is kept in localStorage and sent with the next save, when the device is online again or when the Book is opened. A queued place that meets a newer revision becomes a conflict.
- On a conflict the player pauses and asks: **Jump there** (take the other device's place and revision, drop ours; both of its places are offered when they are more than 10 minutes apart, spec 034) or **Keep my place** (save again with the fresh revision, which is allowed to move backwards). Nothing is sent while the question is open.
- After a republish, a place is resolved by Sentence id (exact offset when the Sentence is unchanged), otherwise by Sentence index clamped to the Chapter, otherwise by the Part offset.

The queued place, the revision and the remembered places are cleared on sign-out and when another Listener signs in on the same browser. In-player navigation state (next Chapter, resume choice) is read once and removed from the history entry, so a reload shows the resume banner instead of saving the start of the Chapter.

### Organization restriction

When `AUDIOBOOK_OIDC_ORG_ID` is set, the authorization request adds the scopes `urn:zitadel:iam:org:id:<id>` (keep the login inside the organization) and `urn:zitadel:iam:user:resourceowner`, and a token whose `urn:zitadel:iam:user:resourceowner:id` is missing or different is refused before roles or email lists are looked at. When the ID token has no such claim the userinfo answer is used (only if it is for the same subject). A session records the organization and is refused when it differs from the configured one, so turning the setting on ends sessions made before it. The user's home organization is what counts, not the organization that granted a role.

### Resume banner

Opening a Book offers, before anything is played, the Last Interaction Place first and the Stopped Place second (one choice when they are within 5 seconds). Either can be in another Chapter. "Start from here instead" dismisses it. When the server cannot be reached, the banner offers the last places this device knows (spec 034). The Reading tab lists the Books this Listener has started, newest first; what it shows of each and what a tap does is in spec 034.

### Sleep Timer

Off, 5, 10, 15, 30, 45 or 60 minutes, or the end of the Chapter. Counts wall-clock time while audio plays and is frozen while paused; it keeps counting across Chapters. At the deadline audio fades out over 8 seconds (following the clock) and pauses. Playing, pausing or seeking during the fade cancels it and an expired timer is dropped. The end-of-Chapter timer stops instead of moving to the next Chapter. A note says why audio stopped. The fade needs a settable media volume; iOS fixes it, so there the audio just pauses after the same delay.

### Unattended Cap

Audio pauses (with the same fade) after 30, 60, 90 or 120 minutes (default 60) without any touch, key press, pointer press or mouse wheel (not scrolling, because the reader scrolls by itself to follow the audio), counted from the last one or from pressing play. It cannot be switched off. The choice is a Reader setting on this device.

### Not in this slice

An Admin screen listing Listeners; deleting Progress when a Book is unpublished (it is kept and applies again if the Book is republished); server-side session revocation.
