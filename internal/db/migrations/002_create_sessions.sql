-- +goose Up
-- Server-side browser sessions (internal/auth/pgstore). id_hash is the SHA-256 of
-- the cookie value, never the value itself. The lower fillfactor leaves room for
-- in-place updates, because activity is recorded by updating last_seen_at and
-- idle_expires_at.
CREATE TABLE sessions (
  id_hash             TEXT PRIMARY KEY,
  user_id             TEXT NOT NULL DEFAULT '',
  role                TEXT NOT NULL DEFAULT '',
  csrf_token          TEXT NOT NULL,
  created_at          TIMESTAMPTZ NOT NULL,
  authenticated_at    TIMESTAMPTZ,
  last_seen_at        TIMESTAMPTZ NOT NULL,
  idle_expires_at     TIMESTAMPTZ NOT NULL,
  absolute_expires_at TIMESTAMPTZ NOT NULL
) WITH (fillfactor = 80);

-- "Sign out everywhere" looks sessions up by user.
CREATE INDEX sessions_user_id_idx ON sessions (user_id) WHERE user_id <> '';

-- +goose Down
DROP TABLE sessions;
