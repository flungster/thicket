# syntax=docker/dockerfile:1
# thicket-web: static SPA served by Caddy (ADR-0014).

FROM node:24-alpine AS build
WORKDIR /src

# pnpm workspace manifests first for layer caching.
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY apps/web/package.json apps/web/
COPY packages/editor/package.json packages/editor/
RUN corepack enable && pnpm install --frozen-lockfile

COPY apps/web/ apps/web/
COPY packages/editor/ packages/editor/
# The editor test route imports the 500 KB corpus document via ?raw.
COPY testdata/markdown/big.md testdata/markdown/big.md
RUN pnpm --filter ./apps/web run build

FROM caddy:2-alpine

# su-exec drops PUID/PGID; libcap-utils lets the non-root user bind :80.
RUN apk add --no-cache su-exec tzdata ca-certificates libcap-utils \
    && setcap 'cap_net_bind_service=+ep' /usr/bin/caddy

COPY --from=build /src/apps/web/dist /srv
COPY apps/web/Caddyfile /etc/caddy/Caddyfile
COPY apps/web/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

ENV THICKET_API_UPSTREAM=thicket-api:8080 \
    PUID=1000 \
    PGID=1000 \
    TZ=Etc/UTC

EXPOSE 80

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1/ || exit 1

ENTRYPOINT ["/entrypoint.sh"]