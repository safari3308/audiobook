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

   Copy `compose.yml` (as `docker-compose.yml`), `.env.example` (as `.env`, then fill it in, `chmod 600 .env`) and `backup.sh` (`chmod +x`). Generate the session key on the server: `openssl rand -hex 32` for `AUDIOBOOK_SESSION_KEY`. Generate the master key for encrypted Storage credentials: `openssl rand -base64 32` for `AUDIOBOOK_MASTER_KEY` (or save it to a `chmod 600` file and point `AUDIOBOOK_MASTER_KEY_FILE` at it). Leave `AUDIOBOOK_PUBLISH_TOKEN` empty and [connect Studio with a code](#pairing-a-studio-instead-of-a-shared-token); set it (the same command) only for a Studio that uses a shared token.
5. **Storages & master key**. With `AUDIOBOOK_MASTER_KEY` (or `AUDIOBOOK_MASTER_KEY_FILE`) set, Hosting stores Storage settings in `app.db` with secrets encrypted by AES-256-GCM. Existing environment variables (`AUDIOBOOK_STORAGE`, `AUDIOBOOK_S3_*`, `AUDIOBOOK_AUDIO_STORAGES`, `AUDIOBOOK_STORAGE_<NAME>_*`) are imported into `app.db` **once** on the first start with a master key; after that only `app.db` counts and those variables can be deleted. Without a master key, existing environment variables continue to be used read-only (and new secret-bearing Storages cannot be saved). Folder Storages live below `AUDIOBOOK_STORAGE_ROOT` (`data/storage` by default).
   - **Upgrading an older `fs` installation:** back up `data/library/` before starting the new version. On first start Hosting moves the old `data/library/<id>/` layout into `<storage-root>/main` (`blobs/` and `books/<id>/book.json`) using hard links (falling back to rename where links are not possible), and removes the old folders only after every Book record exists. Interrupted upgrades resume on the next start. **Going back to an older version afterwards requires the backup.**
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

`backup.sh` writes `backups/audiobook-<time>.tar.gz` with a consistent snapshot of `app.db` (Listeners' Progress and Bookmarks, connected Studios, and encrypted Storage settings) at `.snapshot/app-snapshot.db`, and the Library (`storage/`, or legacy `library/`) when it is on local disk. `dictionary.db` is a cache and is not saved. The Library in Oracle Object Storage is not copied by this script; Studio still holds every Book and can republish it.

**Keep `AUDIOBOOK_MASTER_KEY` (or the key file) and `app.db` backups in two separate places.** Do not put the master key into `data/` or into the backup archive. If the master key is lost or changed, Hosting still starts with those Storages marked **locked**: no Book is lost, and you only need to enter the Storage secrets again.

Before upgrading an `AUDIOBOOK_STORAGE=fs` installation to the driver layout (spec 039), take a backup with `backup.sh` (or copy `data/library/`). After the first start carries the Books over to `data/storage/main` and removes the old folders, going back to an older version requires restoring that backup.

After a Book is unpublished from Studio or deleted on the Admin page, `removed/<id>.json` in the bucket of the Main Storage lists the files that are still to be deleted; it goes away with the last of them. If you copy that bucket back from an older copy, the files listed in the copy that no published Book uses are deleted at once, without the usual 7 days.

To restore Progress and Bookmarks: stop the container, extract the snapshot (`tar xzf backups/audiobook-<time>.tar.gz ./.snapshot/app-snapshot.db`), move it to `data/app.db`, delete `data/app.db-shm`, `data/app.db-wal` and, to start the cache fresh, `data/dictionary.db*`, set the owner with `sudo chown 10001:10001 data/app.db`, then start the container.

## Moving the Library between backends

`docker exec audiobook audiobook-hosting storage migrate --from fs --to s3` (or the reverse; `audiobook` inside the image is a symlink to `audiobook-hosting`, so the old command keeps working), with both backends configured. It moves one Storage: it refuses to run while `AUDIOBOOK_AUDIO_STORAGES` names further ones, and refuses a source with a Book whose audio is in one. The `removed/` entries of an earlier unpublish are not copied. Those of the source stay there, so wait until nothing is left to delete before you give up the source, or empty its bucket yourself. Those of the destination are dropped, and their files go with the ordinary cleanup, 7 days after their upload. Upload URLs last 6 hours: when a long Book fails with a 403 from object storage, run the same command again; it skips the files that already arrived.

## Further Storages for audio

The audio of a Book can live in another S3-compatible Storage than the rest of it ([ADR-0014](../docs/adr/0014-audio-in-a-storage-of-its-own.md)). The Main Storage (`AUDIOBOOK_S3_*`) keeps the records, text, timings and Covers of every Book. This needs `AUDIOBOOK_STORAGE=s3`.

In the server's `.env`, name the Storages and give each its bucket and key:

```text
AUDIOBOOK_AUDIO_STORAGES=nas
AUDIOBOOK_STORAGE_NAS_ENDPOINT=s3.example.com
AUDIOBOOK_STORAGE_NAS_REGION=us-east-1
AUDIOBOOK_STORAGE_NAS_BUCKET=audiobook
AUDIOBOOK_STORAGE_NAS_ACCESS_KEY=
AUDIOBOOK_STORAGE_NAS_SECRET_KEY=
AUDIOBOOK_STORAGE_NAS_LIMIT_GB=500
```

The endpoint is a host name that phones and Studio can reach over https on port 443. `_LIMIT_GB` is optional, as are `AUDIOBOOK_S3_LIMIT_GB` and `AUDIOBOOK_S3_LABEL` for the Main Storage (not the name of another Storage); 1 GB is 10^9 bytes. Then run `docker compose up -d`.

- A publisher chooses the Audio Storage at the first publish of a Book; later publishes keep it. A Studio that does not offer the choice publishes new Books to the Main Storage.
- Hosting starts when a further Storage is off. Its Books can be read but not heard or published until it is back.
- **Leaving out a Storage that Books use makes their audio unavailable** until a Storage with the same name is configured again.
- A further Storage belongs to one Library: Hosting writes `library.json` into it, and refuses a bucket that has another id, or blobs and no id. Use an empty bucket, and do not share it.
- **Do not rename a Storage.** Books name their audio's Storage, and `library.json` in the bucket holds that name. Under another name the bucket is neither used nor cleaned: configure the old name again. For the same reason one bucket cannot be named twice, not even by another address.
- **`library.json` in the bucket of the Main Storage is part of the Library**: copy it whenever you copy or move that bucket. If it is lost while a Book has its audio in a further Storage, Hosting does not start. Restore it as `{"id":"<id>","storage":"main"}`, with the `id` from the `library.json` in the bucket of a further Storage.
- A delete in a further Storage that fails may still be carried out later. For 10 minutes a publish that needs such a file is refused with "is still deleting files this book needs": try again after that. The same holds in the first 10 minutes after Hosting starts for audio that no Book uses and that is more than 7 days old.
- While any Book has its audio in a Storage that is not configured, nothing is deleted in any further Storage.
- A publish that does not fit a limit is refused before any upload. A publish that was given up keeps the space it asked for reserved for up to 7 hours.
- The cleanup deletes in a further Storage one file at a time, which can take hours on a single disk.
- A version of Hosting from before this feature looks for all audio in the Main Storage: going back to it loses the sound of Books whose audio is elsewhere until they are published again.

## RustFS on a NAS as an Audio Storage

This sets up [RustFS](https://github.com/rustfs/rustfs) on a NAS at home, behind a Traefik that already runs there and serves other services. Hosting uses it as a [further Storage](#further-storages-for-audio). Finish with [the check](#check-from-outside-your-network), and go no further while it fails.

```text
phone, Studio, Hosting -> s3.example.com:443 -> home router -> Traefik (NAS) -> rustfs:9000 (no published port)
```

Phones and Studio connect to the NAS directly, so your upload bandwidth at home limits playback.

| File | Purpose |
| :-- | :-- |
| `deploy/rustfs/compose.yml` | RustFS 1.0.7, no published port, console off, Traefik labels |
| `deploy/rustfs/.env.example` | Copy to `.env` next to it and fill in (`chmod 600`) |
| `deploy/rustfs/setup/` | Makes the private bucket `audiobook`, its CORS rule and a key limited to it |

### 1. Public name

- Add a DNS record for `s3.example.com` that points at your home's public address. It must be DNS only: no proxying CDN or tunnel in front of it (at Cloudflare, the grey cloud). If your address changes, keep the record current with your router's or NAS's dynamic DNS.
- On the home router, forward TCP 443 to the NAS, where Traefik listens. Your certificate resolver may need more, for example port 80 for the HTTP challenge.

### 2. Traefik

`compose.yml` expects the Docker provider of Traefik. Look up in your Traefik setup the Docker network it shares with its services, the name of its https entry point and the name of its certificate resolver.

**Raise the read timeout of that entry point.** Traefik stops reading a request after `respondingTimeouts.readTimeout`, 60 seconds by default ([entry points](https://doc.traefik.io/traefik/reference/install-configuration/entrypoints/)), which cuts off the upload of a large file over a slow line. It is static configuration: add it where Traefik is configured, then restart Traefik. It applies to every service on that entry point.

```text
--entrypoints.websecure.transport.respondingTimeouts.readTimeout=30m
```

Do not attach to the router of RustFS a middleware that signs users in, changes the path or the `Host` header, or limits the size of a request body. Clients sign the host and the path into every request.

### 3. RustFS

Copy `deploy/rustfs/` to the NAS. The image runs as uid 10001, so the data folder must belong to it. Use a folder on the NAS's own disks, not a network share.

```bash
sudo mkdir -p /path/on/the/nas/rustfs-data
sudo chown -R 10001:10001 /path/on/the/nas/rustfs-data
cp .env.example .env && chmod 600 .env   # then fill it in
chmod 755 setup && chmod 644 setup/*     # the container user reads these
docker compose up -d
docker compose ps                        # wait for "healthy"
```

### 4. Bucket and limited key

Hosting gets its own key, which can list, read, write and delete in the bucket `audiobook` and nothing else. Make one, and keep it for Hosting and for the check:

```bash
export HOSTING_ACCESS_KEY=$(openssl rand -hex 10) HOSTING_SECRET_KEY=$(openssl rand -hex 32)
printf 'S3_ACCESS_KEY=%s\nS3_SECRET_KEY=%s\nS3_REGION=us-east-1\nS3_BUCKET=audiobook\n' \
  "$HOSTING_ACCESS_KEY" "$HOSTING_SECRET_KEY" > .env.nas && chmod 600 .env.nas
docker compose exec -e HOSTING_ACCESS_KEY -e HOSTING_SECRET_KEY rustfs sh /setup/setup.sh
```

If `docker` needs `sudo` on your NAS, keep the two variables with `sudo --preserve-env=HOSTING_ACCESS_KEY,HOSTING_SECRET_KEY docker compose exec ...`.

Keep `.env.nas` somewhere safe (git ignores the name in this repository): Hosting needs this key for the Storage.

The bucket stays private. Its CORS rule allows `HOSTING_ORIGIN` only, which must be exactly the address Listeners use. After changing it in `.env`, run `docker compose up -d` and then the setup without a key:

```bash
docker compose exec rustfs sh /setup/setup.sh
```

Each run with a new access key adds a user with access to the bucket, and the older ones keep working. To replace a key, list the users and remove the old one:

```bash
docker compose exec rustfs sh -c 'RC_HOST_nas="http://$RUSTFS_ACCESS_KEY:$RUSTFS_SECRET_KEY@127.0.0.1:9000" rc admin user ls nas'
docker compose exec rustfs sh -c 'RC_HOST_nas="http://$RUSTFS_ACCESS_KEY:$RUSTFS_SECRET_KEY@127.0.0.1:9000" rc admin user rm nas THE_OLD_ACCESS_KEY'
```

The clients use path-style addresses (`https://s3.example.com/audiobook/...`), so no wildcard DNS record or certificate is needed.

The router forwards only the paths of the bucket. The console is off, and the admin API, which RustFS serves on the same port, is reached only from inside the container.

### Check from outside your network

Run this on a computer that is **not** on your home network, for example a laptop on a phone's hotspot, so that the DNS record, the router, Traefik and the certificate are all part of the test. In a copy of this repository, with `.env.nas` from step 4:

```bash
go run ./scripts/s3spike -env .env.nas -endpoint s3.example.com -origin https://book.example.com -quick
```

`-quick` leaves out the one check that takes long, of a listing over 1,000 keys, and says so in a `SKIP` line. No line may say `FAIL`, and the command exits with status 0. One `WARN` is acceptable, on `GET with response-content-type`: the store ignores that parameter, and the player then fetches such an audio file twice. The test objects go under `spike/` in the bucket and are deleted again.

Then check that a long upload gets through. `-size-mib` takes up to 200, the largest audio file Hosting accepts; on a phone's data plan, this costs that much data. The result shows the time the upload took, which should be over 60 seconds to test the timeout of step 2:

```bash
go run ./scripts/s3spike -env .env.nas -endpoint s3.example.com -origin https://book.example.com -size-mib 100 -quick
```

### From inside your network

Studio and phones on your home Wi-Fi use the same public name. Run the full check once from a computer at home, without `-quick`:

```bash
go run ./scripts/s3spike -env .env.nas -endpoint s3.example.com -origin https://book.example.com
```

It also writes 1,001 small objects and deletes them again. RustFS syncs every write to disk, so on a single hard disk this can take from half an hour to several hours. Keep the computer awake and on; the check prints how far it is. It stops with a `FAIL` when nothing is written or deleted for 5 minutes, and two presses of Ctrl-C give up the deleting. What is left under `spike/` then has to be removed by hand.

If it cannot connect, your router does not send requests for its own public address back inside (NAT loopback, or hairpin NAT): turn that on, or make your home network's DNS answer `s3.example.com` with the NAS's LAN address.
