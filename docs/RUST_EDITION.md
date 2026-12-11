# Future Rust edition

The frontend uses the versioned HTTP contract and can be embedded by a future independent Rust service. Candidate tools are Axum, Tokio, Serde, SQLx, and rust-embed. Keep build dependencies confined to their respective language editions.

Use the shared OpenAPI, environment schema, and migration files. Agree on on-disk types, migration version tracking, the Argon2id hash format, SHA-256 token bytes, cookie behavior, and API error codes. Use opaque public IDs, UTC RFC 3339 API timestamps, Unix seconds for current SQL expiry fields, and versioned future event, policy, backup, and encryption schemas. Avoid persisting language-specific serialization formats.

Run identical fixtures and black-box contract tests against both executables. Require backup verification and an operator-tested restore before switching. Migrate with exclusive database ownership and support rollback only after verifying shared schema compatibility and failure recovery.
