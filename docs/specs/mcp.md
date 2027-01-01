# Spec — MCP server and access tokens (v1.3)

_Status: v1.0 · 2027-01-01. Agreed with the owner in a grilling session (`questions.md` Q-052). Terms: `GLOSSARY.md` ("Connected tools"). Why tokens and not OAuth: ADR-0016._

## 1. Summary

Thicket serves the Model Context Protocol at `/mcp` so that connected tools (Claude Code, OpenCode and the like, on the same network) can read and write pages for a user. A tool signs in with an access token the user creates. This is not an AI feature: Thicket calls no model.

Out of scope: OAuth; cloud assistants that need Thicket on the internet; tokens for the REST API; delete, move, duplicate, publish and admin tools; creating collections or changing columns or views; attachments; MCP resources, prompts, sampling and elicitation; an activity log of reads.

## 2. Data

Migrations are additive (`database.md` §13).

- `ref_token_access`: `READ` — Read only · `READ_WRITE` — Read and write.
- `access_tokens`: STD, `user_id` → users, `name text` (1–100), `token_hash bytea`, `access_key` → ref_token_access, `expires_at timestamptz`, `last_used_at timestamptz NULL`. Live-unique `(token_hash)` and `(user_id, lower(name))`.
- `access_token_spaces`: STD, `token_id` → access_tokens, `space_id` → spaces. Live-unique `(token_id, space_id)`.
- `page_revisions.via_token_name text NULL`: the token's name when a connected tool wrote the revision. A copy, not a foreign key, so history keeps it after the token is gone. Stays nullable.
- Setting `mcp.enabled` (bool, default `true`, admin).

## 3. Access tokens

- The secret is `thk_` followed by 32 random bytes, base64url. It is returned once, at creation. Only `sha256(secret)` is stored. Never log the secret or the `Authorization` header.
- `expiresInDays` is 30, 90 or 365. There is no "never" and no extending: create a new token.
- At most 50 live tokens per user.
- An expired token stays listed, marked expired, until revoked.
- Revoking soft-deletes the token and its space rows.

### 3.1 Which spaces a token can use

- **Selectable** by a user: live spaces where they are a member (any role), plus live spaces with visibility `MEMBERS` or `PUBLIC`. Being an admin adds nothing. So another person's personal space can be picked only if its owner has shared it.
- A token lists 1 or more spaces, all selectable at creation. There is no "all spaces".
- **Effective spaces** are worked out on every request: the token's live space rows ∩ the user's selectable spaces at that moment. Losing membership takes the space away at once.

### 3.2 What a token may do

- A tool acts as the user **with the role forced to `MEMBER`**, whatever the account's role. Pass that user to every service call, so `authz` never applies the admin override.
- Every tool checks that the target's space is an effective space before anything else. A page, collection or space outside them is "not found", with the same message as one that does not exist.
- Writing needs `READ_WRITE` and `OWNER` or `EDITOR` in that space.

### 3.3 What ends tokens

Revoke (soft delete) every token of a user when the account is disabled, when an admin resets its password, and on the CLI password reset. A backup restore revokes every token of everyone, beside the session revocation (`api.md` §2.11 step 5). Re-enabling an account brings no token back. Changing one's own password revokes none. Do the revocation in the same transaction as the change where the code allows it; a failure must never leave an enabled account with tokens that should be gone.

### 3.4 REST endpoints (session cookie, as all of `/api/v1`)

| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/me/access-tokens` | `[auth]` → `{ items: AccessToken[] }`, newest first |
| POST | `/api/v1/me/access-tokens` | `[auth]` `{ name, access, expiresInDays, spaceIds }` → 201 `{ token: AccessToken, secret }`. Name in use → 409 `CONFLICT`; 51st token → 409; a space that is not selectable → 400 `details.fields.spaceIds`. |
| DELETE | `/api/v1/me/access-tokens/{tokenId}` | `[auth]` own token → 204; anyone else's → 404 |
| GET | `/api/v1/me/access-tokens/spaces` | `[auth]` → `{ items: [{ id, name, icon, canWrite }] }`: the selectable spaces |
| GET | `/api/v1/access-tokens?cursor=` | `[admin]` → paginated, every user's tokens, each with `user: { id, username, displayName }` |
| DELETE | `/api/v1/access-tokens/{tokenId}` | `[admin]` → 204 |

```jsonc
// AccessToken. Never carries the secret or its hash.
{ "id": "…", "name": "Laptop", "access": "READ", "spaces": [{ "id": "…", "name": "Home" }],
  "createdAt": "…", "expiresAt": "…", "lastUsedAt": "…" }
