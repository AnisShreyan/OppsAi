# OppsAi Product Overview

**OppsAi** (`v0.1.0-alpha`) is a self-hosted Linux VPS management panel designed for a single administrator. It combines a lightweight Go HTTP server (with an embedded SvelteKit dashboard and SQLite store) and a separate privileged Linux management agent communicating over a protected Unix domain socket.

OppsAi works fully without an AI provider. An optional Codex App Server integration adds advisory diagnostics, structured incident recommendations, and operator-reviewed project generation.

---

## 1. Architecture and Privilege Separation

OppsAi enforces strict OS-level identity separation so the web-facing dashboard never runs as `root` and browser shells cannot tamper with dashboard state or service configuration.

```mermaid
flowchart LR
    Browser["Operator Browser (HTTPS / Loopback 127.0.0.1:8088)"]
    Proxy["Reverse Proxy / SSH Tunnel"]
    Dash["oppsai (User: oppsai)\nChi API, Embedded SvelteKit, SQLite"]
    Agent["oppsai-agent (Root, CAP_SETUID/SYS_PTRACE)\nUnix Socket: /run/oppsai-agent/agent.sock"]
    Shell["oppsai-shell (Unprivileged)\nBrowser PTY Terminal"]
    Deploy["oppsai-deploy (Optional Rootless Podman)\nBuilds & Runs Project Containers/Pods"]
    Caddy["caddy (Optional Proxy User)\nAdmin Socket: /run/oppsai-caddy/admin.sock"]
    Codex["codex app-server (User: oppsai)\nRead-only Diagnostics & Drafts"]

    Browser --> Proxy --> Dash
    Dash -->|"SO_PEERCRED verified Unix RPC"| Agent
    Dash -->|"Stdio JSON-RPC (no shell/web tools)"| Codex
    Agent -->|"setuid/setgid PTY"| Shell
    Agent -->|"--workload-worker"| Deploy
    Agent -->|"ETag-checked route API"| Caddy
```

### Runtime Identities
| Identity | Role | Boundaries |
| --- | --- | --- |
| `oppsai` | Dashboard HTTP/WebSocket server, SQLite database, monitoring, static file server, and Codex subprocess | Non-root, zero Linux capabilities (`CapabilityBoundingSet=`), `NoNewPrivileges=yes`, `ProtectSystem=strict`, no access to `/var/lib/oppsai-shell`. |
| `oppsai-agent` | Privileged Linux management daemon | Listens on `/run/oppsai-agent/agent.sock`, verifies `SO_PEERCRED` matches the `oppsai` UID, validates every typed request, and drops privileges for shells and workloads. |
| `oppsai-shell` | Interactive browser terminal (`xterm.js`) | Non-root account with zero capabilities; runs in `/srv/oppsai/projects` with shared `oppsai-projects` group access. |
| `oppsai-deploy` *(opt-in)* | Rootless Podman workload runner | Dedicated user with its own rootless Podman socket, user systemd build bus, and cgroup v2 resource limits; isolated from `oppsai` and `oppsai-shell`. |
| `caddy` *(opt-in)* | Managed HTTPS reverse proxy | Exposes `/config/apps/http/servers/oppsai/routes` over a protected Unix admin socket for per-project custom domains. |

---

## 2. Core Product Capabilities

### 2.1 Overview and Real-Time Host Metrics
- **Live telemetry**: Samples CPU, memory, workspace disk usage, network byte counters, distribution/uptime, running systemd services, registered project count, and active incidents (`internal/system/overview.go`).
- **Transport**: Streams snapshots over `WS /api/overview/ws` and serves `GET /api/overview` for initial/fallback loads (`web/src/lib/components/overview.svelte`).

### 2.2 Projects, Discovery, and Live Runtime Inventory
OppsAi tracks projects in SQLite mapped 1:1 to single-level directories under the configured workspace (`/srv/oppsai/projects`).

- **Creation methods** (`POST /api/projects`):
  - **Empty**: Creates a clean project directory.
  - **Import**: Registers an existing workspace directory discovered via `GET /api/projects/discover`.
  - **Git clone**: Performs a shallow (`--depth=1`) public HTTPS clone on Linux (`internal/projects/clone_linux.go`) with SSRF protection (blocks private/loopback/link-local IPv4 and non-public addresses, disables redirects/credentials/submodules/LFS).
