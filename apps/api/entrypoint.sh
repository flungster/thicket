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

if ! getent passwd "$PUID" >/dev/null 2>&1; then
  adduser -D -H -s /sbin/nologin -g thicket -G "$GROUP" -u "$PUID" thicket
fi

mkdir -p "$DATA_DIR"
owner="$(stat -c '%u:%g' "$DATA_DIR")"
if [ "$owner" != "${PUID}:${PGID}" ]; then
  chown -R "${PUID}:${PGID}" "$DATA_DIR"
fi

# Numeric uid:gid so PGID applies even when PUID maps to an existing user
# whose primary group differs.
exec su-exec "${PUID}:${PGID}" "$@"