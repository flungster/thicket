# Upgrading and rollback

## Upgrading

Migrations run automatically when the API starts, and they are additive:
new tables and columns, never drops or retypes. That makes an upgrade two
commands:

```sh
cd /path/to/thicket
docker compose pull
docker compose up -d
```

Before migrating, the API takes a **pre-upgrade** backup automatically (even
with scheduled backups disabled). If that backup fails, the API refuses to
start and migrates nothing — fix the cause (usually disk space, see
**System → Status → freeSpace**) and try again.

After the restart, check:

1. **System → Status**: version and schema version match the new release;
   all health checks green.
2. Open a page, run a search, open a collection — the three things that touch
   the most code.

## Rollback within a major version

Because migrations are additive, the previous image usually still runs
against the migrated database. The images come from `THICKET_VERSION` in your
`.env`, so pin the old version there first:

```sh
# In .env, set THICKET_VERSION to the previous tag (for example 1.0), then:
docker compose pull
docker compose up -d
```

Do this when the new version misbehaves and you want the old one back now.
If the new version already wrote data the old one cannot read (rare within a
major version), restore the pre-upgrade backup — but only **after** you have
pinned and started that old image. Restoring it while the new version is
running does not roll back: its migrations stay applied, and that backup's
schema is older than the new version expects. Once the old image runs, use
**Settings → Backups** (kind `PRE_UPGRADE`) or the CLI route from
[backups.md](backups.md#restore). A restore brings back the exact state from
before the upgrade, minus anything written after it.

### Returning to 0.x

Images on the 0.x line have no restore feature (UI or CLI), so restore the
pre-upgrade backup by hand. `files.tar` in that backup holds only the contents
of `data/thicket/files/`. Replace that one folder, never the whole data
directory: `data/thicket/backups/` holds your backups.

These commands are for `deploy/compose.yaml`. Run them in the folder that holds
it, one block at a time. If one fails, stop and see
[If a step fails](#if-a-step-fails). They keep the current database
and attachments under new names, so you need free space for a second copy of
both.

1. In `.env`, set `THICKET_VERSION` to the 0.x tag you came from (for example
   `0.5`). Do not start it yet:

   ```sh
   docker compose pull
   docker compose stop thicket-api
   docker compose run --rm thicket-api ls /data/backups
   ```

2. Unpack the backup, using its name from the list. You want the
   `-pre-upgrade.zip` taken when you last upgraded away from 0.x (the date and
   time in the name are UTC). Newer ones come from later upgrades and hold
   newer data. If that upgrade failed and kept restarting, it left several in a
   row: use the oldest of those. The container runs as `PUID`/`PGID`, so the
   files get the right owner:

   ```sh
   BACKUP=thicket-backup-20261229-030000-pre-upgrade.zip
   docker compose run --rm -e BACKUP="$BACKUP" thicket-api sh -ec '
     umask 027
     mkdir -p /data/rollback/files
     unzip -o "/data/backups/$BACKUP" database.dump files.tar -d /data/rollback
     tar -xf /data/rollback/files.tar -C /data/rollback/files'
   ```

3. Set the current database aside, create an empty one and load the dump into
   it:

   ```sh
   docker compose exec -T thicket-db psql -U thicket -d postgres -v ON_ERROR_STOP=1 \
     -c 'ALTER DATABASE thicket RENAME TO thicket_before_rollback' \
     -c 'CREATE DATABASE thicket' &&
   docker compose run --rm -T thicket-api cat /data/rollback/database.dump |
     docker compose exec -T thicket-db pg_restore -U thicket -d thicket --no-owner --exit-on-error
   ```

4. Set the current attachments aside and put the old ones in place:

   ```sh
   docker compose run --rm thicket-api sh -ec '
     cd /data
     mv -T files files.before-rollback
     mv -T rollback/files files
     rm -r rollback'
   ```

5. Start the old version:

   ```sh
   docker compose up -d
   ```

Open a few pages and an attachment. Once you are sure you no longer need the
newer data, delete the copies:

```sh
docker compose exec -T thicket-db psql -U thicket -d postgres -c 'DROP DATABASE thicket_before_rollback'
docker compose run --rm thicket-api rm -r /data/files.before-rollback
```

#### If a step fails

Do not drop or delete any copy to get past an error: it may be the only one
that holds your newer data. Rename it instead, using a name that is not taken.
Start the old version (step 5) only after steps 3 and 4 have both succeeded.

- **Step 2 cannot open the backup:** check the name in `BACKUP` and run the
  step again.
- **Step 3, `thicket_before_rollback` already exists:** it is left over from an
  earlier rollback or attempt. Nothing was changed. Rename it, then run step 3
  again:

  ```sh
  docker compose exec -T thicket-db psql -U thicket -d postgres \
    -c 'ALTER DATABASE thicket_before_rollback RENAME TO thicket_before_rollback_1'
  ```

- **Step 3, `pg_restore` reports an error:** `thicket` is only partly loaded,
  and your newer data is in `thicket_before_rollback`. Fix the cause (often
  disk space), then load into another empty database:

  ```sh
  docker compose exec -T thicket-db psql -U thicket -d postgres -v ON_ERROR_STOP=1 \
    -c 'ALTER DATABASE thicket RENAME TO thicket_failed_load' \
    -c 'CREATE DATABASE thicket' &&
  docker compose run --rm -T thicket-api cat /data/rollback/database.dump |
    docker compose exec -T thicket-db pg_restore -U thicket -d thicket --no-owner --exit-on-error
  ```

- **Step 4, `Directory not empty`:** `files.before-rollback` is left over from
  an earlier rollback. Rename it, then run step 4 again:

  ```sh
  docker compose run --rm thicket-api mv -T /data/files.before-rollback /data/files.before-rollback-1
  ```

Copies you renamed stay until you delete them.

### Across a major version

Do **not** roll back across a major version boundary without restoring: the
release notes say when a version is not backward-compatible.

## Postgres major upgrade

The stack pins Postgres 18 (`postgres:18-alpine`). A future major of Postgres
needs a manual move because the data directory format changes. When a new
major is announced:

1. Upgrade Thicket to the latest release first, so the schema is current.
2. Take a backup and download it off-box.
3. On the new host (or after moving `./data/postgres` aside), start the stack
   with the new Postgres major image and a **fresh** data directory:

   ```yaml
   thicket-db:
     image: postgres:19-alpine # whatever the release notes name
   ```

4. Upload the backup and restore it (UI or CLI, see
   [backups.md](backups.md#restore)). The restore rebuilds the database and
   migrates it under the new server.
5. Verify, then take a fresh backup and retire the old data directory.

This is a documented manual step on purpose; release notes announce when one
is due. Until then, `postgres:18-alpine` and the pinned API images move
together and need no action beyond `docker compose pull`.
