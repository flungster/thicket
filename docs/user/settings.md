# Settings reference

Settings live in **Settings** (admin only) and are stored in the database —
they travel with backups and with a copy of `./data`. Environment variables
are only for things needed before the database is reachable; everything below
is edited in the UI.

## General

| Setting        | Default   | What it does                                                                                        |
| -------------- | --------- | --------------------------------------------------------------------------------------------------- |
| Workspace name | `Thicket` | Names the installation in the UI. 1–100 characters. |

## Users

| Setting               | Default     | What it does                                                                                                                                 |
| --------------------- | ----------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Signup mode           | Invite only | Who may create an account: invite-only (an admin creates invite links on the Users page), open (anyone with the URL), or disabled (no new signups). |
| Session length (days) | `30`        | How long a signed-in browser stays signed in, 1–365. Sessions are also ended by a restore or an admin password reset.                        |

Password resets: an admin resets a password from the user list; there is no
email flow in this version. As a last resort, an operator can run
`thicket-api user reset-password <email|username>` inside the api container —
it prints a generated temporary password and ends that user's sessions.

## Data retention

Every value is in days; `0` means "keep forever" where allowed.

| Setting               | Default  | What it does                                                                                                  |
| --------------------- | -------- | ------------------------------------------------------------------------------------------------------------- |
| Trash                 | `30`     | Deleted pages are permanently purged after this many days. `0` keeps them until you empty the trash yourself. |
| Page revisions        | keep all | Revisions older than this many days are deleted, except each page's newest. `0` keeps all revisions.          |
| Sessions              | `30`     | Expired sessions are removed after this many days.                                                            |
| Page view history     | `90`     | Recorded page views are removed after this many days.                                                         |
| Jobs                  | `14`     | Finished background-job records are removed after this many days.                                             |
| Other deleted records | `90`     | Removed memberships, tags, links, invites, favorites and views are deleted after this many days.              |
| Purge time            | `03:30`  | Daily time (24 h, server `TZ`) when the purge runs.                                                           |

The page shows a plain-language summary next to each field and the timestamp
and row counts of the last purge run.

## Backups

| Setting                     | Default       | What it does                                                                  |
| --------------------------- | ------------- | ----------------------------------------------------------------------------- |
| Scheduled backups           | on            | Daily database + attachments backup (see [backups.md](backups.md)).           |
| Backup time                 | `03:00`       | When the daily backup runs (server `TZ`).                                     |
| Keep                        | `7`           | How many scheduled backups to retain, 1–365. Manual backups are never pruned. |
| Scheduled Markdown export   | off           | Also write a nightly Markdown ZIP export, kept for N (1–30) exports.          |
| Markdown export time / keep | `04:00` / `3` | When and how many of those exports.                                           |

Backups taken before an upgrade or a restore always run, whatever this
schedule says.

## System

| Setting           | Default | What it does                                                                                                                                                                                                                                       |
| ----------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Check for updates | on      | Once a day, Thicket reads the newest GitHub release to show an "update available" notice. No identifying data is sent. Turn off here, or entirely with `THICKET_UPDATE_CHECK=false`, to make the instance fully offline. Pre-releases are ignored. |

System pages you can read but not edit: **System → Status** (version, schema
version, database size, free space, health checks), **System → Tasks**
(background jobs), **System → Logs** (the last 1,000 lines from memory).

## Environment variables (operators)

Settings cover everything an admin needs day to day. The variables in
`docs/specs/configuration.md` §1 (`DATABASE_URL`, `THICKET_DATA_DIR`,
`THICKET_BASE_URL`, trusted proxies, upload caps, log level/format,
`PUID`/`PGID`/`TZ`, update check) are read at startup; change them in the
compose file and restart.
