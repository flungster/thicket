# Backups and restore

A Thicket backup is one ZIP file holding the whole installation: the Postgres
database (`pg_dump` in custom format) and your attachments archive. Backups
are **not encrypted** — anyone who reads the file reads your notes. Store
them where you would store plaintext notes.

## What is backed up

| File            | Contents                                                            |
| --------------- | ------------------------------------------------------------------- |
| `manifest.json` | Format version, app version, schema version, creation time          |
| `database.dump` | The entire database: pages, users, settings, shares                 |
| `files.tar`     | Everything under the data directory's `files/` folder (attachments) |

Exports, import staging and older backups are not included. File names look
like `thicket-backup-20261229-030000-scheduled.zip` (UTC).

## Scheduled backups

On by default: daily at 03:00, keeping the last 7 (`Settings → Backups`:
enable, time, number to keep). The schedule runs in the `TZ` you set on the
api container. Turn it off only if something else backs up `./data` — but
then you lose the one-click restore.

Two extra backup kinds are always taken and never governed by that schedule:

- **pre-upgrade**: before the API migrates the database on a new version. If
  it fails, the upgrade stops and the database is not migrated.
- **pre-restore**: before a restore replaces the data (skipped when the
  database is empty).

Pruning keeps `backup.keep` scheduled backups, the last 3 pre-upgrade and
pre-restore ones. While an upgrade keeps failing, the last pre-upgrade backup
taken before any of its migrations ran is kept as well. **Manual backups are never deleted automatically** — they
are yours to remove (or download and delete off-box), so a large corpus with
frequent manual backups is the one way this folder can grow without limit.

## The Backups page

**Settings → Backups** (admin only) lists every backup newest first with size,
date, kind and app version. From there you can:

- **Back up now** — takes a manual backup immediately.
- **Upload** — adds a backup ZIP you already have; it is stored like a manual
  backup and can be restored from.
- **Download** — copies a backup off the host. Do this regularly: a backup
  that only exists on the same disk as the data is not a backup.
- **Delete** — removes one file.
- **Restore** — see below.

The page also shows the outcome of the last restore, if any.

Health: **System → Status** has a `backup` check that fails when backups are
enabled, the instance is older than 48 hours, and no backup is younger than
48 hours. `freeSpace` fails at 1 GB or less free on the data volume.

## Restore

A restore **replaces the whole installation**: the database is rebuilt from
the archive into a new database, migrated, and swapped over the live one; the
attachments folder is swapped the same way. Until both swaps finish, any
failure returns to the old data. On success the API restarts.

Before restoring:

- **Restore only backups you trust and made yourself** (or uploaded from a
  file you trust). The archive drives database restores; an untrusted archive
  is an untrusted database.
- The restore needs the database role to have `CREATEDB` (the compose stack's
  `thicket` user has it).
- Make sure the running Thicket version is at least as new as the backup's
  schema version — an older binary refuses a newer backup. Restoring an
  **older** backup is fine: the restore rebuilds the database and then runs
  every migration added since that backup, before swapping it into place. If
  any migration fails, the restore aborts and your live data is untouched.
- Expect downtime: every request except health and maintenance endpoints
  answers `503 MAINTENANCE` while it runs.

### From the UI

1. **Settings → Backups → Restore** on the backup you want.
2. Type `RESTORE` to confirm.
3. Wait. The app shows the maintenance screen, then reloads signed out with
   the restored data.

### From the CLI

Use this when the UI is unreachable — for example after a bad upgrade:

```sh
# Stop the api container so the restore is not refused (it refuses while a
# server is connected to the database).
docker compose stop thicket-api
docker compose run --rm thicket-api thicket-api restore /data/backups/thicket-backup-20261229-030000-scheduled.zip
docker compose up -d thicket-api
```

`<file>` is a path inside the container, or just the file name if it sits in
`/data/backups` (the `./data/thicket` mount). The command performs the same
steps as the UI restore and exits when done; it prints errors and nothing
else. A restore killed halfway leaves a journal that the next start (or the
next restore) undoes automatically.

## What a restore does not undo

- Pages deleted before the backup are gone for good (the backup predates
  them). After a restore, check the trash and the retention settings.
- Sessions are all soft-deleted: everyone signs in again.
- Background jobs that were running are marked failed (except index rebuilds,
  which are re-queued).
