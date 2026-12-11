# Future Rust edition

The frontend uses the versioned HTTP contract and can be embedded by a future independent Rust service. Candidate tools are Axum, Tokio, Serde, SQLx, and rust-embed. Keep build dependencies confined to their respective language editions.

Use the shared OpenAPI, environment schema, and migration files. The current database records applied migrations in `goose_db_version`, stores token digests as raw 32-byte SHA-256 BLOBs, and stores expiries as Unix seconds. Passwords use Argon2id PHC strings with unpadded standard Base64 salt and derived key fields. Use opaque public IDs, UTC RFC 3339 API timestamps, and versioned future event, policy, backup, and encryption schemas. Avoid persisting language-specific serialization formats.

## Runtime v1 fixtures

The [shared fixtures](../contracts/fixtures/runtime-v1) live outside both implementations. They use disposable test identities and temporary private SQLite directories.

| Fixture | Behavior covered |
| --- | --- |
| `config.json` | Default and relative data paths, IPv4 and IPv6 loopback, log-level syntax, and rejected listener settings. |
| `http.json` | Embedded frontend, health and readiness, setup, cookie attributes, permission checks, expiry, error envelopes, and discovery preferences. A value such as `$setupToken` resolves to a value from the fixture or a prior CLI or HTTP step. |
| `sqlite.json` | Canonical migration 2 data with an Argon2id password vector, live and expired SHA-256 session vectors, and an audit row. The runner verifies upgrade through migration 5 and checks that a fresh SQLite backup can reopen on loopback with its session and setup preferences. |

Run the fixtures against the current Go build with `make test-compatibility`. The Python 3 runner also accepts a prebuilt executable and uses only its `setup`, `serve`, and `version` commands and the shared HTTP and SQL contracts.

```sh
python3 scripts/check-runtime-compatibility.py /path/to/opps
```

The Go reference passes this suite. Rust execution requires an independent backend that implements the same entry points. Before exposing runtime selection or migration, run the suite against both executables and verify each can open a backup produced by the other. Require exclusive database ownership during migration and rehearse restore and rollback after a failed switch.
