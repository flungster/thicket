<div align="center">

<img src="apps/web/public/favicon.svg" alt="Thicket icon" width="96" height="96">

# Thicket

**Your own private place for notes, documents and lists, running on a computer
in your home.**

</div>

Thicket is an app you use in your web browser. Write notes and documents,
arrange them into folders-within-folders of pages, and keep lists such as
recipes, home repairs or a book collection in tables you can sort and filter.
You run it yourself, so what you write stays on your own hardware. There is no
subscription and no company account.

![A page in Thicket, with a checklist, a table and links to other pages](docs/screenshots/editor.png)

## Is it for you?

Thicket suits you if you:

- want your notes at home rather than on someone else's servers;
- have, or would like to set up, a small always-on computer;
- are comfortable copying a few commands into a terminal. You do not need to
  be a programmer.

It is made for one person, a household or a small group on a **home or office
network**. It is not yet safe to put it on the public internet.

## What you can do

**Write**

- Type and format as you would in a word processor: headings, lists,
  checklists, tables, quotes, highlighted notes, collapsible sections and code.
- Type `/` to add something to a page, or right-click to change it.
- Paste or drag in pictures and files.
- Your work saves as you type.

**Organize**

- Group pages into **spaces** (say, one for the house and one for a hobby) and
  nest pages inside pages.
- Link one page to another by typing `[[`. Each page also shows which pages
  link to it, and renaming a page does not break the links.
- Add tags, mark favorites and get back to recent pages.
- Search everything, or press `Ctrl+K` (`Cmd+K` on a Mac) to jump to a page.

**Keep track of things in collections**

A collection is a group of pages shown as a table. Each row is a full page, and
you choose the columns: text, numbers, dates, checkboxes, choice lists, links
and more. Filter, sort and group the rows, save different views, show a view
inside another page, and import or export spreadsheets as CSV files.

![A collection of house projects with status, room, date and cost columns](docs/screenshots/collection.png)

**Share with the people around you**

- Give each person their own account.
- Decide for each space who can see it and who can edit it.
- Publish a page as a read-only link for someone without an account, with an
  optional password and end date. They must be able to reach your server, so
  this works for people on your network.

**Not lose anything**

- Look through a page's earlier versions and restore one.
- Deleted pages go to the trash, for 30 days unless you change it.
- The whole system is backed up every night, and you can restore a backup from
  the settings screen.

**Bring things in and take them out**

- Import a folder of Markdown files or an Obsidian vault.
- Export a page, a space or everything as plain Markdown files, or as a web
  page. PDF export is an optional extra.

It has light and dark themes and works in the browser on phones and tablets.

## What you need

