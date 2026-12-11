-- +goose Up
ALTER TABLE administrators ADD COLUMN discovery_sources TEXT
  CHECK (discovery_sources IS NULL OR (json_valid(discovery_sources) AND json_type(discovery_sources) = 'array'));

-- +goose Down
ALTER TABLE administrators DROP COLUMN discovery_sources;
