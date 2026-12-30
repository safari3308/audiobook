#!/usr/bin/env bash
# Nightly backup of the Hosting data: a consistent snapshot of app.db (Listeners' Progress) and, when the
# Library is on local disk, the Library. dictionary.db is only a cache and is not saved.
# Run from cron, for example:  17 3 * * * /opt/audiobook/backup.sh
set -euo pipefail

cd "$(dirname "$0")"
KEEP="${KEEP:-7}"
stamp="$(date +%Y%m%d-%H%M%S)"
mkdir -p backups
partial="backups/.partial-$stamp"

# SQLite online snapshot, taken inside the container (which owns /data) so it is consistent while the app runs.
SNAP=/data/.snapshot/app-snapshot.db
docker compose exec -T audiobook sh -c "mkdir -p /data/.snapshot && rm -f $SNAP && sqlite3 -cmd '.timeout 5000' /data/app.db \"VACUUM INTO '$SNAP'\""
cleanup() {
  docker compose exec -T audiobook rm -f "$SNAP" >/dev/null 2>&1 || true
  rm -f "$partial"
}
trap cleanup EXIT

# Explicit paths, not excludes: only the snapshot (and the Library when it exists) go into the archive.
# Written under a temporary name first, so a failure never leaves a truncated archive that counts as a backup.
docker compose exec -T audiobook sh -c 'cd /data && tar -czf - .snapshot $( [ -d library ] && echo library ) $( [ -d storage ] && echo storage )' > "$partial"
mv "$partial" "backups/audiobook-$stamp.tar.gz"
chmod 600 "backups/audiobook-$stamp.tar.gz"

# Keep the newest $KEEP archives.
ls -1t backups/audiobook-*.tar.gz | tail -n +"$((KEEP + 1))" | xargs -r rm -f
echo "backup: backups/audiobook-$stamp.tar.gz"
