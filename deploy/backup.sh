#!/usr/bin/env bash
# Nightly backup of the Hosting data: a consistent snapshot of app.db (Listeners' Progress) and, when the
# Library is on local disk, the Library. dictionary.db is only a cache and is not saved.
# Run from cron, for example:  17 3 * * * /opt/docker-projects/audiobook/backup.sh
set -euo pipefail

cd "$(dirname "$0")"
KEEP="${KEEP:-7}"
stamp="$(date +%Y%m%d-%H%M%S)"
mkdir -p backups

# SQLite online snapshot, taken inside the container (which owns /data) so it is consistent while the app runs.
SNAP=/data/.snapshot/app-snapshot.db
docker compose exec -T audiobook sh -c "mkdir -p /data/.snapshot && rm -f $SNAP && sqlite3 /data/app.db \"VACUUM INTO '$SNAP'\""
trap 'docker compose exec -T audiobook rm -f '"$SNAP"' >/dev/null 2>&1 || true' EXIT

# Archived inside the container too: the Library folder is private to the app's user.
docker compose exec -T audiobook tar -czf - -C /data --exclude=app.db --exclude=app.db-shm --exclude=app.db-wal \
  --exclude=dictionary.db --exclude=dictionary.db-shm --exclude=dictionary.db-wal . > "backups/audiobook-$stamp.tar.gz"
chmod 600 "backups/audiobook-$stamp.tar.gz"

# Keep the newest $KEEP archives.
ls -1t backups/audiobook-*.tar.gz | tail -n +"$((KEEP + 1))" | xargs -r rm -f
echo "backup: backups/audiobook-$stamp.tar.gz"
