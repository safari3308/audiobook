# Plan 027: Pair a Studio with Hosting

## Shape

**Hosting**
- `internal/pairing`: the one Pairing Code in memory (`Codes`) and the Studio Tokens in `app.db` (`Store`, table `studio_tokens`). Both take a clock.
- `internal/server/hosting_pairing.go`: the public exchange `POST /api/publish/v1/pair`, and the Admin routes under `/api/admin/`.
- `internal/server/hosting_publish.go`: the publish routes accept the shared token or a Studio Token, plus `GET` and `DELETE /api/publish/v1/token` for the token that sends the request.
- `internal/auth`: `RequireSameOrigin`, which applies the same-origin rule to reading too.
- Web: page `/admin`, linked from Settings for an Admin.

**Studio**
- `internal/config`: settings `publishUrl` and `publishToken`; how they mix with the environment.
- `internal/publish`: `connect.go` (connect, disconnect, state), the pairing calls of the client, and a Manager whose Hosting can change while Studio runs.
- `internal/server/studio_pairing.go`: `GET`, `POST`, `DELETE /api/studio/pairing`.
- `internal/activity`: a secret can be added to a running Console.
- Web: the connect form and Disconnect in the Publish drawer.

## Upgrades

- `app.db` gets its table the way `progress` does: `CREATE TABLE IF NOT EXISTS` at start. An older Hosting opens the same database and never looks at the table, so going back is safe.
- An older Studio reads a `config.json` with the two new settings: it keeps them and says it does not know them. With no other setting saved it asks the first-run questions again, which is harmless.
- The shared token is untouched: same routes, same answers.

## The Books folder and the first-run questions

The note in plan 026 asked 027 to save `dataDir` with its first write. Since spec 031 only the settings the questions ask for count as answered (`Settings.Answered`). The two settings of a Pairing are left out of that count, so after pairing a Studio that uses `./data` still uses it and still asks its questions. Saving `dataDir` would cancel them, so it is not saved.

## Which settings win (spec 026 E)

| Environment | Used | Form |
| :-- | :-- | :-- |
| `AUDIOBOOK_PUBLISH_TOKEN` set | that token; address from the environment, else the saved one | none |
| only `AUDIOBOOK_PUBLISH_URL` set | that address; the saved Studio Token only when it was saved for it | yes, address fixed |
| neither | the saved address and Studio Token | yes |

## Decisions

- **The token table shares the connection of `progress`.** A second connection could make a Progress save fail with `SQLITE_BUSY_SNAPSHOT`.
- **Revoke deletes the row.** Nothing needs a revoked token's history, and an expired one is removed the same way.
- **The code is returned only by the request that creates it.** The state has an id, so a page knows when its code was replaced. Rejected: returning the current code on every read.
- **`GET /api/publish/v1/token`** is one route more than the spec names. The drawer needs to know "expired or revoked" and "unreachable" before a Publish, and listing all Books for it would be wasteful.
- **Studio never passes on what Hosting says while connecting.** Every failure is a code of our own, so a Hosting that repeats the token or the code cannot make Studio show it. In publish errors the token is cut out by the client.
- **A failed Publish asks Hosting whether the token is still accepted**, not only a 401 answer: a server may close the connection of a large upload before the 401 is read.
- **The address typed in the form is reduced to scheme and host**, `https` when none is typed. A pasted `.../admin` would otherwise look like an old Hosting.
- **A 404 to the exchange** asks `/api/info`: an audiobook Hosting is too old, anything else is not a Hosting.
- **Disconnect asks first.** Undoing it needs a new code.
- **Disconnect saves before it revokes.** When `config.json` cannot be written, Studio stays connected and Hosting keeps the token. When Hosting cannot be reached, it is still removed here (spec C).
- **A code's id is random.** A number would start again when Hosting restarts, and a page could take another Admin's code for its own.
- **A 404 on the token check means "too old" only when `/api/info` answers**; otherwise Hosting is unreachable.

## Risks

- Uploads with presigned URLs go to the bucket, not to Hosting. After a revoke they continue until the next request to Hosting (the commit, or a new plan), which is refused; the Book stays as it was. The URLs already handed out stay valid until they expire.
- A request that Hosting has already accepted finishes even if the token is revoked while it runs.
- Anyone who reaches Hosting can cancel a code (spec B).
- A wall clock that jumps forward on the server ages codes and tokens early.
