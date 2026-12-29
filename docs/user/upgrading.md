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
against the migrated database. To roll back:

```sh
# Pin the previous tag in docker-compose.yml (for example :0.5), then:
docker compose pull
docker compose up -d
```

Do this when the new version misbehaves and you want the old one back now.
If the new version already wrote data the old one cannot read (rare within a
major version), restore the pre-upgrade backup instead:
**Settings → Backups** lists it (kind `PRE_UPGRADE`), or use the CLI route
from [backups.md](backups.md#restore). A restore brings back the exact state
from before the upgrade, minus anything written after it.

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
