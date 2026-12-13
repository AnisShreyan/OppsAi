# Verification and progress

## Resume checkpoint

- All five subagent branches were recovered. Their owned trees are present in the main checkout. Main is at the original commit `b7795de`, with the integrated alpha as workspace changes.
- The independent clones under `/private/tmp` are B `f1c117e` in `oppsai-b.EMvRDN`, C `a261c3e` in `oppsai-c.r0vdbJ`, D `e3e8479` in `oppsai-d.EsdXy5`, E `5b4079e` in `oppsai-e.zGLSLd`, and F `351a4a4` in `oppsai-f.ahPXRp`. The main checkout has subsequent integration edits.
- The previous build at `/private/tmp/oppsai-rc3-arm64` finished before the PTY fix. The package now omits the redundant `User=root` unit setting, which restored the agent's intended `CAP_SETUID`. The guest shell retained zero capabilities and `NoNewPrivileges`.
- The corrected rc4 package passed the expanded smoke test on fresh Ubuntu 24.04 and Debian 13 ARM64 systemd VMs. Chrome verified the Secure session cookie across a reload and real shell input/output against the Ubuntu package.
- Registered projects now support persistent loopback HTTP monitoring. Static deployment attempts generate an incident on failure and close it on successful publication. The backend, TLS, type checks and Svelte production build passed.
- Both final Linux executables and local-test-signed release archives are under `dist/`. A common signed manifest covers both architecture archives.
- Final Ubuntu archive smoke passed, including HTTP failure detection and deployment incident creation. The signed Debian upgrade preserved data and produced a verified SQLite snapshot. Same-version and downgrade requests were rejected after fixing Bash tilde expansion in the Debian version comparison.
- Final Debian 13 ARM64 acceptance passed on the fresh disposable `oppsai-debian-release` VM using the post-fix archive. The smoke test completed signed setup, login, nonroot PTY, file and project operations, HTTP monitoring and incidents, approved restart verification, static rollback, backup, reinstall, and data-preserving uninstall.
- All disposable OppsAi VMs were shut down. `LIMA_HOME=/private/tmp/oppsai-lima-v010 limactl list` confirmed they were stopped.
- The last successful acceptance command was `LIMA_HOME=/private/tmp/oppsai-lima-v010 limactl shell oppsai-debian-release bash -c 'cd /tmp && sudo env OPPSAI_DISPOSABLE_TEST=1 python3 linux-smoke.py oppsai-release-acceptance'`. Both release archives and the shared signature separately passed checksum and OpenSSL verification.

## Completed

- Created the Go and Svelte monorepo, embedded SQL migrations and production frontend, protected SQLite authentication and administrator settings, audit logs, and the split dashboard/management-agent architecture.
- Implemented Linux PTY sessions, workspace file operations, systemd controls, project discovery/import, host monitoring, persistent incidents, and audited approval-required restart recovery.
- Implemented the Codex App Server key connection, streaming advisory turns and bounded typed resource diagnostics. Personal-account sign-in is disabled pending live eligibility verification.
- Added an installer with offline signature checking, systemd service units, a setup and maintenance CLI, release CI, and documentation.

## Verified

| Check | Observed result |
| --- | --- |
| `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build` | Build passed with zero Svelte check diagnostics. The lazy-loaded editor triggers a Vite chunk-size advisory |
| `go test -tags frontend ./...`, `go vet -tags frontend ./...` | Host build and tests passed |
| `go test -race -tags frontend ./internal/api ./internal/monitoring ./internal/operations ./internal/recovery ./internal/ssl` | Auth, monitoring, TLS trust, approval scope, concurrent replay protection, audit failure, and status verification passed |
| `bash tests/installer-verification.sh`, `goreleaser check` | Signatures, tampering cases and GoReleaser configuration passed |
| `tests/linux-smoke.py` against the rc4 signed fixture on native ARM64 Ubuntu 24.04 and Debian 13 systemd VMs | Both verified the complete signed install, actual file management, project creation, nonroot PTY, allowlisted restart recovery, replay rejection, static-host isolation and rollback, SQLite backup, reinstall and uninstall |
| Ubuntu 24.04 and Debian 13 ARM64 release acceptance, including new incident checks | HTTP health polling, two-failure incident, clearing on disable, failed static publication incident, and preservation of the previous active site passed along with the earlier lifecycle checks |
| Debian 13 ARM64 signed upgrade to the test version `v0.1.0-alpha.1` | Upgrade passed. The final bootstrap rejected equal versions and downgrades and preserved registered projects in the live database and a verified snapshot |
| Headless Chrome with the installed Ubuntu ARM64 dashboard | Sign-in, Secure cookie persistence after reload, xterm commands, nonroot shell identity, and workspace working directory passed |
| Linux agent tests in Ubuntu and Debian ARM64 containers | UID and socket enforcement, working directory, PTY resize, and protected filesystem resolution passed |
| Linux workspace tests with an explicit seccomp filter returning ENOSYS for openat2 | The descriptor-based fallback uploaded and listed files with symlink and mount protections retained |
| Ubuntu ARM64 Codex CLI 0.172.0 | App Server initialization, empty account state, and acceptance of an ephemeral read-only thread with a typed tool passed |
| Ubuntu ARM64 Git 2.43 | Public HTTPS import, shallow metadata, and duplicate path protection passed |
| Linux AMD64 in an emulated Ubuntu container | Started both compiled release executables |

The first signed installation tests exposed an incompatibility between systemd `RestrictSUIDSGID=yes` and `openat2`. A path-walking fallback retains confinement and required kernel mount identity checks while preserving the service hardening. The corrected package passed both fresh-host suites.

See the [release readiness report](docs/release-readiness.md) for outstanding release gates and disabled features.

## Pending features and release gates

- No open defect is known in the completed ARM64 lifecycle checks. The frontend build reports a size advisory for the lazy-loaded CodeMirror bundle.
- Native AMD64 systemd acceptance, credentialed Codex inference, authorized personal-account verification, official signing, and public bootstrap hosting remain unverified or unconfigured.
- Automated deployment for Node.js, Go, Python and Docker, dashboard-managed DNS and certificates, SMTP, project environment editing, broader filesystem ownership operations, and restricted auto-healing remain pending.

## Exact next steps

1. Run the CI acceptance workflow on a native Linux AMD64 systemd host with the signed AMD64 archive.
2. Provision a trusted Codex App Server executable and an API key on a disposable host. Verify one streamed turn, diagnostic tool use, cancellation and expired credential handling. Validate remote ChatGPT eligibility independently before enabling personal account sign-in.
3. Implement and verify isolated build and run adapters for nonstatic workloads, managed DNS and ACME workflows, and the remaining settings listed in the readiness report before enabling them.
4. Configure the official signing key and bootstrap host after release gates pass. Local packages are under `dist/v0.1.0-alpha`.
