# Verification and progress

## Universal process AI fix with hybrid RAG · 2026-12-22

| Command or check | Result |
| --- | --- |
| `npm --prefix web ci`, `npm --prefix web run check`, and `npm --prefix web run build` | Passed on macOS ARM64 (`svelte-check` found 0 errors and 0 warnings; `vite build` emitted `web/dist`). |
| `npm --prefix web run test` (with loopback/browser access) | All 30 browser and protocol tests passed, including universal Fix with AI (`#processes` RAG retrieval, Codex model + effort selection, typed command preview, and approved verification) alongside catalog, Podman worker, and failed-unit recovery flows. |
| `go test -count=1 -tags frontend ./...` (with loopback socket access) and `go vet -tags frontend ./...` | All Go packages passed (`internal/rag`, `internal/recovery`, `internal/operations`, `internal/projects`, `internal/deployment`, `cmd/oppsai`, `internal/ai`, `internal/api`, `internal/config`, `internal/database`, `internal/monitoring`, `internal/services`, `internal/ssl`, `internal/terminal`). Environment limit: macOS sandbox without loopback network bypass blocks `TestHTTPCheckLifecycle`, `TestPersistentHybridIndex`, and `TestProbeVerifiesCertificate`, and Linux systemd/container recovery actions remain verified by the CI Ubuntu `amd64`/`arm64` upgrade workflow (`.github/workflows/alpha-fifteen.yml`) rather than macOS localhost. |
| `bash tests/installer-verification.sh`, `bash -n scripts/update-alpha-fifteen.sh`, and `python3 -m py_compile tests/alpha-fifteen-upgrade.py` | Passed syntax, signature, and installer bundle verification. |

Added shared hybrid BM25 + vector RAG retrieval (`internal/rag`), authenticated universal process endpoints (`GET /api/recovery/process/rag`, `POST /api/recovery/process/diagnose`, `POST /api/recovery/process/{planId}/approve`), typed session-bound `Restart`/`Action` approvals (`internal/operations`), cross-source redacted evidence indexing (`internal/recovery`), and the universal `<ProcessFix>` panel (`web/src/lib/components/process-fix.svelte`) across all process kinds in `#processes`, plus the `v0.1.0-alpha.15` upgrade script, acceptance test, and release workflow.

## Automatic project deployment queue · 2026-12-21

| Command or check | Result |
| --- | --- |
| `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, and `npm --prefix web test` | Passed on macOS ARM64, including all 19 browser tests. |
| `go test -tags frontend ./...` and `go vet -tags frontend ./...` | Passed on macOS ARM64. Added a queue test that resumes an interrupted deployment. |
| Docker Desktop `oppsai-local` with Ubuntu 24.04 and rootless Podman 4.9.3 | A signed-in smoke fixture saved and automatically served a static page, Dockerfile API, and two-service stack through the project listener. A failed stack update preserved its active release. Installed the verified dashboard binary in the local container and checked the dashboard health endpoint. |
| `bash scripts/enable-project-workloads.sh` in a separate Ubuntu systemd Docker container | Installed the worker dependencies, verified Podman's rootless socket and restarted the management agent. The local stack test required Ubuntu's `catatonit` package, which the bootstrap installs explicitly. |

Verified GitHub `main` at `04a1d428c86b97b1b90435bfb8ee51c5b13eaf62`. The VPS installer retry used a fixed working directory for the rootless Podman probe and explicitly installed the CNI plugins on Ubuntu. Installed both Linux AMD64 binaries after backing up their predecessors, dashboard config, and SQLite. Both installed SHA-256 checks matched and both systemd services reported active. The public dashboard returned HTTP 200.

The deployed VPS binaries passed a signed-in smoke run in a temporary dashboard with its own database. A static site, a Dockerfile API, and a two-service Podman stack queued on save and returned the expected routed HTTP responses. A failed update did not replace the verified stack. An SSH forward on local port 28089 also served the existing `puppy-site` snapshot and returned the Paws & Whiskers homepage. Public project hosting awaits a separate HTTPS hostname.

## Codex draft timeout and static project deployment · 2026-12-21

| Command or check | Result |
| --- | --- |
| `npm --prefix web ci`, `npm --prefix web run check`, and `npm --prefix web run build` | Passed on macOS ARM64. Svelte reported zero diagnostics. npm reported the optional `fsevents` install-script advisory. |
| `npm --prefix web test` | All 19 tests passed. Browser fixtures verified pending draft polling, file review before saving, and opening a private static snapshot when public hosting is disabled. |
| `go test -tags frontend ./...` and `go vet -tags frontend ./...` | Passed on macOS ARM64. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c` for `./internal/projects` and `./internal/deployment` | Both suites passed in a disposable Ubuntu 24.04 ARM64 Lima guest. Verified draft submission returns while the provider is blocked, survives request cancellation, enforces session ownership, and can cancel the provider call. Verified private snapshot creation, rejected unauthenticated preview access, and enforced the sandbox response policy. |
| `curl -fsS https://oppsai2.anis.ink/healthz` | The dashboard returned HTTP 200 after rollout. The VPS retained its `v0.1.0-alpha.2` version label. |

The Linux AMD64 dashboard was rebuilt with `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -tags frontend` and installed over SSH. The installed checksum matched the local build, and the dashboard and management agent both reported active. Backed up the previous binary and SQLite database before restarting the dashboard. The VPS has no public static origin configured. Signed-in browser verification confirmed `puppy-site` became the active private snapshot and opened its Paws & Whiskers homepage. The live Codex request for “build a rest api” returned 202 and continued polling past the former proxy deadline, then returned 200 and opened Review project files with Dockerfile, app.py, index.html, README.md, and .dockerignore. The draft was left unsaved for review.

## Codex process auto-recovery, stderr diagnostics, and draft/build HTTP status mapping · 2026-12-21

| Command or check | Result |
| --- | --- |
| `npm --prefix web run check` and `npm --prefix web run build` | Passed on macOS ARM64 with 0 Svelte diagnostics. |
| `npm --prefix web run test` | All 18 Playwright tests passed outside the command sandbox. |
| `go vet -tags frontend ./...` | Passed on macOS ARM64 with no diagnostics. |
| `go test -count=1 -tags frontend ./...` and `go test -race -tags frontend ./internal/ai` | Passed across all Go packages on macOS ARM64 outside the sandbox, including `TestCodexAutoRecoversDeadProcessAndWorkDir` and `TestBuildAndDraftMapTimeoutTo408InsteadOf502`. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags frontend ./cmd/oppsai` and `GOOS=linux GOARCH=arm64 go build ./cmd/oppsai-agent` | Passed cleanly on macOS ARM64. |

Note: `docker --context desktop-linux` daemon was not running on macOS during this pass (`unix:///Users/anis/.docker/run/docker.sock`), so `oppsai-local` container binary replacement remains pending until Docker Desktop or the target VPS runs and pulls/deploys the updated binary. No release status change was performed.

## Build request alignment · 2026-12-20

`npm --prefix web run check`, `npm --prefix web run build` and `npm --prefix web run test` passed on macOS. A temporary Playwright fixture run with `node --test --test-name-pattern="builds inside" web/tests/align-preview.mjs` verified the light theme at 1440 and 390 pixels using sample model descriptions. The fixture was removed after screenshot review.

## Persistent hybrid project retrieval · 2026-12-20

SQLite stores the project snapshot and embeddings. Preview and build use BM25 plus cosine ranking, with local random indexing by default and optional loopback model inference.

- `go test -tags frontend ./...` and `go vet -tags frontend ./...` passed on macOS.
- `go test -tags frontend ./internal/projects -run TestPersistentHybridIndex -count=5` passed. The test covers database reopen, vector reuse, edits, deletion, local co-occurrence search and provider fallback using a mock HTTP service. Live pretrained inference was not exercised.
- `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web run test` and `git diff --check` passed with zero Svelte diagnostics and 17 passing tests.

## Build with Codex retrieval workbench · 2026-12-20

The build view now puts workspace retrieval beside the build request, shows the excerpts sent to Codex with each proposal, and exposes current file contents during review. Retrieval uses the existing keyword index and project APIs.

| Command or check | Result |
| --- | --- |
| `npm --prefix web run check` | Passed with zero Svelte diagnostics. |
| `npm --prefix web run build` | Passed. |
| `npm --prefix web run test` | All 17 tests passed. The project build test covers request-based previews, query overrides, proposal sources, and apply. |
| `git diff --check` | Passed. |

The browser test used mocked project and Codex API responses on macOS. No release status change was performed.

## Universal AI-built service deployment and loopback subdomain routing · 2026-12-20

