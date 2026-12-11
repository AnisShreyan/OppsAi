-- +goose Up
ALTER TABLE administrators ADD COLUMN setup_complete INTEGER NOT NULL DEFAULT 1
  CHECK (setup_complete IN (0, 1));

-- +goose Down
ALTER TABLE administrators DROP COLUMN setup_complete;
