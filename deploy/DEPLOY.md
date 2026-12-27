# Deploying Hosting to a server

Hosting runs as one container. Studio stays on your own computer and publishes to it. Only Hosting is deployed.

The example here is an arm64 server (an Oracle Cloud VPS) with Oracle Object Storage, a Cloudflare tunnel and Zitadel. Replace `example.com`, `your-server` and `OWNER` (your GitHub user or organization, in lower case) with your own values. In `compose.yml`, change `safari3308` in the `image:` line to your `OWNER`; otherwise the server pulls the image of this repository.

```text
Listener -> Cloudflare -> cloudflared (host) -> 127.0.0.1:8690 -> audiobook container -> Oracle Object Storage
```

## Files

| File | Purpose |
| :-- | :-- |
| `deploy/Dockerfile` | Static Go binary with the web app embedded, on Alpine, running as uid 10001 |
| `deploy/compose.yml` | Copy to `/opt/audiobook/docker-compose.yml` |
| `deploy/.env.example` | Copy to `/opt/audiobook/.env` and fill in (`chmod 600`) |
| `deploy/backup.sh` | Copy next to the compose file; nightly backup, keeps 7 |

## One-time setup

1. **Registry**. On your computer, create a GitHub token with `write:packages` and `read:packages`, then `podman login ghcr.io -u OWNER`, and build with `IMAGE=ghcr.io/OWNER/audiobook`. A pushed package is private: either make it public in the package settings (Change visibility) or, on the VPS, run `docker login ghcr.io -u OWNER` once with a token that has `read:packages`.
2. **Zitadel** (`https://id.example.com`). Create a project with roles `admin` and `listener` and turn on "Assert roles on authentication". Create a Web application with Code flow (PKCE) and authentication method Basic (client secret), redirect URI `https://book.example.com/auth/callback`. On that application turn on "User roles inside ID token"; without it the role claim is missing and everybody, you included, is refused. Give each person an authorization on the project with `admin` or `listener`, yourself first. Set `AUDIOBOOK_OIDC_ORG_ID` to your organization id so users of other organizations on the same Zitadel are refused (turn on "User Info inside ID Token" on the application too; without it the app asks the userinfo endpoint instead). Turning the setting on ends every existing session. If roles cannot be used, set `AUDIOBOOK_ADMIN_EMAILS` or `AUDIOBOOK_ALLOWED_EMAILS` instead. Put the client id and secret into `.env` on the server (never in chat or in git).
3. **Cloudflare Zero Trust**. Add a public hostname `book.example.com` with service `http://localhost:8690` to the existing tunnel. Do not put a Cloudflare Access policy in front: the app signs Listeners in itself. The free plan limits a request body to 100 MB, which is enough because Studio uploads one file at a time.
4. **Server folder** (on the server; the commands use the user `ubuntu`):

   ```bash
   sudo install -d -o ubuntu -g ubuntu /opt/audiobook
   cd /opt/audiobook
   sudo install -d -o 10001 -g 10001 data   # the container user owns it
   mkdir -p backups
   ```

   Copy `compose.yml` (as `docker-compose.yml`), `.env.example` (as `.env`, then fill it in, `chmod 600 .env`) and `backup.sh` (`chmod +x`). Generate the session key on the server: `openssl rand -hex 32` for `AUDIOBOOK_SESSION_KEY`. Leave `AUDIOBOOK_PUBLISH_TOKEN` empty and [connect Studio with a code](#pairing-a-studio-instead-of-a-shared-token); set it (the same command) only for a Studio that uses a shared token.
5. **Object storage**. Use the bucket, region, access key and secret key of your object storage account. The endpoint is `<namespace>.compat.objectstorage.<region>.oraclecloud.com`. Keep the bucket private. To run on local disk instead, set `AUDIOBOOK_STORAGE=fs` and remove the `AUDIOBOOK_S3_*` lines; the Library then lives in `data/library`.
6. **Backup cron** (`crontab -e` as `ubuntu`, who is in the `docker` group): `17 3 * * * PATH=/usr/local/bin:/usr/bin:/bin /opt/audiobook/backup.sh >> /opt/audiobook/backups/backup.log 2>&1`. Run `./backup.sh` once by hand and check it with `tar tzf backups/audiobook-*.tar.gz`: it should list `.snapshot/app-snapshot.db` (and `library/` on local disk) and nothing else.

## Release and update

```bash
make push-image IMAGE=ghcr.io/OWNER/audiobook   # on your computer, clean tree only: builds linux/arm64, pushes :<git sha> and :latest
ssh your-server 'cd /opt/audiobook && docker compose pull && docker compose up -d'
```

CI builds and pushes the image after a merge only while the repository variable `CI_LOCAL` is not `true`. `CI_LOCAL=true` is for a repository with its own self-hosted runner labelled `ci-local`. The workflow sends there only the pull requests and pushes of one GitHub login, written in `.github/workflows/ci.yml` (`canhminh`); change it to use your own runner. With it, no image is built after a merge, and `make push-image` from an up-to-date `main` is the only way to release. No pull request builds the image then, so run `make image` when `deploy/Dockerfile` changes.

Update Hosting before Studio when a release changes the publish limits (spec 004, "Size limits"): an older Hosting refuses the long Books a newer Studio sends.

To pin or roll back to a release, start it with its tag: `AUDIOBOOK_TAG=<git sha> docker compose up -d`.

## Check

```bash
ssh your-server 'docker ps --filter name=audiobook; curl -s http://127.0.0.1:8690/healthz; docker logs --tail 20 audiobook'
curl -s https://book.example.com/healthz
curl -s https://book.example.com/api/hosting/status     # backend, request count
```

Opening `https://book.example.com` should redirect to Zitadel. A signed-out call to `/api/library` answers 401 `signin_required`; `signin_unavailable` means the OIDC variables are missing or wrong.

## Publishing from Studio

[Connect Studio with a code](#pairing-a-studio-instead-of-a-shared-token), or use a shared token: with `AUDIOBOOK_PUBLISH_TOKEN` set in the server's `.env`, set these where Studio runs (its environment file, not git) and restart Studio:

```text
AUDIOBOOK_PUBLISH_URL=https://book.example.com
AUDIOBOOK_PUBLISH_TOKEN=<the token from the server's .env>
```

## Pairing a Studio instead of a shared token

Release Hosting first, then Studio. Sign in to Hosting as an Admin, open **Settings**, then **Admin**, and press **Connect a Studio**. In Studio, open a Book, then **Publish**, and enter the address of Hosting (for example `https://book.example.com`) and the code. Remove the two `AUDIOBOOK_PUBLISH_*` variables where Studio runs first: they win over pairing.

When every Studio is paired, remove `AUDIOBOOK_PUBLISH_TOKEN` from the server's `.env` and run `docker compose up -d`. The shared token is then refused, and `AUDIOBOOK_PUBLISH_TOKEN` is not needed for a new installation either. Removing it does not stop the paired Studios: to stop all publishing, also revoke them on the Admin page.

The connected Studios are in `app.db`, so the nightly backup holds them (as digests, not as tokens). A code is kept in memory only: restarting Hosting cancels it.

## Backup and restore

`backup.sh` writes `backups/audiobook-<time>.tar.gz` with a consistent snapshot of `app.db` (Listeners' Progress and Bookmarks, and the connected Studios) at `.snapshot/app-snapshot.db`, and the Library when it is on local disk. `dictionary.db` is a cache and is not saved. The Library in Oracle Object Storage is not copied by this script; Studio still holds every Book and can republish it.

To restore Progress and Bookmarks: stop the container, extract the snapshot (`tar xzf backups/audiobook-<time>.tar.gz ./.snapshot/app-snapshot.db`), move it to `data/app.db`, delete `data/app.db-shm`, `data/app.db-wal` and, to start the cache fresh, `data/dictionary.db*`, set the owner with `sudo chown 10001:10001 data/app.db`, then start the container.

## Moving the Library between backends

`docker exec audiobook audiobook storage migrate --from fs --to s3` (or the reverse), with both backends configured. Upload URLs last 6 hours: when a long Book fails with a 403 from object storage, run the same command again; it skips the files that already arrived.
