# Verification and progress

## Track E live-auth follow-up · 2026-12-14

- Provisioned a separate disposable Ubuntu ARM64 systemd VM using the signed Track E fixture, Codex 0.172.0, bubblewrap and the Ubuntu bubblewrap AppArmor profile. Verified the fixture's OpenSSL signature and SHA-256 checksum, and confirmed that the signed dashboard was healthy.
- Ran separate interactive guest checks using `/usr/local/lib/oppsai-live-auth.py device` as the nonroot dashboard identity and `/usr/local/lib/oppsai-live-auth.py platform` against the signed dashboard's authenticated loopback API. The device test obtained a new OpenAI challenge. The Platform test reached its hidden key prompt. The first pair of prompts timed out awaiting user input, so neither run completed a live inference turn. Both checks publish credential-free completion status. A subsequent Platform retry passed local key validation, connected through the installed dashboard, and attempted a live turn. OpenAI returned HTTP 401, and the dashboard audit recorded a failed turn and successful disconnect. The separate ChatGPT test was still awaiting the App Server's device authorization completion and had no streamed turn.

## Track E diagnostics and recovery · 2026-12-14

- Implemented optional Codex App Server access on branch `codex/track-e-diagnostics`, with isolated ephemeral profiles and conversations, bounded stdio JSON-RPC, a named read-only permission profile, streamed turns, cancellation, local credential status and a separate inference-verification flag. The model receives aggregate metrics and bounded single-unit diagnostic state. Management operations stay on the protected agent socket.
- Extended the independent incident monitor to preserve active incidents through missing and transitional observations. Codex can return a structured recommendation for an exact allowlisted failed unit. A restart requires explicit approval from the issuing dashboard session and is rechecked by the agent immediately before dispatch. Optional `autoRestartUnits` uses the same agent and verification path, defaults to empty and persists one automatic attempt per incident with a 15-minute per-unit cooldown.
- Generated the protocol schema with `codex app-server generate-json-schema --experimental --out /private/tmp/oppsai-track-e-schema`. Codex CLI 0.172.0 rejected the documented legacy `readOnly.access` payload at runtime. The integration now passes a named `permissions` profile for the thread and turn. The Linux host needs the official executable, bubblewrap and a compatible user namespace policy.
- Ran an isolated stdio authentication probe on Ubuntu 24.04 ARM64 using `python3 -u /tmp/oppsai-e-auth-probe.py`. Device login returned a real OpenAI verification challenge and accepted cancellation. An independent process loaded the deliberately invalid test API key, reported account type `apiKey`, and received OpenAI HTTP 401 on its first turn. No eligible user completed interactive ChatGPT consent and no authorized Platform API key was available. Successful upstream inference remains pending for both paths.

