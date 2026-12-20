CREATE TABLE project_rag (
    folder TEXT PRIMARY KEY REFERENCES projects(path) ON DELETE CASCADE,
    fingerprint TEXT NOT NULL,
    model TEXT NOT NULL,
    chunks BLOB NOT NULL
);
