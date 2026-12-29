#!/bin/sh
# Runs inside the RustFS container: makes the private bucket, its CORS rule, and an access key that reaches
# only this bucket. Run it again without a key to change only the CORS rule and the policy, for example after
# HOSTING_ORIGIN changed. Every new access key adds a user; the older ones stay until they are removed.
#
#   docker compose exec -e HOSTING_ACCESS_KEY -e HOSTING_SECRET_KEY rustfs sh /setup/setup.sh
#   docker compose exec rustfs sh /setup/setup.sh
set -eu

if [ -n "${HOSTING_ACCESS_KEY:-}${HOSTING_SECRET_KEY:-}" ]; then
	: "${HOSTING_ACCESS_KEY:?pass both keys, or neither}"
	: "${HOSTING_SECRET_KEY:?pass both keys, or neither}"
fi
: "${HOSTING_ORIGIN:?set it in .env}"

# The root account, given to rc through the environment so that it is not written to a file.
export RC_HOST_nas="http://${RUSTFS_ACCESS_KEY}:${RUSTFS_SECRET_KEY}@127.0.0.1:9000"

rc bucket create nas/audiobook --ignore-existing
sed "s|HOSTING_ORIGIN|${HOSTING_ORIGIN}|" /setup/cors.xml | rc bucket cors set nas/audiobook -
rc admin policy create nas audiobook-hosting /setup/policy.json
if [ -n "${HOSTING_ACCESS_KEY:-}" ]; then
	rc admin user add nas "$HOSTING_ACCESS_KEY" "$HOSTING_SECRET_KEY"
	rc admin policy attach nas audiobook-hosting --user "$HOSTING_ACCESS_KEY"
fi
rc bucket cors list nas/audiobook