| Command or check | Result |
| --- | --- |
| `npm --prefix web run check` and `npm --prefix web run build` | Passed on macOS ARM64 with 0 Svelte diagnostics. |
| `npm --prefix web run test` | All 17 Playwright tests passed outside the sandbox, verifying subdomain `http://<id>.localhost:18089/` URLs in `Build with Codex` and the workload `Deployment` view. |
| `go vet -tags frontend ./...` | Passed on macOS ARM64 with no diagnostics. |
| `go test -count=1 -tags frontend ./...` | Passed across all Go packages on macOS ARM64 outside the sandbox, including `TestAutoDeployWorkloadsAndDeploymentURL` (`node`, `go`, `python`, `rust`, `php`, `docker`, `stack`). |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c ./internal/deployment` executed inside `oppsai-local` | Passed all 6 Linux `internal/deployment` tests, including `TestLoopbackStaticOriginAndAutoDeploy` (static and reverse-proxied API subdomain routing + excluded listener guard). |
| `oppsai-local` workload runner & Podman rollout | Installed `podman`, `dbus-user-session`, `uidmap`, `slirp4netns`, `fuse-overlayfs`; provisioned `oppsai-deploy` (UID 1001) with cgroup v2 delegation and `oppsai-podman.service` (`vfs` storage driver for nested-Docker compatibility); verified rootless Podman port publish (`HTTP 200`); updated `oppsai` and `oppsai-agent` binaries plus `oppsai-agent.service.d/workload.conf`; verified `--workload-worker` `capabilities`, bind-mounted user bus inside `oppsai-agent`, and `http://127.0.0.1:18088/` returning `200`. |

Compose projects (`compose.yaml`) intentionally remain source-only to preserve isolation guarantees, while `buildProject` instructs Codex to target deployable single-service `Dockerfile` apps, `static` sites, or `oppsai-stack.json` multi-service stacks; `npm --prefix web ci` was skipped because locked dependencies were unchanged. No release status change was performed.

## Immediate AI live URL deployment and loopback static hosting · 2026-12-20

| Command or check | Result |
| --- | --- |
| `npm --prefix web run check` and `npm --prefix web run build` | Passed on macOS ARM64 with 0 Svelte diagnostics. |
| `npm --prefix web run test` | All 17 Playwright tests passed outside the command sandbox, including immediate `liveUrl` rendering after `POST /api/projects/draft/save` and `POST /api/projects/{id}/build/apply`. |
| `go vet -tags frontend ./...` | Passed on macOS ARM64 with no diagnostics. |
| `go test -count=1 -tags frontend ./...` | Passed across all Go packages on macOS ARM64 outside the sandbox (required for loopback listeners in `internal/monitoring` and `internal/ssl`), including `TestValidateStaticOriginLoopbackAndHTTPS`, `TestStaticOriginURLAcceptsLoopbackHTTP`, `TestAutoDeploySkipsWhenUnavailable`, and `TestApplyBuildAutoDeployReturnsLiveURLAndNonFatalError`. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -c ./internal/deployment` executed inside `oppsai-local` | Passed all 5 deployment tests on Linux ARM64, including `TestLoopbackStaticOriginAndAutoDeploy` (snapshot deploy + serving `/p/{id}/` strictly on the loopback static origin). |
| `oppsai-local` live container rollout | Built `linux/arm64` binary into `/usr/local/lib/oppsai/current/oppsai`, configured `staticListen: "127.0.0.1:8089"` and `staticOrigin: "http://localhost:18089"`, added `oppsai-docker-static-port.service`, republished port `127.0.0.1:18089:18089`, confirmed all four systemd units active, and verified `http://127.0.0.1:18088/` returns `200` and `http://localhost:18089/p/...` reaches the static listener. |

Auto-deploy on AI draft save and build apply runs without requiring a separate deploy click when static hosting or workload runtime support is configured; `npm --prefix web ci` was skipped because locked dependencies were unchanged. No release status change was performed.

## In-project RAG, Codex model selection and Build with Codex · 2026-12-20

| Command or check | Result |
| --- | --- |
| `npm --prefix web run check` and `npm --prefix web run build` | Passed on macOS ARM64 with 0 Svelte diagnostics. |
| `npm --prefix web run test` | All 17 Playwright tests passed outside the command sandbox, including the new in-project RAG context, model selector, ChatGPT usage limits, and review-and-apply build flow. |
| `go test -count=1 -tags frontend ./...` and `go vet -tags frontend ./...` | All Go test packages passed on macOS ARM64 outside the sandbox (required for loopback listeners in `internal/monitoring` and `internal/ssl`), including `TestCodexModelsAndSelectedTurn`, `TestRAGIndexingExcludesSecretsAndRanksMatches`, and `TestProjectBuildReviewAndApply`. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags frontend ./cmd/oppsai`, `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/oppsai-agent`, and `GOOS=linux GOARCH=arm64 go vet -tags frontend ./...` | Passed on macOS ARM64 (Go reported the read-only module stat cache). |

Live Codex `model/list` and `thread/tokenUsage/updated` behavior against OpenAI servers was exercised with the mock App Server in unit/Playwright tests; live account inference remains subject to an active ChatGPT or API key connection on the Linux container. No release status change was performed.

## Single-VPS dashboard redesign · 2026-12-20

The four primary views share theme tokens, navigation and existing authenticated handlers. The monitor samples every 15 seconds while the socket repeats snapshots every three seconds. The additive overview fields expose collection time, logical CPUs and byte counts. The frontend skips repeated timestamps and resets rate history across gaps or counter resets. The provider exposes allowance windows without per-turn input/output records or daily totals. Process inventory lacks per-process CPU and memory.

| Command or check | Result on macOS ARM64 |
| --- | --- |
| `npm --prefix web ci` | Locked install passed with the optional fsevents script advisory. No vulnerabilities reported. |
| `npm --prefix web run check`, `npm --prefix web run build` | Zero errors and warnings from Svelte. Static production build passed. |
| `npm --prefix web test` | All 16 tests passed. Includes device login, streaming, CSRF rotation, terminal reconnect, file editing, project review, Compose restrictions, deployment cancellation, verified recovery, expiry, observe-only and restricted units. |
| `node --test web/tests/visual.tmp.mjs` (temporary local comparison harness removed after QA) | Headless Chrome compared the local design-reference prototype and fixture-backed production build at 1440, 1024 and 390 px in both themes. Dashboard card bounds matched at 1440 px. Checked direct hash reloads and page width for primary and secondary views, including login. No page overflow or uncaught errors. Expected signed-out session 401s appeared in the console. Mobile usage remains accessible below the process and activity cards. |
| `go test -tags frontend ./...`, `go vet -tags frontend ./...` | Passed. |
| `go run -tags frontend /tmp/opps-embed.go`, `go build -tags frontend -o /tmp/oppsai-ui-check ./cmd/oppsai` | Temporary verifier checked CSP, theme script, all 14 referenced assets in web.FS and absence of prototype markers. Dashboard binary built successfully. |
| `git diff --check`, `git status --short` | Reviewed changes and preserved existing .gitignore and docs/product-overview.md work. |

Browser API and WebSocket tests used isolated fixtures. No live VPS, real credentials, paid inference, installer, service restart or deployment. Linux agent, systemd, real PTY, Podman and public TLS operations were not exercised live. Release status is unchanged.

## Bug fixes: agent capability, inventory, compose runtime and UI AI state · 2026-12-20

| Command or check | Result |
| --- | --- |
| `npm --prefix web run check` and `npm --prefix web run build` | Passed on macOS ARM64 with 0 Svelte diagnostics. |
| `npm --prefix web run test` | All 11 tests passed outside the command sandbox, including the updated check verifying Projects updates `Create with AI` to `Connect AI` when AI disconnects. Inside the sandbox, the 9 Chrome loopback tests failed with `net::ERR_ACCESS_DENIED`. |
| `go test -count=1 -tags frontend ./...` and `go vet -tags frontend ./...` | Passed on macOS ARM64 outside the sandbox (required for `internal/monitoring` and `internal/ssl` loopback binds). Includes `TestDetectRuntimeDistinguishesComposeAndStack` and `TestComposeProjectsRejectManagedWorkloads`. |
| `GOOS=linux GOARCH=arm64 go vet -tags frontend ./...`, `GOOS=linux GOARCH=arm64 go build -tags frontend -o /tmp/oppsai-local/linux-test-oppsai ./cmd/oppsai`, `GOOS=linux GOARCH=arm64 go build -o /tmp/oppsai-local/linux-test-agent ./cmd/oppsai-agent`, and `GOOS=linux GOARCH=arm64 go test -c` on `internal/agent` and `internal/projects` | Cross-compiled cleanly on macOS ARM64 (Go reported the read-only module stat cache). Linux-only test binaries were compiled but not executed on macOS. |
| `bash tests/installer-verification.sh` | Passed inside the sandbox. |

Systemd unit capability (`CAP_SYS_PTRACE` in `oppsai-agent.service`) and Linux inventory deduplication were verified by cross-compilation and unit tests on macOS; live execution under systemd on Linux was not run in this check. No release status change was performed.

## Dashboard, Codex limits and project stacks · 2026-12-14

| Command or check | Result |
| --- | --- |
| `npm --prefix web ci --offline --cache /private/tmp/oppsai-track-b-npm` | Installed locked dependencies. npm reported the optional `fsevents` install-script advisory. |
| `npm --prefix web run check`, `npm --prefix web run build` | Passed on macOS ARM64 with no Svelte diagnostics. |
| `npm --prefix web test` | All 11 tests passed with Chrome and the loopback fixture outside the command sandbox. The new mobile test covers limit rendering, inventory filtering and explicit save after AI draft review. Chrome aborted inside the sandbox. |
| `GOCACHE=/private/tmp/oppsai-personal-go-build go test -tags frontend ./...` and `go vet -tags frontend ./...` | Passed on macOS with loopback access. The sandbox denied the existing monitoring test's loopback bind and writes to the default Go cache. The Codex usage RPC test covers multiple buckets, a zero-used window and switching to an API key. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...` and `GOOS=linux GOARCH=arm64 go vet -tags frontend ./...` | Passed using the writable Go build cache. Go reported a read-only module metadata cache. |
| ARM64 Linux test binaries for `internal/projects`, `internal/agent`, and `internal/deployment` | Passed in the disposable Track D Lima VM. Checks include staged registration, duplicate-path protection, Linux TCP listener parsing and Docker metadata parsing. |
| Disposable Lima workload-worker smoke with Podman 5.4.2 | A synthetic HTTP app reached its companion over the pod network and returned the expected response over the published loopback port. Both running containers were attributed to the project. Verified logs, stop, start, restart, a second deploy, rollback and preservation of the active release when a candidate companion exited. |

