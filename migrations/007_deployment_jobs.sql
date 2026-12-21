CREATE TABLE project_deployment_jobs (
    project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'ready', 'failed')),
    updated_at INTEGER NOT NULL,
    message TEXT NOT NULL DEFAULT ''
);
