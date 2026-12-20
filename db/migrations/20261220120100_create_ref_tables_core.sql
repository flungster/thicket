-- Baseline: core reference tables (specs/database.md §1.2)

-- migrate:up
CREATE TABLE ref_user_role (
  key         text PRIMARY KEY CONSTRAINT ref_user_role_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_user_role (key, description) VALUES
  ('ADMIN',  'Manages users, settings and all spaces'),
  ('MEMBER', 'Regular user')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_signup_mode (
  key         text PRIMARY KEY CONSTRAINT ref_signup_mode_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_signup_mode (key, description) VALUES
  ('INVITE_ONLY', 'Users join through invite links'),
  ('OPEN',        'Anyone can sign up'),
  ('DISABLED',    'No new accounts')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_space_visibility (
  key         text PRIMARY KEY CONSTRAINT ref_space_visibility_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_space_visibility (key, description) VALUES
  ('PRIVATE',  'Only members'),
  ('MEMBERS',  'All signed-in users can read'),
  ('PUBLIC',   'Published as a public read-only wiki')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_space_role (
  key         text PRIMARY KEY CONSTRAINT ref_space_role_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_space_role (key, description) VALUES
  ('OWNER',  'Full control including membership'),
  ('EDITOR', 'Create and edit pages'),
  ('VIEWER', 'Read only')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_job_kind (
  key         text PRIMARY KEY CONSTRAINT ref_job_kind_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_job_kind (key, description) VALUES
  ('PURGE',             'Retention purge'),
  ('SEARCH_INDEX',      'Update search index'),
  ('RENAME_LINKS',      'Rewrite link text after rename'),
  ('BACKFILL',          'Data backfill for a migration'),
  ('EXPORT',            'Export'),
  ('IMPORT',            'Import'),
  ('BACKUP',            'Database and files backup'),
  ('COLLECTION_RETYPE', 'Convert property values after a type change')
ON CONFLICT (key) DO NOTHING;

CREATE TABLE ref_job_status (
  key         text PRIMARY KEY CONSTRAINT ref_job_status_key_chk CHECK (key ~ '^[A-Z][A-Z0-9_]*$'),
  description text NOT NULL
);
INSERT INTO ref_job_status (key, description) VALUES
  ('QUEUED',    'Waiting to run'),
  ('RUNNING',   'Currently running'),
  ('SUCCEEDED', 'Finished successfully'),
  ('FAILED',    'Finished with an error'),
  ('CANCELLED', 'Cancelled before finishing')
ON CONFLICT (key) DO NOTHING;

-- migrate:down
DROP TABLE IF EXISTS ref_job_status;
DROP TABLE IF EXISTS ref_job_kind;
DROP TABLE IF EXISTS ref_space_role;
DROP TABLE IF EXISTS ref_space_visibility;
DROP TABLE IF EXISTS ref_signup_mode;
DROP TABLE IF EXISTS ref_user_role;