```

`spaces` in an admin's list shows the names of the token's spaces only to the extent needed to judge it: id and name.

## 4. The MCP endpoint

### 4.1 Transport

- Path `/mcp`, Streamable HTTP, using `github.com/modelcontextprotocol/go-sdk` v1.7.0 or later (approved, standards §4.2, with its transitive dependencies). Check signatures with `go doc` rather than from memory.
- **Stateless** mode with JSON responses: no sessions kept in memory, `GET` and `DELETE` answer 405.
- Caddy (`apps/web/Caddyfile`, add `/mcp` to `@backend`) and the Vite dev proxy forward it. Keep the SDK's localhost protection on.
- Request body cap 2 MiB. A page written by a tool obeys the same 1 MiB page limit as the REST API.

### 4.2 Checks, in this order

1. A restore is running → 503. Setup not done → 503.
2. `mcp.enabled` is false → 404.
3. An `Origin` header is present and its host differs from the request's host → 403. Applies to every method.
4. `Authorization: Bearer <secret>` only. Cookies are ignored, and a token in the query string is not accepted. Missing, unknown, revoked or expired token, or disabled user → 401 with `WWW-Authenticate: Bearer`, the same body for all.
5. Rate limits (in memory, as `api.md` §1.5): 10 failed sign-ins per minute per IP, then 429; 120 requests per minute per token. 429 carries `Retry-After`.
6. Set `last_used_at`, at most once per 5 minutes.

The REST API does not accept access tokens.

### 4.3 Tools

`tools/list` for a `READ` token omits the write tools, and calling one anyway is an error. Failures are tool errors (`isError`) with a short plain message; internal errors say only that something went wrong and are logged with the request id. Log tool name, token id and user id at `info`; never arguments or page content.

Reading through MCP does not record page views or presence.

| Tool | Input | Returns |
|---|---|---|
| `list_spaces` | — | effective spaces: `id`, `name`, `canWrite` |
| `search` | `query`, `spaceId?`, `tag?`, `limit?` (default 20, max 50) | id, title, spaceId, snippet; effective spaces only, filtered in the query, not after it |
| `list_pages` | `spaceId`, `parentId?` | direct children: id, title, `isCollection`, `hasChildren` |
| `get_page` | `pageId` | id, spaceId, parentId, title, `markdown` (front-matter and body, as `GET /pages/{id}/raw`), `version`, `isCollection`, `published` |
| `get_collection` | `collectionId` | properties (key, name, type, options) and views (name, definition) |
| `query_rows` | `collectionId`, `filter?`, `sort?`, `limit?` (default 50, max 100), `cursor?` | rows (id, title, property values, `version`) and `nextCursor`. `filter` and `sort` as `collections.md` §3; compiled by the existing view compiler |
| `create_page` ✎ | `spaceId`, `parentId?`, `title`, `markdown?` | as `get_page`. Appended last |
| `update_page` ✎ | `pageId`, `version`, `title?`, `markdown?` | as `get_page`. At least one of `title`, `markdown`. `markdown` replaces the whole file, front-matter included; the icon is unchanged |
| `create_row` ✎ | `collectionId`, `title`, `properties?` | the row |
| `set_properties` ✎ | `pageId`, `version`, `set?`, `unset?` | as `get_page`. As `PATCH /pages/{id}/properties` |

Tool descriptions must say what each does, that `update_page` replaces the whole file, and that `version` comes from the latest read. Writes go through the existing `page` and `collection` services, so links, tags, search and rename propagation behave as usual.

### 4.4 Refusals for writes

Checked after §3.2. Each is a tool error that says why.

1. **Stale version:** `version` differs from the page's → tell the tool to read again.
2. **Someone is typing:** presence shows any user, the token's own included, on the page with `editing: true` → try later.
3. **Published:** the page, or any ancestor, has a live share (expired ones count). For `create_page` and `create_row`, the same for the parent and its ancestors. Reading stays allowed.
4. **Published link text:** a title change, when a published page (as in 3) links to this page, because rename propagation would change what readers see.

## 5. History

For a write made by a tool (`via` = token name), in the same transaction:

1. If the newest live revision does not match the page's current title, front-matter and content (or there is none), first insert a revision of the current state: author `pages.updated_by`, `created_at` = `pages.updated_at`, `via_token_name` NULL.
2. Insert a new revision for the tool's write with `via_token_name` set. It never coalesces.

For `create_page` and `create_row`, record one revision of the new page with `via_token_name` set.

A write by a person coalesces only into a revision whose `via_token_name` is NULL (`database.md` §5.1). Revision responses gain `via?: string`, and the history drawer shows "Ann · via Laptop".

## 6. Web

- `/settings/access-tokens`, every signed-in user, titled "Access tokens". Lists the user's tokens (name, access, spaces, created, expires, last used) with Revoke (confirm first).
- "New token": name, access (**Read only** selected), expiry (30, **90**, 365 days), spaces as checkboxes, none ticked.
- After creating, show the secret once with a copy button and the server address (`<origin>/mcp`), with setup snippets for Claude Code and OpenCode. Closing discards it.
- On the page, when the origin is `http:`: "This server does not use HTTPS, so your token crosses the network unencrypted."
- When MCP is off: "An admin has turned off connected tools." Tokens can still be listed and revoked.
- Admins also see "Everyone's tokens" below, with revoke.
- `/settings/general` (admin): a switch, "Allow connected tools (MCP)".

Use the words **connected tool** and **access token**. Not "agent" or "harness".

## 7. Tests that must exist

Integration, real Postgres, through HTTP with the SDK's client where it is an MCP behaviour:

- an admin's token cannot reach a private space the admin is not a member of, even if listed;
- a token cannot reach an unlisted space by any tool, by id, search or parent id;
- losing membership removes access on the next request;
- expired, revoked, disabled-user, password-reset and restored tokens get 401;
- a `READ` token cannot write; a `VIEWER` cannot write with a `READ_WRITE` token;
- each refusal in §4.4, including a create under a published page;
- a tool edit on a page with no revision keeps the original restorable, and a person's save right after does not overwrite the tool's revision;
- a foreign `Origin`, a cookie without a token, and `mcp.enabled` false are refused;
- the secret appears in no log line and no response after creation.