| | |
|---|---|
| **A computer** | A mini PC, home server, NAS, Raspberry Pi 4 or newer, or an old laptop. Intel, AMD and 64-bit ARM all work. |
| **Software** | [Docker](https://docs.docker.com/get-started/get-docker/) with Docker Compose. Docker runs the app in self-contained packages, so there is nothing else to install. |
| **Memory** | 1 GB free is plenty. |
| **Disk** | 2 GB free to start, plus room for your files and backups. |
| **Internet** | Needed to download and update. Day to day, Thicket works without it. |
| **To use it** | A current version of Chrome, Firefox, Safari or Edge. |

## Install

These commands are for Linux or macOS.

**1.** Make a folder for Thicket:

```sh
mkdir thicket
cd thicket
```

**2.** In that folder, create a file called `compose.yaml` with this inside. It
describes the three parts of Thicket: the database, the app and the web server.

```yaml
services:
  thicket-db:
    image: postgres:18-alpine
    environment:
      POSTGRES_USER: thicket
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?set a password}
      POSTGRES_DB: thicket
    volumes:
      - ./data/postgres:/var/lib/postgresql   # your pages, accounts and settings
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U thicket"]
      interval: 5s
    restart: unless-stopped

  thicket-api:
    image: ghcr.io/flungster/thicket-api:1
    environment:
      DATABASE_URL: postgres://thicket:${POSTGRES_PASSWORD}@thicket-db:5432/thicket?sslmode=disable
      PUID: 1000      # user and group that own your files
      PGID: 1000
      TZ: Etc/UTC     # your time zone, such as America/New_York
    volumes:
      - ./data/thicket:/data                  # attachments, backups and exports
    depends_on:
      thicket-db:
        condition: service_healthy
    stop_grace_period: 45s
    restart: unless-stopped

  thicket-web:
    image: ghcr.io/flungster/thicket-web:1
    ports:
      - "8080:80"     # change 8080 if something else already uses it
    depends_on:
      - thicket-api
    restart: unless-stopped
```

Keep the three names (`thicket-db`, `thicket-api`, `thicket-web`) as they are,
because the parts use them to find each other.

**3.** Set your database password. Create a second file in the same folder,
called `.env`, with this one line, using your own password:

```sh
POSTGRES_PASSWORD=ChooseALongPassword
```

Use **letters and numbers only**, because symbols can stop Thicket from starting.
Choose it before the first start: changing this line later does not change the
password inside the database, and Thicket will no longer connect.

**4.** Start it:

```sh
docker compose up -d
```

**5.** Open <http://localhost:8080> in your browser. From another device, use
the computer's address instead, such as `http://192.168.1.20:8080`.

**6.** Follow the setup screen to name your workspace and create your account.
**Do this straight away:** until you do, anyone on your network could claim it.

If you would rather not type the file, download
[the full version](deploy/compose.yaml), which also includes the optional PDF
export.

## Stopping, starting and updating

Run these in your `thicket` folder.

| To | Run |
|---|---|
| Shut Thicket down | `docker compose down` |
| Start it again | `docker compose up -d` |
| Restart it | `docker compose restart` |
| See whether it is running | `docker compose ps` |
| See what it is doing, if something is wrong | `docker compose logs` |
| Update to the latest 1.x version | `docker compose pull`, then `docker compose up -d` |

Shutting down does not delete anything. Thicket also starts by itself after the
computer reboots, unless you shut it down first. Before an update changes your
database, Thicket backs it up.

## What to keep safe

Everything that makes your Thicket yours is in the `thicket` folder:

| Keep | What it holds |
|---|---|
| `data/postgres/` | The database: pages, earlier versions, collections, accounts and settings |
| `data/thicket/` | Pictures and files you attached, backups and exports |
| `.env` | Your database password |
| `compose.yaml` | How Thicket is set up, including any changes you made |

The program itself is not worth saving, as Docker downloads it again.

### Moving to another computer

This copies the folder as it is, without using the app's backup feature.

**On the old computer**, from inside the `thicket` folder, shut down first (a
copy of a running database can be unusable), then pack up the folder:

```sh
docker compose down
cd ..
sudo tar -czpf thicket-copy.tar.gz --numeric-owner thicket
```

**On the new computer**, install Docker, copy `thicket-copy.tar.gz` across,
then:

```sh
sudo tar -xzpf thicket-copy.tar.gz --numeric-owner
cd thicket
docker compose up -d
```

`sudo` is needed because some of the files belong to the database, not to you.
The packed file contains your notes and password unencrypted, so look after it.

Copying the folder works between computers with the same kind of processor. To
move between Intel/AMD and ARM (say, from a PC to a Raspberry Pi), use the
app's [backup and restore](docs/user/moving.md) instead.

## Backups

Thicket also makes its own backup every night, from the start. Those sit on the
same disk as your notes, so now and then download one from
**Settings → Backups** and keep it somewhere else. They are not encrypted.

## Good to know

- **Your data.** Pages are written as Markdown, a plain text format that many
  apps can read. They are kept in a database, and you can export them as
  ordinary files whenever you like.
- **Privacy.** There is no tracking. Once a day Thicket asks GitHub whether
  there is a newer version; you can turn that off.
- **No built-in AI features, for now.** Many online services add AI search,
  chatbots or assistants that do work for you. Thicket does not currently offer
  any of these.
- **Not included (yet).** There is no phone app, no signing in with Google or
  similar, no "forgot password" email (an administrator resets passwords), and
  two people cannot type in the same page at once.

## More help

- [User guide](docs/user/): backups, moving to a new computer, upgrading,
  secure (HTTPS) access, importing and common questions.
- [Roadmap](docs/roadmap.md): what may come next.
- [Report a problem](https://github.com/flungster/thicket/issues) or, for
  security issues, see the [security policy](SECURITY.md).

## Open source, written by AI

Thicket is free and open source under the [MIT license](LICENSE): use it, change
it and share it. It comes with no warranty.

All of its code was written by AI, using a mix of models and coding tools.
Much of it came from models running on a home computer rather than in the
cloud. A person decides what gets built and the models work from written plans.
We try to have code reviewed by a different model from the one that wrote it.
[How that works](docs/ai-workflow.md).

Like any software, it can have bugs, so keep backups of anything that matters.
AI built this app, but the app does not currently offer AI features of its own.

Want to change the code? See [CONTRIBUTING.md](CONTRIBUTING.md).