The Codex usage UI and RPC were verified with test responses. A live ChatGPT-account limit read and real Codex-generated source were outside the test run. The VM exercised the workload worker with a synthetic project. No VPS rollout or release status change was performed.

## Local Docker setup on Mac · 2026-12-14

| Command or check | Result |
| --- | --- |
| `npm --prefix web ci --offline --cache /private/tmp/oppsai-track-b-npm`, `npm --prefix web run check`, `npm --prefix web run build` | Passed on macOS ARM64. Svelte reported zero diagnostics. npm reported an advisory for the optional `fsevents` install script. |
| `GOCACHE=/private/tmp/oppsai-personal-go-build bash tests/package-fixture.sh /private/tmp/oppsai-docker-fixture-6091f86 arm64` | Built the embedded dashboard and agent and signed the local fixture. The Go module stat cache was read-only. OpenSSL and SHA-256 checks passed. |
| `docker --context desktop-linux build -t oppsai-local-systemd:ubuntu24.04 dist/docker-local` | Built the Ubuntu 24.04 ARM64 demo image. The `oppsai-local` container booted systemd with private cgroups and without Mac filesystem or Docker socket mounts. It uses `--privileged` and publishes `127.0.0.1:18088`. |
| `OPPSAI_RELEASE_DIR=$PWD bash install.sh --verify-only v0.1.0-alpha linux_arm64` inside the container | The staged installer verified the signed fixture. The interactive install and dashboard administrator setup require the operator's terminal. |
| `codex --version`, `bwrap`, and an App Server stdio `initialize` request as an unprivileged container user | The verified Codex 0.172.0 ARM64 release ran, bubblewrap created a user namespace, and App Server returned an initialization result. Live account sign-in and inference remain pending. |

The container has a staged demo systemd unit for a manual recovery exercise. This run did not verify dashboard sign-in, recovery, or optional Podman and Caddy integrations in Docker. Container state stays in Docker's writable layer. The setup does not change release status.

## Main integration · 2026-12-14

- Integrated Track C Linux management, Track D project workloads and domains, Track E diagnostics and recovery, Track F release hardening, and the ChatGPT device-code flow with Track B. The one-off AMD64 verification workflow and its signed binary fixture remain on the acceptance branch.
- The assistant retains Track E’s read-only permission profile and reports successful inference for both account types. The Linux agent keeps the pinned workspace descriptor for terminal sessions. The workload worker uses the configured path under its own service identity.

| Command | Result |
| --- | --- |
| `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build` | Passed. Svelte reported zero errors and warnings. |
| `npm --prefix web test` | All ten tests passed with local Chrome and loopback access. |
| `GOCACHE=/private/tmp/oppsai-personal-go-build go test -count=1 -tags frontend ./...`, `go vet -tags frontend ./...`, `go test -race -tags frontend ./internal/ai` | Passed on macOS ARM64. Go tests used loopback access and a writable build cache. |
| `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags frontend ./...` and the equivalent with `GOARCH=arm64` | Both cross-builds passed. |
| `bash tests/installer-verification.sh`, `goreleaser check` | Passed signature and archive verification fixtures and release configuration validation. |

The integrated tree still requires native systemd acceptance and credentialed Codex inference. The local checks did not install or start system services.

## Personal ChatGPT Codex sign-in · 2026-12-14

- Added the device-code flow alongside API-key login. ChatGPT credentials persist in the private Codex home for startup restore. Explicit disconnect clears the stored credentials. API keys use the App Server's memory-only store.
- Added mock App Server and HTTP coverage for completion, advisory turns, decline, cancellation, invalid verification URLs, restore, credential cleanup, and session and CSRF enforcement. Headless Chrome exercised the device-code prompt, polling, cancellation, connection badges, and the existing API-key flow against API fixtures.

| Command | Result |
| --- | --- |
| `npm --prefix web ci` | Passed. npm reported an install-script notice for `fsevents`. |
| `npm --prefix web run check` | Passed with zero errors and warnings. |
| `npm --prefix web run build` | Passed. SvelteKit wrote the static site to `web/dist`. |
| `GOCACHE=/private/tmp/oppsai-personal-go-build go test -tags frontend ./...` | Passed on macOS ARM64 with loopback access. The default sandbox denied the listener binds in the monitoring and TLS tests. |
| `GOCACHE=/private/tmp/oppsai-personal-go-build go vet -tags frontend ./...` | Passed. |
| `GOCACHE=/private/tmp/oppsai-personal-go-build go test -race -tags frontend ./internal/ai` | Passed. |
| `npm --prefix web test` | All nine tests passed with local Chrome and loopback access. Chrome exited during startup in the default sandbox. |

Live ChatGPT authorization, restart restore with live credentials, and upstream inference remain unverified. This run used a mock App Server and browser fixtures on macOS ARM64.

## Native AMD64 systemd acceptance · 2026-12-13

