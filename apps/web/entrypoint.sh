#!/bin/sh
# Run Caddy as PUID/PGID (*arr-style, ADR-0014). No persistent state, so the
# XDG dirs live under a writable temp home.
set -eu

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"

if getent group "$PGID" >/dev/null 2>&1; then
  GROUP="$(getent group "$PGID" | cut -d: -f1)"
else
  addgroup -g "$PGID" thicket
  GROUP=thicket
fi

if ! getent passwd "$PUID" >/dev/null 2>&1; then
  adduser -D -H -s /sbin/nologin -g thicket -G "$GROUP" -u "$PUID" thicket
fi

export HOME=/tmp/thicket-web
mkdir -p "$HOME"
chown -R "${PUID}:${PGID}" "$HOME"

# Numeric uid:gid so PGID applies even when PUID maps to an existing user
# whose primary group differs.
exec su-exec "${PUID}:${PGID}" caddy run --config /etc/caddy/Caddyfile