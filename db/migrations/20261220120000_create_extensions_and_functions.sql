-- Baseline: extensions and shared functions (specs/database.md §1.1)

-- migrate:up
CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;

CREATE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END $$;

-- English stemming with accent folding. The regconfig-typed to_tsvector() is IMMUTABLE,
-- so it can be used in a generated column.
CREATE TEXT SEARCH CONFIGURATION thicket_search (COPY = english);
ALTER TEXT SEARCH CONFIGURATION thicket_search
  ALTER MAPPING FOR asciiword, asciihword, hword_asciipart, word, hword, hword_part
  WITH unaccent, english_stem;

-- migrate:down
DROP TEXT SEARCH CONFIGURATION IF EXISTS thicket_search;
DROP FUNCTION IF EXISTS set_updated_at();
DROP EXTENSION IF EXISTS unaccent;
DROP EXTENSION IF EXISTS pg_trgm;
DROP EXTENSION IF EXISTS citext;