- **Runtime auto-detection** (`detectRuntime` in `internal/projects/projects.go`): Identifies `stack` (`oppsai-stack.json`), `compose` (`compose.yaml` / `docker-compose.yml`), `docker` (`Dockerfile`), `node`, `go`, `python`, `rust`, `php`, and `static` (`index.html`).
- **AI Project Drafting** (`POST /api/projects/draft` & `/api/projects/draft/save`): When AI is connected on Linux, Codex generates structured files (`<= 32` files, `<= 96 KiB`) for `static`, `container`, `stack`, or `compose` briefs. The operator reviews the generated files in `ProjectDraft` before atomically saving them into the workspace.
- **VPS Workload Inventory** (`GET /api/projects/inventory`): Combines active systemd units, running Docker containers (from `/run/docker.sock` if present), managed Podman containers (`io.oppsai.project` label), workspace-associated processes, and listening TCP sockets (`ss -H -lntp`) with search/filtering in the **Running on VPS** tab.

### 2.3 Deployments and Managed Workloads
OppsAi supports three deployment models depending on project runtime and host provisioning:

1. **Static Site Snapshots** (`staticListen` + `staticOrigin`):
   - Publishes ordinary files (`index.html` + assets, rejecting links/special files) to a private state directory served only at `/p/{project-id}/` on a separate loopback listener behind a distinct HTTPS origin.
   - Supports one-click **Deploy** and **Rollback** to the previous snapshot. Failed publications open an incident and preserve the active site.
2. **Managed Single-Container & Multi-Service Podman Releases** (`oppsai-deploy` + rootless Podman):
   - **Supported runtimes**: `node` (Node 24), `go` (Go 1.27 multi-stage), `python` (Python 3.13), `docker` (root `Dockerfile`), and `stack` (`oppsai-stack.json` with 1–3 companion services under `services/<name>/Dockerfile` sharing a Podman pod network).
   - **Execution & Hardening**: Per-build `systemd-run --user` slice (`MemoryMax=1G`, `TasksMax=256`, `CPUQuota=100%`, 4m30s timeout) with cancellation (`POST /api/projects/{id}/deployment/cancel`). Containers run as `65532:65532` with `--cap-drop=all` and `--security-opt=no-new-privileges`.
   - **Environment variables**: Stored in SQLite and injected via temporary `--env-file` (`PORT` managed by OppsAi); only variable names are returned to the browser.
   - **Verification & Rollback**: Publishes an ephemeral IPv4 loopback port, waits up to 20s for HTTP 2xx (without following redirects) on the configured health path, activates atomically, and retains the previous release for verified rollback.
3. **Docker Compose Export** (`compose`):
   - Treated as reviewed workspace source only; managed Podman configuration/deployment endpoints are disabled for `compose` projects.

*(Opt-in Caddy Integration)*: When configured with `projectListen`, `projectDomainSuffix`, and `projectIngressAddresses`, the **Domain** tab (`PUT /api/projects/{id}/domain`) verifies external DNS alignment, configures Caddy routes with `If-Match` ETag concurrency checks, and verifies HTTPS certificate trust.

### 2.4 Workspace Files and Browser Terminal
- **Files** (`internal/filesystem`): Directory listing, raw file download/view, CodeMirror text editing, `mkdir`, `create`, `rename`, `move`, `copy`, `delete`, and `chmod`. On Linux, `workspace_linux.go` uses `openat2` (`RESOLVE_BENEATH`, `RESOLVE_NO_SYMLINKS`, `RESOLVE_NO_XDEV`) with a descriptor-walking fallback (`open_fallback_linux.go`) to block symlink escapes and special files.
- **Terminal** (`internal/terminal` + `xterm.js`): Streams binary PTY input/output and JSON resize messages over `WS /api/terminal/ws` running inside the `oppsai-shell` account.

### 2.5 Services, Monitoring, Incidents, and Verified Recovery
- **Services** (`internal/services`): Lists systemd units, Docker containers, and processes. Unit mutations (`start`, `stop`, `restart`, `enable`, `disable`) and `journalctl` logs are restricted strictly to exact unit names listed in the root-owned `/etc/oppsai/managed-units` allowlist.
- **Host & Project Monitoring** (`internal/monitoring`):
  - **Host monitor** (every 15s): Opens/resolves incidents after **two consecutive matching observations** for CPU `>= 90%`, memory `>= 90%`, workspace disk `>= 95%`, failed systemd units, and stopped Docker containers.
  - **Project HTTP checks**: Polls configured `127.0.0.1` ports (`1024–65535`) without following redirects; opens an incident after two consecutive non-2xx/failed checks.
  - **TLS monitor**: Checks configured dashboard/static HTTPS origins for invalid or expiring certificates.
  - **Retention**: One active incident per fingerprint (`incidents_active` unique index); resolved incidents are retained for 30 days.
