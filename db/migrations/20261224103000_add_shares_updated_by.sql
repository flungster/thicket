-- shares.updated_by: shares are patchable (password, expiry), and an
-- attributable table carries created_by / updated_by (standards §1.1).
-- Additive and nullable: existing rows keep NULL, no backfill needed (R5-F01).

-- migrate:up
ALTER TABLE shares ADD COLUMN updated_by uuid NULL REFERENCES users(id);

-- migrate:down
ALTER TABLE shares DROP COLUMN updated_by;