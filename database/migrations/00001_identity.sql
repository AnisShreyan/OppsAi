-- +goose Up
CREATE TABLE administrators (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  username TEXT NOT NULL,
  password_hash TEXT NOT NULL
) STRICT;

CREATE TABLE setup_token (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  digest BLOB NOT NULL CHECK (length(digest) = 32),
  expires_at INTEGER NOT NULL
) STRICT;

CREATE TABLE sessions (
  digest BLOB PRIMARY KEY NOT NULL CHECK (length(digest) = 32),
  administrator_id INTEGER NOT NULL REFERENCES administrators(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL
) STRICT;

CREATE INDEX sessions_expiration ON sessions(expires_at);

-- +goose Down
DROP TABLE sessions;
DROP TABLE setup_token;
DROP TABLE administrators;
