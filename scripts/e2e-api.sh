#!/usr/bin/env bash
# e2e-api.sh — the API side of `make e2e`: a throwaway Postgres container and
# thicket-api against a fresh database, so every run is a fresh install
# (implementation-plan M1-T04). The container and database are removed when
# the script exits.
set -euo pipefail

# Tee everything to a file: Playwright swallows webServer stdout on success.
# tee outlives SIGTERM: Playwright waits for this output to close, and so for
# the cleanup below.
exec > >(trap '' TERM; exec tee "${TMPDIR:-/tmp}/thicket-e2e-api.log") 2>&1

CONTAINER=thicket-e2e-db
DB_NAME="thicket_e2e_$$"
DATA_DIR="$(mktemp -d)"

cleanup() {
	docker rm -f -v "$CONTAINER" >/dev/null 2>&1 || true
	rm -rf "$DATA_DIR" >/dev/null 2>&1 || true
}
trap cleanup EXIT

cleanup # never leave a stale container from a previous run

# Port 0 lets Docker pick a free host port; we read it back with docker port.
CONTAINER_ID=$(docker run -d --name "$CONTAINER" \
	-e POSTGRES_USER=thicket \
	-e POSTGRES_PASSWORD=thicket \
	-e POSTGRES_DB=postgres \
	-p 127.0.0.1:0:5432 \
	postgres:18)

PORT=""
for _ in $(seq 1 30); do
	PORT=$(docker port "$CONTAINER_ID" 5432/tcp 2>/dev/null | head -1 | awk -F: '{print $NF}')
	[ -n "$PORT" ] && break
	sleep 1
done
[ -n "$PORT" ] || { echo "could not determine the mapped port" >&2; exit 1; }

# During initdb Postgres runs a temporary server that pg_isready can hit and
# then lose, so require two consecutive successes before calling it ready.
ready=0
for _ in $(seq 1 90); do
	if docker exec "$CONTAINER" pg_isready -U thicket -q >/dev/null 2>&1; then
		ready=$((ready + 1))
		[ "$ready" -ge 2 ] && break
	else
		ready=0
	fi
	sleep 1
done
[ "$ready" -ge 2 ] || { echo "postgres did not start" >&2; exit 1; }

docker exec "$CONTAINER" createdb -U thicket "$DB_NAME"

cd "$(dirname "$0")/../apps/api"
export DATABASE_URL="postgres://thicket:thicket@127.0.0.1:${PORT}/${DB_NAME}?sslmode=disable"
export THICKET_LISTEN=":8080"
export THICKET_LOG_FORMAT=text
# Attachments live under the data dir; use a throwaway one for the suite.
export THICKET_DATA_DIR="$DATA_DIR"
# No exec: the shell must outlive the API for the EXIT trap to run. Playwright
# must also stop it with SIGTERM (gracefulShutdown), not its default SIGKILL.
go run ./cmd/thicket-api serve
