-- Baseline: link kinds (specs/database.md §4.1)

-- migrate:up
CREATE TABLE ref_link_kind (
  key         text PRIMARY KEY CONSTRAINT ref_link_kind_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_link_kind (key, description) VALUES
  ('WIKI',     '[[link]] in body'),
  ('MENTION',  '@user mention (reserved)'),
  ('EMBED',    'Embedded page or view'),
  ('PROPERTY', 'Link held in a property (reserved)')
ON CONFLICT (key) DO NOTHING;

-- migrate:down
DROP TABLE IF EXISTS ref_link_kind;