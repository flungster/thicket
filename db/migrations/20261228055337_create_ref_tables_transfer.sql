-- Export scopes and formats (specs/database.md §8.1)

-- migrate:up
CREATE TABLE ref_export_scope (
  key         text PRIMARY KEY CONSTRAINT ref_export_scope_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_export_scope (key, description) VALUES
  ('PAGE',       'Just the page'),
  ('PAGE_TREE',  'The page and its subpages'),
  ('SPACE',      'A whole space'),
  ('WORKSPACE',  'Every space in the workspace')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_export_format (
  key         text PRIMARY KEY CONSTRAINT ref_export_format_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_export_format (key, description) VALUES
  ('MARKDOWN_ZIP', 'Markdown files and attachments in a ZIP archive'),
  ('HTML',         'One self-contained HTML file'),
  ('PDF',          'A PDF document')
ON CONFLICT (key) DO NOTHING;

-- migrate:down
DROP TABLE IF EXISTS ref_export_format;
DROP TABLE IF EXISTS ref_export_scope;