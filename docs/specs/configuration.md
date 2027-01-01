# Spec — Configuration

_Status: v1.0 · 2026-12-20. Principle (*arr-style): environment variables only for things needed **before** the app can read its database; everything else is a setting edited in the UI._

## 1. Environment variables {#env}

### 1.1 `thicket-api`
| Variable | Default | Notes |
|---|---|---|
| `DATABASE_URL` | — (required) | `postgres://user:pass@host:5432/db?sslmode=disable` |
| `THICKET_DATA_DIR` | `/data` | Holds `files/`, `backups/`, `exports/`, `imports/` (created on start) |
| `THICKET_LISTEN` | `:8080` | |
| `THICKET_BASE_URL` | — | Public URL, e.g. `https://notes.example.com`. Used for published-page and invite links. If unset, derived from the request (`X-Forwarded-Proto`/`Host` from trusted proxies). |
| `THICKET_TRUSTED_PROXIES` | `10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,127.0.0.0/8,::1/128,fc00::/7` | CIDRs whose `X-Forwarded-*` headers are trusted (client IP, proto) |
| `THICKET_AUTO_MIGRATE` | `true` | Apply embedded migrations on startup |
| `THICKET_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `THICKET_LOG_FORMAT` | `json` | `json` or `text` |
| `THICKET_MAX_UPLOAD_MB` | `25` | |
| `THICKET_MAX_IMPORT_MB` | `500` | Size limit for an import ZIP |
| `THICKET_EXPORT_URL` | — | e.g. `http://thicket-export:8090`. Enables PDF export. |
| `THICKET_UPDATE_CHECK` | `true` | Daily GitHub releases check; `false` disables all outbound calls |
| `PUID` / `PGID` | `1000` / `1000` | Entrypoint drops privileges to these IDs and `chown`s `THICKET_DATA_DIR` if needed |
| `TZ` | `Etc/UTC` | Used for scheduled job times |

Parsing: `caarlos0/env` into one `Config` struct in `internal/config`. Invalid values fail startup with a clear message.

### 1.2 `thicket-web` (Caddy)
| Variable | Default | Notes |
|---|---|---|
| `THICKET_API_UPSTREAM` | `thicket-api:8080` | Where `/api/*`, `/share/*`, `/healthz`, `/readyz` are proxied |
| `PUID` / `PGID` / `TZ` | as above | |

### 1.3 `thicket-export` (optional)
| Variable | Default |
|---|---|
| `THICKET_EXPORT_LISTEN` | `:8090` |
| `THICKET_EXPORT_TIMEOUT_SECONDS` | `120` |

## 2. Settings (stored in `settings`, edited in the UI) {#settings}

Read through `internal/setting` with typed getters. Defaults live in code (`setting/definition.go`) and are returned when no row exists; a row is written only when an admin changes a value. Validation happens on `PATCH /api/v1/settings`.

| Key | Type | Default | Validation | UI section |
|---|---|---|---|---|
| `workspace.name` | string | `"Thicket"` | 1–100 chars | General |
| `auth.signup_mode` | ref key | `"INVITE_ONLY"` | `ref_signup_mode` | Users |
| `auth.session_days` | int | `30` | 1–365 | Users |
| `retention.trash_days` | int | `30` | 0–3650; 0 = never purge | Data retention |
| `retention.revisions_days` | int | `0` | 0–3650; 0 = keep all | Data retention |
| `retention.sessions_days` | int | `30` | 1–365 | Data retention |
| `retention.jobs_days` | int | `14` | 1–365 | Data retention |
| `retention.page_views_days` | int | `90` | 1–3650 | Data retention |
| `retention.deleted_records_days` | int | `90` | 0–3650; 0 = never | Data retention |
| `retention.purge_time` | `"HH:MM"` | `"03:30"` | 24 h, local `TZ` | Data retention |
| `backup.enabled` | bool | `true` | | Backups |
| `backup.time` | `"HH:MM"` | `"03:00"` | | Backups |
| `backup.keep` | int | `7` | 1–365 | Backups |
| `export.scheduled_markdown_enabled` | bool | `false` | | Backups |
| `export.scheduled_markdown_time` | `"HH:MM"` | `"04:00"` | | Backups |
| `export.scheduled_markdown_keep` | int | `3` | 1–30 | Backups |
| `mcp.enabled` | bool | `true` | v1.3; `mcp.md` | General |
| `updates.check_enabled` | bool | `true` | ANDed with `THICKET_UPDATE_CHECK` | System |

`backup.enabled` covers only the daily schedule; the backups taken before an upgrade or a restore always run (API§2.11). `updates.last_check` is an internal key written by the update check and not exposed by the settings API.

Secrets use the prefix `secret.` (e.g. `secret.session_pepper`), are generated on first start, and are **never** returned by the API.

The Data retention page shows a plain-language summary next to each field ("Deleted pages are permanently removed after 30 days. Set to 0 to keep them until you empty the trash.") and the timestamp and row counts of the last purge run.
