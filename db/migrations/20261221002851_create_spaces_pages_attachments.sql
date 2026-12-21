-- Content: spaces, space_members, pages, attachments (specs/database.md §3.1)

-- migrate:up
CREATE TABLE spaces (
  id             uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  deleted_at     timestamptz NULL,
  slug           citext      NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
  name           text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  description    text        NULL CHECK (char_length(description) <= 1000),
  icon           text        NULL CHECK (char_length(icon) <= 32),
  visibility_key text        NOT NULL DEFAULT 'PRIVATE' REFERENCES ref_space_visibility(key),
  created_by     uuid        NULL REFERENCES users(id),
  updated_by     uuid        NULL REFERENCES users(id)
);
CREATE UNIQUE INDEX spaces_slug_live_uq ON spaces (slug) WHERE deleted_at IS NULL;

CREATE TRIGGER spaces_set_updated_at BEFORE UPDATE ON spaces
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE space_members (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  space_id   uuid        NOT NULL REFERENCES spaces(id),
  user_id    uuid        NOT NULL REFERENCES users(id),
  role_key   text        NOT NULL REFERENCES ref_space_role(key)
);
CREATE UNIQUE INDEX space_members_live_uq ON space_members (space_id, user_id) WHERE deleted_at IS NULL;

CREATE TRIGGER space_members_set_updated_at BEFORE UPDATE ON space_members
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE pages (
  id               uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  deleted_at       timestamptz NULL,
  space_id         uuid        NOT NULL REFERENCES spaces(id),
  parent_id        uuid        NULL REFERENCES pages(id),
  position         text COLLATE "C" NOT NULL,      -- fractional index key; byte order
  title            text        NOT NULL DEFAULT '' CHECK (char_length(title) <= 500),
  icon             text        NULL CHECK (char_length(icon) <= 32),
  frontmatter_raw  text        NOT NULL DEFAULT '', -- exact YAML (no --- fences); canonical
  properties       jsonb       NOT NULL DEFAULT '{}'::jsonb, -- parsed copy of frontmatter_raw
  content_md       text        NOT NULL DEFAULT '', -- Markdown body; canonical
  version          integer     NOT NULL DEFAULT 1,
  search           tsvector    GENERATED ALWAYS AS (
                     setweight(to_tsvector('thicket_search'::regconfig, coalesce(title, '')), 'A') ||
                     setweight(to_tsvector('thicket_search'::regconfig, coalesce(content_md, '')), 'B')
                   ) STORED,
  created_by       uuid        NULL REFERENCES users(id),
  updated_by       uuid        NULL REFERENCES users(id),
  CONSTRAINT pages_not_own_parent_chk CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE UNIQUE INDEX pages_sibling_position_live_uq
  ON pages (space_id, parent_id, position) NULLS NOT DISTINCT WHERE deleted_at IS NULL;
CREATE INDEX pages_parent_idx      ON pages (parent_id) WHERE deleted_at IS NULL;
CREATE INDEX pages_search_idx      ON pages USING gin (search);
CREATE INDEX pages_title_trgm_idx  ON pages USING gin (title gin_trgm_ops);
CREATE INDEX pages_properties_idx  ON pages USING gin (properties jsonb_path_ops);
CREATE INDEX pages_updated_idx     ON pages (space_id, updated_at DESC) WHERE deleted_at IS NULL;

CREATE TRIGGER pages_set_updated_at BEFORE UPDATE ON pages
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE attachments (
  id          uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  deleted_at  timestamptz NULL,
  page_id     uuid        NULL REFERENCES pages(id),
  sha256      bytea       NOT NULL,
  mime_type   text        NOT NULL,
  size_bytes  bigint      NOT NULL CHECK (size_bytes >= 0),
  filename    text        NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 255),
  storage_key text        NOT NULL,          -- e.g. "sha256/ab/cd/abcd…"
  created_by  uuid        NULL REFERENCES users(id)
);
CREATE INDEX attachments_page_idx   ON attachments (page_id) WHERE deleted_at IS NULL;
CREATE INDEX attachments_sha256_idx ON attachments (sha256);

CREATE TRIGGER attachments_set_updated_at BEFORE UPDATE ON attachments
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS attachments;
DROP TABLE IF EXISTS pages;
DROP TABLE IF EXISTS space_members;
DROP TABLE IF EXISTS spaces;