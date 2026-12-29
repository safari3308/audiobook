#!/bin/sh
# Runs inside the RustFS container: makes the private bucket, its CORS rule, and an access key that reaches
# only this bucket. It can be run again, for example after HOSTING_ORIGIN changed.
#
#   docker compose exec -e HOSTING_ACCESS_KEY -e HOSTING_SECRET_KEY rustfs sh /setup/setup.sh
set -eu

: "${HOSTING_ACCESS_KEY:?export it and pass it with -e}"
: "${HOSTING_SECRET_KEY:?export it and pass it with -e}"
: "${HOSTING_ORIGIN:?set it in .env}"

# The root account, given to rc through the environment so that it is not written to a file.
export RC_HOST_nas="http://${RUSTFS_ACCESS_KEY}:${RUSTFS_SECRET_KEY}@127.0.0.1:9000"

rc bucket create nas/audiobook --ignore-existing
sed "s|HOSTING_ORIGIN|${HOSTING_ORIGIN}|" /setup/cors.xml | rc bucket cors set nas/audiobook -
rc admin policy create nas audiobook-hosting /setup/policy.json
rc admin user add nas "$HOSTING_ACCESS_KEY" "$HOSTING_SECRET_KEY"
rc admin policy attach nas audiobook-hosting --user "$HOSTING_ACCESS_KEY"
rc bucket cors list nas/audiobook
