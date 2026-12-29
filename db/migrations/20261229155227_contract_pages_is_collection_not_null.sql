-- contract: DB§9.1 — contract pages.is_collection after the M6 expand
-- (add_pages_is_collection) and one full minor release of writes.

-- migrate:up

-- Backfill first, so the check never fails on an upgrade with data
-- (M7-T04). Every write since the expand sets the column; NULL can only
-- survive on rows the old default missed.
UPDATE pages SET is_collection = false WHERE is_collection IS NULL;

ALTER TABLE pages ADD CONSTRAINT pages_is_collection_nn_chk CHECK (is_collection IS NOT NULL) NOT VALID;
ALTER TABLE pages VALIDATE CONSTRAINT pages_is_collection_nn_chk;
ALTER TABLE pages ALTER COLUMN is_collection SET NOT NULL;
ALTER TABLE pages DROP CONSTRAINT pages_is_collection_nn_chk;

-- migrate:down

ALTER TABLE pages ALTER COLUMN is_collection DROP NOT NULL;