| Command | Result |
| --- | --- |
| `npm --prefix web ci --offline --cache /private/tmp/oppsai-track-b-npm`, `npm --prefix web run check`, `npm --prefix web run build` | Clean install and production build passed. Svelte reported zero errors or warnings. The npm package cache was used offline. |
| `npm --prefix web test` | Nine tests passed using Chrome and loopback HTTP fixtures. |
| `GOCACHE=/private/tmp/oppsai-ui-gocache go test -tags frontend ./...` and `GOCACHE=/private/tmp/oppsai-ui-gocache go vet -tags frontend ./...` | Passed on macOS ARM64. The default sandbox does not permit the test suites to bind the required loopback sockets. |
| `GOCACHE=/private/tmp/oppsai-ui-gocache go test -race -tags frontend ./internal/ai ./internal/monitoring ./internal/operations ./internal/recovery` | All applicable race suites passed. The AI package is exercised by the disposable Linux acceptance harness. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOCACHE=/private/tmp/oppsai-ui-gocache go build -tags frontend ./cmd/oppsai ./cmd/oppsai-agent` | Linux AMD64 cross-build passed. |

| `GOCACHE=/private/tmp/oppsai-ui-gocache bash tests/package-fixture.sh /private/tmp/oppsai-track-e-arm64-profile arm64` | Built and locally signed the ARM64 package. Both OpenSSL manifest verification and `sha256sum -c checksums.txt` passed in the guest. Archive SHA-256 was `f0f7e87d1b2382d4c019267cc848fdc981a9c47f95c0c1e4d7f9bec7c3d838ee`. |
| `sudo env OPPSAI_DISPOSABLE_TEST=1 python3 -u track-e-smoke.py oppsai-track-e-arm64-profile /tmp/oppsai-e-codex` | Passed with the signed package on a fresh disposable Ubuntu 24.04 ARM64 systemd VM. The real App Server reached OpenAI and the dashboard disconnected after HTTP 401 from the dummy key. A deterministic App Server fixture verified streaming, chat reuse, typed metrics, shell approval denial, cancellation, subsequent turns and structured diagnosis. Actual systemd failures verified manual and automatic recovery, approval replay rejection, a failed restart reported as `restart_unconfirmed`, deduplication and no repeated automatic attempt after a dashboard restart. Data-preserving uninstall passed. |

Ubuntu 24.04 required `bubblewrap` 0.9.0 and the distribution's `bwrap-userns-restrict` AppArmor profile. The acceptance VM used `apt-get install bubblewrap apparmor-profiles apparmor-utils`, installed the extra profile into `/etc/apparmor.d` and loaded it with `apparmor_parser -r /etc/apparmor.d/bwrap-userns-restrict`. The packaged systemd service ran without a hardening override. Earlier attempts identified a fixture listener startup race, the rejected legacy sandbox payload and the bubblewrap prerequisite. The successful run used the fixture's bounded listener retry and the named permission profile. Lima confirmed that all Track E test guests were stopped after acceptance. [Linux App Server prerequisites](https://learn.chatgpt.com/docs/sandboxing#prerequisites)



## Track D native Linux AMD64 acceptance · 2026-12-14

- Built the Track D fixture with `GOCACHE=/private/tmp/oppsai-ui-gocache bash tests/package-fixture.sh /private/tmp/oppsai-track-d-native-amd64-fixture amd64`. OpenSSL verified the manifest signature, `sha256sum -c checksums.txt` verified the archive, and `file` identified both binaries as statically linked x86-64 Linux executables. Archive SHA-256 is `265d462ec17d1d5e1aa39243fa43b30733a68d54f005b4f7aac6975938880ff3`.
- Ran the same signed-archive harness, `tests/linux-smoke.py` and `tests/track-d-smoke.py`, on the disposable GitHub-hosted Ubuntu 24.04 runner. The job verified `Linux x86_64`, `RUNNER_ARCH=X64` and systemd as PID 1. The signed installer accepted the original archive, rejected a changed manifest and archive, and installed the matching binaries and service units. [Passing workflow run](https://github.com/AnisShreyan/OppsAi/actions/runs/49147996456)
- All five sample runtimes passed with systemd 255, rootless Podman 4.9.3 and Caddy 2.6.2. Verified Git cloning, deployment configuration and environment variables, logs, actual Dockerfile build cancellation, failed-health preservation, rollback, lifecycle, trusted HTTPS, unrelated Caddy route preservation, backup, reinstall, and data-preserving uninstall.
- Initial runs uncovered hosted-runner environment leakage into the rootless Podman account. The passing run used socket activation and the deployment account's own home, storage configuration and runtime directory. It used the same signed archive and the shipped OppsAi units with the Track D drop-in. The HTTPS check used a trusted local Caddy CA.
- The cleanup job deleted `codex/track-d-native-amd64-acceptance` using a lease on the tested commit. An independent GitHub ref lookup subsequently returned HTTP 404. [Cleanup job](https://github.com/AnisShreyan/OppsAi/actions/runs/49147996456/job/151189828807)

## Track D signed-package acceptance · 2026-12-13

| Check | Result |
| --- | --- |
| `GOCACHE=/private/tmp/oppsai-ui-gocache bash tests/package-fixture.sh /private/tmp/oppsai-track-d-signed-fixed-fixture arm64` | Built the embedded dashboard and agent as Linux ARM64 binaries and signed the local fixture with a disposable key. Both `openssl dgst -sha256 -verify signing.pub -signature checksums.txt.sig checksums.txt` and `sha256sum -c checksums.txt` passed. Archive SHA-256 was `57fff6d2cef594b3d49f51bb1f1708d40c5ac6cc9f346c7e4896d09ade4ce51a`. |
| `bash tests/installer-verification.sh` and the package's `install.sh --verify-only v0.1.0-alpha linux_arm64` | The fixture passed verification. Changes to the manifest and archive were rejected in the guest. The running binaries and installed units matched the signed archive, and migration `004_project_deployment.sql` applied. |
| `OPPSAI_DISPOSABLE_TEST=1 OPPSAI_TEST_GIT_REPOSITORY=https://github.com/octocat/Hello-World.git python3 /tmp/oppsai-track-d-signed-fixed/signed-track-d.py` | The local harness ran `tests/linux-smoke.py` and `tests/track-d-smoke.py` against a clean OppsAi install on a disposable Debian 13 ARM64 Lima VM, using the packaged systemd units, Podman 5.4.2, and Caddy 2.6.2. All five sample runtimes passed. The run verified Git cloning, configuration and environment editing, logs, actual build cancellation, failed-health preservation, rollback, lifecycle, and data-preserving uninstall. |
| Caddy HTTPS | Workload and static routes passed trusted TLS, hostname and ingress checks, route conflict and removal checks, and a check that the unrelated Caddy route still served its original response. The VM used guest hostname mappings and a trusted local Caddy CA. |
| Public ACME | Skipped. The repository and task environment supplied no authorized staging hostname or publicly reachable staging ingress. Both GitHub metadata queries returned empty lists. [Environments](https://api.github.com/repos/AnisShreyan/OppsAi/environments) · [Deployments](https://api.github.com/repos/AnisShreyan/OppsAi/deployments) |

The first signed run reproduced a Podman build failure when the supervising process and OCI payload shared one cgroup. The corrected agent puts them in sibling subgroups of the delegated systemd service. The rebuilt and re-signed package completed the full rerun, including cancellation of an in-flight Dockerfile build. The disposable VM was confirmed stopped after acceptance. Go tests, vet, and the Linux AMD64 cross-build passed after the fix. This acceptance used a local signing key and ARM64. Official signing and public ACME issuance and renewal remain release gates.

## Track D projects and deployment · 2026-12-13

- Implemented authenticated project configuration, write-only environment values, deployment operations, bounded build and runtime logs, cancellation, and verified rollback. Existing discovery, empty creation, public HTTPS clone, manual import, static snapshots, and manual HTTP monitoring remain available.
- The typed Linux agent runs Node.js, Go, Python and Dockerfile releases through a dedicated rootless Podman account. A healthy candidate becomes active only after its loopback HTTP check passes. Managed Caddy domains use a reserved route list, conditional updates, DNS ingress validation, and trusted HTTPS route verification.
- Track branch is `codex/track-d-projects`. Integrate migration `004_project_deployment.sql` and deploy the matching dashboard and agent binaries together. Optional capabilities require the systemd drop-in, rootless socket, Caddy server and gateway settings in the [Track D integration guide](docs/tracks/D-projects.md).

| Command | Result |
| --- | --- |
| `npm --prefix web ci --offline --cache /private/tmp/oppsai-track-b-npm`, `npm --prefix web run check`, `npm --prefix web run build` | Clean frontend install, zero check diagnostics, and successful embedded static build. |
| `npm --prefix web test` | Nine tests passed with Chrome and the production assets, including workload configuration, environment editing, cancellation, and domain status. |
| `GOCACHE=/private/tmp/oppsai-ui-gocache go test -tags frontend ./...` and `go vet -tags frontend ./...` | Passed on macOS ARM64. The tests use loopback listeners. |
| `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags frontend ./cmd/oppsai ./cmd/oppsai-agent` | Passed. Native AMD64 acceptance is recorded above. |
| Cross-compiled `go test -tags frontend -c` binaries for `./internal/agent`, `./internal/deployment` and `./internal/projects`, executed under Debian 13 ARM64 | All three suites passed in the disposable systemd VM. |
| `OPPSAI_DISPOSABLE_TEST=1 OPPSAI_TEST_GIT_REPOSITORY=https://github.com/octocat/Hello-World.git python3 tests/track-d-smoke.py smoke-admin /srv/oppsai/track-d apps.oppsai.test /usr/local/share/ca-certificates/oppsai-track-d-test.crt` | Passed in disposable Debian 13 ARM64 with Podman 5.4.2 and Caddy 2.6.2. Verified five real HTTP sample applications, Git import and path conflicts, configuration validation, environment application, logs, termination of an in-flight Dockerfile build and cancellation before health activation, failed health preservation, rollback, start, stop and restart, working static and workload HTTPS routes, DNS and hostname rejection, route conflicts and removal, and the unrelated Caddy route still serving the same response. |

The TLS run used a temporary trusted local Caddy CA and guest host mappings. Live public DNS, ACME issuance and renewal, and production load remain unverified. DNS changes, other proxy engines, Compose deployments and workload data persistence are outside the implemented adapter scope.

## Track B dashboard · 2026-12-13

- Completed the SvelteKit dashboard pass for sign-in, onboarding, overview, projects, terminal, files and editing, services, incidents, the AI assistant, and settings. The frontend uses the existing authenticated routes and capability flags, keeps unavailable actions disabled, and only reports mutations and recovery from backend responses.
- Added production-build browser coverage for session and CSRF rotation, onboarding, project capability and filesystem failures, preserving editor line endings and unsaved changes, file operations, live metrics and terminal reconnection, service allowlisting, verified incident recovery, and assistant streaming and cancellation. CodeMirror language modules now load on demand, and the production build emitted no size advisory.

| Command | Result |
| --- | --- |
| `npm --prefix web ci --offline --cache /private/tmp/oppsai-track-b-npm` | Clean install passed using a writable copy of the local npm cache. |
| `npm --prefix web run check` and `npm --prefix web run build` | Zero Svelte diagnostics and successful static build in `web/dist`. |
| `npm --prefix web test` | Eight tests passed against the production build or NDJSON parser. The browser tests use installed Chrome and loopback contract fixtures. Set `CHROME_BIN` when Chrome is in a custom location. |
| `GOCACHE=/private/tmp/oppsai-ui-gocache go test -tags frontend ./...` and `GOCACHE=/private/tmp/oppsai-ui-gocache go vet -tags frontend ./...` | Passed on macOS ARM64. Chrome startup and the Go HTTP/TLS listeners required running outside the default sandbox. |
| `GOCACHE=/private/tmp/oppsai-ui-gocache node /private/tmp/oppsai-track-b-live.mjs` | Chrome used the actual Go binary built with `-tags frontend` and a disposable SQLite database and workspace. Verified CLI setup, sign-in, Secure HttpOnly SameSite=Strict cookie across reload, persisted onboarding, real overview WebSocket, project registration, settings persistence, and sign-out. |

Lead integration requirements are a same-origin HTTPS dashboard with WebSocket forwarding and unbuffered NDJSON, the protected Linux agent socket and workspace, and a configured Codex App Server with an authorized API key for credentialed AI testing. Static publication needs the separate configured HTTPS origin and listener. Live verification of Linux PTY, filesystem, systemd, static publication, and credentialed Codex inference is pending for this frontend revision. The browser test coverage for those features uses fixtures. Setup and password recovery use the existing CLI. Personal account sign-in is disabled for the alpha.

Track B work is on `feature/ui` and uses the existing API contracts. The lead can document fields and events already emitted by the backend, including service `manageable`, filesystem `uid` and `gid`, assistant `thread`, `delta`, `tool`, `done` and `error` events, and the terminal close reason.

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

- No open defect is known in the completed ARM64 lifecycle checks.
- Credentialed Codex inference, authorized personal-account verification, official signing, and public bootstrap hosting remain unverified or unconfigured.
- Public DNS and ACME acceptance for the optional Caddy integration, SMTP, and broader filesystem ownership operations remain pending.

## Exact next steps

1. Run the Track E smoke test with `--live-key` for successful streamed inference using an authorized Platform project key. Complete native device sign-in with an eligible ChatGPT account and verify a successful turn independently before enabling personal account sign-in.
2. Run the Track D acceptance suite against an authorized staging ingress with public DNS and ACME.
3. Configure the official signing key and bootstrap host after release gates pass. Local packages are under `dist/v0.1.0-alpha`.
