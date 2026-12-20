-- Identity: users, sessions, invites (specs/database.md §2.1)

-- migrate:up
CREATE TABLE users (
  id            uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  deleted_at    timestamptz NULL,
  email         citext NOT NULL CHECK (char_length(email) <= 320),
  username      citext NOT NULL CHECK (username ~ '^[a-zA-Z0-9_.-]{2,40}$'),
  display_name  text   NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 100),
  password_hash text   NULL,          -- argon2id PHC string; NULL only for future SSO-only users
  role_key      text   NOT NULL DEFAULT 'MEMBER' REFERENCES ref_user_role(key),
  disabled_at   timestamptz NULL,
  last_login_at timestamptz NULL
);
CREATE UNIQUE INDEX users_email_live_uq ON users (email) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX users_username_live_uq ON users (username) WHERE deleted_at IS NULL;

CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE settings ADD CONSTRAINT settings_updated_by_fk FOREIGN KEY (updated_by) REFERENCES users(id);
ALTER TABLE jobs     ADD CONSTRAINT jobs_created_by_fk     FOREIGN KEY (created_by) REFERENCES users(id);

CREATE TABLE sessions (
  id           uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  deleted_at   timestamptz NULL,
  user_id      uuid        NOT NULL REFERENCES users(id),
  token_hash   bytea       NOT NULL,  -- sha256 of the 32-byte random token
  expires_at   timestamptz NOT NULL,
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  user_agent   text        NULL,
  ip           inet        NULL
);
CREATE UNIQUE INDEX sessions_token_hash_live_uq ON sessions (token_hash) WHERE deleted_at IS NULL;
CREATE INDEX sessions_user_idx ON sessions (user_id) WHERE deleted_at IS NULL;

CREATE TRIGGER sessions_set_updated_at BEFORE UPDATE ON sessions
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE invites (
  id          uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  deleted_at  timestamptz NULL,
  token_hash  bytea       NOT NULL,
  role_key    text        NOT NULL DEFAULT 'MEMBER' REFERENCES ref_user_role(key),
  email       citext      NULL,       -- optional: restrict invite to this address
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz NULL,
  used_by     uuid        NULL REFERENCES users(id),
  created_by  uuid        NOT NULL REFERENCES users(id)
);
CREATE UNIQUE INDEX invites_token_hash_live_uq ON invites (token_hash) WHERE deleted_at IS NULL;

CREATE TRIGGER invites_set_updated_at BEFORE UPDATE ON invites
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS invites;
DROP TABLE IF EXISTS sessions;
ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_created_by_fk;
ALTER TABLE settings DROP CONSTRAINT IF EXISTS settings_updated_by_fk;
DROP TABLE IF EXISTS users;