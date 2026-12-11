# Testing

`make check` runs Go handler, auth, and migration tests, vet and gofmt checks, Svelte type checks, Vitest, and contract consistency checks. `make race` repeats the Go tests with race detection. The auth tests cover token rotation, expiry, atomic administrator creation across connections, session expiry, and credential hashing. The handler tests exercise host and origin validation, setup, login, revocation, rate limits, readiness failures, and authenticated host inspection.

Install Chromium with `npm --prefix frontend exec -- playwright install chromium`, then run `make test-e2e` as a normal user. It runs the embedded binary with a temporary SQLite directory on loopback port 18080 and verifies setup, authentication, telemetry, theme persistence, a mobile-sized viewport, and logout.

CI also regenerates SQL queries and builds Linux AMD64 and ARM64. Run release and installation integration tests on disposable Linux machines. Signed-install, upgrade, rollback, and Rust compatibility tests are future gates. See [project status](../PROJECT_STATUS.md) for verified results.
