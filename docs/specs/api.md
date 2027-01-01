# Spec — HTTP API

_Status: v1.0 · 2026-12-20. The OpenAPI file `packages/api-schema/openapi.yaml` is written from this spec (task by task) and is then the machine-readable source for code generation._

## 1. Conventions

### 1.1 Basics
- Base path `/api/v1`. JSON in and out (`application/json; charset=utf-8`), except where noted (Markdown, files, CSV).
- Field names **camelCase**. IDs are UUID strings. Times are RFC 3339 UTC strings (`2027-01-15T09:30:00Z`).
- Reference values are the uppercase keys (`"role": "EDITOR"`).
- Omitted optional fields are left out of responses rather than sent as `null`, except where `null` carries meaning (documented per field).
- Code generation: **oapi-codegen** generates Go types plus a **strict server interface** for chi (`apps/api/internal/openapi/gen.go`). **openapi-typescript** + **openapi-fetch** generate the web client (`apps/web/src/api/schema.d.ts`). Handlers implement the generated interface; they never hand-parse JSON.

### 1.2 Errors {#errors}
Every non-2xx response:
```json
{ "error": { "code": "VERSION_CONFLICT", "message": "The page was changed by someone else.", "details": { "currentVersion": 7 } } }
```
| HTTP | `code` | When |
|---|---|---|
| 400 | `VALIDATION_FAILED` | Body/query invalid. `details.fields`: `{ "<field>": "<reason>" }` |
| 401 | `UNAUTHENTICATED` | No or invalid session |
| 403 | `FORBIDDEN` | Authenticated but not allowed |
| 404 | `NOT_FOUND` | Missing, soft-deleted, or not visible to the caller (never reveal existence) |
| 409 | `VERSION_CONFLICT` | `If-Match` version is stale. `details.currentVersion` |
| 409 | `CONFLICT` | Uniqueness clash (slug, username, email). `details.field` |
| 409 | `SETUP_COMPLETE` | Setup called after an admin exists |
| 413 | `PAYLOAD_TOO_LARGE` | Upload over the limit, or any other request body over 1 MiB |
| 415 | `UNSUPPORTED_MEDIA_TYPE` | Disallowed upload type |
| 428 | `PRECONDITION_REQUIRED` | `If-Match` missing on a versioned write |
| 429 | `RATE_LIMITED` | `Retry-After` header set |
| 503 | `SETUP_REQUIRED` | Any authenticated endpoint before setup is done |
| 503 | `MAINTENANCE` | A restore is running (§2.11) |
| 500 | `INTERNAL` | Unexpected; message is generic, details logged with `request_id` |

Error codes are transient protocol values and are **not** reference tables. They are Go constants in `internal/httpx/error.go`.

### 1.3 Pagination {#pagination}
List endpoints take `?limit=` (default 50, max 200) and `?cursor=` (opaque base64url string). They return:
```json
{ "items": [ ... ], "nextCursor": "eyJ...", "total": 123 }
```
`nextCursor` is absent on the last page. `total` is included only where noted (it is expensive). Cursors encode the sort key plus `id` (keyset pagination). Never use `OFFSET`.

### 1.4 Versioned writes
Resources with a `version` (pages, collection schemas, collection views) return `ETag: "<version>"` on GET. Writes require `If-Match: "<version>"`. Missing → 428; stale → 409 `VERSION_CONFLICT`. A successful write returns the new representation and new `ETag`.

