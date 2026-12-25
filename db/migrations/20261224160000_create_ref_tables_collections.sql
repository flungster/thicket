-- Baseline: collection reference tables (specs/database.md §7.1)

-- migrate:up
CREATE TABLE ref_property_type (
  key         text PRIMARY KEY CONSTRAINT ref_property_type_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_property_type (key, description) VALUES
  ('TEXT',        'Free text'),
  ('NUMBER',      'Number'),
  ('SELECT',      'Single select option'),
  ('MULTI_SELECT', 'Multiple select options'),
  ('STATUS',      'Status select option'),
  ('DATE',        'Date or date-time'),
  ('CHECKBOX',    'Checked or not'),
  ('URL',         'Link with optional label'),
  ('PERSON',      'Space member'),
  ('PAGE_LINK',   'Link to a page')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_view_type (
  key         text PRIMARY KEY CONSTRAINT ref_view_type_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_view_type (key, description) VALUES
  ('TABLE', 'Table grid'),
  ('BOARD', 'Board grouped by a select property')
ON CONFLICT (key) DO NOTHING;

-- Operators, directions and colors live inside jsonb view definitions, so no
-- table has a foreign key to them; they are still reference tables so the code
-- constants are generated and the API validates every value (DB§7.1).
CREATE TABLE ref_filter_operator (
  key         text PRIMARY KEY CONSTRAINT ref_filter_operator_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_filter_operator (key, description) VALUES
  ('EQ',          'Equals'),
  ('NEQ',         'Does not equal'),
  ('CONTAINS',    'Contains'),
  ('NOT_CONTAINS', 'Does not contain'),
  ('STARTS_WITH', 'Starts with'),
  ('GT',          'Greater than'),
  ('GTE',         'Greater than or equal'),
  ('LT',          'Less than'),
  ('LTE',         'Less than or equal'),
  ('IN',          'Is any of'),
  ('NOT_IN',      'Is none of'),
  ('IS_EMPTY',    'Is empty'),
  ('IS_NOT_EMPTY', 'Is not empty')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_sort_direction (
  key         text PRIMARY KEY CONSTRAINT ref_sort_direction_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_sort_direction (key, description) VALUES
  ('ASC',  'Ascending'),
  ('DESC', 'Descending')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_option_color (
  key         text PRIMARY KEY CONSTRAINT ref_option_color_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_option_color (key, description) VALUES
  ('GRAY',   'Gray'),
  ('BROWN',  'Brown'),
  ('ORANGE', 'Orange'),
  ('YELLOW', 'Yellow'),
  ('GREEN',  'Green'),
  ('BLUE',   'Blue'),
  ('PURPLE', 'Purple'),
  ('PINK',   'Pink'),
  ('RED',    'Red')
ON CONFLICT (key) DO NOTHING;

-- New job kind: update rows after a select option is renamed (DB§7.1).
INSERT INTO ref_job_kind (key, description) VALUES
  ('COLLECTION_OPTION_RENAME', 'Update rows after an option is renamed')
ON CONFLICT (key) DO NOTHING;

-- migrate:down
DELETE FROM ref_job_kind WHERE key = 'COLLECTION_OPTION_RENAME';
DROP TABLE IF EXISTS ref_option_color;
DROP TABLE IF EXISTS ref_sort_direction;
DROP TABLE IF EXISTS ref_filter_operator;
DROP TABLE IF EXISTS ref_view_type;
DROP TABLE IF EXISTS ref_property_type;