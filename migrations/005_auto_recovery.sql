CREATE TABLE auto_restart_attempts (
    incident_id TEXT PRIMARY KEY REFERENCES incidents(id) ON DELETE CASCADE,
    unit TEXT NOT NULL,
    attempted_at INTEGER NOT NULL
);
CREATE INDEX auto_restart_cooldown ON auto_restart_attempts(unit, attempted_at);
