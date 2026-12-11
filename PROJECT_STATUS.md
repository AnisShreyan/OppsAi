# Opps AI project status

Opps AI is a self-hosted infrastructure control plane. The Go and Rust backends each run as one unprivileged process with embedded SQLite and a Svelte dashboard. Current version is **0.1.0-dev**. Phase 01 is implemented and verified locally. Phase 02 includes loopback authentication, role-based permissions, browser password changes, local password recovery, persistent authentication auditing, and a first-run wizard for the current integrations. See [Roadmap](ROADMAP.md) and the [334-feature matrix](docs/FEATURE_MATRIX.md).

## Completed

- [x] FOUNDATION-001 — Established the repository layout, Go module, Svelte app, shared contracts, and development workflow.
- [x] FOUNDATION-002 — Implemented Go startup and graceful shutdown, structured logs, API error envelopes, request IDs, panic recovery, headers, health, readiness, and version.
- [x] FOUNDATION-003 — Verified private SQLite, embedded Goose migrations, sqlc queries, WAL, foreign keys, and concurrent initialization.
- [x] FOUNDATION-004 — Built and served the responsive dashboard with light and dark themes and authenticated host readings.
- [x] FOUNDATION-005 — Built standalone macOS ARM64 and Linux AMD64/ARM64 binaries. Verified Linux artifact checksums and the macOS binary in Chromium.
- [x] FOUNDATION-006 — Added local validation, browser and race tests, benchmarks, documentation, and the draft Linux installer and service templates.
- [x] FOUNDATION-007 — Published `dd317f8` to `origin/main` and verified its hosted GitHub Actions `Check` workflow passed. [Workflow run](https://github.com/AnisShreyan/OppsAi/actions/runs/48826603843)
- [x] AUTH-001 — Verified one-time token expiry and rotation, concurrent setup, Argon2id, session expiry, login and logout, origin checks, and throttling.
- [x] AUTH-002 — Verified `opps reset-password` with hidden password confirmation and atomic session revocation. Concurrent logins check the verified hash at session creation.
- [x] AUTH-003 — Verified administrator and viewer permissions on authenticated routes, including existing sessions and a role check inside the password change transaction.
- [x] AUTH-004 — Verified browser password changes with current-password confirmation and atomic revocation of all sessions.
- [x] AUTH-005 — Verified persistent authentication audit events with fixed metadata and atomic authentication state changes.
- [x] AUTH-006 — Verified token validation, administrator creation, signed-in server and security review, skippable integrations, and durable setup completion.
- [x] HOST-001 — Verified authenticated readings for CPU usage, memory, data disk, uptime, OS, hostname, and architecture.
- [x] HOST-002 — Verified the Go binary, shipped systemd unit, and authenticated service discovery and details on Ubuntu 24.04 LTS AMD64 and ARM64 guests.
- [x] HOST-003 — Added 1-, 5-, and 15-minute load averages and local network interfaces to the authenticated server snapshot and dashboard.
- [x] HOST-004 — Added a paginated, read-only process inventory under `server:read` with PID, name, state, CPU usage, and resident memory.
- [x] HOST-005 — Added a read-only inventory of local TCP listening sockets under `server:read`.
- [x] HOST-006 — Added read-only discovery of loaded and installed systemd services under `server:read`.
- [x] HOST-007 — Added read-only systemd service details under `server:read` with unit states and available process and resource counters.
- [x] INTEGRATION-001 — Added a skippable AI step and saved dashboard discovery choices for supported local inventories during first-run setup.
- [x] RELEASE-001 — Verified locally signed installation, update, removal, and recovery on Ubuntu 24.04 LTS AMD64 and ARM64 guests.
- [x] RUNTIME-001 — Defined shared runtime compatibility fixtures and verified them against the Go reference executable.
- [x] P21-001 — Built the independent Rust backend with the shared dashboard, HTTP API, environment settings, and SQLite migrations. Verified the runtime fixtures on macOS and Ubuntu ARM64.

## Pending and blocked

- [ ] P21-011 — Complete broader feature parity and interrupted migration recovery testing. Both runtimes passed the shared fixtures and opened disposable backups produced by the other.

## Technical debt, known issues, and security

Credential throttling is in-process. Expired sessions are rejected immediately and old rows are cleaned up on successful login. The permission model applies to the current single account. In-app role assignment and multiple accounts are pending. Audit records are available through local SQLite queries. Audit retention and application-level review controls remain pending. The current loopback cookie is HttpOnly and SameSite=Strict, with expiry and server-side revocation. A production TLS and proxy boundary remains to be designed. No privileged helper or provider credentials are active. See [known issues](docs/KNOWN_ISSUES.md) and [the threat model](docs/THREAT_MODEL.md).

## Verification and measurements

| Check | Result |
| --- | --- |
| `make setup` | Clean npm install and Go module download passed. |
| Go dependencies and generated queries | `go mod verify` and `sqlc diff` passed. |
| `make check` | Go packages, vet and formatting, Svelte strict type checking, 2 Vitest tests, 16 API operations and 3 configuration keys passed. |
| `make race` | Passed for API, authentication, config, database, and server packages. |
| `make test-e2e` | Both embedded Chromium flows passed. Covers first-run defaults and custom discovery choices, host inventories, Linux service fixtures, password changes, and sign-out. |
| `make test-compatibility` | Passed against the Go executable. Verified eight configuration cases, the HTTP setup and cookie contracts, legacy migration 2 through 5, synthetic Argon2id and SHA-256 vectors, viewer permissions, and isolated SQLite backup restore with a live session and discovery preferences. |
| Rust backend | Formatting, Clippy with warnings denied, and three Rust tests passed. The shared runtime suite passed on macOS and Ubuntu 24.04.5 LTS ARM64. Both Chromium flows passed against Rust on macOS. The Linux run verified a live TCP listener, process pagination, and systemd inventory and detail. A macOS terminal smoke test confirmed hidden CLI password entry, restored terminal echo, and session revocation. |
| Backup interchange | On macOS, Go and Rust each opened an isolated SQLite backup produced by the other while preserving the original session and discovery preferences. |
| GitHub Actions | The hosted `Check` workflow passed on published `main` commit `dd317f8`. Setup, Go and frontend checks, race tests, generated SQL verification, Chromium end-to-end tests, and Linux release builds all passed. [Workflow run](https://github.com/AnisShreyan/OppsAi/actions/runs/48826603843) |
| Browser password change | Go tests passed for origin and session checks, wrong and invalid credentials, rollback after failed session deletion, and stale hash and session checks. Chromium confirmed revocation across two sessions, rejection of the old password, and sign-in with the new one. |
| Password reset | Go integration coverage passed for transaction rollback, invalid passwords, concurrent login, and stale-hash rejection. A macOS terminal smoke test verified hidden input, cancellation, terminal restoration, session revocation, and sign-in with the replacement password on a running server. |
| Authentication audit | Go tests verified restart persistence, fixed event fields, rollback when an audit insert fails, and migration from an existing SQLite schema with active identity data. Verified the documented read-only SQLite query against an event from the setup command. |
| Phase 02 permissions | Go tests verified authorization after a role change on an existing session, viewer access to reads and logout, denied password changes, stale-role write rejection, and an upgrade preserving identity, sessions, and audit history. |
| First-run wizard | Go tests verified token checks, administrator-only completion, rejection of unsupported and repeated discovery sources, preservation of the first selection on retry, and defaults for upgraded accounts. Chromium verified skipping AI, using discovery defaults, and saving a custom inventory selection that survived reload. AI providers and automatic project discovery remain pending. |
| Host snapshot | Go tests verified valid load readings, index-ordered interfaces, a local loopback address, and cancellation handling. Chromium verified live load and IP display, an unavailable load reading, and an empty interface list. Runtime checks ran on macOS. |
| Process inventory | Go tests verified authentication, pagination, state and resource parsing, unavailable values, and cancellation. Chromium verified a live server process row through a viewer session and the inventory layout at 375 px. Runtime checks ran on macOS. |
| Listening socket inventory | Go tests verified authentication, read-only methods, cancellation, and Linux and macOS parsing with established connections filtered out. Chromium verified that opening and closing a temporary TCP listener updated the inventory through a viewer session. Live checks ran on macOS. |
| Linux service discovery and details | Go server tests passed in Ubuntu 24.04.5 LTS guests with systemd 255 on virtualized ARM64 and QEMU-emulated AMD64. A viewer session verified live discovery and matched the shipped unit's detail PID and state against systemd. Both hosts reported task count, memory, and CPU time. An installed-only unit stayed unloaded after both reads. Anonymous reads and write methods were rejected. |
| Linux systemd service | The checksum-verified release binaries started under the unchanged unit as the dedicated service user. Verified readiness, the embedded dashboard, private SQLite state, restart with persisted setup, and clean stop in both guests. |
| AMD64 installed-unit query | The emulated guest exposed the three-second timeout. Adding a fixed service pattern to the manager query preserved the returned service rows and reduced two samples from 3.15–3.19 seconds to 1.83–1.87 seconds. Live discovery and details passed after the change. |
| Development proxy | `make dev` served Vite and proxied readiness and administrator setup using a fresh database and custom Go port. |
| `make release` | Built Linux AMD64 and ARM64 binaries and verified the SHA-256 manifest covering both binaries and the shipped systemd unit. |
| Signed release lifecycle | `scripts/test-release-linux.py` passed on Ubuntu 24.04.5 LTS with systemd 255 on virtualized ARM64 and QEMU-emulated AMD64. Ephemeral signing keys covered wrong-key and tampered-unit rejection, unprivileged service startup with private state, signed updates, recovery after failed readiness and SIGKILL, explicit rollback, and uninstall/reinstall with retained setup. The first ARM64 run exposed the systemd start rate limit during rapid maintenance. The lifecycle passed after resetting the retry counter before a deliberate update or recovery start. |
| Startup and idle | Apple M5/macOS ARM64, median 14.4 ms to readiness, 17.14 MiB idle RSS, 0.0% sampled idle CPU. |

[Performance methods and benchmark results](docs/PERFORMANCE.md)

## Decisions and requirements

Current decisions are a modular Go application, a static embedded dashboard, a single local SQLite writer per process, and a CLI-issued bootstrap token for one loopback-only administrator. See [architecture](docs/ARCHITECTURE.md) and [decisions](docs/decisions).

No environment overrides are required for default startup. Optional settings are `OPPS_ADDR`, `OPPS_DATA_DIR`, and `OPPS_LOG_LEVEL`. Development uses Go 1.27.5, Node.js 24 LTS or the tested Node.js 26.13.1, npm, Make, Bash, Git, and Python 3. Browser tests need Playwright Chromium. Production core uses the platform binary and a private writable local data directory under an unprivileged account. The process inventory uses the host's `/bin/ps`, supplied by procps on Linux. Node.js, Docker, and an external database service are optional for the broader ecosystem and unnecessary for this binary.

| Resource | Purpose | Mandatory for | Status and configuration | Estimate | Dependencies and blockers |
| --- | --- | --- | --- | --- | --- |
| Git hosting | Source review and collaboration | Public release | GitHub origin exists locally. Repository workflow configuration needs owner access. | Unknown | Hosted workflow depends on publishing changes. |
| Release artifact hosting | Distribute binaries and checksums | Phase 19 | No release channel configured. Retain artifacts and signatures together. | Unknown | Owner account and release policy. |
| Official domain | Stable install and docs URLs | Public launch | Name and domain availability pending. | Unknown | Owner selection and DNS control. |
| Install script hosting | Serve the installer | Phase 19 | Placeholder only. Needs HTTPS and immutable releases. | Unknown | Domain and package hosting. |
| Documentation hosting | Public usage and contribution guides | Phase 20 | In-repository docs available. Public host pending. | Unknown | Hosting decision and publish access. |
| Linux test VPS instances | Distro and recovery rehearsals | Phases 19–20 | Needs disposable Ubuntu and Debian targets. | Unknown | Test account or VM access. |
| AMD64 test environment | Runtime and installer QA | Phase 19 | Ubuntu 24.04 LTS runtime and signed lifecycle verified in a QEMU system VM. | Unknown | Broader distribution coverage pending. |
| ARM64 test environment | Runtime and installer QA | Phase 19 | Ubuntu 24.04 LTS runtime and signed lifecycle verified in a Lima system VM. | Unknown | Broader distribution coverage pending. |
| CI/CD infrastructure | Reproducible validation and publication | Public release | GitHub Actions checks passed on published `main` commit `dd317f8`. Release publication jobs are pending. | Unknown | Release credentials and hosting for publication. |
| Release signing keys | Verify artifact provenance | Phase 19 | Pending. Needs protected offline or managed signing and rotation. | Unknown | Owner and key policy. |
| AI authentication requirements | Provider sign-in and terms review | Phase 10 | Review documented Codex flows with current runtime. No credentials requested. | Unknown | Supported client auth and trust model. |
| Embedding provider | Semantic retrieval | Optional Phase 12 | Deferred while FTS5 is evaluated. | Unknown | Relevance benchmarks and approved provider. |
| Remote backup storage | Off-host recovery | Optional Phase 17 | Deferred. Needs encrypted backups and scoped storage access. | Unknown | Backup format and restore validation. |
| Security reporting contact | Private reporting | Public launch | Owner contact is interim. Dedicated channel pending. | Unknown | Owner approval. |
| Software license | Establish distribution rights | Public source release | Owner decision pending. | Unknown | Rights and licensing review. |
| Branding assets | Public identity | Public launch | Text wordmark in the app. Name and trademark checks pending. | Unknown | Owner approval and name availability. |
| Privacy policy | Explain data collection and processing | Public launch as applicable | Pending feature and data-flow review. | Unknown | Provider and hosting decisions. |
| Terms of service | Define hosted service terms | Public launch as applicable | Pending. | Unknown | Distribution and hosting decisions. |

## Next task

**P21-011** — Complete cross-runtime parity and rehearse recovery after an interrupted migration before enabling runtime selection.

## Last development session

2026-12-11. Built the independent Rust backend and verified the shared runtime fixtures on macOS and Ubuntu ARM64. Both Chromium tests passed against Rust on macOS. Go passed `make check`, `make race`, and `make test-compatibility`. Disposable SQLite backups opened in both directions.
