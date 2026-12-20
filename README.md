# OppsAi

OppsAi is a self-hosted Linux VPS management panel. The Go dashboard embeds a SvelteKit frontend and stores settings, sessions, projects, incidents, and audit events in SQLite. A separate agent handles restricted Linux operations over a Unix socket.

**[Download v0.1.0-alpha.1 for Linux AMD64 and ARM64 (35 MiB)](https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.1/oppsai_0.1.0-alpha.1_linux_test.tar.gz)** · [GitHub release](https://github.com/AnisShreyan/OppsAi/releases/tag/v0.1.0-alpha.1) · [Installation guide](#install-oppsai)

This GitHub prerelease is for disposable test VMs. Choose the Linux test archive under Assets. The source code downloads are for developers. The archive includes both architectures and requires no source build. The bundled README predates public distribution. Use the download instructions below. See the [release readiness report](docs/release-readiness.md), [compatibility matrix](docs/compatibility.md), and [security model](docs/security.md).

## Update to v0.1.0-alpha.2

For existing managed alpha or alpha.1 installations, take a VPS snapshot, pause project writes and run:

```sh
update=$(curl -fsSL https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.2/update-alpha.sh) && sudo bash -c "$update" oppsai
```

The updater verifies the new release, backs up settings and workspace files, creates a SQLite snapshot and checks both services after the upgrade. The same dashboard URL and login remain available. Active terminals and memory-only API-key connections end during the restart. The project build dialog now displays Codex errors with credential redaction. See the [alpha.2 release](https://github.com/AnisShreyan/OppsAi/releases/tag/v0.1.0-alpha.2).

## Update an existing VPS to alpha.1

For a managed **v0.1.0-alpha → v0.1.0-alpha.1** installation, use the command below over SSH. The two preview archives have different signing keys. This script pins the new archive digest and verifies its installer and signed payload before upgrading in place. Do not uninstall or run the fresh installer.

Take a VPS snapshot first. Pause project writes and deployments, close active dashboard terminals and allow enough free space for a workspace copy, SQLite snapshot and release files. Requires Bash, curl, Python 3 and sudo. As root, omit `sudo`.

```sh
update=$(curl --disable -fsSL --proto '=https' --proto-redir '=https' https://raw.githubusercontent.com/AnisShreyan/OppsAi/2cae6cd172988369df3462adf0a68f2d0aece006/scripts/update-alpha.sh) && sudo bash -c "$update" oppsai
```

The updater backs up `/etc/oppsai`, the guided Nginx site if present and the configured workspace under `/var/backups/oppsai-alpha.*`. It stops the dashboard briefly, snapshots SQLite under `/var/lib/oppsai/update-backup.*`, switches releases and checks both services. Keep the printed paths private and copy backups off the VPS. External volumes and databases need separate backups.

Open the same dashboard URL with your existing login, check projects and settings, then run `sudo -u oppsai oppsai doctor`. In-memory chats and terminal connections end at restart. Reconnect API keys. If activation fails, the installer attempts to restore the previous binaries and leaves services stopped for [database recovery](docs/install.md#recover-a-failed-or-interrupted-upgrade). Never clear a recovery marker before checking the snapshot.

## One-command installation

Use a **fresh disposable Ubuntu 24.04 or Debian 13 VPS** running systemd on AMD64 or ARM64. This alpha is for testing only. Connect with `ssh -t USER@VPS` as root or a sudo user. You need Bash, curl, trusted CA certificates and the [standard host tools](#prepare-the-linux-host). If curl is missing, follow that preparation section first.

For access at **https://panel.example.com/** without a port, point your own DNS hostname at the VPS first. Any A and AAAA records must reach this server. Allow inbound TCP 80 and 443, keep 8088 private and use a dedicated hostname. The guided installer configures Nginx and TLS. The offline package alone provides loopback access.

Paste this line into the **VPS terminal** and press Enter.

```sh
installer=$(curl -fsSL https://raw.githubusercontent.com/AnisShreyan/OppsAi/2cae6cd172988369df3462adf0a68f2d0aece006/scripts/get-oppsai.sh) && bash -c "$installer" oppsai
```

1. The [installer script](https://raw.githubusercontent.com/AnisShreyan/OppsAi/2cae6cd172988369df3462adf0a68f2d0aece006/scripts/get-oppsai.sh) checks the host, downloads the 35 MiB package from GitHub Releases and verifies its pinned SHA-256 and signatures. To check the download without installing, append ` --verify-only` to the command.
2. Enter your sudo password if asked. Choose a dashboard username and enter a unique password of at least 12 bytes twice. Password input stays hidden. Setup enables the dashboard and agent at boot.
   If the password is too short or confirmation fails, setup retries. Your username is retained.
3. Answer **y** to install Codex CLI and bubblewrap if you want the assistant. At the domain prompt, enter just the hostname, such as `panel.example.com`. Setup installs Nginx and Certbot, requests a public Let's Encrypt certificate and configures the dashboard at the root path. Follow Certbot's prompts. After the health check passes, open the HTTPS URL printed by setup. Sign in with your dashboard credentials. HTTP redirects to HTTPS.
4. For SSH-only access, press Enter at the domain prompt. Use the [SSH tunnel instructions](#first-login-and-acceptance-checks). You can rerun the command when DNS is ready. Existing custom origins and an existing `/etc/nginx/conf.d/oppsai.conf` require manual review.

If certificate issuance fails, check DNS and ports 80/443. The dashboard retains loopback access. If proxy activation fails, check the reported backup and `sudo nginx -t`. See [troubleshooting](#troubleshooting). Before uninstalling an automatically proxied dashboard, move its `/etc/nginx/conf.d/oppsai.conf` outside the Nginx configuration directory, run `sudo nginx -t && sudo systemctl reload nginx` and review certificate renewal with `sudo certbot certificates`. Uninstallation leaves Nginx and Certbot installed.

### Repair “Codex App Server is unavailable”

On the VPS, run this as root or a sudo user. It installs missing Codex CLI 0.172.0 and bubblewrap, checks the executable as `oppsai` and restarts the dashboard. Active terminal sessions may disconnect.

```sh
installer=$(curl -fsSL https://raw.githubusercontent.com/AnisShreyan/OppsAi/2cae6cd172988369df3462adf0a68f2d0aece006/scripts/get-oppsai.sh) && bash -c "$installer" oppsai --codex-only
```

Refresh the dashboard and reconnect in Assistant. Existing executables and custom `codexBinary` settings are preserved. If the configured path is invalid or under a private home directory, correct it in `/etc/oppsai/config.json` to `/usr/local/bin/codex` and retry. See [assistant setup](docs/assistant.md).

## Dashboard features

| Area | What you can do |
| --- | --- |
| Overview | Monitor host resources, network activity, and incidents. |
| Projects | Discover workspace folders and visible VPS workloads. Create an empty project, import a folder, or clone an HTTPS Git repository. |
| Create with AI | Generate and review a static site, web app, API, managed multi-service stack, or Docker Compose source. Save the files into a new project. |
| Deployment | Publish static snapshots or launch Dockerfile-based apps and managed stacks on a configured rootless Podman host. Verify the release and roll back from the dashboard. |
| Services, files and terminal | Inspect services, manage allowlisted units, edit workspace files, and open an unprivileged shell. |
| Codex | Connect ChatGPT or an OpenAI API key for advisory assistance. View ChatGPT usage windows and reset times in Settings and the assistant. |

Managed stacks support one HTTP app and up to three companion containers with per-release ephemeral storage. Compose source requires a separate runtime. See the [project API and runtime requirements](docs/api.md#managed-project-releases).

## Install OppsAi

**Use the public alpha on a disposable VM only.** Production deployment is pending native AMD64 lifecycle acceptance, protected signing, bootstrap verification and publication approval. Check [release readiness](docs/release-readiness.md) before deploying.

### Prepare the Linux host

Use a fresh Ubuntu 24.04 or Debian 13 server running systemd, with an SSH account that can use sudo and a terminal. Both x86_64 (AMD64) and aarch64 (ARM64) are supported targets. Allow at least 512 MiB free on each installation and data filesystem plus space for projects and backups. Keep TCP 8088 free and private. Go and Node.js are only needed on a build machine.

```sh
uname -m
cat /etc/os-release
ps -p 1 -o comm=
df -h /usr/local /var/lib /srv
sudo apt-get update
sudo apt-get install -y bash ca-certificates curl openssl tar gzip coreutils util-linux passwd diffutils mawk
```

For an offline test, provision these dependencies before disconnecting. A standard container without systemd can verify archives but cannot run the full installation.

### Test installation from one archive

The file `oppsai_0.1.0-alpha.1_linux_test.tar.gz` contains both Linux builds, the embedded dashboard, management agent, units, default configuration, pinned installer, signed checksums, test public key and documentation. The installer selects the CPU automatically. The one-use signing key is discarded. **Verify the outer SHA-256 against the digest supplied independently by the builder** before extracting. A key shipped inside the archive cannot authenticate its source.

Connect with `ssh -t admin@your-vps`, replacing the destination with your VM login. After preparing the host, download the archive directly on the VM as your regular user.

```sh
cd "$HOME" &&
  curl --disable --fail --show-error --location --proto '=https' --proto-redir '=https' \
    --output oppsai_0.1.0-alpha.1_linux_test.tar.gz \
    https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.1/oppsai_0.1.0-alpha.1_linux_test.tar.gz
```

For an offline VM, download on your workstation and transfer with `scp oppsai_0.1.0-alpha.1_linux_test.tar.gz admin@your-vps:`.

**SHA-256 for this public preview**

```text
3a94e4a2d460ce9a737da0e3f67ae99dc91a4717ec5dab19ce87f67c1ca626e9
```

Compare this value through an independent trusted channel before running the installer as root. Locally rebuilt archives have different digests. Use the value printed by your builder for those.

On the VM, run this block in Bash. Enter the trusted 64-character digest when prompted. The block ends after verification and makes no service changes.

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
```

Continue only after both platforms report success. Use a fresh directory if retrying extraction.

```sh
cd "$HOME/oppsai_0.1.0-alpha.1_linux_test" &&
  sudo env OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh
```

Keep this directory to repeat the same installation. Each rebuild has a new test key. Use a fresh VM for a different build.

### Production installation after release approval

**v0.1.0-alpha.1 does not include the production assets below.** Use a future approved signed release on a separate clean host. Never promote the test key or test installation. Obtain `oppsai-release.pub` through an independent trusted channel and confirm its fingerprint with the release operator. Put it in your home directory. Take a host snapshot and confirm SSH recovery access. The commands below require published [release assets](https://github.com/AnisShreyan/OppsAi/releases). Set the exact approved tag when available.

```bash
(
  set -eu
  tag=${OPPSAI_PRODUCTION_TAG:?Set OPPSAI_PRODUCTION_TAG to an approved production release first}
  release="https://github.com/AnisShreyan/OppsAi/releases/download/$tag"
  cd "$(mktemp -d)"
  curl --disable --fail-early --fail --show-error --silent --location --tlsv1.2 \
    --proto '=https' --proto-redir '=https' \
    --output install.sh "$release/install.sh" \
    --output install.sh.sig "$release/install.sh.sig"
  openssl dgst -sha256 -verify "$HOME/oppsai-release.pub" -signature install.sh.sig install.sh
  sudo bash ./install.sh --version "$tag"
)
```

The authenticated installer downloads the signed manifest and matching CPU archive, then verifies the signature and digest before installation. Stop on any verification failure. For production hosts without outbound access, follow [offline release verification](docs/install.md#verify-and-install-offline) using official artifacts.

#### Single offline production package

After release approval, transfer the official `oppsai_VERSION_linux_offline.tar.gz` and its detached `.sig` to your home directory. Obtain the public key separately as above. Adjust the tag to match the approved release. Verify the outer signature before extracting anything.

```bash
(
  set -eu
  tag=${OPPSAI_PRODUCTION_TAG:?Set OPPSAI_PRODUCTION_TAG to an approved production release first}
  file="$HOME/oppsai_${tag#v}_linux_offline.tar.gz"
  key="$HOME/oppsai-release.pub"
  openssl dgst -sha256 -verify "$key" -signature "$file.sig" "$file"
  cd "$(mktemp -d)"
  tar -xzf "$file"
  openssl dgst -sha256 -verify "$key" -signature install.sh.sig install.sh
  for arch in amd64 arm64; do
    OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh --verify-only "$tag" "linux_$arch"
  done
  sudo env OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh --version "$tag"
)
```

### First login and acceptance checks

At the terminal prompts, create the dashboard administrator. Use 3–64 ASCII letters or digits for the username, with dots, underscores and hyphens allowed after the first character. Enter a unique password of at least 12 bytes twice. Password entry is hidden. A repeat installation preserves credentials and configuration.

The installer enables both services at boot. The dashboard runs as `oppsai`, the terminal as `oppsai-shell`, and the privileged agent exposes restricted operations through `/run/oppsai-agent/agent.sock`. Check the server before signing in.

```sh
sudo systemctl is-enabled oppsai.service oppsai-agent.service
sudo systemctl is-active oppsai.service oppsai-agent.service
sudo -u oppsai oppsai doctor
```

Expect both services enabled and active, and a healthy dashboard report. If you configured Nginx, use your HTTPS URL directly. For loopback installations only, on your **workstation**, keep this tunnel open in a separate terminal.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8088:127.0.0.1:8088 admin@your-vps
```

Open [http://127.0.0.1:8088](http://127.0.0.1:8088), sign in and reload. On the test VM, create an empty project, save and reopen a file, and run `whoami` in Terminal. Expect `oppsai-shell`. Reboot the VM, reconnect the tunnel and repeat the health checks to confirm persistence.

### Production access and optional features

Skip manual proxy setup if the guided installer already configured Nginx. Keep the SSH tunnel for private access. For HTTPS, point your dashboard DNS name to the server and configure a trusted reverse proxy with TLS, Host forwarding and WebSocket upgrades. For example, add this block to an existing Caddy configuration using your own domain.

```caddyfile
dashboard.example.com {
    reverse_proxy 127.0.0.1:8088
}
```

Validate and reload the proxy. In `/etc/oppsai/config.json` change only `origin` to `https://dashboard.example.com`, retaining `listen` at `127.0.0.1:8088`. Run `sudo oppsai restart`, repeat the health checks and sign in at the configured HTTPS URL. Restrict dashboard access to trusted networks. Keep the agent socket private.

AI is optional. [Assistant setup](docs/assistant.md), [static hosting](docs/install.md#publish-static-projects-through-an-existing-https-proxy) and [rootless Podman and domain setup](docs/tracks/D-projects.md) describe additional dependencies and configuration. These external services are excluded from the package.

### Operations, backups and removal

```sh
sudo oppsai status
sudo oppsai logs
sudo oppsai restart
sudo -u oppsai oppsai password-reset
```

Password reset revokes all sessions. Before an update, create a database snapshot and separately back up configuration in `/etc/oppsai` and projects in `/srv/oppsai/projects`. Store backups securely off-host and test restoration.

```sh
sudo -u oppsai oppsai backup --output "/var/lib/oppsai/manual-$(date +%Y%m%d-%H%M%S).db"
```

For future production releases using the same signing key, run `sudo oppsai update NEW_TAG` with an exact newer signed tag. Repeat the health and login checks. If activation fails or an update is interrupted, follow [database and binary recovery](docs/install.md#recover-a-failed-or-interrupted-upgrade) before clearing any pending marker.

To remove the services and binaries after backing up, run `sudo oppsai uninstall --yes`. Accounts, configuration, credentials, backups and project data remain. Destroy the disposable VM to discard all test data.

### Troubleshooting

- **Signature or checksum failure** — Stop and obtain a complete matching bundle and trusted digest or release key.
- **No controlling terminal** — Reconnect with `ssh -t` and run the installer interactively.
- **Service startup failure** — Check `sudo journalctl -u oppsai -u oppsai-agent -n 100 --no-pager`, port availability, free space and the doctor report.
- **Login loops** — Check the exact configured origin and browser support for Secure cookies on loopback HTTP, or use trusted HTTPS.
- **Unmanaged paths** — Inspect previous installations and preserve their data before moving anything. See [installation and upkeep](docs/install.md).

## Build from source

Requirements are Go 1.27.5 and a Node.js version compatible with the locked frontend dependencies. The CI configuration uses Node.js 24. Production needs the embedded Go binaries and the Linux prerequisites in the [installation guide](docs/install.md).

```sh
npm --prefix web ci
npm --prefix web run check
npm --prefix web run build
go test -tags frontend ./...
go vet -tags frontend ./...
bash scripts/package-local.sh
```

Run from the repository root with Bash, OpenSSL, tar supporting `--no-xattrs` and sha256sum. The packaging script cross-compiles both Linux targets, checks each signed payload, replaces the test archive in `dist/` and prints its SHA-256. Share that digest through a trusted channel. For release signing, use the [production runbook](docs/tracks/F-release.md#production-signing-setup).
