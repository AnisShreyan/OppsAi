# Opps AI project status

Opps AI is a self-hosted infrastructure control plane. The Go foundation runs as one unprivileged process with embedded SQLite and a Svelte dashboard. Current version is **0.1.0-dev**. Phase 01 is implemented and verified locally. Phase 02 includes loopback authentication, role-based permissions, browser password changes, local password recovery, persistent authentication auditing, and a first-run wizard for the current integrations. See [Roadmap](ROADMAP.md) and the [334-feature matrix](docs/FEATURE_MATRIX.md).

## Completed

- [x] FOUNDATION-001 — Established the repository layout, Go module, Svelte app, shared contracts, and development workflow.
- [x] FOUNDATION-002 — Implemented Go startup and graceful shutdown, structured logs, API error envelopes, request IDs, panic recovery, headers, health, readiness, and version.
- [x] FOUNDATION-003 — Verified private SQLite, embedded Goose migrations, sqlc queries, WAL, foreign keys, and concurrent initialization.
- [x] FOUNDATION-004 — Built and served the responsive dashboard with light and dark themes and authenticated host readings.
- [x] FOUNDATION-005 — Built standalone macOS ARM64 and Linux AMD64/ARM64 binaries. Verified Linux artifact checksums and the macOS binary in Chromium.
- [x] FOUNDATION-006 — Added local validation, browser and race tests, benchmarks, documentation, and the draft Linux installer and service templates.
- [x] AUTH-001 — Verified one-time token expiry and rotation, concurrent setup, Argon2id, session expiry, login and logout, origin checks, and throttling.
- [x] AUTH-002 — Verified `opps reset-password` with hidden password confirmation and atomic session revocation. Concurrent logins check the verified hash at session creation.
- [x] AUTH-003 — Verified administrator and viewer permissions on authenticated routes, including existing sessions and a role check inside the password change transaction.
- [x] AUTH-004 — Verified browser password changes with current-password confirmation and atomic revocation of all sessions.
- [x] AUTH-005 — Verified persistent authentication audit events with fixed metadata and atomic authentication state changes.
- [x] AUTH-006 — Verified token validation, administrator creation, signed-in server and security review, skippable integrations, and durable setup completion.
- [x] HOST-001 — Verified authenticated readings for CPU usage, memory, data disk, uptime, OS, hostname, and architecture.
- [x] HOST-003 — Added 1-, 5-, and 15-minute load averages and local network interfaces to the authenticated server snapshot and dashboard.
- [x] HOST-004 — Added a paginated, read-only process inventory under `server:read` with PID, name, state, CPU usage, and resident memory.
- [x] HOST-005 — Added a read-only inventory of local TCP listening sockets under `server:read`.
- [x] HOST-006 — Added read-only discovery of loaded and installed systemd services under `server:read`.
- [x] HOST-007 — Added read-only systemd service details under `server:read` with unit states and available process and resource counters.

## Pending and blocked

- [ ] FOUNDATION-007 — Observe a hosted GitHub Actions build. Workflow is configured and local equivalents passed. Requires changes in the remote repository.
- [ ] INTEGRATION-001 — Add configurable AI and discovery steps when their integrations are available.
- [ ] HOST-002 — Run the Go binary and systemd service on disposable supported Linux hosts across AMD64 and ARM64. Needs test environments.
- [ ] RELEASE-001 — Validate signed install, update, uninstall, and recovery. Needs Linux coverage and release signing and hosting.
- [ ] RUNTIME-001 — Define and verify Rust compatibility fixtures before runtime selection or migration.

## Technical debt, known issues, and security

Credential throttling is in-process. Expired sessions are rejected immediately and old rows are cleaned up on successful login. The permission model applies to the current single account. In-app role assignment and multiple accounts are pending. Audit records are available through local SQLite queries. Audit retention and application-level review controls remain pending. The current loopback cookie is HttpOnly and SameSite=Strict, with expiry and server-side revocation. A production TLS and proxy boundary remains to be designed. No privileged helper or provider credentials are active. See [known issues](docs/KNOWN_ISSUES.md) and [the threat model](docs/THREAT_MODEL.md).

