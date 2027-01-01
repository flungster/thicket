# Installation

Thicket runs as three containers on any machine with Docker and Docker
Compose: Postgres, the API, and a small web server that serves the app and
proxies API calls. One environment variable is required:
`POSTGRES_PASSWORD`. Everything else (workspace name, signup mode, backups,
retention) is configured in the UI on first run.

## Requirements

- Docker Engine with the Compose plugin (`docker compose version`)
- A Linux host with 1 GB of free RAM and 2 GB of free disk to start
- Ports: the stack publishes `8080` on every host interface by default. It
  serves plain HTTP and has no authentication until the setup wizard is done,
  so front it with a TLS-terminating reverse proxy if the host is reachable from
  anywhere but this machine, or bind loopback only (`ports: ["127.0.0.1:8080:80"]`);
  see [reverse-proxy.md](reverse-proxy.md)

## Quick start

```sh
mkdir -p thicket/data/postgres thicket/data/thicket
cd thicket
# Download the compose file from the release, or copy deploy/compose.yaml
# from the repository.
echo 'POSTGRES_PASSWORD=ChooseALongPassword' > .env
docker compose up -d
```

Then open <http://localhost:8080> (or your server's address) and finish the
setup wizard: name the workspace, create the admin account. That account owns
the installation.

> [!NOTE]
> Use a long random password of letters and numbers (it goes into a database
> address, where symbols can break it) and keep the `.env` file: it holds
> the only secret you must carry between hosts (the session signing key is
> generated on first start and stored in the database, so it travels with a
> backup or a copy of `./data`).

## The data directory

Two bind mounts hold everything:

| Path              | Contents                                      |
| ----------------- | --------------------------------------------- |
| `./data/postgres` | The Postgres cluster: pages, users, settings  |
| `./data/thicket`  | Attachments, backups, exports, import staging |

Back both up (see [backups.md](backups.md)). To move hosts, copy both
(see [moving.md](moving.md)).

## Optional: PDF export

PDF export runs as an optional sidecar container. Start it with the `export`
profile; the API probes it and offers PDF export only when it is healthy:

```sh
docker compose --profile export up -d
```

Without the sidecar, Markdown and ZIP export still work.

## Environment variables

Only `POSTGRES_PASSWORD` is required. The compose file also reads, with
defaults that suit a plain single-host install:

| Variable                      | Default        | Purpose                                                                                      |
| ----------------------------- | -------------- | -------------------------------------------------------------------------------------------- |
| `THICKET_WEB_TRUSTED_PROXIES` | loopback only  | CIDRs whose `X-Forwarded-*` the web container trusts (set when a TLS proxy fronts the stack) |
| `THICKET_TRUSTED_PROXIES`     | private ranges | CIDRs whose `X-Forwarded-*` the API trusts                                                   |
| `THICKET_MAX_IMPORT_MB`       | `500`          | Upload cap for import ZIPs                                                                   |

The full list for the API and web containers is in the configuration spec
(`docs/specs/configuration.md` §1); the common ones are covered in
[reverse-proxy.md](reverse-proxy.md).

## First-run checklist

1. Finish the setup wizard.
2. Open **Settings → Users** and set the signup mode (invite-only by default).
3. Open **Settings → Backups** and confirm the daily schedule (default 03:00,
   keep 7). Check **System → Status**: the `backup` health check turns green
   once the first backup exists.
4. Put a reverse proxy with HTTPS in front if the host is reachable from
   anywhere but your LAN.
