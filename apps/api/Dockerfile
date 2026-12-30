# syntax=docker/dockerfile:1
# thicket-api: static Go binary + Postgres client tools for backups (ADR-0014).

FROM golang:1.27-alpine AS build
WORKDIR /src

# Multi-module repo: apps/api replaces ../db. Copy only what the build needs.
COPY db/ db/
COPY apps/api/ apps/api/
WORKDIR /src/apps/api
ENV GOWORK=off CGO_ENABLED=0
ARG VERSION=dev
# COMMIT is the release tag's git sha, passed by CI (R8-F17); local builds
# keep the "dev" default.
ARG COMMIT=dev
RUN go build -trimpath -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" -o /out/thicket-api ./cmd/thicket-api

FROM alpine:3.23

# postgresql18-client matches the pinned Postgres major (pg_dump/pg_restore for
# backups, ADR-0014); su-exec drops PUID/PGID; tzdata for scheduled job times.
RUN apk add --no-cache postgresql18-client su-exec tzdata ca-certificates

COPY --from=build /out/thicket-api /usr/local/bin/thicket-api
COPY apps/api/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

ENV THICKET_LISTEN=:8080 \
    THICKET_DATA_DIR=/data \
    PUID=1000 \
    PGID=1000 \
    TZ=Etc/UTC

VOLUME /data
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/entrypoint.sh"]
CMD ["thicket-api", "serve"]