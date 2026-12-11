-- name: SetupRequired :one
SELECT CAST(NOT EXISTS(SELECT 1 FROM administrators WHERE id = 1) AS INTEGER);

-- name: CheckSetupToken :one
SELECT CAST(EXISTS(SELECT 1 FROM setup_token WHERE id = 1 AND digest = CAST(sqlc.arg(digest) AS BLOB) AND expires_at > CAST(sqlc.arg(now) AS INTEGER)) AS INTEGER);

-- name: IssueSetupToken :execrows
INSERT INTO setup_token (id, digest, expires_at)
SELECT 1, CAST(sqlc.arg(digest) AS BLOB), CAST(sqlc.arg(expires_at) AS INTEGER) WHERE NOT EXISTS (SELECT 1 FROM administrators WHERE id = 1)
ON CONFLICT (id) DO UPDATE SET digest = excluded.digest, expires_at = excluded.expires_at;

-- name: ConsumeSetupToken :execrows
DELETE FROM setup_token WHERE id = 1 AND digest = CAST(sqlc.arg(digest) AS BLOB) AND expires_at > CAST(sqlc.arg(now) AS INTEGER);

-- name: CreateAdministrator :exec
INSERT INTO administrators (id, username, password_hash, setup_complete) VALUES (1, ?, ?, 0);

-- name: CompleteSetup :execrows
UPDATE administrators SET setup_complete = 1,
  discovery_sources = CASE WHEN setup_complete = 0 THEN CAST(sqlc.narg(discovery_sources) AS TEXT) ELSE discovery_sources END
WHERE id = 1 AND role = sqlc.arg(role)
AND EXISTS (
  SELECT 1 FROM sessions
  WHERE administrator_id = administrators.id AND digest = sqlc.arg(digest)
  AND expires_at > unixepoch()
);

-- name: AdministratorPasswordHash :one
SELECT password_hash FROM administrators WHERE id = 1 AND username = ?;

-- name: UpdateAdministratorPassword :execrows
UPDATE administrators SET password_hash = ? WHERE id = 1;

-- name: SessionPasswordHash :one
SELECT administrators.password_hash, administrators.role FROM sessions
JOIN administrators ON administrators.id = sessions.administrator_id
WHERE sessions.digest = ? AND sessions.expires_at > ?;

-- name: ChangeAdministratorPassword :execrows
UPDATE administrators SET password_hash = sqlc.arg(new_hash)
WHERE id = 1 AND password_hash = sqlc.arg(current_hash) AND role = sqlc.arg(role)
AND EXISTS (
  SELECT 1 FROM sessions
  WHERE administrator_id = administrators.id AND digest = sqlc.arg(digest)
  AND expires_at > sqlc.arg(now)
);

-- name: CreateSession :execrows
INSERT INTO sessions (digest, administrator_id, expires_at)
SELECT CAST(sqlc.arg(digest) AS BLOB), id, CAST(sqlc.arg(expires_at) AS INTEGER)
FROM administrators
WHERE id = 1 AND password_hash = sqlc.arg(password_hash);

-- name: DeleteAdministratorSessions :exec
DELETE FROM sessions WHERE administrator_id = 1;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= ?;

-- name: SessionPrincipal :one
SELECT administrators.username, administrators.role, administrators.setup_complete, administrators.discovery_sources FROM sessions
JOIN administrators ON administrators.id = sessions.administrator_id
WHERE sessions.digest = ? AND sessions.expires_at > ?;

-- name: DeleteSession :execrows
DELETE FROM sessions WHERE digest = ?;
