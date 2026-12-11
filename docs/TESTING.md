# Testing

`make check` runs Go handler, auth, and migration tests, vet and gofmt checks, Svelte type checks, Vitest, and contract consistency checks. `make race` repeats the Go tests with race detection. The auth tests cover token rotation, expiry, atomic administrator creation across connections, session expiry, and credential hashing. The handler tests exercise host and origin validation, setup, login, revocation, rate limits, readiness failures, and authenticated host inspection.

Install Chromium with `npm --prefix frontend exec -- playwright install chromium`, then run `make test-e2e` as a normal user. It runs the embedded binary with a temporary SQLite directory on loopback port 18080 and verifies setup, authentication, telemetry, theme persistence, a mobile-sized viewport, and logout.

`make test-compatibility` exercises the shared runtime fixtures against Go. Use `make test-rust-compatibility` for Rust. Both test configuration, HTTP and session behavior, a legacy SQLite upgrade, and reopening an isolated backup. To run the dashboard browser suite against the Rust build, set `OPPS_TEST_BINARY` to its absolute path and run `npm --prefix frontend run test:e2e`. [Runtime fixtures](RUST_EDITION.md#runtime-v1-fixtures)

The Go CI job also regenerates SQL queries, runs the browser and runtime compatibility suites, and builds Linux AMD64 and ARM64. Run release and installation integration tests on disposable Linux machines. Cross-runtime parity and rollback are release gates for Rust runtime selection. [Project status](../PROJECT_STATUS.md)
