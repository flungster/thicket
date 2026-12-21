-- Content: page_links, tags, page_tags, favorites (specs/database.md §4.2)

-- migrate:up
CREATE TABLE page_links (
  id              uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  deleted_at      timestamptz NULL,
  source_page_id  uuid        NOT NULL REFERENCES pages(id),
  target_page_id  uuid        NULL REFERENCES pages(id), -- NULL = unresolved
  target_title    text        NOT NULL,                  -- display/target title as written
  link_kind_key   text        NOT NULL REFERENCES ref_link_kind(key)
);
-- NULLS NOT DISTINCT: several unresolved links to the same title on one page
-- are one row, not infinitely many.
CREATE UNIQUE INDEX page_links_live_uq
  ON page_links (source_page_id, link_kind_key, target_page_id, target_title)
  NULLS NOT DISTINCT
  WHERE deleted_at IS NULL;

CREATE INDEX page_links_target_idx ON page_links (target_page_id) WHERE deleted_at IS NULL;
CREATE INDEX page_links_unresolved_idx ON page_links (lower(target_title))
  WHERE deleted_at IS NULL AND target_page_id IS NULL;

CREATE TRIGGER page_links_set_updated_at BEFORE UPDATE ON page_links
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE tags (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  name       citext      NOT NULL CHECK (name ~ '^[^\s#,]{1,64}$')
);
CREATE UNIQUE INDEX tags_name_live_uq ON tags (name) WHERE deleted_at IS NULL;

CREATE TRIGGER tags_set_updated_at BEFORE UPDATE ON tags
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE page_tags (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  page_id    uuid        NOT NULL REFERENCES pages(id),
  tag_id     uuid        NOT NULL REFERENCES tags(id)
);
CREATE UNIQUE INDEX page_tags_live_uq ON page_tags (page_id, tag_id) WHERE deleted_at IS NULL;

CREATE INDEX page_tags_tag_idx ON page_tags (tag_id) WHERE deleted_at IS NULL;

CREATE TRIGGER page_tags_set_updated_at BEFORE UPDATE ON page_tags
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE favorites (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  user_id    uuid        NOT NULL REFERENCES users(id),
  page_id    uuid        NOT NULL REFERENCES pages(id),
  position   text COLLATE "C" NOT NULL
);
CREATE UNIQUE INDEX favorites_live_uq ON favorites (user_id, page_id) WHERE deleted_at IS NULL;

CREATE TRIGGER favorites_set_updated_at BEFORE UPDATE ON favorites
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS page_tags;
DROP TABLE IF EXISTS favorites;
DROP TABLE IF EXISTS page_links;
DROP TABLE IF EXISTS tags;