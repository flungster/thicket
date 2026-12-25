-- Import sources (specs/database.md §7.4)

-- migrate:up
CREATE TABLE ref_import_source (
  key         text PRIMARY KEY CONSTRAINT ref_import_source_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_import_source (key, description) VALUES
  ('THICKET', 'Thicket Markdown export'),
  ('MARKDOWN', 'Plain Markdown files'),
  ('OBSIDIAN', 'Obsidian vault'),
  ('NOTION', 'Notion export'),
  ('CSV', 'Comma-separated values')
ON CONFLICT (key) DO NOTHING;

-- migrate:down
DROP TABLE IF EXISTS ref_import_source;