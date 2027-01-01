# Spec — Database

_Status: v1.0 · 2026-12-20. Source of truth for tables, columns, indexes and migration order. Rules: `engineering-standards.md` §1–3._

Target: **PostgreSQL 18** (needed for built-in `uuidv7()`). Extensions: `citext`, `pg_trgm`, `unaccent`.

## 0. How to use this spec

- Each section below is **one migration** (or a small group), listed in the order they must be created, tagged with the task that creates it.
- Create files with `make db-new name=<name>`; copy the SQL; add the `-- migrate:down` that reverses it (dev only).
- Tables created **new** may declare `NOT NULL` columns directly. The expand/backfill/contract rule applies to **adding columns to tables that already exist in a released version**.
- Every non-reference table gets the standard columns and the `updated_at` trigger. The shorthand `STD` below means exactly:
  ```sql
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL
  ```
  and after the `CREATE TABLE`:
  ```sql
  CREATE TRIGGER <table>_set_updated_at BEFORE UPDATE ON <table>
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
  ```
  **Write the expanded form in the migration file.** `STD` is only shorthand in this document.
- `LIVE-UNIQUE(cols)` means:
  ```sql
  CREATE UNIQUE INDEX <table>_<cols>_live_uq ON <table> (<cols>) WHERE deleted_at IS NULL;
  ```
- Reference tables (`ref_*`) all have this exact shape, plus seed rows inserted with `ON CONFLICT (key) DO NOTHING`:
  ```sql
  CREATE TABLE ref_x (
    key         text PRIMARY KEY CONSTRAINT ref_x_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
    description text NOT NULL
  );
  ```

## 1. Baseline (M0-T03)

### 1.1 `create_extensions_and_functions`
```sql
CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;

CREATE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END $$;

-- English stemming with accent folding. The regconfig-typed to_tsvector() is IMMUTABLE,
-- so it can be used in a generated column.
CREATE TEXT SEARCH CONFIGURATION thicket_search (COPY = english);
ALTER TEXT SEARCH CONFIGURATION thicket_search
  ALTER MAPPING FOR asciiword, asciihword, hword_asciipart, word, hword, hword_part
  WITH unaccent, english_stem;
```

### 1.2 `create_ref_tables_core`
| Table | Seed rows (key — description) |
|---|---|
| `ref_user_role` | `ADMIN` — Manages users, settings and all spaces · `MEMBER` — Regular user |
| `ref_signup_mode` | `INVITE_ONLY` — Users join through invite links · `OPEN` — Anyone can sign up · `DISABLED` — No new accounts |
| `ref_space_visibility` | `PRIVATE` — Only members · `MEMBERS` — All signed-in users can read · `PUBLIC` — Not offered in the UI; behaves as `MEMBERS` |
| `ref_space_role` | `OWNER` — Full control including membership · `EDITOR` — Create and edit pages · `VIEWER` — Read only |
| `ref_job_kind` | `PURGE` — Retention purge · `SEARCH_INDEX` — Update search index · `RENAME_LINKS` — Rewrite link text after rename · `BACKFILL` — Data backfill for a migration · `EXPORT` — Export · `IMPORT` — Import · `BACKUP` — Database and files backup · `COLLECTION_RETYPE` — Convert property values after a type change · `TAG_CHANGE` (v1.2, own migration) — Rename, merge or delete a tag |
| `ref_job_status` | `QUEUED` · `RUNNING` · `SUCCEEDED` · `FAILED` · `CANCELLED` (descriptions: plain English) |

### 1.3 `create_settings_and_jobs`
```sql
CREATE TABLE settings (
  STD,
  key        text  NOT NULL CHECK (key ~ '^[a-z][a-z0-9_.]*$'),
  value      jsonb NOT NULL,
  updated_by uuid  NULL            -- FK added in 2.1 once users exists
);
LIVE-UNIQUE(key)

CREATE TABLE jobs (
  STD,
  job_kind_key   text NOT NULL REFERENCES ref_job_kind(key),
  job_status_key text NOT NULL DEFAULT 'QUEUED' REFERENCES ref_job_status(key),
  payload        jsonb NOT NULL DEFAULT '{}'::jsonb,
  run_at         timestamptz NOT NULL DEFAULT now(),
  started_at     timestamptz NULL,
  finished_at    timestamptz NULL,
  attempts       integer NOT NULL DEFAULT 0,
  max_attempts   integer NOT NULL DEFAULT 5,
  last_error     text NULL,
  locked_by      text NULL,
  result         jsonb NULL,
  created_by     uuid NULL            -- FK added in 2.1
);
CREATE INDEX jobs_claim_idx ON jobs (job_status_key, run_at) WHERE deleted_at IS NULL;
```

