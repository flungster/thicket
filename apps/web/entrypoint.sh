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

if getent passwd "$PUID" >/dev/null 2>&1; then
  USER="$(getent passwd "$PUID" | cut -d: -f1)"
else
  adduser -D -H -s /sbin/nologin -g thicket -G thicket -u "$PUID" thicket
  USER=thicket
fi

export HOME=/tmp/thicket-web
mkdir -p "$HOME"
chown -R "${PUID}:${PGID}" "$HOME"

exec su-exec "$USER" caddy run --config /etc/caddy/Caddyfile