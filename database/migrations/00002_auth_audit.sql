-- +goose Up
CREATE TABLE auth_audit_events (
  id INTEGER PRIMARY KEY,
  occurred_at INTEGER NOT NULL DEFAULT (unixepoch()),
  action TEXT NOT NULL CHECK (action IN (
    'setup_token_issue', 'administrator_setup', 'login', 'logout', 'password_change', 'password_reset'
  )),
  outcome TEXT NOT NULL CHECK (outcome IN ('succeeded', 'denied')),
  reason TEXT CHECK (reason IN (
    'invalid_credentials', 'invalid_input', 'invalid_session', 'setup_complete', 'setup_required'
  )),
  CHECK ((outcome = 'succeeded') = (reason IS NULL))
) STRICT;

-- +goose Down
DROP TABLE auth_audit_events;
