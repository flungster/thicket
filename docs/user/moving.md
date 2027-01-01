# Moving to a new host

Two ways to move a Thicket installation, in order of preference.

## Option A: copy `./data`

Everything Thicket knows lives in two directories. Copy them and the new host
is the old host.

1. On the old host, take a backup first (**Settings → Backups → Back up
   now**) and download it off-box. Then stop the stack:

   ```sh
   docker compose down
   ```

2. Copy the whole project directory (compose file plus `./data`) to the new
   host, preserving ownership if you set `PUID`/`PGID` to non-default values:

   ```sh
   rsync -aH thicket/ newhost:/opt/thicket/
   ```

3. On the new host, install Docker + Compose, then start:

   ```sh
   cd /opt/thicket
   docker compose up -d
   ```

   The `.env` file must come across too (`rsync` above copies it).
   `POSTGRES_PASSWORD` must be the **same** one the old host used: the
   Postgres data directory has it baked in, and the API reads it from
   `DATABASE_URL`. Setting a different one makes the api fail to connect.

4. Open the web UI and sign in. If the address changed, update
   `THICKET_BASE_URL` (and your reverse proxy) so share and invite links
   stay correct.

Downtime is however long the copy takes. This option keeps UUIDs, sessions
(invalidated by a restart anyway) and all settings exactly.

## Option B: install fresh, then restore a backup

Use this when the old host stays up while you build the new one, or when the
new host has a different architecture and you would rather let Postgres
rebuild its cluster.

1. On the old host, take a backup and download it.
2. On the new host, follow [install.md](install.md) with a (possibly new)
   `POSTGRES_PASSWORD`, and finish setup.
3. On the new host, **Settings → Backups → Upload** the downloaded ZIP, then
   **Restore** it (type `RESTORE` to confirm). Or use the CLI route from
   [backups.md](backups.md#restore).

The restore replaces everything, including the workspace name and users from
the backup — the account you created in step 2 is overwritten. Database
credentials stay the new host's: the restore builds the database under the
role from `DATABASE_URL`, so the old host's password is irrelevant here.

After either option: verify a page opens, a search returns results, an
attachment loads, and **System → Status** is all green; then take a fresh
backup on the new host and delete the old one's data when you are satisfied.