## 2. Identity (M1-T01)

### 2.1 `create_users_sessions_invites`
```sql
CREATE TABLE users (
  STD,
  email          citext NOT NULL CHECK (char_length(email) <= 320),
  username       citext NOT NULL CHECK (username ~ '^[a-zA-Z0-9_.-]{2,40}$'),
  display_name   text   NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 100),
  password_hash  text   NULL,          -- argon2id PHC string; NULL only for future SSO-only users
  role_key       text   NOT NULL DEFAULT 'MEMBER' REFERENCES ref_user_role(key),
  disabled_at    timestamptz NULL,
  last_login_at  timestamptz NULL
);
LIVE-UNIQUE(email)
LIVE-UNIQUE(username)

ALTER TABLE settings ADD CONSTRAINT settings_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users(id);
ALTER TABLE jobs     ADD CONSTRAINT jobs_created_by_fk     FOREIGN KEY (created_by) REFERENCES users(id);

CREATE TABLE sessions (
  STD,
  user_id      uuid  NOT NULL REFERENCES users(id),
  token_hash   bytea NOT NULL,         -- sha256 of the 32-byte random token
  expires_at   timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  user_agent   text NULL,
  ip           inet NULL
);
LIVE-UNIQUE(token_hash)
CREATE INDEX sessions_user_idx ON sessions (user_id) WHERE deleted_at IS NULL;

CREATE TABLE invites (
  STD,
  token_hash  bytea NOT NULL,
  role_key    text  NOT NULL DEFAULT 'MEMBER' REFERENCES ref_user_role(key),
  email       citext NULL,             -- optional: restrict invite to this address
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz NULL,
  used_by     uuid NULL REFERENCES users(id),
  created_by  uuid NOT NULL REFERENCES users(id)
);
LIVE-UNIQUE(token_hash)
```

## 3. Content (M1-T05)

### 3.1 `create_spaces_pages_attachments`
```sql
CREATE TABLE spaces (
  STD,
  slug            citext NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
  name            text   NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  description     text   NULL CHECK (char_length(description) <= 1000),
  icon            text   NULL CHECK (char_length(icon) <= 32),
  visibility_key  text   NOT NULL DEFAULT 'PRIVATE' REFERENCES ref_space_visibility(key),
  created_by      uuid   NULL REFERENCES users(id),
  updated_by      uuid   NULL REFERENCES users(id)
);
LIVE-UNIQUE(slug)

CREATE TABLE space_members (
  STD,
  space_id  uuid NOT NULL REFERENCES spaces(id),
  user_id   uuid NOT NULL REFERENCES users(id),
  role_key  text NOT NULL REFERENCES ref_space_role(key)
);
LIVE-UNIQUE(space_id, user_id)

CREATE TABLE pages (
  STD,
  space_id        uuid NOT NULL REFERENCES spaces(id),
  parent_id       uuid NULL REFERENCES pages(id),
  position        text COLLATE "C" NOT NULL,      -- fractional index key; byte order
  title           text NOT NULL DEFAULT '' CHECK (char_length(title) <= 500),
  icon            text NULL CHECK (char_length(icon) <= 32),
  frontmatter_raw text NOT NULL DEFAULT '',       -- exact YAML (no --- fences); canonical
  properties      jsonb NOT NULL DEFAULT '{}'::jsonb,  -- parsed copy of frontmatter_raw
  content_md      text NOT NULL DEFAULT '',       -- Markdown body; canonical
  version         integer NOT NULL DEFAULT 1,
  search          tsvector GENERATED ALWAYS AS (
                    setweight(to_tsvector('thicket_search'::regconfig, coalesce(title, '')), 'A') ||
                    setweight(to_tsvector('thicket_search'::regconfig, coalesce(content_md, '')), 'B')
                  ) STORED,
  created_by      uuid NULL REFERENCES users(id),
  updated_by      uuid NULL REFERENCES users(id),
  CONSTRAINT pages_not_own_parent_chk CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE UNIQUE INDEX pages_sibling_position_live_uq
  ON pages (space_id, parent_id, position) NULLS NOT DISTINCT WHERE deleted_at IS NULL;
CREATE INDEX pages_parent_idx      ON pages (parent_id) WHERE deleted_at IS NULL;
CREATE INDEX pages_search_idx      ON pages USING gin (search);
CREATE INDEX pages_title_trgm_idx  ON pages USING gin (title gin_trgm_ops);
CREATE INDEX pages_properties_idx  ON pages USING gin (properties jsonb_path_ops);
CREATE INDEX pages_updated_idx     ON pages (space_id, updated_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE attachments (
  STD,
  page_id      uuid NULL REFERENCES pages(id),
  sha256       bytea NOT NULL,
  mime_type    text  NOT NULL,
  size_bytes   bigint NOT NULL CHECK (size_bytes >= 0),
  filename     text  NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 255),
  storage_key  text  NOT NULL,          -- e.g. "sha256/ab/cd/abcd…"
  created_by   uuid  NULL REFERENCES users(id)
);
CREATE INDEX attachments_page_idx   ON attachments (page_id) WHERE deleted_at IS NULL;
CREATE INDEX attachments_sha256_idx ON attachments (sha256);
```

