-- name: InsertAuthAuditEvent :exec
INSERT INTO auth_audit_events (action, outcome, reason) VALUES (?, ?, ?);
