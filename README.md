# OppsAi

OppsAi is a self-hosted Linux VPS management dashboard built around Codex. Build and deploy projects, diagnose service failures from logs, and review and approve fixes from the same dashboard.

**[Official documentation](https://oppsai.anis.ink/)** covers installation, VPS setup, deployment, and recovery.


## Live demo

Try the [OppsAi demo dashboard](https://oppsai2.anis.ink/).

- **Username:** `anis`
- **Password:** `Abcdxyz@1234`

The demo is a shared, disposable VPS with administrator access. Explore the demo projects, Codex integration, and repair workflows. Please avoid uploading private information or connecting personal credentials. Data may be reset at any time.

The Go dashboard embeds a SvelteKit frontend and stores settings, sessions, projects, incidents, and audit events in SQLite. A separate agent handles restricted Linux operations over a Unix socket.

See the [product overview](docs/product-overview.md), [release readiness report](docs/release-readiness.md), [compatibility matrix](docs/compatibility.md), and [security model](docs/security.md).

---

## Quick Start: Install on a Fresh VPS (SSH)

Use a **fresh Ubuntu 24.04 or Debian 13 VPS** running systemd on **AMD64 (`x86_64`)** or **ARM64 (`aarch64`)**. Connect over SSH as root or a sudo user (`ssh -t USER@VPS`).

> **Want HTTPS at `https://panel.example.com/`?** Point your DNS `A`/`AAAA` record at the VPS and open TCP ports `80` and `443` before running setup (keep `8088` private).

Run this one-line installer on the **VPS terminal** to install alpha.15 directly:

```sh
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f"
```

During setup:
1. Confirm your sudo password if prompted, then choose a dashboard username and password (12+ bytes, entered twice).
2. The installer automatically installs and verifies the dedicated rootless Podman deployment worker, networking/storage dependencies, Git and Python 3. Answer **`y`** when asked to install **Codex CLI** and `bubblewrap` for the built-in AI assistant & RAG builder.
3. Enter your domain (for example `panel.example.com`) for automatic Nginx + Let's Encrypt HTTPS, or press **Enter** for SSH-tunnel access only.
4. Once `oppsai doctor` reports healthy, open your HTTPS URL (or forward `127.0.0.1:8088` over SSH) and sign in.

If you skipped or need to repair Codex later on the VPS:

```sh
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f" --codex-only
```

---

## Publish projects on your existing HTTPS dashboard

On an existing guided HTTPS installation, this command configures the managed shared-host Nginx route.

```bash
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f" --project-hosting
```

The setup adds the managed Nginx route on the existing dashboard certificate. Existing and future verified deployments receive a live link immediately, for example `https://panel.example.com/p/PROJECT_ID/`. The project is served from the dashboard's root domain; no extra domain or DNS record is required. Podman and its rootless networking, storage and pod dependencies are installed automatically by the guided installer when missing.

Shared hosting isolates project documents using an opaque browser sandbox. It strips dashboard cookies and authorization headers from project requests and strips upstream cookies and sensitive response headers. Browser scripts, anonymous API requests and forms can run. Apps must honor their URL prefix. Browser storage, authenticated cookies, service workers, protocol upgrades and popups are restricted. Use a separate projects hostname for applications that need those capabilities.

## Publish project links through Nginx

On current source builds, the project listener serves verified static sites and running workloads at `https://projects.example.com/p/PROJECT_ID/`. Point a separate projects DNS hostname to the VPS, with ports 80 and 443 reachable. For applications that need a separate origin, create the corresponding DNS record at your DNS provider or use an existing wildcard record.

For an existing VPS running the current source build, choose a separate public projects hostname with `--project-hosting projects.example.com`.

```bash
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f" --project-hosting projects.example.com
```

This creates the dedicated Nginx site, requests its certificate, updates only the project hosting settings and retains a configuration backup in `/var/backups/oppsai-projects.*`. The dashboard and project origins must differ. Keep workload ports private. Apps using the shared prefix must use relative URLs or honor `X-Forwarded-Prefix`.

## Update Anytime from SSH (See Latest Changes on Dashboard)

Your configuration (`/etc/oppsai`), SQLite database (`/var/lib/oppsai`), Codex sign-in, TLS setup, and workspace projects (`/srv/oppsai/projects`) are preserved across updates.

### Update a managed alpha installation and repair Codex sandboxing

```bash
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f" --update
```

The guided updater verifies and applies alpha.15 in place when needed using the existing backup and health-check flow. When Codex is installed, it loads the distribution's Bubblewrap AppArmor profile on hosts that restrict unprivileged user namespaces, checks Bubblewrap as the OppsAi account and restarts the dashboard. On an existing alpha.15 install this repairs sandbox setup without reinstalling OppsAi.

### Option A: Update directly from Git (`main`) on the VPS

Run this on your VPS over SSH whenever new commits are pushed to GitHub. Requires **Go 1.27+** and **Node.js 24+** on the VPS (or use Option B below to build on your laptop).

```bash
set -euo pipefail

# 1. Back up the database first
sudo -u oppsai oppsai backup --output "/var/lib/oppsai/backup-$(date +%Y%m%d-%H%M%S).db"

# 2. Fetch or update the source repo
if [ -d /opt/oppsai-src/.git ]; then
  git -C /opt/oppsai-src pull --ff-only origin main
else
  sudo mkdir -p /opt/oppsai-src && sudo chown "$USER":"$USER" /opt/oppsai-src
  git clone --branch main https://github.com/AnisShreyan/OppsAi.git /opt/oppsai-src
fi
cd /opt/oppsai-src

# 3. Build embedded frontend + Go binaries
npm --prefix web ci
npm --prefix web run build
CGO_ENABLED=0 go build -trimpath -tags frontend -ldflags="-X main.version=git-$(git rev-parse --short HEAD)" -o /tmp/oppsai.new ./cmd/oppsai
CGO_ENABLED=0 go build -trimpath -o /tmp/oppsai-agent.new ./cmd/oppsai-agent

# 4. Stage as a new release (keeps previous releases intact) and switch atomically
REL="git-$(git rev-parse --short HEAD)-$(date +%Y%m%d%H%M%S)"
DEST="/usr/local/lib/oppsai/releases/$REL"
sudo mkdir -p "$DEST"
sudo install -o root -g root -m 0755 /tmp/oppsai.new "$DEST/oppsai"
sudo install -o root -g root -m 0755 /tmp/oppsai-agent.new "$DEST/oppsai-agent"
sudo cp -a /usr/local/lib/oppsai/current/*.service /usr/local/lib/oppsai/current/config.json /usr/local/lib/oppsai/current/install.sh "$DEST/"
rm -f /tmp/oppsai.new /tmp/oppsai-agent.new

sudo systemctl stop oppsai.service oppsai-agent.service
sudo ln -sfn "releases/$REL" /usr/local/lib/oppsai/current
sudo systemctl daemon-reload
sudo systemctl start oppsai-agent.service oppsai.service

# 5. Verify health and running version
sudo -u oppsai oppsai doctor
sudo oppsai status
```

Then reload your dashboard in the browser (hard-refresh if cached) to see the updated UI and backend immediately. To roll back to an earlier release directory under `/usr/local/lib/oppsai/releases/`, switch `current` back and restart both services: `sudo ln -sfn releases/PREVIOUS_RELEASE /usr/local/lib/oppsai/current && sudo systemctl restart oppsai-agent.service oppsai.service`.

### Option B: Build on your local machine and deploy to the VPS over SSH

If your VPS has limited RAM/CPU for Node/Go builds, cross-compile on your Mac/Linux workstation (`amd64` for standard x86 VPS, or `arm64`):

```bash
# On your local machine (change GOARCH=arm64 if your VPS is ARM64):
npm --prefix web ci && npm --prefix web run build
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -tags frontend -o /tmp/oppsai ./cmd/oppsai
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /tmp/oppsai-agent ./cmd/oppsai-agent
scp /tmp/oppsai /tmp/oppsai-agent USER@YOUR_VPS:/tmp/
```

Then on the **VPS over SSH**:

```bash
set -euo pipefail
sudo -u oppsai oppsai backup --output "/var/lib/oppsai/backup-$(date +%Y%m%d-%H%M%S).db"
sudo systemctl stop oppsai.service oppsai-agent.service
sudo install -o root -g root -m 0755 /tmp/oppsai /usr/local/lib/oppsai/current/oppsai
sudo install -o root -g root -m 0755 /tmp/oppsai-agent /usr/local/lib/oppsai/current/oppsai-agent
rm -f /tmp/oppsai /tmp/oppsai-agent
sudo systemctl start oppsai-agent.service oppsai.service
sudo -u oppsai oppsai doctor
```

### Option C: Update between packaged GitHub prereleases

For existing managed installations tracking GitHub Releases, use the alpha.15 update package:

```sh
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f" --update
```

For `v0.1.0-alpha -> v0.1.0-alpha.1` specifically:

```sh
update=$(curl --disable -fsSL --proto '=https' --proto-redir '=https' https://raw.githubusercontent.com/AnisShreyan/OppsAi/2cae6cd172988369df3462adf0a68f2d0aece006/scripts/update-alpha.sh) && sudo bash -c "$update" oppsai
```

For future signed production releases using the same signing key, run `sudo oppsai update NEW_TAG`.

---

## Dashboard features

| Area | What you can do |
| --- | --- |
| Overview | Monitor host resources, network activity, and incidents. |
| Projects | Discover workspace folders and visible VPS workloads. Create an empty project, import a folder, or clone an HTTPS Git repository. |
| Build with Codex & RAG | Generate projects with AI or edit existing projects inside the workspace with RAG context, Codex model/reasoning selection, ChatGPT token limit tracking, and instant review-and-apply. |
| Deployment & Live URLs | Automatically publish static sites and container/multi-service workloads (`node`, `go`, `python`, `rust`, `php`, `docker`, `stack`) with immediate live links and rollback. |
| Services, files and terminal | Inspect services, manage allowlisted units, edit workspace files, and open an unprivileged shell. |
| Codex | Connect ChatGPT or an OpenAI API key for advisory assistance and automated diagnostics. |

Managed stacks support one HTTP app and up to three companion containers with per-release ephemeral storage. Compose source (`compose.yaml`) remains export-only for external Compose runtimes. See the [project API and runtime requirements](docs/api.md#managed-project-releases).

---

## Manual Installation & Host Details

**Use the public alpha on a disposable VM only.** Check [release readiness](docs/release-readiness.md) before deploying in production.

### Prepare the Linux host

Use Ubuntu 24.04 or Debian 13 running systemd, with an SSH account that can use sudo. Both `x86_64` (AMD64) and `aarch64` (ARM64) are supported. Allow at least 512 MiB free on `/usr/local`, `/var/lib`, and `/srv`.

```sh
uname -m
cat /etc/os-release
ps -p 1 -o comm=
df -h /usr/local /var/lib /srv
sudo apt-get update
sudo apt-get install -y bash ca-certificates curl openssl tar gzip coreutils util-linux passwd diffutils mawk
```

### Install from the signed test archive

**[Download v0.1.0-alpha.1 for Linux AMD64 and ARM64 (35 MiB)](https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.1/oppsai_0.1.0-alpha.1_linux_test.tar.gz)** · [GitHub release](https://github.com/AnisShreyan/OppsAi/releases/tag/v0.1.0-alpha.1)

```sh
cd "$HOME" &&
  curl --disable --fail --show-error --location --proto '=https' --proto-redir '=https' \
    --output oppsai_0.1.0-alpha.1_linux_test.tar.gz \
    https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.1/oppsai_0.1.0-alpha.1_linux_test.tar.gz
```

Expected SHA-256 (`v0.1.0-alpha.1`):

```text
3a94e4a2d460ce9a737da0e3f67ae99dc91a4717ec5dab19ce87f67c1ca626e9
```

Verify and install:

```bash
(
  set -eu
  cd "$HOME"
  name=oppsai_0.1.0-alpha.1_linux_test
  read -rp 'Expected SHA-256: ' digest
  [[ $digest =~ ^[0-9a-fA-F]{64}$ ]]
  printf '%s  %s\n' "$digest" "$name.tar.gz" | sha256sum -c -
  mkdir -m 700 "$name"
  tar -xzf "$name.tar.gz" -C "$name" --strip-components=1
  cd "$name"
  openssl dgst -sha256 -verify test.pub -signature install.sh.sig install.sh
  for arch in amd64 arm64; do
    OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh --verify-only v0.1.0-alpha.1 "linux_$arch"
  done
)
cd "$HOME/oppsai_0.1.0-alpha.1_linux_test" &&
  sudo env OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh
```

### First login and SSH tunnel access

Check both services after installation:

```sh
sudo systemctl is-enabled oppsai.service oppsai-agent.service
sudo systemctl is-active oppsai.service oppsai-agent.service
sudo -u oppsai oppsai doctor
```

If you did not configure Nginx HTTPS during install, forward port `8088` from your **workstation**:

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8088:127.0.0.1:8088 admin@your-vps
```

Open [http://127.0.0.1:8088](http://127.0.0.1:8088) and sign in.

### Optional reverse proxy, static hosting, and container workloads

For Caddy reverse proxy, set `origin` in `/etc/oppsai/config.json` to `https://dashboard.example.com` (keeping `listen` at `127.0.0.1:8088`) and run `sudo oppsai restart`:

```caddyfile
dashboard.example.com {
    reverse_proxy 127.0.0.1:8088
}
```

For Codex setup, static hosting, and rootless Podman workload deployment, see:
- [Assistant setup](docs/assistant.md)
- [Static hosting and TLS](docs/install.md#publish-static-projects-through-an-existing-https-proxy)
- [Rootless Podman & domain integration](docs/tracks/D-projects.md)

---

## Operations, backups and removal

```sh
sudo oppsai status
sudo oppsai logs
sudo oppsai restart
sudo -u oppsai oppsai doctor
sudo -u oppsai oppsai password-reset
```

Create a SQLite backup anytime:

```sh
sudo -u oppsai oppsai backup --output "/var/lib/oppsai/manual-$(date +%Y%m%d-%H%M%S).db"
```

To remove OppsAi services and binaries (keeping `/etc/oppsai`, `/var/lib/oppsai`, and `/srv/oppsai/projects`):

```sh
sudo oppsai uninstall --yes
```

---

## Clean install alpha.15 on a VPS

Run this command on the VPS to clean-install the published alpha.15 package. It archives the previous configuration, database, workspace, service files, Nginx sites and binaries under `/var/backups/oppsai-clean.*`, then creates a fresh dashboard and workspace. It automatically installs and verifies rootless Podman plus its networking, storage and pod dependencies. During setup, enter the existing dashboard domain; the installer configures HTTPS through Nginx and routes deployment live URLs through that same domain.

```sh
f=$(mktemp) && curl --disable -fsSL --proto "=https" --proto-redir "=https" https://oppsai-guide-anis.gentlebuttercup32.chatgpt.site/install-guided-alpha15.sh -o "$f" && printf '%s  %s\n' '91dd9927cf813b177a6f9cb75847b44a051a8df222b11ef3d8dab3f597fdb75a' "$f" | sha256sum -c - && bash "$f" --clean-install
```

This initializes a new dashboard administrator and default empty workspace. It stops existing workloads using the dedicated Podman socket; custom external project directories and volumes remain separate. Keep the backup directory private. To update an existing VPS while preserving its data and settings, use the **Update Anytime from SSH** command above instead of `--clean-install`.

## Troubleshooting

- **Service or Codex error (`502` / `503`)** — Inspect live logs with `sudo journalctl -u oppsai -u oppsai-agent -n 100 --no-pager` and run `sudo -u oppsai oppsai doctor`. If behind Nginx, keep `proxy_read_timeout 3600s;` so multi-minute Codex turns and container builds do not time out.
- **No controlling terminal during setup** — Reconnect with `ssh -t USER@VPS` and run the installer interactively.
- **Login loops** — Verify `origin` in `/etc/oppsai/config.json` matches the exact URL in your browser (including `https://` vs `http://`).
- **Failed or interrupted package update** — See [database and binary recovery](docs/install.md#recover-a-failed-or-interrupted-upgrade) before removing `.update-pending`.

## Build and test from source

Requirements: Go 1.27.5+ and Node.js 24+.

```sh
npm --prefix web ci
npm --prefix web run check
npm --prefix web run build
go test -tags frontend ./...
go vet -tags frontend ./...
bash scripts/package-local.sh
```
