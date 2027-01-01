# Thicket user guide

Thicket is a self-hosted notes and documents app. Everything is stored as
Markdown files in a Postgres database on hardware you own. It does not
currently offer AI features such as AI search, a chatbot or built-in agents.

| Guide                                  | Contents                                                                |
| -------------------------------------- | ----------------------------------------------------------------------- |
| [Installation](install.md)             | Docker Compose quick start, setup wizard, optional PDF export           |
| [Reverse proxy](reverse-proxy.md)      | Putting Thicket behind Traefik, Caddy or Nginx Proxy Manager with HTTPS |
| [Backups and restore](backups.md)      | Scheduled backups, the Backups page, restoring from the UI or the CLI   |
| [Moving to a new host](moving.md)      | Copying `./data`, or reinstall and restore                              |
| [Upgrading and rollback](upgrading.md) | Pulling new images, rolling back, Postgres major upgrades               |
| [Migrating from Obsidian](obsidian.md) | Importing an Obsidian vault or a folder of Markdown files               |
| [Settings reference](settings.md)      | Every setting, what it does and where it lives                          |
| [FAQ](faq.md)                          | Short answers to common questions                                       |

Deployment templates for Unraid and Portainer live in `deploy/` and are
marked untested.
