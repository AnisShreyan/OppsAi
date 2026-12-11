-- +goose Up
ALTER TABLE administrators ADD COLUMN role TEXT NOT NULL DEFAULT 'administrator'
  CHECK (role IN ('administrator', 'viewer'));

-- +goose Down
ALTER TABLE administrators DROP COLUMN role;
