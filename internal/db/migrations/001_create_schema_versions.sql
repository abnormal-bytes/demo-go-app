-- +goose Up
CREATE TABLE schema_versions (
  version BIGINT PRIMARY KEY,
  description TEXT NOT NULL DEFAULT '',
  applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO schema_versions (version, description)
VALUES (1, 'initial service schema');

-- +goose Down
DROP TABLE schema_versions;