- **Recovery & Auto-Healing** (`internal/recovery`):
  - **Manual recovery**: `POST /api/incidents/{id}/recovery` inspects the live systemd unit via the agent (and optionally runs structured Codex diagnosis recommending `observe` or `restart`). Restart plans expire in **2 minutes**, are bound to the originating session ID, require explicit confirmation (`POST .../approve`), and verify two consecutive active/running observations with a positive `MainPID`.
  - **Auto-healing** (disabled by default): Enabled per unit via `autoRestartUnits` (up to 8 exact units, also required in `/etc/oppsai/managed-units`), limited to one attempt per incident and a 15-minute per-unit cooldown.

### 2.6 Optional Codex AI Assistant
- Runs `codex app-server` (`0.172.0`+) over stdio JSON-RPC as the non-root `oppsai` user inside an empty `codex-work` directory with read-only permissions and shell/connector/web tools disabled (`internal/ai`).
- **Authentication modes**:
  - **ChatGPT Plus/Pro device-code sign-in**: Stores credentials in `codex-home/auth.json` (`0700`), restores on restart, and exposes usage rate-limit buckets (`GET /api/ai/usage`).
  - **OpenAI API key**: Kept strictly in memory for the current connection.
- **Advisory streaming & tools**: Streams `thread`, `delta`, `tool`, `done`, and `error` NDJSON events (`POST /api/ai/turn`), exposing only the read-only `server_summary` aggregate metrics tool (`internal/mcp/summary.go`).

---

## 3. Data Model (SQLite)

Embedded SQL migrations (`migrations/001_initial.sql` – `005_auto_recovery.sql`) manage all persistent state:

| Table | Purpose |
| --- | --- |
| `users` | Single administrator row (`id = 1`), username, Argon2id password hash. |
| `sessions` | Session ID, SHA-256 token & CSRF hashes, 12-hour expiry. |
| `settings` | Singleton dashboard name and onboarding flag. |
| `audit` | Append-only audit trail (`action`, `target`, `outcome`, `occurred_at`). |
| `projects` | Registered workspace projects (`id`, `name`, `path`, `runtime`, `created_at`). |
| `incidents` | Deduplicated active/resolved incidents keyed by `fingerprint`. |
| `project_http_checks` | Configured loopback HTTP health targets, status, and failure counter (`0..2`). |
| `project_deployment_config` | JSON workload `configuration` and `environment` per project. |
| `auto_restart_attempts` | Per-incident auto-recovery records and per-unit cooldown index. |

---

## 4. Security and Operations Model

- **Authentication & Web Security**:
  - Argon2id password hashing with bounded concurrent hash slots (`2`).
  - `__Host-oppsai` cookie (`Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/`).
  - Exact `Origin` validation on all mutations and WebSocket upgrades; `X-CSRF-Token` enforced on every authenticated mutation.
  - Strict CSP (`script-src 'self'` with SvelteKit hash mode), `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`.
- **CLI & Lifecycle** (`cmd/oppsai/main.go`):
  - `setup`, `password-reset` (requires `/dev/tty`, revokes all sessions), `serve`, `status`, `doctor`, `logs`, `restart`, `backup` (SQLite snapshot), `update` (signed archive verification + rollback protection via `.update-pending`), and `uninstall --yes` (preserves data).
- **Signed Distribution** (`scripts/install.sh`):
  - Verifies detached OpenSSL RSA/SHA-256 manifest signatures (`checksums.txt.sig`) and archive SHA-256 digests before atomic symlink activation under `/usr/local/lib/oppsai/releases/<tag>`.

---

## 5. Compatibility and Alpha Boundaries

- **Supported production hosts**: Ubuntu 24.04 and Debian 13 (`systemd`, `arm64` / `amd64`).
- **macOS (`darwin/arm64`)**: Supports building, frontend type checks/tests, and running the dashboard UI + SQLite API locally, while Linux-only components (`oppsai-agent`, PTY terminal, workspace file operations, systemd, and Codex App Server) return unavailable/unsupported.
- **Current alpha exclusions** (see [docs/release-readiness.md](release-readiness.md)): SMTP/email alerts, browser-side backups/updates, Git credentials/submodules/LFS, recursive file copy/delete/chown, Docker Compose runtime execution, and persistent container volumes are not included in `v0.1.0-alpha`.