**Passed on native AMD64.** GitHub Actions run `49119656162`, job `151097817247`, completed successfully on the disposable `ubuntu-24.04` runner. The logs reported `Linux x86_64`, runner architecture `X64`, and PID 1 `systemd`. The reassembled bundle checksum, fixture signature, and AMD64 archive checksum all passed before installation. [Acceptance run](https://github.com/AnisShreyan/OppsAi/actions/runs/49119656162)

The signed fixture passed install, authentication, live host metrics, process and systemd discovery, workspace operations, PTY resize and cleanup, HTTP monitoring, approval-bound restart verification, static rollback, SQLite backup, reinstall, and data-preserving uninstall. The optional Docker detection test ran in the prior ARM64 acceptance. No blocker remains for the native AMD64 systemd acceptance. The approved public test branch `codex/native-amd64-acceptance` points to `288403dc6eb9a3930d20a310ec0a3cae873334f4`.

| Command | Observed result |
| --- | --- |
| `uname -sm` and `LIMA_HOME=/private/tmp/oppsai-lima-v010 limactl list --format '{{.Name}} {{.Arch}} {{.VMType}}'` | The development host reported `Darwin arm64`. All nine local disposable guests reported `aarch64 vz`. The local SSH configuration exposed only Colima. |
| `GIT_TERMINAL_PROMPT=0 git ls-remote --exit-code origin refs/heads/main refs/heads/codex/track-c-linux` | A read-only check outside the network sandbox returned `main` at `391f2789a4023557d158cd27dc93e6446f9b4d42`. It returned no remote Track C branch. The checked-in CI builds a new fixture from its checkout and has no manual dispatch trigger. |
| `cd /private/tmp/oppsai-track-c-verified-amd64 && openssl dgst -sha256 -verify signing.pub -signature checksums.txt.sig checksums.txt && shasum -a 256 -c checksums.txt && file payload/oppsai payload/oppsai-agent` | Signature verification returned `Verified OK`, the AMD64 archive checksum matched, and both binaries were statically linked x86-64 ELF executables. |
| `tar -tf /private/tmp/oppsai-native-amd64.HGeoJY/acceptance.tar` | The staged bundle contains the original signed archive, checksum, signature and public key, the matching installer, and the current Linux smoke script. Signature and checksum verification also passed against the staged copies. |
| GitHub repository metadata and the default branch's `.github/workflows/ci.yml` and `.github/workflows/release.yml` | GitHub access returned the public `AnisShreyan/OppsAi` repository with write permission. CI builds its own fixture. The manual release workflow requires a tag and prepares a draft release. Neither workflow accepts the existing signed bundle. |
| `GIT_TERMINAL_PROMPT=0 git push --dry-run origin HEAD:refs/heads/codex/native-amd64-acceptance` | The local Git CLI had no GitHub credential. Chrome also rejected local file selection with its file-URL access setting off. The authenticated GitHub connector published the bundle parts and the one-off workflow without changing `main`. |
| `split -b 768000 -a 2 acceptance.tar acceptance-parts/part-` and `cat acceptance-parts/part-* \| shasum -a 256` | Reassembling the 21 parts produced the original bundle digest `0bacad8fe1f3f158ded34ddfa524663abb9fbbc08624a6ae4d002832f16ad6cd`. The remote Git blob SHA for each part matched its local Git blob SHA. |

The one-off workflow uses GitHub-hosted `ubuntu-24.04` and runs:

```bash
set -euo pipefail
uname -sm
uname -m | grep -Fx x86_64
printf '%s\n' "$RUNNER_ARCH" | grep -Fx X64
grep -Fx systemd /proc/1/comm
sudo -n true
cat acceptance-parts/part-* > acceptance.tar
printf '%s  %s\n' '0bacad8fe1f3f158ded34ddfa524663abb9fbbc08624a6ae4d002832f16ad6cd' acceptance.tar | sha256sum -c -
mkdir "$RUNNER_TEMP/oppsai-acceptance"
tar -xf acceptance.tar -C "$RUNNER_TEMP/oppsai-acceptance"
cd "$RUNNER_TEMP/oppsai-acceptance"
(cd fixture && openssl dgst -sha256 -verify signing.pub -signature checksums.txt.sig checksums.txt && sha256sum -c checksums.txt)
sudo -n env OPPSAI_DISPOSABLE_TEST=1 python3 linux-smoke.py fixture
```

## Track C Linux management · 2026-12-13

- Kept the authenticated API shapes and the dashboard, management agent, and shell identities. The agent validates exact service actions and resolves terminal starting directories under a pinned workspace before the nonroot shell enters them. Terminal teardown closes the PTY, gives Bash a chance to signal its jobs, and reaps the shell. Filesystem listing and operation-source checks now omit or reject mount crossings, including bind mounts.
- Added discovery for installed, inactive allowlisted systemd units. Processes and Docker containers are read-only under the approved API. Docker discovery checks the root-owned local socket and uses a bounded list command.

| Command | Observed result |
| --- | --- |
| `npm --prefix web ci --offline --cache /private/tmp/oppsai-track-b-npm`, `npm --prefix web run check`, `npm --prefix web run build` | Clean dependency install, zero Svelte diagnostics, and successful embedded frontend build on macOS ARM64. |
| `npm --prefix web test` | All eight browser and stream tests passed using local Chrome and loopback contract fixtures. |
| `GOCACHE=/private/tmp/oppsai-ui-gocache go test -count=1 -tags frontend ./...`, `GOCACHE=/private/tmp/oppsai-ui-gocache go vet -tags frontend ./...` | Passed on macOS ARM64. The Go test run used loopback listeners outside the default sandbox. |
| `bash tests/installer-verification.sh`, `bash tests/package-fixture.sh` for Linux ARM64 and AMD64 | Signature and tamper cases passed. Both architectures produced CGO-free dashboard and agent binaries and locally signed test packages. |
| `sudo env OPPSAI_LINUX_TEST_USERS=1 /tmp/agent.test -test.v`, `sudo env OPPSAI_LINUX_TEST_USERS=1 /tmp/filesystem.test -test.v`, `/tmp/services.test -test.v`, `/tmp/terminal.test -test.v` | Passed on disposable Debian 13 ARM64. Covered wrong Unix UID, typed request rejection, confined nonroot PTY start, resize, disconnect and ordinary background-job cleanup, bind mounts, symlinks, hardlinks, special files, the filtered-openat2 fallback, log redaction, and WebSocket origin rejection. The PTY test helper uses `/var/tmp` because the guest mounts `/run` with `noexec`. |
| `sudo env OPPSAI_DISPOSABLE_TEST=1 OPPSAI_EXPECT_DOCKER_CONTAINER=oppsai-track-c-smoke python3 linux-smoke.py oppsai-track-c-verified` | The final local package passed on the disposable Debian 13 ARM64 Lima guest. Verified signed install, authenticated host metrics and live overview samples, real process and Docker discovery, all file API actions, PTY resize and disconnect, inactive allowlisted unit discovery with a bare template entry, service logs and actions, approval-bound restart verification, reinstall, and data-preserving uninstall. |

Both final fixture signatures and archive checksums passed OpenSSL and SHA-256 verification. The terminal starting-path check uses Linux `openat2`. The shell retains the dedicated account's OS permissions and can deliberately detach jobs. Docker detection covers the rootful local system socket. Native AMD64 systemd acceptance passed in the GitHub Actions run recorded above.

## Track F draft PR CI · 2026-12-14

- Both native Ubuntu jobs passed frontend, Go, and installer verification checks before the lifecycle smoke test rejected the hosted runner's group-writable `/usr/local/bin`. CI now removes group and other write access from that directory on the disposable runners after building the fixture. The production installer still rejects unsafe permissions. [Failing CI run](https://github.com/AnisShreyan/OppsAi/actions/runs/49217861790) · [Draft PR checks](https://github.com/AnisShreyan/OppsAi/pull/6/checks)
- The next run passed ARM64. AMD64 passed installation and signed upgrade, then the deliberately failing candidate exhausted systemd's start budget and prevented the restored dashboard from starting. The installer now clears the two units' failed states and start counters after rollback while retaining the database recovery marker. The smoke test uses a fixed start limit to cover recovery after repeated failures. [AMD64 job log](https://github.com/AnisShreyan/OppsAi/actions/runs/49218365918/job/151413985846)
- **Production signing and native AMD64 acceptance remain pending.** The CI installation smoke test does not cover reboot persistence. The PR remains draft, with no release workflow dispatch or publication.

## Track F production signing settings recheck · 2026-12-14

- After the operator reported saving the settings in `AnisShreyan/OppsAi`, a fresh read-only check of the signed-in repository settings still showed no `release-signing` environment and no tag rulesets. A separate public API request with a fresh query returned zero environments, HTTP 404 for `release-signing`, and an empty ruleset list. [Environments](https://github.com/AnisShreyan/OppsAi/settings/environments) · [Rulesets](https://github.com/AnisShreyan/OppsAi/settings/rules)
- The Actions settings showed empty environment and repository lists for both secrets and variables. The signing secret entry, public PEM and fingerprint remain unverified on this repository. [Actions secrets](https://github.com/AnisShreyan/OppsAi/settings/secrets/actions) · [Actions variables](https://github.com/AnisShreyan/OppsAi/settings/variables/actions)
- Screenshot comparison is pending. The operator reported sharing environment and ruleset screenshots, but no images were available in this chat or workspace. A fresh read-only public API request again returned zero environments and zero rulesets for `AnisShreyan/OppsAi`. This confirms the public metadata result, while the screenshots and any private signing settings still need verification. [Environment API](https://api.github.com/repos/AnisShreyan/OppsAi/environments) · [Ruleset API](https://api.github.com/repos/AnisShreyan/OppsAi/rulesets)
- Production signing remains blocked until the saved protections and entries are visible on this repository. **Native AMD64 acceptance remains pending.** The public releases list was empty. No GitHub settings were changed, no workflow was dispatched, and no release was staged or published.

## Track F production signing configuration check · 2026-12-14

- The operator reported configuring production signing. A read-only check of the signed-in GitHub Settings UI for `AnisShreyan/OppsAi` showed no repository environments and no rulesets. The legacy tag protection page showed that protected tags had been deprecated. [Environments](https://github.com/AnisShreyan/OppsAi/settings/environments) · [Rulesets](https://github.com/AnisShreyan/OppsAi/settings/rules)
- The signed-in Actions settings showed no environment or repository secrets and no environment or repository variables. The public REST check also returned HTTP 404 for `release-signing`, an empty ruleset list, and HTTP 401 for environment secret and variable metadata. Production key provisioning and its expected fingerprint remain unverified. The local checkout expects `OPPSAI_RELEASE_SIGNING_KEY_PEM`, `OPPSAI_RELEASE_PUBLIC_KEY_PEM`, and `OPPSAI_RELEASE_PUBLIC_KEY_SHA256` under `release-signing`. [Actions secrets](https://github.com/AnisShreyan/OppsAi/settings/secrets/actions) · [Actions variables](https://github.com/AnisShreyan/OppsAi/settings/variables/actions)
- Production signing remains blocked until the settings are visible on the intended repository. **Native AMD64 acceptance remains pending.** This check made no GitHub changes, dispatched no workflow, and staged or published no release.

## Track F production signing and HTTPS preparation · 2026-12-14

- Prepared the protected workflow, a [release-key fingerprint helper](scripts/release-key-fingerprint.sh), and a [read-only HTTPS preflight](scripts/verify-https-bootstrap.sh). The workflow checks the configured public-key fingerprint before it builds and again before signing. `stage_draft` defaults to `false`. The HTTPS preflight authenticates the standalone bootstrap and manifest before downloading both archives, then checks that each contains the same bootstrap.
- Selected the existing GitHub Releases HTTPS origin, `https://github.com/AnisShreyan/OppsAi/releases/download`. It uses GitHub's DNS and TLS. The six signed release assets must be available under the same versioned path. No separate domain was configured or assumed. A read-only public API check returned zero listed [environments](https://api.github.com/repos/AnisShreyan/OppsAi/environments), [rulesets](https://api.github.com/repos/AnisShreyan/OppsAi/rulesets) and [releases](https://api.github.com/repos/AnisShreyan/OppsAi/releases). The public results do not establish which private secrets or organization policies exist.

| Local check | Observed result |
| --- | --- |
| `goreleaser release --skip=publish,sign,validate,changelog`, `scripts/sign-packages.sh`, `openssl dgst -sha256 -verify` and `scripts/verify-packages.sh` | Built and signed both Linux architectures in `dist/track-f-production-preflight/v0.1.0-alpha`. The bootstrap signature and both archives verified with a disposable key. |
| Extracted workflow render step and `scripts/release-key-fingerprint.sh` | Accepted the matching fingerprint and rendered the same bootstrap bytes. Rejected missing and mismatched fingerprints. Parsed the workflow to confirm the draft step requires an explicit opt-in. |
| `scripts/verify-https-bootstrap.sh` against a loopback TLS fixture | Downloaded and verified all six assets with a trusted test certificate. Rejected an untrusted certificate, an HTTPS-to-HTTP redirect, a non-HTTPS or empty base, and changes to the bootstrap, manifest or archive. The altered bootstrap and manifest cases stopped before archive downloads. |
| Bash syntax checks, `bash tests/installer-verification.sh`, `goreleaser check` and `git diff --check` | Passed. |

**Operator configuration still required**

1. Create the GitHub `release-signing` environment. Set authorized required reviewers, prevent self-review, restrict it to the release-tag pattern `v*`, and protect release tag creation, updates and deletion with a repository ruleset.
2. Provision the authorized production key in your approved key store. Set environment secret `OPPSAI_RELEASE_SIGNING_KEY_PEM` and environment variables `OPPSAI_RELEASE_PUBLIC_KEY_PEM` and `OPPSAI_RELEASE_PUBLIC_KEY_SHA256`. Use the helper to derive the fingerprint from the public PEM and distribute the trust anchor through a separately trusted channel. No production key or secret was created or changed here.
3. Run native AMD64 systemd lifecycle and reboot acceptance. **Native AMD64 acceptance remains pending.** With the protected settings and approved tag in place, first run the signing workflow with `stage_draft` unchecked and review its results.
4. Run the HTTPS preflight from the installation environment against the approved endpoint once the signed assets are available. To rehearse before publication, serve the same versioned asset layout on an approved private HTTPS endpoint and pass its base URL to the preflight. The final public asset path is still unverified.

The [production runbook](docs/tracks/F-release.md#production-signing-setup) contains the exact settings and commands. No hosted workflow was dispatched and no release was staged or published.

## Track F local security review · 2026-12-14

- Reviewed the bootstrap trust chain, installed executable and configuration permissions, systemd service identities, the upgrade recovery gate and draft-release workflow. The installer now rejects unexpected and non-regular archive members and checks root ownership and write permissions of protected paths. The privileged CLI validates the release path and installer before executing it. Both systemd services now require a live installer activation while the recovery marker exists. An ordinary stale permit can no longer authorize startup.
- The release workflow builds without the private key, then supplies it only to `scripts/sign-packages.sh` in the signing step. The helper validates both archive digests, the rendered bootstrap and the key pair, signs the bootstrap and the checksum manifest separately, and removes its temporary key. The installation instructions require verification with an independently trusted public key before running the bootstrap as root.

| Check | Observed result |
| --- | --- |
| `bash tests/installer-verification.sh`, Bash syntax checks, `goreleaser check`, workflow YAML parse and `git diff --check` | Passed. The installer rejected wrong keys, modified or duplicate entries, unexpected archive members and non-regular members. Ambient `TAR_OPTIONS` did not affect the check. |
| `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build` | Passed on macOS ARM64. Svelte reported zero errors and warnings. npm reported an advisory for the optional `fsevents` install script. |
| `go test -count=1 -tags frontend ./...`, `go vet -tags frontend ./...` | Passed on macOS ARM64. The uncached tests ran outside the default sandbox for loopback access. |
| Local `goreleaser release --skip=publish,sign,validate,changelog`, `scripts/sign-packages.sh`, `openssl dgst -sha256 -verify` and `scripts/verify-packages.sh` | Built and verified AMD64 and ARM64 at `dist/track-f-security/v0.1.0-alpha`. A mismatched signing key and an altered standalone bootstrap were rejected. The local signing key was disposable. |
| Loopback HTTPS release download using a disposable TLS certificate and `install.sh --verify-only` | Verified a signed AMD64 download with a trusted certificate. Rejected both an untrusted certificate and an HTTPS-to-HTTP redirect. |
| Extracted the draft-staging step from `.github/workflows/release.yml` and ran it against a local Git remote with a stub `gh` command | Accepted unchanged lightweight and annotated tags and passed `--draft` and `install.sh.sig` to the stub. Rejected a moved tag before calling `gh`. |
| `tests/ssh-release-smoke.sh` with the hardened ARM64 lifecycle fixture | Passed on fresh Ubuntu 24.04 and Debian 13 ARM64 systemd VMs, including real guest reboots and automatic startup. The installer and root CLI rejected a group-writable installed installer. Both units stayed stopped during pending recovery with a stale permit. Signed upgrade, failed-activation recovery, password reset and data-preserving uninstall passed. Both guests were stopped after testing. |
| Network-disabled Ubuntu ARM64 container with a synthetic activation permit | A live process's file descriptor matched the lock inode. After `SIGKILL` the abandoned symlink no longer matched. |

**Remaining release blockers**

- Native AMD64 lifecycle and reboot acceptance is still pending for this revision. Both architectures build locally. The systemd lifecycle still needs a native AMD64 host.
- Configure and verify protected release tags and the `release-signing` environment, provision the production signing key, and distribute its trust anchor independently of the bootstrap. Verify the production HTTPS endpoint and exercise the revised draft workflow with those controls in place. The local review used only disposable keys and a loopback HTTPS endpoint.
- Publication requires explicit approval. No draft or release was staged or published during this review.

The stale-permit regression exercises the startup gate. An abrupt power cut during activation and production signing-key rotation were outside the local tests. The retained SQLite snapshot is service-owned, so disaster recovery from a compromised dashboard requires an independently protected backup.

## Track F private SSH runner preparation · 2026-12-14

- Added `tests/ssh-release-smoke.sh` and documented the private SSH invocation in `docs/tracks/F-release.md`. The driver verifies the base, upgrade and failed-activation archives locally. It streams only the rendered bootstrap, archives and signature files to the disposable guest. It checks the target architecture and systemd PID 1, requests a systemd reboot and requires a new Linux boot ID before continuing the lifecycle tests.
- The local transfer check staged ten expected files and re-verified all three AMD64 archives through the staged bootstrap. `bash -n tests/ssh-release-smoke.sh`, `bash tests/installer-verification.sh`, `goreleaser check`, and `git diff --check` passed. The driver refused an AMD64 fixture against an ARM64 guest before installation.
- `bash tests/ssh-release-smoke.sh --disposable lima-oppsai-track-f-ssh-final /private/tmp/oppsai-track-f-fixture arm64` passed on a fresh Ubuntu 24.04 ARM64 Lima guest with Lima's SSH configuration. The guest rebooted from boot ID `ab9fcd9c-9df2-4fe2-acd8-5b8e89550a46` to `114bc53c-7f41-4e0c-a797-22f9714c6728`. The run verified signed installation and reinstall, automatic startup of both services with existing data, signed upgrade, rejected equal and older versions, failed-activation recovery from SQLite, password reset and session revocation, and data-preserving uninstall. An earlier launch was interrupted when the driver file was edited while Bash still had it open. Its staged post-boot checks passed when resumed separately. Both guests were stopped.
- `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `go test -tags frontend ./...`, and `go vet -tags frontend ./...` passed on macOS ARM64. The Go suite used cached test results and Svelte reported zero diagnostics.
- Native AMD64 acceptance remains pending. All follow-up verification ran locally. No release was staged or published.

## Track F native AMD64 follow-up · 2026-12-14

- Built the AMD64 lifecycle fixture with `GOCACHE=/private/tmp/oppsai-ui-gocache bash tests/package-fixture.sh /private/tmp/oppsai-track-f-native-amd64-fixture amd64 --lifecycle`. Both packaged executables are statically linked x86-64 Linux binaries. OpenSSL and `sha256sum -c checksums.txt` verified all three locally signed archives. The SHA-256 digests are `171f79abb34260ed061d1db41398e25ca4cd7fda0da5587a32d7860274b3e501` for the base, `ef3646364650e059552fbbc1c4b65c175f9e01e757b8757d9b0795a4f90e46c2` for the upgrade, and `d5e31b9229665091479ea9e677006798bee5def91c49316e461ac32a80a7646d` for the deliberate activation-failure fixture.
- Prepared a disposable GitHub-hosted x64 workflow with a digest-pinned Ubuntu 24.04 guest, mandatory KVM acceleration, and a guest boot ID comparison around `systemctl reboot`. Automatic approval review rejected uploading the unpublished Track F implementation and workflow to the public GitHub repository. A read-only `git ls-remote --exit-code origin refs/heads/codex/track-f-native-amd64` returned exit status 2, confirming the acceptance branch was absent. There was no workflow run, staging, or release publication.
- Native signed install, reboot persistence, upgrade and failed-activation recovery, password reset, and uninstall remain pending. The available local host is macOS ARM64. The follow-up needs an approved private AMD64 systemd runner or host that can reboot.

## Track F release packaging and lifecycle · 2026-12-14

- The curl-compatible bootstrap detects native AMD64 or ARM64, authenticates the release manifest and archive, keeps setup on the controlling TTY, and installs the dashboard and agent under their packaged systemd identities. Installed upgrades check the live dashboard version and agent socket. A durable recovery record points to the checked pre-update database snapshot and gates dashboard startup while recovery is pending.
- The GitHub Actions matrix builds signed test packages on native Ubuntu AMD64 and ARM64 systemd runners. The manually dispatched release workflow accepts a tag from `main`, requires both jobs, signs with a configured key, verifies both archives against the rendered installer, and stages a draft. This work did not stage or publish a release.

| Check | Observed result |
| --- | --- |
| `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build` | Passed on macOS ARM64. Svelte reported zero errors and warnings. npm reported an install-script advisory for the optional macOS package `fsevents`. |
| `go test -count=1 -tags frontend ./...`, `go vet -tags frontend ./...` | Passed. The uncached tests ran outside the default sandbox to allow loopback listeners. |
| `bash tests/installer-verification.sh`, `goreleaser check` | Passed. Rejected missing or incorrect trust roots, a missing platform entry, altered manifest and archive, and duplicated digest and archive members. |
| `goreleaser release --skip=publish,validate,changelog` with a local `v0.1.0-alpha` tag override and output path `dist/track-f/v0.1.0-alpha` | Built both architecture archives, including four stripped, statically linked Linux binaries. OpenSSL verified the detached signature, `sha256sum -c checksums.txt` matched both archives, and `scripts/verify-packages.sh` verified each archive and its embedded bootstrap against the standalone installer. The local build used a one-use RSA key and no Git tag or publishing token. |
| `bash tests/package-fixture.sh /private/tmp/oppsai-track-f-fixture arm64 --lifecycle`, `python3 -u linux-smoke.py oppsai-track-f-fixture --phase before-reboot` and `--phase after-reboot` | Passed in fresh Ubuntu 24.04 and Debian 13 ARM64 systemd guests. Verified piped installation, hidden setup, repeat installation, a changed boot ID and automatic startup of both services, successful signed upgrade, rejection of equal and older tags, deliberately failed signed activation with dashboard startup gated, checked SQLite snapshot recovery, password reset with old password and session rejection, and data-preserving uninstall. |
| `bash tests/lima-release-smoke.sh dist/track-f/v0.1.0-alpha /private/tmp/oppsai-track-e-lima.yaml` | Passed from provisioning through shutdown on a fresh Ubuntu 24.04 ARM64 systemd guest. The exact GoReleaser archive passed piped installation, boot persistence, password recovery and uninstall. Signed upgrades used the separate same-key lifecycle fixture above. The harness log is at `/private/tmp/oppsai-track-f-goreleaser-smoke.log`. |
| `docker run --rm --network none --pull never --platform linux/amd64 … ubuntu:24.04` | Extracted the exact GoReleaser AMD64 archive. The emulated `x86_64` container ran `oppsai version` and `oppsai-agent --help`. The ARM64 Docker host cannot supply native AMD64 systemd boot acceptance. |

The AMD64 archive SHA-256 is `b8ef85f4023b63525decfcf067863427423fc29f64c39ab22c91fb7a081990d3`. The ARM64 archive SHA-256 is `e1de00a001f79c7c840b4cf3d2e5bb948b6f3623db471cdefde51af1fe0103c1`. The directory also holds `install.sh`, `checksums.txt`, `checksums.txt.sig`, and `signing.pub`. An initial post-boot invocation found that both guests clear `/tmp` at boot. The corrected Lima driver stages the fixture and test script under `/var/tmp`.

Open release gates are native AMD64 lifecycle and boot acceptance on this revision, protected production signing and bootstrap distribution, security review, and explicit publication approval. The disposable key authenticates local artifacts only. Public HTTPS release downloads and an abrupt power cut during a running update were outside the completed tests.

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

Lead integration requirements are a same-origin HTTPS dashboard with WebSocket forwarding and unbuffered NDJSON, the protected Linux agent socket and workspace, and a configured Codex App Server with an authorized API key for credentialed AI testing. Static publication needs the separate configured HTTPS origin and listener. Live verification of Linux PTY, filesystem, systemd, static publication, and credentialed Codex inference is pending for this frontend revision. The browser test coverage for those features uses fixtures. Setup and password recovery use the existing CLI. Personal account sign-in had not been implemented for that frontend revision.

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
- Implemented the Codex App Server API-key and ChatGPT device-code connections, streaming advisory turns, and bounded typed resource diagnostics. Live personal-account verification is pending.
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

1. Run the Track E smoke test with `--live-key` for successful streamed inference using an authorized Platform project key. With an authorized ChatGPT Plus or Pro account, verify device-code authorization, a streamed turn, service restart and restore, and explicit disconnect.
2. Run the Track D acceptance suite against an authorized staging ingress with public DNS and ACME.
3. Configure the official signing key and bootstrap host after release gates pass. Local packages are under `dist/v0.1.0-alpha`.

### 2026-12-20 — Single offline test archive

- On macOS ARM64 with Node 26.15.0 and Go 1.27.5, `npm --prefix web ci` (fsevents script warning), `npm --prefix web run check` (zero errors/warnings), `npm --prefix web run build`, `go test -tags frontend ./...` and `go vet -tags frontend ./...` passed.
- `bash scripts/package-local.sh` built both CPU packages and verified signatures and embedded installers. Final archive SHA-256 ed0eea08ae037512513706169874e6404c6e9298d4fc50c596125b87d04ecf0e. One-use test key only.
- Docker bind mounts did not expose the file. Streamed it over stdin to `docker run --rm -i oppsai-local-systemd:ubuntu24.04 bash -ec` and ran the README verification block with HOME=/tmp. Digest, installer signature, both --verify-only checks and README hash comparison passed. No live systemd install, native AMD64 lifecycle, production signing or publication in this run. Release status unchanged.

### 2026-12-20 — Public alpha download

- GitHub Actions API reported CI success for 4f3aab6. Copied the previously verified dual-architecture archive unchanged into downloads/ and confirmed its recorded digest with `sha256sum -c -`. Added direct download, offline transfer and verification to README.md. The embedded guide is the original build snapshot.
- Public test distribution only. No change to production readiness, signing or lifecycle evidence.
- Verified the public commit-specific download with `curl -fsSL` piped to `sha256sum`. Its digest matches. Pinned both README URLs to a0ca7c6 because the branch URL returned HTTP 404 immediately after upload.

### 2026-12-20 — GitHub prerelease v0.1.0-alpha

- CI 50656594345 passed for f589fe2. One-time GitHub Actions run 50657052050 checked the original package digest and published the prerelease with `gh release create`. Removed the temporary workflow after success.
- `git ls-remote origin refs/tags/v0.1.0-alpha` returned f589fe2. GitHub releases API confirmed a public prerelease with one 36,909,945-byte Linux test asset matching the previously recorded SHA-256. Updated both README download links. No production signing or new reboot tests.
- Downloaded the GitHub release URL with `curl -fsSL` and piped into `sha256sum`. The complete download matched ed0eea08ae037512513706169874e6404c6e9298d4fc50c596125b87d04ecf0e.

### 2026-12-20 — Guided terminal installation

- `bash -n scripts/get-oppsai.sh` passed. `curl -fsSL` on the pinned 59702c9 URL piped to `cmp - scripts/get-oppsai.sh` matched.
- Ran the README command with `--verify-only` using `docker run --rm oppsai-local-systemd:ubuntu24.04 bash -c` on ARM64. GitHub release download, SHA-256, bootstrap signature and platform verification passed. Running without the flag stopped as expected without systemd. No live service setup, credential prompts or AMD64 execution tested in this run.

### 2026-12-20 — Nginx root URL and password retry

- `go test -tags frontend ./cmd/oppsai`, `go test -tags frontend ./...`, `go vet -tags frontend ./...`, `bash -n scripts/get-oppsai.sh` and `git diff --check` passed. Tests cover short input, mismatch, valid input and EOF.
- Disposable Ubuntu 24.04 ARM64 Docker container only: installed nginx and certbot, ran `nginx -t`, tested HTTP redirect and HTTPS / with curl and a local certificate, and exercised config preservation and health verification using a Python loopback server. Stubbed systemctl, apt and certificate issuance in the configuration test. No public ACME, reboot or live VPS install tested. Final host guard passed nginx -t.
- Existing alpha archive unchanged. The guided command retries the published CLI on its two password errors, repeating username entry. New builds retry password only. No production release change.

### 2026-12-20 — Codex repair

- `bash -n scripts/get-oppsai.sh` passed. Checked official rust-v0.172.0 Linux musl SHA-256 values via GitHub API. In disposable Ubuntu ARM64 Docker, downloaded the official archive and tested the helper with cached download, apt, restart and doctor stubs. Real digest, extraction, `runuser -u oppsai -- /usr/local/bin/codex --version` and App Server initialize passed. Confirmed Nginx helper and domain validation still load in Linux Bash. No live VPS, full systemd restart, AMD64 execution or sign-in tested.

### 2026-12-20 — Codex request rejection and gateway handling

- Fixed a test fixture quoting error during development. `go test -tags frontend ./internal/ai`, `go test -race ./internal/ai`, `go test -tags frontend ./...`, `go vet -tags frontend ./...`, `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web test` (18 passed) and `git diff --check` passed. Mock RPC rejections allowed a subsequent turn. A simulated HTML 502 on status recovered without a POST.
- `cd build/502 && bash package.sh` used a local copy of scripts/package-local.sh with adjusted working directory and test tag v0.1.0-alpha.1. Both Linux payloads verified, SHA-256 3a94e4a2d460ce9a737da0e3f67ae99dc91a4717ec5dab19ce87f67c1ca626e9. Fresh VM fixture only. No GitHub release or VPS changes. No live proxy logs, credentials or reproduction of the reported 502.

### v0.1.0-alpha.1 release preparation

- `npm --prefix web ci`, `npm --prefix web run check` (0 warnings/errors), `npm --prefix web run build`, `go test -tags frontend ./...`, `go vet -tags frontend ./...`, `npm --prefix web test` (18 passed), and `bash -n` on both guided scripts passed on macOS ARM64. Reused the verified alpha.1 archive above. The public alpha packages have different one-use keys, so the guided update verifies the new package independently before invoking its managed update mode.
- Public release run 50664615354 passed on native Ubuntu 24.04 AMD64 and ARM64 using the actual old and new packages. Both verified login, project, file, settings, backups, and repeat invocation. GitHub API release digests matched local SHA-256. Downloaded both updater URLs with curl and checked against scripts/update-alpha.sh. No user VPS accessed.

### Alpha.2 provider errors

- The user's Nginx log showed POST /api/projects/{id}/build returning 502 while health, status, usage and models returned 200. Changed project build responses to report provider error messages and RPC codes with credential-pattern redaction, returning 422 for provider rejection and distinct statuses for busy, disconnected and timed-out requests. No raw provider payloads in logs.
- Tests cover rejection details, credential redaction, subsequent turns and the project build error response. npm ci/check/build and go test -tags frontend ./... / go vet -tags frontend ./... passed on macOS ARM64 after correcting the new test request content type.
- Release workflow builds the package on GitHub and exercises existing alpha → alpha.1 → alpha.2 on native disposable systemd runners before publishing. No access to the user's VPS.

### Guided Bubblewrap AppArmor repair

- Added distribution profile installation and loading to Codex setup and the guided updater. The runtime probe creates user and network namespaces as `oppsai`. The updater verifies the existing release script and delegates database and workspace backups to it on version changes.
- `bash -n scripts/get-oppsai.sh` and `git diff --check` passed. Live AppArmor enforcement on the user VPS remains to be verified.

### Public Nginx project hosting

- Added guided Nginx project hostname configuration, separate HTTPS project origin, backup and rollback and removed the direct workload port fallback in the dashboard.
- `npm --prefix web ci`, `npm --prefix web run check` (zero diagnostics), `npm --prefix web run build`, `go test -tags frontend ./...`, `go vet -tags frontend ./...`, `bash -n scripts/get-oppsai.sh`, and `git diff --check` passed on macOS ARM64. Cross-built Linux ARM64 deployment tests and ran TestLoopbackStaticOriginAndAutoDeploy in disposable Ubuntu Docker, including real loopback HTTP proxy and HTTPS hostname/prefix routing. Public DNS and certificate issuance require a live hostname.

### Preserve existing project listener

- Corrected guided public hosting to retain the configured IPv4/IPv6 loopback address and port and use its canonical form in the Nginx upstream. Rejects non-loopback addresses and ports conflicting with other listeners. Tested the config transformation with custom IPv4 and IPv6 listeners, default listener, invalid public address and dashboard collision. `bash -n scripts/get-oppsai.sh` and `git diff --check` passed. Live DNS and certificate issuance pending.

### Automatic projects hostname

- Guided fresh installation and standalone project-hosting mode derive a projects subdomain from the configured dashboard HTTPS origin and retain an existing public projects hostname. A DNS resolution check gives the exact hostname to configure before attempting certificate issuance.
- `bash -n scripts/get-oppsai.sh`, `git diff --check` and extracted Python helper tests passed for apex domain, nested dashboard domain, existing project host, private HTTP and public IP origins. Live DNS and certificate issuance depend on the VPS DNS configuration.

### Clean reinstall mode

- Added a guided reset that verifies the signed package before archiving managed configuration, database, workspace, service and proxy configuration, and releases. Retains the managed marker and service accounts for safe reinitialization. Stops dedicated Podman workloads when the socket is available. Retains certificates and installed host packages.
- `bash -n scripts/get-oppsai.sh` and `git diff --check` passed. Live reset has not been attempted on the user VPS because no authenticated SSH target is available.

### Shared HTTPS dashboard project routing

- Explicit sharedProjectOrigin setting permits the same dashboard HTTPS origin on a separate loopback project listener. Opaque CSP sandbox, stripped cookies and authorization, response-header allowlist, and blocked protocol upgrades protect the dashboard origin. Guided Nginx setup adds a managed /p/ location using the existing dashboard hostname and TLS certificate. Retains configuration backup and rolls back on failed health or sandbox probe.
- npm ci/check/build, go test -tags frontend ./..., go vet -tags frontend ./..., bash syntax checks and git diff --check passed. Linux ARM64 Docker deployment test verified shared static and proxied workload routing, credential stripping and response sandbox policy. Alpha.3 workflow builds both packages and tests real upgrades and HTTPS Nginx activation on disposable native runners.
- Headless Chrome on a disposable local HTTP fixture with the exact shared CSP confirmed the document origin is null, localStorage access fails, and credentialed fetch cannot read the dashboard session response.
- Public alpha.3 workflow 50732997048 completed successfully on both native Ubuntu architectures, including regular package upgrades, a managed source-build directory upgrade and live Nginx HTTPS sandbox configuration. Published archive digest daadf009318e2795f03b65e2a1e8f354f83dbce2f5d171206025dad0ff7044be; downloaded updater matched GitHub digest a103bddace82ca57cdf1f8055c90c4e35dd5e09d79bf8e738f161395921d33d9. Guided installer now defaults to shared HTTPS hosting using the pinned alpha.3 release and updater.

### Automatic workload prerequisites in guided setup

- Fresh and clean alpha.3 setup fetches the pinned, SHA-256-verified rootless Podman bootstrap before changing the installation. Installs Podman, catatonit, UID mapping, rootless networking/storage, D-Bus user services, CNI plugins, Git and Python 3. Uses the protected management agent's read-only workload capability request under the dashboard identity after checking doctor. A failed probe stops setup with an actionable error. Added --workloads-only for retrying setup on the installed VPS.
- Verified the published bootstrap SHA-256, Bash syntax and git diff. Tested the exact capability probe against disposable Unix socket fixtures for success, worker unavailable and agent error. The existing pinned bootstrap has previous disposable Linux workload acceptance recorded above. This change does not alter the published alpha.3 binaries. Fresh live installation on the user's VPS has not been performed.

### Same-domain live deployment links

- The frontend rejected every HTTPS URL on the dashboard hostname even after alpha.3 enabled sandboxed shared hosting. The link validator now accepts only the exact current project path on the dashboard host, while preserving existing separate-host behavior. Manual deployment actions refresh the project header and the queue refreshes URLs when ready. Workload links require a running, verified release on an eligible backend port. Codex changes are guided to use relative browser and API URLs.
- Added browser regression cases for same-domain static deployment, queued Podman completion, and rejection of dashboard API and other-project paths. npm ci/check/build, browser tests, go test -tags frontend ./... and go vet -tags frontend ./... passed locally. Alpha.4 workflow verifies data-preserving upgrades and opens the existing published static snapshot over the same Nginx HTTPS origin.
- Published alpha.4 after workflow 50788484507 passed both native AMD64 and ARM64 upgrades, preserved database/config/workspace, and verified the existing static snapshot returned the expected HTML over HTTPS with its exact dashboard-domain deployment URL. Public archive SHA-256 5acaa1685c9113bad54c7523751d75810ea2e1ec5f3f3e35f583d9f69b0a3f66 and downloaded updater SHA-256 5a24f4039d99ab37181d68712c0e6b4f37cb56f272cd3ca363a3cc1589d58b33. Guided installer updated to those pinned assets.

### AI repair entry points

- Failed deployment jobs, failed deployment operations, stopped or unverified releases, failed project workloads, and failed HTTP health checks can open a prefilled project Codex repair request. Changes use the existing proposal and approval flow.
- Service rows with issues offer AI diagnosis. Eligible incident recovery uses the existing typed approval and verification flow. Other services open an advisory request in the assistant.
- `git diff --check` passed. No application tests or live VPS recovery were run.

### Fix with AI release candidate v0.1.0-alpha.5

- `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web test` (24 passed), `go test -tags frontend ./...`, and `go vet -tags frontend ./...` passed. Browser tests use mocked provider and service responses.
- The alpha.5 workflow gates publication on the browser and Go checks and disposable Linux AMD64/ARM64 upgrades, including preservation of SQLite, configuration, and the project workspace through alpha.4 to alpha.5. This workflow has not run yet.
- GitHub HTTPS push has no credentials available and GitHub SSH rejected the agent's key.

### Start AI project repair from the failure action

- Fix with AI now starts one project repair proposal when Codex is connected. Applying files and any associated deployment remain in the existing review flow.
- Services eligible for managed recovery still open the typed diagnosis and approval flow. Other service rows label their chat action Diagnose with AI.
- Updated the browser regression case to expect a build request and no apply request. `git diff --check` passed. The browser case was not run for this change.

### Alpha.6 release candidate

- `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web test` (24 passed), `go test -tags frontend ./...`, and `go vet -tags frontend ./...` passed. The repair regression confirms one proposal request and no apply request.
- The alpha.6 updater keeps the existing Nginx configuration and uses the in-place update path. The release workflow tests persistence through alpha.5 to alpha.6 on disposable AMD64 and ARM64 Linux runners before publishing. Those upgrade jobs have not run.
- GitHub HTTPS authentication is unavailable and SSH rejected the active key.

### Model selection for AI repair

- Project repair opens the project workbench with the failure context and waits for the selected model and reasoning effort before generating the reviewable proposal.
- Service recovery offers the same model choices and passes the selections to the read-only Codex diagnosis. The existing incident, allowlist, approval and verification checks still govern restarts.
- Updated the existing browser cases for the new selection step. Ran gofmt and git diff --check. Application tests were not run.

### Open service recovery directly from the failed unit

- A failed manageable systemd unit can start recovery before the monitor records its incident. The authenticated preparation route rereads the unit through the protected agent and records an active incident only when the unit is allowlisted and currently failed. Diagnosis, restart approval and verification still run through the existing incident recovery routes.
- Project repair labels the apply action and reports when applying the selected files queued deployment. Deployment status remains visible while the job runs.
- Ran gofmt and git diff --check. Application tests and live recovery were not run.

### Alpha.7 release candidate

- `npm --prefix web ci`, frontend check and build, `npm --prefix web test` (24 passed), `go test -tags frontend ./...`, and `go vet -tags frontend ./...` passed. Browser and Go tests stub the AI provider. They confirm selected model and effort, approved project file application, and verified service restart after approval.
- Built the alpha.7 test package and installed it in a disposable Ubuntu 24.04 ARM64 systemd container. The recovery smoke test opened an incident for a real failed service, restarted it after approval, and verified it. The deployment smoke test broke a static deployment, applied deterministic repair files through the same endpoint used by Fix with AI, waited for deployment, and checked the served bytes.
- The full release workflow will run in-place upgrade and repair checks on both Linux architectures. The local full-chain attempt was stopped while waiting for a historical release download. GitHub push requires credentials.

### Retry AI repair with the latest deployment failure

- Project repair now includes the displayed deployment failure report and can start a revised proposal when the approved repair fails deployment. The operator still selects the model and reasoning effort before generation.
- The managed-service repair button reports a missing Codex connection in place instead of opening chat. The existing typed restart and verification flow remains the execution path.
- `git diff --check` passed. Application tests were not run.

### Alpha.8 release candidate

- `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web test` (24 passed), `go test -tags frontend ./...`, and `go vet -tags frontend ./...` passed. The browser regression checks that a failed repair deployment offers a new proposal with the latest error in its prompt.
- Prepared the alpha.8 workflow and updater. Bash syntax, Python syntax, and `git diff --check` passed. The workflow gates publication on disposable AMD64 and ARM64 upgrade and repair checks. Those jobs have not run because HTTPS push requires GitHub credentials.

### Process repair workbench

- Added the dashboard route `#process-repair`, linked as **Fix with AI** under Processes. It lists detected issues without the overview limit and supports searching and filtering. The page shows incident evidence, opens service logs for operator review, and renders model and reasoning selection, plan review, restart approval, and verification inline.
- Reused the existing authenticated service diagnosis and recovery endpoints. Codex receives structured agent observations. The workbench does not send raw logs to the provider or build a new vector index.
- `git diff --check` passed. No application tests or live restarts were run.

### Alpha.9 release candidate

- `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web test` (24 passed), `go test -tags frontend ./...`, and `go vet -tags frontend ./...` passed. The browser regression verifies navigation into the workbench, evidence, model and effort selection, observe-only and expired plans.
- Alpha.9 workflow includes the data-preserving upgrade and actual recovery checks on disposable AMD64 and ARM64 runners.

### Individual process diagnosis pages

- Process names, inspect actions and AI actions open a dedicated hash route keyed by kind, name and process PID where applicable. The detail page shows related incidents, searchable redacted service logs, model and effort controls, and inline service actions.
- The authenticated recovery endpoint retrieves up to 60 recent matching journal lines (12,000 characters) from the agent. Other processes use the advisory turn endpoint inline. Updated existing browser expectations for navigation.
- Ran gofmt and `git diff --check`. Application checks and live VPS recovery were not run for this revision.

### Alpha.10 release candidate

- `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `npm --prefix web test` (25 passed after correcting navigation and log selectors), `go test -tags frontend ./...` and `go vet -tags frontend ./...` passed. Browser coverage includes a direct page reload, filtered logs, model and effort selection, and inline restart approval and verification using mocked responses. The Go diagnosis fixture confirmed journal filtering and credential redaction before provider submission.
- `bash -n scripts/update-alpha-ten.sh`, Python AST parsing and `git diff --check` passed. The release workflow checks the upgrade from alpha.9 and real service and deployment recovery on both architectures.

### Alpha.11 release candidate

- Frontend check and build, all 26 browser tests, Go tests and vet passed. The new browser case checks hidden process tabs and filtered journal evidence in the linked project repair prompt. The dashboard tests use mocked API responses.
- Bash syntax, Python AST parsing and git diff checks passed. The workflow gates publication on in-place AMD64 and ARM64 upgrades from alpha.10, backup integrity and recovery checks. GitHub HTTPS credentials and an accepted SSH key were unavailable, so the workflow has not run.

### Alpha.12 release candidate

- Frontend check and build, the 26-test browser suite, the focused catalog browser test, Go tests and vet passed. Catalog HTTP tests run fixture executables and cover approval, session binding, replay prevention, and both cleared and persistent faults. The browser test uses mocked API responses.
- Updater Bash syntax, upgrade fixture Python syntax and `git diff --check` passed. The release workflow checks upgrades from alpha.11 on AMD64 and ARM64 before publication. The GitHub push is blocked by missing HTTPS credentials.

### Guided Podman worker repair

- Added a session-bound approval for repairing the guided rootless Podman API worker. The agent uses its existing unprivileged worker identity, fixed systemd user service and actual rootless Podman API probe. The process repair page and relevant service detail pages expose the command and verification arguments.
- Ran gofmt and git diff --check. Application tests and live worker recovery were not run.

### Alpha.13 release candidate

- Frontend check and build, the 27-test browser suite, the focused Podman approval browser test, Go tests and vet passed. The approval tests use a simulated worker to verify command preview, session binding, replay protection and the failure response when the worker does not verify.
- Bash syntax, Python AST parsing and `git diff --check` passed. The release workflow checks in-place upgrades from alpha.12 on both Linux architectures. A live Podman repair was not performed. GitHub HTTPS credentials are unavailable.

### Alpha.14 release candidate

- Frontend check and build, all 29 browser tests, Go tests and vet passed. The Podman detail regression verifies the worker control is visible, the conflicting catalog warning is absent, and a healthy probe does not send an approval request. The browser uses mocked worker responses.
- Bash syntax, Python AST parsing and `git diff --check` passed. The workflow gates publication on in-place upgrade checks from alpha.13 on both Linux architectures. HTTPS push requires credentials unavailable in this workspace.

### Guided alpha.15 installation

- Updated the guided installer to verify and install alpha.15 directly with the existing Podman, Codex and Nginx setup prompts. Shared project hosting now uses a separately pinned setup script instead of executing an older release updater.
- Updated the README and packaged the guided script and revised instructions for the public documentation site. Bash syntax and git diff checks passed. A live VPS install was not run.

- Tested the exact guided installer on a disposable Ubuntu 24.04 ARM64 Lima VM, first with a fresh install and then with `--clean-install`. Both reported alpha.15 and passed the rootless Podman API check, Codex App Server availability, Nginx HTTPS health, and shared project route policy. The VM used a trusted fixture certificate with Certbot issuance simulated.
- The clean reinstall archived the original configuration and workspace marker. The archived SQLite database passed its integrity check and retained its marker. The new database and workspace lacked the old markers. The published installer matched the tested script byte for byte. GitHub HTTPS credentials were unavailable and SSH authentication was rejected.