## Verification and measurements

| Check | Result |
| --- | --- |
| `make setup` | Clean npm install and Go module download passed. |
| Go dependencies and generated queries | `go mod verify` and `sqlc diff` passed. |
| `make check` | Go packages, vet and formatting, Svelte strict type checking, 2 Vitest tests, 16 API operations and 3 configuration keys passed. |
| `make race` | Passed for API, authentication, config, database, and server packages. |
| `make test-e2e` | Embedded Chromium flow passed. Covers first-run setup, host inventories, Linux service inventory and detail fixtures, password changes, and sign-out. |
| Browser password change | Go tests passed for origin and session checks, wrong and invalid credentials, rollback after failed session deletion, and stale hash and session checks. Chromium confirmed revocation across two sessions, rejection of the old password, and sign-in with the new one. |
| Password reset | Go integration coverage passed for transaction rollback, invalid passwords, concurrent login, and stale-hash rejection. A macOS terminal smoke test verified hidden input, cancellation, terminal restoration, session revocation, and sign-in with the replacement password on a running server. |
| Authentication audit | Go tests verified restart persistence, fixed event fields, rollback when an audit insert fails, and migration from an existing SQLite schema with active identity data. Verified the documented read-only SQLite query against an event from the setup command. |
| Phase 02 permissions | Go tests verified authorization after a role change on an existing session, viewer access to reads and logout, denied password changes, stale-role write rejection, and an upgrade preserving identity, sessions, and audit history. |
| First-run wizard | Go tests verified non-consuming token checks, rejection of used tokens, administrator-only idempotent completion, and migration of existing accounts with setup already complete. Chromium verified sign-in, server and security review, skipping integrations, and dashboard access after completion and reload. |
| Host snapshot | Go tests verified valid load readings, index-ordered interfaces, a local loopback address, and cancellation handling. Chromium verified live load and IP display, an unavailable load reading, and an empty interface list. Runtime checks ran on macOS. |
| Process inventory | Go tests verified authentication, pagination, state and resource parsing, unavailable values, and cancellation. Chromium verified a live server process row through a viewer session and the inventory layout at 375 px. Runtime checks ran on macOS. |
| Listening socket inventory | Go tests verified authentication, read-only methods, cancellation, and Linux and macOS parsing with established connections filtered out. Chromium verified that opening and closing a temporary TCP listener updated the inventory through a viewer session. Live checks ran on macOS. |
| Linux service discovery | Go tests verified read-only command arguments, merged unit and file states, command failure handling, and authorization. Chromium verified the macOS unsupported response and rendered active and unloaded services from fixtures. Linux live execution requires a systemd host and remains pending. |
| Linux service details | Go tests verified exact unit selection, fixed command arguments, permitted response fields, unavailable counters, and API authorization and method checks. Chromium verified loaded and installed-only details in a viewer session. Linux systemd runtime execution remains pending under HOST-002. |
| Development proxy | `make dev` served Vite and proxied readiness and administrator setup using a fresh database and custom Go port. |
| `make release` | Built Linux AMD64 and ARM64 binaries and verified SHA-256 checksums. Linux runtime tests are pending. |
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
| AMD64 test environment | Runtime and installer QA | Phase 19 | Cross-build only. Needs an AMD64 Linux target. | Unknown | VM or host access. |
| ARM64 test environment | Runtime and installer QA | Phase 19 | Cross-build only. Needs an ARM64 Linux target. | Unknown | VM or host access. |
| CI/CD infrastructure | Reproducible validation and publication | Public release | GitHub Actions config added. Hosted scheduling and release jobs pending. | Unknown | Repo and release credentials where applicable. |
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

**HOST-002** — Validate the Go binary, systemd service, and service inspection on supported AMD64 and ARM64 Linux hosts. Requires disposable Linux test environments.

## Last development session

2026-12-11. Added read-only systemd service details to the authenticated API and dashboard. `make check`, `make race`, and `make test-e2e` passed. Linux AMD64 and ARM64 release builds passed checksum verification. Source changes remain in the working tree for review.
