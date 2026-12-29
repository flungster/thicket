# ADR-0015: Backup archive and restore by database swap

- Status: Accepted
- Date: 2026-12-28
- Deciders: Owner, anthropic/claude-sonnet-5-6 (planning; Q-037)

## Decision

- A backup is one ZIP holding `manifest.json`, `database.dump` (`pg_dump --format=custom`) and `files.tar` (attachments). It is not encrypted. Its `formatVersion` starts at 1, and every later release must restore every earlier format.
- A restore replaces the whole installation. It loads the dump into a new, empty database, migrates that database, and then renames it over the live one. The attachment folder is swapped the same way. Until both swaps are done, any failure or crash returns to the old data.
- The api restarts after a successful restore.
- The statements this needs (`CREATE`, `ALTER` and `DROP DATABASE`, `pg_terminate_backend`, and reads of `pg_database`, `pg_stat_activity` and `schema_migrations`) are written as raw SQL in `internal/backup`. sqlc cannot express them.

## Why

- `pg_restore --clean --if-exists` drops only the objects named in the dump. Restoring an older backup over a newer schema leaves the newer tables behind, and the migrations that create them then fail.
- Renaming the `public` schema aside does not work either: the extensions live in it and would move with it.
- A second database gives a truly empty target and keeps the old data untouched until the new data is complete.
- Restarting is simpler than reloading every cache and secret held in memory.

## Consequences

- The database role needs `CREATEDB` and access to the `postgres` maintenance database. The bundled compose file's role has both. Without them a restore is refused before anything changes.
- A restore needs disk space for a second copy of the database and attachments, plus the safety backup.
- A successful restore drops the old database and attachment folder. This is an exception to ADR-0010; the safety backup taken first is the way back.
- Restoring runs the SQL in the dump with the database role's rights, which are superuser rights in the bundled stack. Uploading a backup is as powerful as administering the server, so it is admin only and the user docs say to restore only backups you made.
- The api relies on a restart policy (`restart: unless-stopped`) to come back after a restore.
