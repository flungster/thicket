# syntax=docker/dockerfile:1
# thicket-export: the PDF conversion sidecar (plan M6-T03, ADR-0012). Pandoc
# ships here as a separate program, called over HTTP, so the GPL tool stays
# out of the permissively licensed api and web images.

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY apps/export/ apps/export/
WORKDIR /src/apps/export
ENV GOWORK=off CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/thicket-export .

FROM pandoc/core:3-alpine

# The Typst PDF engine from the official image, pinned; pandoc finds it on
# PATH. DejaVu covers Latin scripts, Noto CJK the homelab's CJK notes.
COPY --from=ghcr.io/typst/typst:0.15.1 /bin/typst /bin/typst
RUN apk add --no-cache ttf-dejavu font-noto-cjk && fc-cache -f

COPY --from=build /out/thicket-export /usr/local/bin/thicket-export

ENV THICKET_EXPORT_LISTEN=:8090
EXPOSE 8090
# The conversion runs in temp directories with HOME inside them; the service
# itself never writes anywhere else.
USER nobody
ENTRYPOINT ["thicket-export"]