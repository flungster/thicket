-- Baseline: settings and jobs (specs/database.md §1.3)

-- migrate:up
CREATE TABLE settings (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  key        text  NOT NULL CHECK (key ~ '^[a-z][a-z0-9_.]*$'),
  value      jsonb NOT NULL,
  updated_by uuid  NULL            -- FK added in 2.1 once users exists
);
CREATE UNIQUE INDEX settings_key_live_uq ON settings (key) WHERE deleted_at IS NULL;

CREATE TRIGGER settings_set_updated_at BEFORE UPDATE ON settings
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE jobs (
  id              uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  deleted_at      timestamptz NULL,
  job_kind_key    text NOT NULL REFERENCES ref_job_kind(key),
  job_status_key  text NOT NULL DEFAULT 'QUEUED' REFERENCES ref_job_status(key),
  payload         jsonb NOT NULL DEFAULT '{}'::jsonb,
  run_at          timestamptz NOT NULL DEFAULT now(),
  started_at      timestamptz NULL,
  finished_at     timestamptz NULL,
  attempts        integer NOT NULL DEFAULT 0,
  max_attempts    integer NOT NULL DEFAULT 5,
  last_error      text NULL,
  locked_by       text NULL,
  result          jsonb NULL,
  created_by      uuid NULL            -- FK added in 2.1
);
CREATE INDEX jobs_claim_idx ON jobs (job_status_key, run_at) WHERE deleted_at IS NULL;

CREATE TRIGGER jobs_set_updated_at BEFORE UPDATE ON jobs
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS settings;
