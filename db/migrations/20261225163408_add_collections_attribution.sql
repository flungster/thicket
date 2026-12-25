-- collection_schemas and collection_views are attributable (standards §1.1), but the M5-T01 migration omitted created_by / updated_by (R6-F01).
-- Additive and nullable: existing rows stay NULL; M5-T02a and M5-T04 set the values (Q-030).

-- migrate:up
ALTER TABLE collection_schemas
  ADD COLUMN created_by uuid NULL REFERENCES users(id),
  ADD COLUMN updated_by uuid NULL REFERENCES users(id);

ALTER TABLE collection_views
  ADD COLUMN created_by uuid NULL REFERENCES users(id),
  ADD COLUMN updated_by uuid NULL REFERENCES users(id);

-- migrate:down
ALTER TABLE collection_schemas DROP COLUMN updated_by;
ALTER TABLE collection_schemas DROP COLUMN created_by;

ALTER TABLE collection_views DROP COLUMN updated_by;
ALTER TABLE collection_views DROP COLUMN created_by;
