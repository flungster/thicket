#!/bin/sh
# Drop privileges to PUID/PGID and run the API (*arr-style, ADR-0014).
# Runs as root, creates (or reuses) the group/user for PGID/PUID, chowns the
# data dir only when the owner differs, then su-exec's into the command.
set -eu

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"
DATA_DIR="${THICKET_DATA_DIR:-/data}"

if getent group "$PGID" >/dev/null 2>&1; then
  GROUP="$(getent group "$PGID" | cut -d: -f1)"
else
  addgroup -g "$PGID" thicket
  GROUP=thicket
fi

if getent passwd "$PUID" >/dev/null 2>&1; then
  USER="$(getent passwd "$PUID" | cut -d: -f1)"
else
  adduser -D -H -s /sbin/nologin -g thicket -G thicket -u "$PUID" thicket
  USER=thicket
fi

mkdir -p "$DATA_DIR"
owner="$(stat -c '%u:%g' "$DATA_DIR")"
if [ "$owner" != "${PUID}:${PGID}" ]; then
  chown -R "${PUID}:${PGID}" "$DATA_DIR"
fi

exec su-exec "$USER" "$@"