CREATE TABLE project_http_checks (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    revision TEXT NOT NULL,
    port INTEGER NOT NULL CHECK (port BETWEEN 1024 AND 65535),
    path TEXT NOT NULL,
    checked_at INTEGER,
    http_status INTEGER CHECK (http_status BETWEEN 0 AND 599),
    failures INTEGER NOT NULL DEFAULT 0 CHECK (failures BETWEEN 0 AND 2)
);
