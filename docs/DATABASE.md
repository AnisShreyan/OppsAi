# Database

SQLite opens `opps.sqlite3` in the private data directory with WAL mode, per-connection foreign keys, a 5-second busy timeout, and one connection per process. Startup serializes migrations using an advisory local-file lock. Keep the database and its sidecars on a local filesystem. [SQLite WAL](https://www.sqlite.org/wal.html) · [Goose provider](https://pressly.github.io/goose/documentation/provider/)

The initial migration creates a singleton administrator, a singleton setup token, and indexed sessions. Tokens are stored as SHA-256 digests and passwords as salted Argon2id strings. Dates in SQLite are Unix seconds in UTC. Token consumption and administrator creation happen in the same write transaction.

Migration 00003 adds the stored role with an `administrator` default, which preserves existing accounts and sessions. Session lookups join the account and resolve its current role. See the [permission matrix](SECURITY_ARCHITECTURE.md#phase-02-permissions).

Migration 00004 adds the setup completion flag. Existing accounts start with the review complete. A newly created administrator starts with the review pending. The completion update checks the live session and its role in the same statement that saves the flag.

Migration 00005 adds a nullable `discovery_sources` column to the singleton setup record. `NULL` keeps the default dashboard panels for upgraded or skipped setups. A selected JSON array is stored with setup completion. The empty array represents an explicit choice to hide all optional inventory panels.

Use new versioned SQL files for schema changes. Plan settings, servers, projects and resources, environment variables, containers, deployments and events, domains, database connections, metrics, incidents and events, AI providers, chats and messages, tool executions, approvals, knowledge documents and chunks, automation rules, jobs, backups, notifications, and wider audit coverage when their modules arrive.

Test the SQLite online-backup API or `VACUUM INTO` and verify snapshots with `PRAGMA integrity_check` plus a restore rehearsal before supporting live backups. Encrypt infrastructure secrets using a versioned authenticated-encryption envelope with a separately protected key and a rotation procedure before storing them.

## Authentication audit

Migration 00002 adds `auth_audit_events` to new and existing data directories. Each row stores an event ID, a UTC Unix timestamp, an allowlisted action and outcome, and an optional fixed reason code. The table records setup-token issuance, administrator setup, login, logout that removes a session, browser password changes, and local password resets. Denials that reach the authentication service are recorded with their reason code. Requests first pass the existing HTTP origin, body validation, session, and rate limit checks where applicable.

On the host, inspect recent events as the service user with a read-only SQLite client. Run from the server's working directory if you use a relative data path.

```sh
sqlite3 -readonly "${OPPS_DATA_DIR:-.data}/opps.sqlite3" \
  "SELECT id, datetime(occurred_at, 'unixepoch') AS occurred_at_utc, action, outcome, reason
   FROM auth_audit_events ORDER BY id DESC LIMIT 50;"
```

Successful changes and their audit rows commit together. Audit retention and review controls remain pending.
