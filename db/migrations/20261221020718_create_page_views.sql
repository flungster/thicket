-- Content: page_views (specs/database.md §3.2)

-- migrate:up
CREATE TABLE page_views (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  user_id    uuid        NOT NULL REFERENCES users(id),
  page_id    uuid        NOT NULL REFERENCES pages(id),
  viewed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX page_views_live_uq ON page_views (user_id, page_id) WHERE deleted_at IS NULL;

CREATE INDEX page_views_recent_idx ON page_views (user_id, viewed_at DESC) WHERE deleted_at IS NULL;

CREATE TRIGGER page_views_set_updated_at BEFORE UPDATE ON page_views
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS page_views;