# Thicket deployment

Three containers: Postgres 18, the Go API and a Caddy-served web app.
One required variable: `POSTGRES_PASSWORD`. Everything else (workspace name,
signup mode, backups, retention) is configured in the UI on first run.

## Quick start

```sh
mkdir -p deploy/data/postgres deploy/data/thicket
cd deploy
POSTGRES_PASSWORD=change-me docker compose up -d
```

Then open <http://localhost:8080> and finish the setup wizard (create the
admin account, name the workspace).

To also serve PDF export, start the optional sidecar with the `export`
profile and the API picks it up on its next health probe:

```sh
POSTGRES_PASSWORD=change-me docker compose --profile export up -d
```

## Building from source

`compose.yaml` pulls published images from GHCR. To build them from this
checkout instead (for development, or before a release exists):

```sh
cd deploy
POSTGRES_PASSWORD=change-me docker compose -f compose.yaml -f compose.build.yaml up -d --build
```

## Layout

| Path | Purpose |
|---|---|
| `./data/postgres` | Postgres cluster. Back this up. |
| `./data/thicket` | Attachments, backups, exports, imports. Back this up. |

Moving hosts: stop the stack, copy `./data`, start it again.

## Upgrade

```sh
docker compose pull && docker compose up -d
```

Migrations run automatically on API start and are additive, so rolling back
within a major version is safe. Postgres major upgrades are a documented
manual step (backup in the UI, start the new stack, restore) — see
release notes when one is announced.

## Configuration

All knobs are environment variables read before the database is reachable
(`specs/configuration.md` §1): `DATABASE_URL`, `THICKET_DATA_DIR`,
`THICKET_LISTEN`, `THICKET_TRUSTED_PROXIES`, `PUID`/`PGID`/`TZ`, and more.
Set them under each service's `environment:` block.

If Thicket sits behind a reverse proxy that terminates TLS, tell both
containers which proxies to trust so the forwarded headers survive:

- `THICKET_WEB_TRUSTED_PROXIES` (thicket-web/Caddy): space-separated CIDRs;
  Caddy keeps inbound `X-Forwarded-Proto`/`X-Forwarded-For` from these peers
  instead of overwriting them. Default: loopback only — set it to your proxy's
  address, or a client on a LAN address could forge `X-Forwarded-For` and
  escape the per-IP rate limits (R5-F13).
- `THICKET_TRUSTED_PROXIES` (thicket-api): comma-separated CIDRs whose
  `X-Forwarded-*` the API trusts; also set `THICKET_BASE_URL` to the public
  URL so share and invite links are correct.

Caddy trusts loopback by default; the API still defaults to the private
network ranges, which covers a proxy running on the same host. If your proxy
is elsewhere — another container or box — set `THICKET_WEB_TRUSTED_PROXIES`
to its address before `docker compose up -d`, or client IPs collapse onto it.