### 3.2 `create_page_views` (M1-T13)
```sql
CREATE TABLE page_views (
  STD,
  user_id   uuid NOT NULL REFERENCES users(id),
  page_id   uuid NOT NULL REFERENCES pages(id),
  viewed_at timestamptz NOT NULL DEFAULT now()
);
LIVE-UNIQUE(user_id, page_id)               -- upsert; one row per user+page
CREATE INDEX page_views_recent_idx ON page_views (user_id, viewed_at DESC) WHERE deleted_at IS NULL;
```

## 4. Linking, tags, favorites (M2-T01)

### 4.1 `create_ref_link_kind`
`ref_link_kind`: `WIKI` — `[[link]]` in body · `MENTION` — @user mention (reserved) · `EMBED` — embedded page or view · `PROPERTY` — link held in a property (reserved for relations)

### 4.2 `create_links_tags_favorites`
```sql
CREATE TABLE page_links (
  STD,
  source_page_id uuid NOT NULL REFERENCES pages(id),
  target_page_id uuid NULL REFERENCES pages(id),     -- NULL = unresolved
  target_title   text NOT NULL,                      -- display/target title as written
  link_kind_key  text NOT NULL REFERENCES ref_link_kind(key)
);
LIVE-UNIQUE(source_page_id, link_kind_key, target_page_id, target_title)
  -- use NULLS NOT DISTINCT on this index
CREATE INDEX page_links_target_idx ON page_links (target_page_id) WHERE deleted_at IS NULL;
CREATE INDEX page_links_unresolved_idx ON page_links (lower(target_title))
  WHERE deleted_at IS NULL AND target_page_id IS NULL;

CREATE TABLE tags (
  STD,
  name citext NOT NULL CHECK (name ~ '^[^\s#,]{1,64}$')
);
LIVE-UNIQUE(name)

CREATE TABLE page_tags (
  STD,
  page_id uuid NOT NULL REFERENCES pages(id),
  tag_id  uuid NOT NULL REFERENCES tags(id)
);
LIVE-UNIQUE(page_id, tag_id)
CREATE INDEX page_tags_tag_idx ON page_tags (tag_id) WHERE deleted_at IS NULL;

CREATE TABLE favorites (
  STD,
  user_id  uuid NOT NULL REFERENCES users(id),
  page_id  uuid NOT NULL REFERENCES pages(id),
  position text COLLATE "C" NOT NULL
);
LIVE-UNIQUE(user_id, page_id)
```

## 5. History (M3-T04)

### 5.1 `create_page_revisions`
```sql
CREATE TABLE page_revisions (
  STD,
  page_id         uuid NOT NULL REFERENCES pages(id),
  page_version    integer NOT NULL,     -- pages.version captured by this revision
  title           text NOT NULL,
  frontmatter_raw text NOT NULL,
  content_md      text NOT NULL,
  author_id       uuid NULL REFERENCES users(id)
);
CREATE INDEX page_revisions_page_idx ON page_revisions (page_id, created_at DESC) WHERE deleted_at IS NULL;
```
Coalescing rule (in code): on save, if the newest live revision for the page has the same `author_id` and `created_at > now() - interval '10 minutes'`, **update** that row (content, title, frontmatter, page_version). Otherwise insert a new row. Restoring a revision is a normal save of its content (it creates a new version and revision). From v1.3, never coalesce into a revision whose `via_token_name` is set, and a tool's write never coalesces (`mcp.md` §5).

## 6. Sharing (M4-T03)