### 1.5 Authentication and CSRF
- Session cookie `thicket_session`: 32 random bytes, base64url; `HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the request is HTTPS (direct or via `X-Forwarded-Proto` from a trusted proxy). The DB stores only `sha256(token)`.
- Session lifetime: `auth.session_days` (default 30), sliding. `last_seen_at` is updated at most once per 5 minutes.
- Logging in or signing up revokes the session named by the request's cookie, if any. A role change applies from the next request and signs nobody out.
- CSRF: Go's `http.CrossOriginProtection` middleware on all non-GET/HEAD/OPTIONS requests. No CSRF tokens.
- Rate limits (`golang.org/x/time/rate`, in-memory): login, signup and password change 5/min per IP and 10/hour per account identifier; share-password unlock 5/min per IP per share.
- Passwords: argon2id, `m=19456 KiB, t=2, p=1`, 16-byte salt, 32-byte key, stored as a PHC string. Minimum length 10, maximum 256. No other composition rules.

### 1.6 Authorization (summary; implemented in `internal/authz`)
| Actor | Can |
|---|---|
| `ADMIN` user | Everything, in every space |
| Space `OWNER` | Read/write pages, manage members and visibility, publish and unpublish pages |
| Space `EDITOR` | Read/write pages, publish and unpublish pages |
| Space `VIEWER` | Read |
| Any signed-in user | Read spaces with visibility `MEMBERS` or `PUBLIC` |
| Anonymous with share token | Read the published page and its subpages via `/share/*` HTML routes only |

The space creator automatically becomes `OWNER`. Every handler calls `authz` before touching data, and inaccessible resources return 404, not 403, unless the caller can see the resource but not change it.

### 1.7 Common objects
```jsonc
// User
{ "id": "…", "email": "a@b.c", "username": "ann", "displayName": "Ann", "role": "ADMIN",
  "disabled": false, "createdAt": "…", "lastLoginAt": "…" }
// Space
{ "id": "…", "slug": "homelab", "name": "Homelab", "description": "…", "icon": "🏠",
  "visibility": "PRIVATE", "myRole": "OWNER", "createdAt": "…", "updatedAt": "…" }
// PageSummary (tree, lists, search)
{ "id": "…", "spaceId": "…", "parentId": null, "title": "VLAN plan", "icon": "📄",
  "position": "a0", "hasChildren": true, "isCollection": false, "updatedAt": "…" }
// Page (full)
{ ...PageSummary, "frontmatterRaw": "tags: [net]\n", "properties": { "tags": ["net"] },
  "contentMd": "# …", "version": 7, "createdBy": "…", "updatedBy": "…", "createdAt": "…",
  "breadcrumbs": [ { "id": "…", "title": "…", "icon": "…", "isCollection": false } ] }
```

## 2. Endpoints by milestone

Notation: `→` response body; `[admin]`, `[owner]`, `[editor]`, `[viewer]`, `[auth]` (any signed-in user), `[public]`.

### 2.1 Health (M0)
| Method | Path | Notes |
|---|---|---|
| GET | `/healthz` | `[public]` 200 `ok` when the process is alive |
| GET | `/readyz` | `[public]` 200 when DB reachable and migrations applied, else 503 |

### 2.2 Setup and auth (M1)
| Method | Path | Body → Response |
|---|---|---|
| GET | `/api/v1/setup` | `[public]` → `{ "required": true }` |
| POST | `/api/v1/setup` | `[public]` `{ workspaceName, email, username, displayName, password }` → 201 `User`; creates the admin and (M4) their personal space, sets `workspace.name`, generates secrets, logs in (sets cookie). 409 `SETUP_COMPLETE` if any user exists. Runs in one transaction with an advisory lock. |
| POST | `/api/v1/auth/login` | `[public]` `{ login, password }` (`login` = email or username) → 200 `User` + cookie. Same 401 for unknown user, wrong password and disabled user. |
| POST | `/api/v1/auth/logout` | `[auth]` → 204; soft-deletes the session, clears cookie |
| GET | `/api/v1/me` | `[auth]` → `User` + `workspaceName` |
| PATCH | `/api/v1/me` | `[auth]` `{ displayName }` → `User` |
| POST | `/api/v1/me/password` | `[auth]` `{ currentPassword, newPassword }` → 204; soft-deletes all other sessions |

The CLI `thicket-api user reset-password` sets a temporary password and soft-deletes all of that user's sessions.

### 2.3 Spaces (M1; members M4)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/spaces` | `[auth]` → `{ items: Space[] }` visible to caller, ordered by name |
| POST | `/api/v1/spaces` | `[auth]` `{ name, slug?, icon?, description? }` → 201 `Space`; slug derived from name if omitted (lowercase, non-alnum → `-`, de-duplicated with `-2`, `-3`) |
| GET | `/api/v1/spaces/{spaceId}` | `[viewer]` → `Space` |
| PATCH | `/api/v1/spaces/{spaceId}` | `[owner]` `{ name?, slug?, icon?, description?, visibility? }`. The UI offers `PRIVATE` and `MEMBERS` only; `PUBLIC` behaves as `MEMBERS` and grants nothing to anonymous visitors. |
| DELETE | `/api/v1/spaces/{spaceId}` | `[owner]` soft delete space and all its pages (same `deleted_at`) |
| GET | `/api/v1/spaces/{spaceId}/recent?limit=` | `[viewer]` (v1.2) → `{ items: [{ page: PageSummary, excerpt }] }`: the space's live pages by `updatedAt` desc, `limit` default 3, max 12. `excerpt` is the start of the body as plain text, at most 160 characters, and may be empty. Excerpts are page content: never log them. |
| GET | `/api/v1/spaces/{spaceId}/members` | `[viewer]` (M4) → `{ items: [{ user: { id, displayName, username? }, role }] }`. `username` for everyone who can read the space (from M5-T04; before that, owners and admins only), so `PERSON` values can be picked (Q-029). Never email or last login. |
| GET | `/api/v1/spaces/{spaceId}/member-candidates?cursor=` | `[owner]` (M4) → paginated `{ id, username, displayName }`: active users who are not yet members. |
| PUT | `/api/v1/spaces/{spaceId}/members/{userId}` | `[owner]` (M4) `{ role }`. Cannot remove or demote the last active owner (409 `CONFLICT`); disabled users do not count. Disabled users cannot be added. |
| DELETE | `/api/v1/spaces/{spaceId}/members/{userId}` | `[owner]` (M4). Same last-owner rule. |

### 2.4 Pages (M1)
Request bodies other than uploads are limited to 1 MiB, so that is also the largest page that can be saved; over it → 413 `PAYLOAD_TOO_LARGE`.

| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/spaces/{spaceId}/tree?parentId=` | `[viewer]` → `{ items: PageSummary[] }` direct children of `parentId` (root if omitted), ordered by `position`, each with `childCount` (v1.2), its number of live direct children. Not paginated (max 1000 children; more → 400). |
| POST | `/api/v1/pages` | `[editor]` `{ spaceId, parentId?, title?, afterId?, contentMd?, frontmatterRaw? }` → 201 `Page`. Inserted after `afterId` among siblings, or last. |
| GET | `/api/v1/pages/{pageId}` | `[viewer]` → `Page` + `ETag`. Also upserts `page_views` for the caller (M1-T13). `Page` (on every endpoint that returns it) includes `links: [{ title, pageId }]`, the page's live outgoing `page_links` (page links and embeds) ordered by title; `pageId` is `null` when the link is unresolved **or** the caller cannot read the target (Q-011). |
| PUT | `/api/v1/pages/{pageId}` | `[editor]` `If-Match` `{ title, icon, frontmatterRaw, contentMd }` → `Page`. Save pipeline: validate YAML → parse to `properties` → update row → (M2) reconcile links/tags → (M3) revision → (M2) enqueue `SEARCH_INDEX` (no-op for Postgres). Invalid YAML → 400 with `details.fields.frontmatterRaw`. |
| PATCH | `/api/v1/pages/{pageId}/properties` | `[editor]` (M3) `If-Match` `{ set: { key: value }, unset: [key] }` → `Page`. Patches `frontmatterRaw` in place (other lines untouched), then reparses. |
| GET | `/api/v1/pages/{pageId}/raw` | `[viewer]` (M3) → `text/markdown` full file (`---\n{frontmatterRaw}---\n{contentMd}`, or just `contentMd` when front-matter is empty) + `ETag` |
| PUT | `/api/v1/pages/{pageId}/raw` | `[editor]` (M3) `If-Match`, `text/markdown` body; split per `specs/markdown.md#file` |
| POST | `/api/v1/pages/{pageId}/move` | `[editor]` on source and destination `{ parentId: uuid\|null, beforeId?, afterId?, spaceId? }` → `Page`. Rejects moving into own subtree (400). Cross-space move moves the subtree. |
| DELETE | `/api/v1/pages/{pageId}` | `[editor]` soft delete page + subtree → 204 |
| POST | `/api/v1/pages/{pageId}/duplicate` | `[editor]` (v1.1) no body → 201 `Page`, the copy. See below. |
| GET | `/api/v1/me/recent?limit=` | `[auth]` (M1-T13) → `{ items: PageSummary[] }` by `viewed_at` desc, max 20 |

**Duplicate** (v1.1) copies the page and its subtree within its space, in one transaction.

- The copy goes directly after the original among its siblings. The root copy's title is `<title> (copy)`, cut to 500 characters; subpages keep their titles. All copies have new ids, version 1, and the caller as author.
- Copied: content, front-matter, icon, tags and, for collections, schema and views.
- Attachments: each attachment row owned by a copied page is inserted again for the copy, with a new id, pointing at the same stored file. No file bytes are copied.
- In every copied `contentMd`, `frontmatterRaw` and view definition, each old id of a copied page, view or attachment is replaced by the new id. Other ids, and link display text, are unchanged.
- Not copied: history, publishing, favorites, page views.
- A subtree of more than 500 pages → 400 `VALIDATION_FAILED`, `details.fields.pageId`: "More than 500 pages cannot be duplicated at once".
- A missing or unreadable page → 404; readable but not editable → 403.

### 2.5 Files (M1)
| Method | Path | Notes |
|---|---|---|
| POST | `/api/v1/files` | `[editor]` multipart: `file`, `pageId` → 201 `{ id, url, filename, mimeType, sizeBytes }`. Max `THICKET_MAX_UPLOAD_MB` (default 25). MIME is sniffed with `http.DetectContentType` plus the extension; deny-list `text/html`, `image/svg+xml`, `application/javascript`, `application/x-msdownload` unless served as an attachment download. Stored content-addressed (`specs/markdown.md#attachments`). |
| GET | `/api/v1/files/{fileId}/{filename}` | `[viewer]` of the owning page → bytes (published pages serve files through `/share` only, §2.8). Headers: `Content-Type` (from DB), `X-Content-Type-Options: nosniff`, `Cache-Control: private, max-age=31536000, immutable`; images `inline`, everything else `attachment`. |

### 2.6 Links, search, tags, favorites (M2)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/pages/{pageId}/backlinks` | `[viewer]` → `{ items: [{ page: PageSummary, snippet }] }` live sources the caller can see |
| GET | `/api/v1/search?q=&spaceId=&tag=&updatedAfter=&limit=&cursor=` | `[auth]` → `{ items: [{ page: PageSummary, spaceName, snippet, rank }], nextCursor }`. `snippet` is HTML containing only `<mark>` tags (everything else escaped). |
| GET | `/api/v1/pages/suggest?q=&spaceId=&limit=` | `[auth]` → `{ items: PageSummary[] }` (max 10; quick switcher and `[[`). Empty `q` returns recent pages. |
| GET | `/api/v1/tags` | `[auth]` → `{ items: [{ name, pageCount }] }` (visible pages only) |
| GET | `/api/v1/tags/{name}/pages?cursor=` | `[auth]` → paginated `PageSummary[]` |
| POST | `/api/v1/tags/rename` | `[admin]` (v1.2) `{ name, to }` → 202 `{ jobId }`. 404 unknown `name`; 400 invalid `to`; 409 `CONFLICT` if another tag is called `to`. Changing only the case is allowed. |
| POST | `/api/v1/tags/merge` | `[admin]` (v1.2) `{ name, into }` → 202 `{ jobId }`. 404 if either is unknown; 400 if they are the same tag. |
| POST | `/api/v1/tags/delete` | `[admin]` (v1.2) `{ name }` → 202 `{ jobId }`. 404 unknown `name`. |
| GET | `/api/v1/me/favorites` | `[auth]` → `{ items: PageSummary[] }` by position |
| PUT | `/api/v1/me/favorites/{pageId}` | `[auth]` add (appends) → 204 |
| DELETE | `/api/v1/me/favorites/{pageId}` | `[auth]` → 204 |

**Tag changes** (v1.2) run as one `TAG_CHANGE` job, payload `{ from, to, attempt, pageIds }` (no `to` deletes; `pageIds` is set on retries only). Names follow the front-matter tag rule (1–64 characters, no spaces, `#` or `,`) and match case-insensitively.

- Every live page carrying `from`, in every space, has its front-matter `tags` rewritten: `from` becomes `to`, or is removed. Duplicates collapse, the key is removed when the list empties, and other lines are untouched. `properties` and `page_tags` are updated to match.
- The rewrite follows link rename propagation: no version bump, no revision, `updated_at` unchanged, and a concurrent save wins. A page with someone present is retried 10 minutes later, at most 6 times, then rewritten. A retry covers only the pages named in `pageIds`, not pages tagged since. A new change updates `to` in the unfinished changes it outdates.
- Because the version does not change, an editor that loaded the page before the rewrite can save the old tag back without a conflict. This is accepted: the tag shows in the list again and the admin can repeat the change.
- Pages in trash and old revisions are not changed. A tag with no live page left is soft-deleted.
- Request bodies carry the names because a name may contain `/`.

### 2.7 History, trash, presence, settings (M3)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/pages/{pageId}/revisions?cursor=` | `[viewer]` → `[{ id, pageVersion, title, author: {id, displayName}, createdAt }]` newest first |
| GET | `/api/v1/pages/{pageId}/revisions/{revisionId}` | `[viewer]` → full revision (title, frontmatterRaw, contentMd) |
| POST | `/api/v1/pages/{pageId}/revisions/{revisionId}/restore` | `[editor]` `If-Match` → `Page` |
| GET | `/api/v1/trash?spaceId=&cursor=` | `[auth]` → top-level deleted pages (whose parent is live or null) in spaces where caller is editor+ |
| POST | `/api/v1/trash/{pageId}/restore` | `[editor]` → `Page`. If the old parent is gone, restore to space root. |
| DELETE | `/api/v1/trash/{pageId}` | `[owner]` or admin → 204; enqueues an immediate `PURGE` for that subtree |
| POST | `/api/v1/pages/{pageId}/presence` | `[viewer]` heartbeat `{ editing: bool }` → `{ editors: [{ id, displayName, editing }] }` (others active in last 45 s; in-memory, single instance) |
| GET | `/api/v1/settings` | `[admin]` → `{ "<key>": value }` all non-secret settings with defaults applied |
| PATCH | `/api/v1/settings` | `[admin]` `{ "<key>": value }` validated against `specs/configuration.md` → full settings |

### 2.8 Users, invites, signup, publishing (M4)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/users?cursor=` | `[admin]` → paginated `User[]` |
| PATCH | `/api/v1/users/{userId}` | `[admin]` `{ role?, disabled?, displayName? }`. Cannot demote/disable the last active admin (409); disabled admins do not count. Disabling soft-deletes the user's sessions. Disabling a space's only owner is allowed; an admin can then manage that space. |
| POST | `/api/v1/users/{userId}/password-reset` | `[admin]` → `{ temporaryPassword }` (14 chars, shown once); user's sessions revoked. The CLI reset generates the same length. |
| POST | `/api/v1/invites` | `[admin]` `{ role, email?, expiresInDays (1–30, default 7) }` → `{ id, url, expiresAt }` |
| GET | `/api/v1/invites` | `[admin]` → live, unused invites |
| DELETE | `/api/v1/invites/{inviteId}` | `[admin]` revoke |
| GET | `/api/v1/auth/signup-info?invite=` | `[public]` → `{ mode, inviteValid, email? }` |
| POST | `/api/v1/auth/signup` | `[public]` `{ invite?, email, username, displayName, password }` → 201 `User` + cookie. See rules below. |
| POST | `/api/v1/shares` | `[editor]` publish: `{ pageId, password?, expiresAt? }` → 201 `Share`. 409 `CONFLICT` if the page already has a live share. |
| GET | `/api/v1/shares?pageId=` | `[editor]` → `{ items: Share[] }` (the page's own share, so zero or one) |
| PATCH | `/api/v1/shares/{shareId}` | `[editor]` `{ password?: string\|null, expiresAt?: timestamp\|null }` → `Share`; `null` removes it. The link does not change. |
| DELETE | `/api/v1/shares/{shareId}` | `[editor]` unpublish |

**Signup rules.** Mode `DISABLED` → 403. `INVITE_ONLY` requires a valid invite; `OPEN` accepts signup with or without one. A valid invite sets the role and is marked used in the same transaction; without one the role is `MEMBER`. An invite that is unknown, expired, used, revoked or restricted to another email gives the same 403 `FORBIDDEN` with the same message.

**Personal space.** Every account created by setup or signup (M4 on) gets a `PRIVATE` space named "`<displayName>`'s space" (cut to 100 characters), owned by that user, in the same transaction. Existing accounts are not backfilled. Admins can access it like any other space.

**`Share`** is `{ id, pageId, url, expiresAt, hasPassword }`. `url` = `<base>/share/<token>` (token: 32 random bytes, base64url). The UI calls a share "published". Editors can copy the link again at any time, so the token is stored as it is (DB§6); it is never logged, and access and panic logs redact it from the path.

**Publishing rules.**
- A share covers the page and all its subpages, including ones added or moved in later. Nothing else is visible through it.
- `expiresAt` must be in the future. Link passwords follow the account password rules (§1.5) and are hashed the same way. An expired share stays listed until it is changed or removed.
- The share survives its creator being disabled, demoted or removed.
- A trashed page (or one in a deleted space) is not served; restoring it brings the link back.
- Moving a page to another space soft-deletes the shares of every page in the moved subtree.

**Public share routes** (served by the API as server-rendered HTML, outside `/api/v1`; Caddy forwards `/share/*`):
| Method | Path | Notes |
|---|---|---|
| GET | `/share/{token}` | The published page |
| GET | `/share/{token}/p/{pageId}` | A subpage; 404 if outside the published subtree |
| POST | `/share/{token}/unlock` | Form `password` → sets cookie `thicket_share_<shareId>` (HttpOnly, `SameSite=Lax`, `Path=/share/{token}`, `Secure` as in §1.5, 12 h) and redirects. The value is an HMAC, keyed with `secret.session_pepper`, over the share id, password hash and cookie expiry, so changing the password invalidates it. This route, and no other, is exempt from the cross-origin check (Q-026). |
| GET | `/share/{token}/files/{fileId}/{filename}` | A file that a published page uses and whose owning page is in the same space; otherwise 404 |

Expired, unpublished or unknown tokens → the same 404 page. Every page includes `<meta name="robots" content="noindex">`. A page shows its title, body and the subpage tree only: no authors, tags, properties or ancestors above the published page. A collection lists its rows as subpages, without columns or values, and collection views render as the same placeholder as other unavailable embeds (`specs/collections.md` §10). Embeds of pages outside the subtree render as a placeholder; links to them render as their text, with no `href` or id. Responses use `Cache-Control: private, max-age=60`.

### 2.9 Collections (M5)
Details of JSON shapes: `specs/collections.md`.
| Method | Path | Notes |
|---|---|---|
| POST | `/api/v1/pages/{pageId}/collection` | `[editor]` convert page to collection → `{ schema, views }` (creates empty schema and a default `TABLE` view "All"); 409 `CONFLICT` if it already is one |
| DELETE | `/api/v1/pages/{pageId}/collection` | `[editor]` turn back into a page: soft-deletes schema and views, rows stay as subpages → 204 |
| GET | `/api/v1/collections/{pageId}/schema` | `[viewer]` → `CollectionSchema` + `ETag` |
| PUT | `/api/v1/collections/{pageId}/schema` | `[editor]` `If-Match` `{ schema, optionRenames?: [{ key, from, to }] }` → `{ schema, jobIds }`. Type changes enqueue `COLLECTION_RETYPE`, option renames `COLLECTION_OPTION_RENAME`. |
| GET | `/api/v1/collections/{pageId}/views` | `[viewer]` → `{ items: View[] }` |
| POST | `/api/v1/collections/{pageId}/views` | `[editor]` `{ name, type, definition }` → 201 `View` |
| PUT | `/api/v1/views/{viewId}` | `[editor]` `If-Match` `{ name, definition }` → `View` |
| DELETE | `/api/v1/views/{viewId}` | `[editor]`; cannot delete the last view (409) |
| POST | `/api/v1/collections/{pageId}/query` | `[viewer]` `{ viewId?, definition?, group?: { value }, rowIds?, timeZone?, limit?, cursor? }` → `{ items: Row[], pageLinks, nextCursor, total }`. `definition` overrides the saved view (unsaved UI changes). `group` returns one group's rows (`value: null` = "No value"). `rowIds` (max 200) limits the result to those rows. `timeZone` is an IANA name. |
| POST | `/api/v1/collections/{pageId}/groups` | `[viewer]` `{ viewId?, definition?, timeZone? }` → `{ items: [{ value, total }] }` in display order; 400 without `groupBy` |
| POST | `/api/v1/collections/{pageId}/rows` | `[editor]` `{ title, properties }` → 201 `Row` (creates a child page) |
| POST | `/api/v1/collections/{pageId}/import-csv/preview` | `[editor]` multipart `file` → `{ lines, matched, created, unclear, valuesCleared, newProperties: [{ name, type }] }`; saves nothing |
| POST | `/api/v1/collections/{pageId}/import-csv` | `[editor]` multipart `file`, `updateMatching` (boolean) → 202 `{ jobId }`. Matching is done again when the job runs; `result` reports what happened. |
| GET | `/api/v1/views/{viewId}/export.csv` | `[viewer]` → `text/csv` |
Row edits use `PATCH /api/v1/pages/{rowId}/properties`.

### 2.10 Export, import, jobs (M6; `/jobs/{jobId}` M5)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/exports/formats` | `[auth]` → `{ items: ["MARKDOWN_ZIP","HTML", …] }` (`PDF` only if `THICKET_EXPORT_URL` is set and healthy) |
| POST | `/api/v1/exports` | `[viewer]` of scope (`WORKSPACE`: admin) `{ scope, pageId?, spaceId?, format }` → 202 `{ jobId }`. `HTML` and `PDF` require scope `PAGE` (400 otherwise). `linkStyle` as in `specs/markdown.md` §6. |
| GET | `/api/v1/jobs/{jobId}` | creator or admin → `{ id, kind, status, progress?, result?, error?, createdAt, finishedAt }` |
| GET | `/api/v1/exports/{jobId}/download` | creator or admin → the file |
| POST | `/api/v1/imports` | `[editor]` of the target; multipart `file` (ZIP), `source` (`THICKET`, `MARKDOWN`, `OBSIDIAN`), `spaceId?`, `parentId?` → 202 `{ jobId }`. Without `spaceId` the spaces are recreated from the archive (`[admin]`, `THICKET` only). `result` contains a report: pages created, links resolved/unresolved, warnings. CSV goes through §2.9. |

A job's `error` is a short message that is safe to show to its creator; the full error is only in the server log.

### 2.11 System and backups (M7)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/system/status` | `[admin]` → `{ version, commit, schemaVersion, postgresVersion, dbSizeBytes, dataDirFreeBytes, uptimeSeconds, health: [{ name, ok, message }] }` |
| GET | `/api/v1/system/jobs?status=&kind=&cursor=` | `[admin]` paginated jobs, newest first. Read only: no run or retry. Payloads are not returned |
| GET | `/api/v1/system/logs?level=` | `[admin]` → last 1,000 log lines from an in-memory ring buffer |
| GET | `/api/v1/system/update` | `[admin]` → `{ current, latest?, releaseUrl?, checkedAt? }` (from cached GitHub releases check) |
| GET | `/api/v1/backups` | `[admin]` → `{ items: [{ name, sizeBytes, createdAt, appVersion, kind }], lastRestore?: { state, backupName, finishedAt, error? } }`, newest first |
| POST | `/api/v1/backups` | `[admin]` → 202 `{ jobId }` |
| GET | `/api/v1/backups/{name}/download` | `[admin]` |
| DELETE | `/api/v1/backups/{name}` | `[admin]` → 204; removes the file |
| POST | `/api/v1/backups/upload` | `[admin]` multipart `file` → 201 the list item; stored in `/data/backups` as `MANUAL`. No size limit. An invalid archive is removed and answered with 400 |
| POST | `/api/v1/backups/{name}/restore` | `[admin]` `{ confirm: "RESTORE" }` → 202 (no `jobId`); 400 if the archive is invalid or newer than the binary; 409 `CONFLICT` if a backup or restore is running |
| GET | `/api/v1/maintenance` | public → `{ active }` |

**Health checks** (`health[]`, by `name`): `database`, `migrations`, `dataDirWritable`, `freeSpace` (fails at 1 GB or less), `backup` (fails when `backup.enabled`, the instance is older than 48 h and no backup is younger than 48 h), `exportSidecar` (always `ok: true`; the message says `running`, or `not running` and that PDF export is optional).

**Update check:** at most once a day, GET the latest GitHub release of `flungster/thicket`. Pre-releases are ignored. No identifying data is sent; `User-Agent` is `thicket`. Off when `THICKET_UPDATE_CHECK=false` or `updates.check_enabled` is false: then no outbound call is made. The result is cached in the internal setting `updates.last_check`, which the settings API neither returns nor accepts. Failures are logged and keep the previous result.

#### Backups

- File name: `thicket-backup-YYYYMMDD-HHMMSS-<kind>.zip` (UTC), with `-2`, `-3`, … on a clash. `<kind>` is `scheduled`, `manual`, `pre-upgrade` or `pre-restore`; in JSON `SCHEDULED`, `MANUAL`, `PRE_UPGRADE`, `PRE_RESTORE`. The kind is not stored in the database, so it has no reference table. `{name}` must match this pattern; anything else is 404.
- Contents: `manifest.json` (`{ formatVersion: 1, appVersion, schemaVersion, createdAt, kind }`), `database.dump` (`pg_dump --format=custom`), `files.tar` (`/data/files`). `schemaVersion` is the newest applied migration version. No exports, import staging or other backups. Not encrypted.
- The dump is taken before the files. A file that disappears while being archived is skipped. The archive is written under a temporary name and renamed when complete. File mode `0600`.
- The database password goes to `pg_dump`/`pg_restore` in `PGPASSWORD`, never as an argument.
- Pruning, each kind by itself: `SCHEDULED` keeps `backup.keep`; `PRE_UPGRADE` and `PRE_RESTORE` keep 3; `MANUAL` is never pruned.
- **Before an upgrade:** when migrations are pending and the database already has applied migrations, take a `PRE_UPGRADE` backup before migrating (both `serve` with `THICKET_AUTO_MIGRATE` and `thicket-api migrate`). If it fails, exit with the error without migrating. `backup.enabled` does not turn this off.

#### Restore

Both the endpoint and `thicket-api restore <file>` run these steps (ADR-0015). One backup or restore runs at a time.

1. Check the archive: manifest, `formatVersion`, `schemaVersion` not newer than the binary's newest migration, and `files.tar` entries that are regular files or folders with clean relative paths. Check that the database role has `CREATEDB`.
2. Enter maintenance: every request except `/healthz`, `/api/v1/maintenance` and static assets answers 503 `MAINTENANCE` (including `/share/*` and `/readyz`). Stop the scheduler and the job worker.
3. Take a `PRE_RESTORE` backup (skipped when the database is empty). If it fails, stop here.
4. `pg_restore --no-owner --exit-on-error` into a new database, then migrate it. No `PRE_UPGRADE` backup is taken for this.
5. In the new database: soft-delete every session; set `QUEUED` and `RUNNING` jobs to `FAILED` with `last_error` `Interrupted by a restore`, except `RENAME_LINKS`, `TAG_CHANGE`, `COLLECTION_RETYPE`, `COLLECTION_OPTION_RENAME`, `BACKFILL` and `SEARCH_INDEX`, which are set to `QUEUED`.
6. Extract `files.tar` beside `/data/files`.
7. Swap: stop new connections to the live database and terminate the open ones, rename it aside, rename the new one into its place; swap the folders the same way.
8. Mark the restore committed, drop the old database and folder, and exit with status 0 so the container restarts (the CLI just exits).

Progress is journalled in `/data/restore-state.json`. A failure before step 8 undoes the swaps, drops the new database, records `FAILED`, restarts the scheduler and worker and leaves maintenance. At startup, before migrating, an uncommitted journal is undone the same way.

`thicket-api restore` refuses while a server is connected to the database (found by its `application_name`, `thicket-api-server`). `<file>` is a path, or a name in `/data/backups`. There is no restore on the setup screen.

### 2.12 SSO (V1.4)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/auth/providers` | `[public]` → `{ password: bool, providers: [{ key, name }] }` |
| GET | `/api/v1/auth/oidc/{providerKey}/start` | `[public]` → 302 to IdP (state, nonce, PKCE in a short-lived cookie) |
| GET | `/api/v1/auth/oidc/{providerKey}/callback` | `[public]` → 302 to `/` with session cookie, or to `/login?error=` |

### 2.13 Connected tools (V1.3)
Access-token endpoints (`/api/v1/me/access-tokens*`, `/api/v1/access-tokens*`) and the MCP endpoint `/mcp` are specified in `mcp.md`.
