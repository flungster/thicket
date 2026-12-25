-- Collections: collection_schemas and collection_views (specs/database.md §7.3)

-- migrate:up
CREATE TABLE collection_schemas (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  page_id    uuid        NOT NULL REFERENCES pages(id),
  -- See specs/collections.md §2 for the schema shape.
  schema     jsonb       NOT NULL DEFAULT '{"properties":[]}'::jsonb,
  version    integer     NOT NULL DEFAULT 1
);

CREATE UNIQUE INDEX collection_schemas_page_id_live_uq ON collection_schemas (page_id) WHERE deleted_at IS NULL;

CREATE TRIGGER collection_schemas_set_updated_at BEFORE UPDATE ON collection_schemas
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE collection_views (
  id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  deleted_at         timestamptz NULL,
  collection_page_id uuid        NOT NULL REFERENCES pages(id),
  name               text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  view_type_key      text        NOT NULL REFERENCES ref_view_type(key),
  position           text COLLATE "C" NOT NULL,      -- fractional index key; byte order
  -- See specs/collections.md §3 for the view definition shape.
  definition         jsonb       NOT NULL DEFAULT '{}'::jsonb,
  version            integer     NOT NULL DEFAULT 1
);

CREATE INDEX collection_views_page_idx ON collection_views (collection_page_id, position) WHERE deleted_at IS NULL;

CREATE TRIGGER collection_views_set_updated_at BEFORE UPDATE ON collection_views
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS collection_views;
DROP TABLE IF EXISTS collection_schemas;