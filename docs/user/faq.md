# FAQ

**Does Thicket have AI features? Not currently.**
There is no AI-powered search, chatbot or built-in agent that does work for you.
A way for AI tools that you run yourself to connect to Thicket (an MCP server)
is planned but not built. The update check contacts GitHub once a day and
nothing else leaves your server.

**Where is my data?**
Two folders on the host: `./data/postgres` (the database) and
`./data/thicket` (attachments, backups, exports). Pages are stored as
Markdown text with a small metadata block; export any page or space as
Markdown at any time.

**Do I need to understand Docker to run it?**
You need enough to run `docker compose up -d` and read a log. The compose
file is three services and one required variable.

**How do users join?**
By default an admin creates an invite link (**Settings → Users**).
An admin can switch to open signup or disable it. There is one admin account
created by the setup wizard; others are members unless promoted.

**Can I share a page with someone who has no account?**
Yes: publish it. The page gets a public link, optionally with a password and
an expiry. Readers see a clean, server-rendered page — no Thicket account
needed.

**What happens to deleted pages?**
They go to the trash and are purged after the retention period (30 days by
default; see [settings.md](settings.md)). Publishing and shares stop working
as soon as a page is trashed.

**Can I use Thicket offline / on a LAN with no internet?**
Yes. Turn off the update check in **Settings → System** (or set
`THICKET_UPDATE_CHECK=false`) and the instance makes no outbound calls at
all.

**Does it work on a phone?**
The web app adapts to small screens: the sidebar collapses into a drawer and
the top-bar actions into a menu. There is no native app.

**Can several people edit the same page at once?**
They can edit; Thicket shows when someone else is viewing a page and warns
about conflicting saves. There is no real-time collaborative editing (no
cursors, no merging keystrokes).

**How do I back up?**
See [backups.md](backups.md). Short version: scheduled daily backups with
one-click restore, plus download the ZIPs somewhere off-box.

**How do I move servers or upgrade?**
See [moving.md](moving.md) and [upgrading.md](upgrading.md). Short version:
copy `./data`, or restore a backup; upgrades are `docker compose pull &&
docker compose up -d`.

**What if I lose my admin password?**
There is no email reset in this version. An admin resets it from the user
list; if no admin remains, an operator runs `thicket-api user
reset-password <email|username>` in the api container.

**Which browsers are supported?**
Current Chrome, Firefox, Safari and Edge. The app needs JavaScript; there is
no usable no-JS mode.

**How much hardware do I need?**
Modest: the whole stack idles around 30 MB of RAM for the app containers
plus Postgres. A Raspberry Pi 4-class machine handles a personal or small
team installation; 100k pages stay fast on ordinary hardware.
