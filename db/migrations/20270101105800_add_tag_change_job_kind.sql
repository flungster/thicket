-- migrate:up

-- New job kind: rewrite pages' tags after an admin renames, merges or
-- deletes a tag (API§2.6 "Tag changes", specs/polish.md story 31).
INSERT INTO ref_job_kind (key, description) VALUES
  ('TAG_CHANGE', 'Rewrite pages after a tag is renamed, merged or deleted')
ON CONFLICT (key) DO NOTHING;

-- migrate:down
DELETE FROM ref_job_kind WHERE key = 'TAG_CHANGE';