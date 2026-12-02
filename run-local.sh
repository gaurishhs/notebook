#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
umask 077
state="$PWD/.local"
mkdir -p "$state/socket"
chmod 700 "$state" "$state/socket"
# Serialize first-run initialization if two terminals start the launcher.
exec 9>"$state/start.lock"
flock 9
if [[ ! -s "$state/data/PG_VERSION" ]]; then
    initdb -D "$state/data" --auth-local=trust --auth-host=reject --no-locale >/dev/null
fi
if ! pg_ctl -D "$state/data" status >/dev/null; then
    if ! pg_ctl -D "$state/data" -l "$state/postgres.log" \
        -o "-c listen_addresses='' -c logging_collector=off -k '$state/socket'" -w start 9>&-; then
        tail -n 10 "$state/postgres.log" >&2
        exit 1
    fi
fi
if [[ ! -s "$state/sync-token" ]]; then
    openssl rand -hex 32 > "$state/sync-token"
fi
export SYNC_TOKEN="$(cat "$state/sync-token")"
export DATABASE_URL="host='$state/socket' dbname=postgres sslmode=disable"
export DISCOVERY_PREVIEW=1
flock -u 9
exec 9>&-
exec go run -buildvcs=false .
