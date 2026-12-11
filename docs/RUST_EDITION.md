# Rust edition

The independent Rust service uses Axum, Tokio, Serde, and rusqlite with bundled SQLite. It embeds the shared Svelte build and serves the versioned API on a numeric loopback address. It provides the same `serve`, `setup`, `reset-password`, and `version` commands as the Go edition. The Rust build uses Cargo and the shared frontend build.

Both backends use the shared OpenAPI, environment settings, and migration files. Rust reads defaults from the environment schema and translates the shared SQL query parameters at build time. The database records applied migrations in `goose_db_version`, stores token digests as raw 32-byte SHA-256 BLOBs, and stores expiries as Unix seconds. Passwords use Argon2id PHC strings with unpadded standard Base64 salt and derived key fields.

## Build and run

Install Rust 1.88 or later, a C compiler for bundled SQLite, Node.js, npm, and Make. Run these commands from the repository root as a normal user. Use a fresh private directory for the Rust instance.

```sh
npm --prefix frontend ci
make build-rust
OPPS_DATA_DIR=.data-rust ./implementations/rust/target/release/opps serve
```

In another terminal, run setup against the same directory and open the loopback dashboard.

```sh
OPPS_DATA_DIR=.data-rust ./implementations/rust/target/release/opps setup
```

## Runtime v1 fixtures

The [shared fixtures](../contracts/fixtures/runtime-v1) live outside both implementations. They use disposable test identities and temporary private SQLite directories.

| Fixture | Behavior covered |
| --- | --- |
| `config.json` | Default and relative data paths, IPv4 and IPv6 loopback, log-level syntax, and rejected listener settings. |
| `http.json` | Embedded frontend, health and readiness, setup, cookie attributes, permission checks, expiry, error envelopes, and discovery preferences. A value such as `$setupToken` resolves to a value from the fixture or a prior CLI or HTTP step. |
| `sqlite.json` | Canonical migration 2 data with an Argon2id password vector, live and expired SHA-256 session vectors, and an audit row. The runner verifies upgrade through migration 5 and checks that a fresh SQLite backup can reopen on loopback with its session and setup preferences. |

Run `make test-compatibility` for Go or `make test-rust-compatibility` for Rust. The Python 3 runner also accepts a prebuilt executable and uses only its `setup`, `serve`, and `version` commands and the shared HTTP and SQL contracts.

```sh
python3 scripts/check-runtime-compatibility.py /path/to/opps
```

Both executables pass this suite. Each also opened a disposable SQLite backup produced by the other and preserved the existing session and discovery preferences. Installer selection and production migration still require broader parity and a recovery rehearsal after an interrupted switch.