### 6.1 `create_shares`
A share is a published page: the page and its subpages (API§2.8). There is no scope column.
```sql
CREATE TABLE shares (
  STD,
  token         text  NOT NULL,       -- kept readable so editors can copy the link again (Q-021)
  page_id       uuid  NOT NULL REFERENCES pages(id),
  password_hash text  NULL,
  expires_at    timestamptz NULL,
  created_by    uuid  NOT NULL REFERENCES users(id),
  updated_by    uuid  NULL  REFERENCES users(id)     -- shares are patchable: who changed them (standards §1.1)
);
LIVE-UNIQUE(token)
LIVE-UNIQUE(page_id)
```
Unpublishing a share = soft delete.

## 7. Collections (M5-T01)

### 7.1 `create_ref_tables_collections`
| Table | Seed rows |
|---|---|
| `ref_property_type` | `TEXT`, `NUMBER`, `SELECT`, `MULTI_SELECT`, `STATUS`, `DATE`, `CHECKBOX`, `URL`, `PERSON`, `PAGE_LINK` |
| `ref_view_type` | `TABLE`, `BOARD` |
| `ref_filter_operator` | `EQ`, `NEQ`, `CONTAINS`, `NOT_CONTAINS`, `STARTS_WITH`, `GT`, `GTE`, `LT`, `LTE`, `IN`, `NOT_IN`, `IS_EMPTY`, `IS_NOT_EMPTY` |
| `ref_sort_direction` | `ASC`, `DESC` |
| `ref_option_color` | `GRAY`, `BROWN`, `ORANGE`, `YELLOW`, `GREEN`, `BLUE`, `PURPLE`, `PINK`, `RED` |

Also adds `COLLECTION_OPTION_RENAME` — Update rows after an option is renamed — to `ref_job_kind`.

Operators, directions and colors are stored inside `jsonb` view definitions, so they cannot have foreign keys. They are still reference tables so that code constants are generated from them, and the API validates every value against the generated constants.

### 7.2 `add_pages_is_collection` (expand; demonstrates the policy)
```sql
ALTER TABLE pages ADD COLUMN is_collection boolean NULL DEFAULT false;
```
The contract step (`SET NOT NULL` via the check-constraint recipe) happens in M7-T04.

### 7.3 `create_collection_schemas_and_views`
```sql
CREATE TABLE collection_schemas (
  STD,
  page_id  uuid  NOT NULL REFERENCES pages(id),
  schema   jsonb NOT NULL DEFAULT '{"properties":[]}'::jsonb,   -- see specs/collections.md
  version  integer NOT NULL DEFAULT 1,
  created_by uuid NULL REFERENCES users(id),   -- both added by `add_collections_attribution` (Q-030)
  updated_by uuid NULL REFERENCES users(id)    -- set on every user write (standards §1.1)
);
LIVE-UNIQUE(page_id)

CREATE TABLE collection_views (
  STD,
  collection_page_id uuid NOT NULL REFERENCES pages(id),
  name               text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  view_type_key      text NOT NULL REFERENCES ref_view_type(key),
  position           text COLLATE "C" NOT NULL,
  definition         jsonb NOT NULL DEFAULT '{}'::jsonb,           -- see specs/collections.md
  version            integer NOT NULL DEFAULT 1,
  created_by         uuid NULL REFERENCES users(id),   -- as on collection_schemas
  updated_by         uuid NULL REFERENCES users(id)
);
CREATE INDEX collection_views_page_idx ON collection_views (collection_page_id, position) WHERE deleted_at IS NULL;
```

### 7.4 `create_ref_import_source` (M5-T10b)
| Table | Seed rows |
|---|---|
| `ref_import_source` | `THICKET`, `MARKDOWN`, `OBSIDIAN`, `NOTION`, `CSV` |

## 8. Import/export (M6-T01)

### 8.1 `create_ref_tables_transfer`
| Table | Seed rows |
|---|---|
| `ref_export_scope` | `PAGE`, `PAGE_TREE`, `SPACE`, `WORKSPACE` |
| `ref_export_format` | `MARKDOWN_ZIP`, `HTML`, `PDF` |

`ref_import_source` already exists (§7.4). Its `NOTION` row is unused until the Notion importer is built (after v1.0).

No new tables: exports and imports are `jobs` rows (payload holds scope/format/source; `result` holds the output file path and a report). Output files live in `/data/exports/<job-id>/`.

## 9. Contract migrations (M7-T04)

### 9.1 `contract_pages_is_collection_not_null`
Standards §3.2 recipe: `CHECK (is_collection IS NOT NULL) NOT VALID` → `VALIDATE` → `SET NOT NULL` → drop the check.

## 10. Post-1.0: SSO (V1.4-T01)

