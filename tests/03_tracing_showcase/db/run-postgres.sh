#!/bin/sh
# Runs a throwaway Postgres for the showcase on port 5440 (so it doesn't clash with one of your
# own on 5432), with its data in .data/postgres next to the Projectfile. Needs the Homebrew
# postgresql formula (initdb and postgres on PATH).
set -e
DATA="$(cd "$(dirname "$0")/.." && pwd)/.data/postgres"
if [ ! -f "$DATA/PG_VERSION" ]; then
	mkdir -p "$DATA"
	initdb -D "$DATA" -U ldev --auth=trust >/dev/null
fi

# ldev stops a service with SIGTERM, which makes Postgres wait for every client to disconnect
# ("smart" shutdown). Ask for a "fast" shutdown (SIGINT) instead.
postgres -D "$DATA" -p 5440 -k /tmp -c listen_addresses=127.0.0.1 &
pid=$!
trap 'kill -INT "$pid"' TERM INT
wait "$pid" || wait "$pid"
