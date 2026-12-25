-- Expand step: pages.is_collection (specs/database.md §7.2).
-- Nullable with a default, so old code keeps working. The contract step
-- (SET NOT NULL via the check-constraint recipe) happens in M7-T04 (DB§9.1).

-- migrate:up
ALTER TABLE pages ADD COLUMN is_collection boolean NULL DEFAULT false;

-- migrate:down
ALTER TABLE pages DROP COLUMN is_collection;