### 10.1 `create_ref_auth_provider_and_user_identities`
`ref_auth_provider`: `OIDC` — Generic OpenID Connect provider · `GOOGLE` — Google (OIDC preset)
```sql
CREATE TABLE user_identities (
  STD,
  user_id       uuid NOT NULL REFERENCES users(id),
  provider_key  text NOT NULL REFERENCES ref_auth_provider(key),
  issuer        text NOT NULL,
  subject       text NOT NULL,
  email         citext NULL,
  last_login_at timestamptz NULL
);
LIVE-UNIQUE(provider_key, issuer, subject)
CREATE INDEX user_identities_user_idx ON user_identities (user_id) WHERE deleted_at IS NULL;
```

## 11. Query rules (apply to every `query.sql`)

1. Every `SELECT`/`UPDATE` on a standard table includes `deleted_at IS NULL` for that table (and for each joined table), unless the query is annotated with a line comment `-- allow-deleted: <reason>` (trash, history, purge, restore).
2. Soft delete: `UPDATE t SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`.
3. Optimistic locking: `UPDATE pages SET …, version = version + 1 WHERE id = $1 AND version = $2 AND deleted_at IS NULL RETURNING …`. Zero rows means conflict or not found; the service distinguishes the two with a follow-up `SELECT`.
4. Page subtree soft delete: a recursive CTE sets the same `deleted_at` value (captured once as `$now`) on the page and all live descendants. Restore clears `deleted_at` on the page and every descendant whose `deleted_at` equals the page's.
5. The job queue claims work with:
   ```sql
   UPDATE jobs SET job_status_key = 'RUNNING', started_at = now(), attempts = attempts + 1, locked_by = $1
   WHERE id = (SELECT id FROM jobs WHERE job_status_key = 'QUEUED' AND run_at <= now() AND deleted_at IS NULL
               ORDER BY run_at FOR UPDATE SKIP LOCKED LIMIT 1)
   RETURNING *;
   ```
6. Derived rows (`page_links`, `page_tags`) are reconciled by diff inside the save transaction: insert missing, soft-delete removed, clear `deleted_at` on re-added (matching the natural key).

## 12. Retention purge (hard deletes)

The `PURGE` job runs daily (time configurable) and is the **only** code path that executes `DELETE`. Windows come from settings (`specs/configuration.md#retention`). A value of `0` means "never purge".

| Setting | Deletes |
|---|---|
| `retention.trash_days` | Pages with `deleted_at` older than N days, with their revisions, links, tags, views, favorites, shares and collection schema/views (children first). Attachments only referenced by purged pages are deleted with their blobs if no other live attachment row has the same `sha256`. |
| `retention.revisions_days` | Live revisions older than N days, except each page's newest revision. |
| `retention.sessions_days` | Sessions expired or soft-deleted more than N days ago. |
| `retention.jobs_days` | Finished jobs (`SUCCEEDED`/`FAILED`/`CANCELLED`) older than N days, plus their export files. |
| `retention.page_views_days` | Page views older than N days. |
| `retention.deleted_records_days` | Any other soft-deleted row (memberships, tags, links, invites, shares, favorites, views, collection schemas, collection views) older than N days. |

Purges run in batches of 500 rows per transaction and log counts per table at `info` level.

## 13. Connected tools (V1.3-T01)

### 13.1 `create_access_tokens`
Seed `ref_token_access` (`READ` — Read only · `READ_WRITE` — Read and write), then:
```sql
CREATE TABLE access_tokens (
  STD,
  user_id      uuid        NOT NULL REFERENCES users(id),
  name         text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  token_hash   bytea       NOT NULL,
  access_key   text        NOT NULL REFERENCES ref_token_access(key),
  expires_at   timestamptz NOT NULL,
  last_used_at timestamptz NULL
);
LIVE-UNIQUE(token_hash)
CREATE UNIQUE INDEX access_tokens_user_name_live_uq ON access_tokens (user_id, lower(name)) WHERE deleted_at IS NULL;

CREATE TABLE access_token_spaces (
  STD,
  token_id uuid NOT NULL REFERENCES access_tokens(id),
  space_id uuid NOT NULL REFERENCES spaces(id)
);
LIVE-UNIQUE(token_id, space_id)
CREATE INDEX access_token_spaces_space_idx ON access_token_spaces (space_id) WHERE deleted_at IS NULL;
```
`STD` and the `updated_at` triggers as in §0.

### 13.2 `add_page_revisions_via_token_name`
```sql
ALTER TABLE page_revisions ADD COLUMN via_token_name text NULL;
```

### 13.3 Retention
Soft-deleted tokens and token space rows follow `retention.deleted_records_days` (§12).

