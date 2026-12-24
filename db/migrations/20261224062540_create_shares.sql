-- Sharing: shares (specs/database.md §6.1)

-- migrate:up
CREATE TABLE shares (
  id            uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  deleted_at    timestamptz NULL,
  -- Kept readable so editors can copy the link again (Q-021 #7).
  token         text        NOT NULL,
  page_id       uuid        NOT NULL REFERENCES pages(id),
  password_hash text        NULL,
  expires_at    timestamptz NULL,
  created_by    uuid        NOT NULL REFERENCES users(id)
);

CREATE UNIQUE INDEX shares_token_live_uq ON shares (token) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX shares_page_id_live_uq ON shares (page_id) WHERE deleted_at IS NULL;

CREATE TRIGGER shares_set_updated_at BEFORE UPDATE ON shares
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS shares;