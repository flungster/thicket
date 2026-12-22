-- Content: page_revisions (specs/database.md §5.1)

-- migrate:up
CREATE TABLE page_revisions (
  id               uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  deleted_at       timestamptz NULL,
  page_id          uuid        NOT NULL REFERENCES pages(id),
  page_version     integer     NOT NULL, -- pages.version captured by this revision
  title            text        NOT NULL,
  frontmatter_raw  text        NOT NULL,
  content_md       text        NOT NULL,
  author_id        uuid        NULL REFERENCES users(id)
);

CREATE INDEX page_revisions_page_idx ON page_revisions (page_id, created_at DESC)
  WHERE deleted_at IS NULL;

CREATE TRIGGER page_revisions_set_updated_at BEFORE UPDATE ON page_revisions
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS page_revisions;