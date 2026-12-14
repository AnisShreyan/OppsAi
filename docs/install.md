# Installation and upkeep

Use a fresh supported Linux systemd host. Check [compatibility](compatibility.md) and [release readiness](release-readiness.md) first.

## Install a signed release

Use Debian 13 or Ubuntu 24.04 with systemd on AMD64 (`x86_64`) or ARM64 (`aarch64`). The bootstrap checks the host architecture and requires 512 MiB free on the installation and data filesystems. Have `curl`, `openssl`, `ca-certificates`, `tar`, and the distribution's system utilities available. Sign in over SSH with a terminal and sudo access.

Once the signed release is approved and public, download `install.sh` and `install.sh.sig` from the official release page. Obtain the release public key separately through a trusted channel and save it as `oppsai-release.pub`. Verify the bootstrap with that key before executing it as root. [OppsAi releases](https://github.com/AnisShreyan/OppsAi/releases)

```sh
release_url=https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha
curl --disable --fail-early --fail --show-error --silent --location --tlsv1.2 \
  --proto '=https' --proto-redir '=https' \
  --output ./install.sh "$release_url/install.sh" \
  --output ./install.sh.sig "$release_url/install.sh.sig" &&
  openssl dgst -sha256 -verify ./oppsai-release.pub -signature ./install.sh.sig ./install.sh &&
  sudo bash ./install.sh
```

The verified bootstrap also accepts standard input through `sudo bash < ./install.sh`. Keep a controlling terminal for credential entry. The installer reads setup responses from `/dev/tty` and hides both password entries.

The bootstrap verifies the detached manifest signature and selected archive's SHA-256 digest before installing. It creates system accounts and project directories, prompts for administrator credentials, and enables the two systemd services at boot. Repeat installation preserves credentials and config. Usernames accept 3–64 ASCII letters and digits, plus dots, underscores, and hyphens after the first character. Passwords need at least 12 bytes.

From the client machine, forward the local port and open the dashboard in a browser.

```sh
ssh -L 8088:127.0.0.1:8088 admin@your-vps
```

Open [the local dashboard](http://127.0.0.1:8088). The initial dashboard requires a browser that accepts Secure cookies on loopback HTTP. A trusted HTTPS reverse proxy is an alternative. Configure the exact external HTTPS origin in `/etc/oppsai/config.json`, preserve the loopback application listener, and forward WebSocket upgrades.

## Verify and install offline

Copy the archive for your architecture, `checksums.txt`, `checksums.txt.sig`, `install.sh`, and `install.sh.sig` into a directory on the target host. Use the independently trusted public key to verify the bootstrap before running it. Change the platform argument to `linux_amd64` for AMD64.

```sh
bundle=/tmp/oppsai-release
openssl dgst -sha256 -verify ./oppsai-release.pub -signature "$bundle/install.sh.sig" "$bundle/install.sh" &&
  OPPSAI_RELEASE_DIR="$bundle" bash "$bundle/install.sh" --verify-only v0.1.0-alpha linux_arm64 &&
  sudo env OPPSAI_RELEASE_DIR="$bundle" bash "$bundle/install.sh"
```

For a disposable local fixture, first build the frontend as described in the README, then run `bash tests/package-fixture.sh /tmp/oppsai-fixture arm64 --lifecycle`. The builder stores the pinned bootstrap in `payload/install.sh` and deletes the temporary signing key. Switch to `amd64` for that architecture. Use `--lifecycle` to also generate same-key upgrade and activation-failure packages for the integration harness.

## Service commands

```sh
sudo oppsai status
sudo -u oppsai oppsai doctor
sudo oppsai logs
sudo oppsai restart
sudo -u oppsai oppsai password-reset
sudo -u oppsai oppsai backup --output /var/lib/oppsai/manual-snapshot.db
sudo oppsai update v0.1.0-alpha.1
sudo oppsai uninstall --yes
```

Use an exact, newer signed release tag to update. The installer stops the dashboard, creates a SQLite snapshot, and verifies that the candidate dashboard and agent are live before accepting the upgrade. Uninstall removes the binaries, unit files and boot links. Service accounts, settings, credentials, backups and project data stay on disk. Password reset requires a terminal and revokes all dashboard sessions.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Signature or digest verification fails | Obtain the manifest, signature and target archive from the same tag and run `--verify-only` with the bootstrap from the trusted distribution source. Check the configured release key and system clock if the source is official. |
| Setup requires a controlling terminal | Connect with `ssh -t` or use the console, then run the same installer again. |
| Health check fails | Run `sudo systemctl status oppsai.service oppsai-agent.service` and `sudo oppsai logs`. Confirm the configured loopback listener and port are available. Run `sudo -u oppsai oppsai doctor` to check the application, workspace and agent socket. |
| Dashboard loads but sign-in does not persist | Use the default `127.0.0.1` URL through the SSH tunnel or use HTTPS. Confirm the proxy's external scheme and host match `origin`, and that the browser accepts the Secure session cookie. |
| Installer reports an unmanaged path | Inspect existing accounts, service units and directories for a previous manual installation. Back up the existing installation before moving any paths. |

### Recover a failed or interrupted upgrade

The recovery record at `/usr/local/lib/oppsai/.update-pending` identifies the previous release and the pre-update snapshot. A failed activation puts the previous executables back. A power loss can leave the candidate selected. While the record exists, both packaged services require a live installer activation before they can start.

1. Confirm the installer has exited, then stop both units with `sudo systemctl stop oppsai.service oppsai-agent.service`. Read the recovery record and the journal. Keep the current database and any `-wal` or `-shm` sidecars together in a private recovery directory before restoring the snapshot.
2. Verify the snapshot with `sqlite3 -readonly /path/from/recovery/record/oppsai.db 'PRAGMA quick_check;'`. Restore it to the configured database location with owner and group `oppsai`, mode `0600`, and no stale sidecars at that location.
3. Inspect `readlink /usr/local/lib/oppsai/current`. If it selects the candidate, use `sudo ln -sfn releases/PREVIOUS_TAG /usr/local/lib/oppsai/current` with the exact tag in the record. After the database and selected version agree, remove `/usr/local/lib/oppsai/.update-pending` and run `sudo systemctl daemon-reload`. Run `sudo systemctl reset-failed oppsai.service oppsai-agent.service` to clear any start-rate limit left by the failed upgrade, then start both services. Confirm health with `sudo -u oppsai oppsai doctor`.

## Publish static projects through an existing HTTPS proxy

For optional static hosting, set `staticListen` to a second loopback address and `staticOrigin` to an HTTPS hostname distinct from the dashboard's `origin`. The dashboard account must own its private SQLite state directory. Restart OppsAi after updating its config.

For an existing Caddy service and domains you control, back up the Caddyfile, check DNS and port ownership, then add the two site blocks to your configuration. Validate your full Caddyfile before reloading the proxy. Caddy maintains certificates for eligible domains with automatic HTTPS. [Reverse proxy configuration](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy) · [Automatic HTTPS requirements](https://caddyserver.com/docs/automatic-https)

```caddyfile
dashboard.example.com {
    reverse_proxy 127.0.0.1:8088
}

sites.example.com {
    reverse_proxy 127.0.0.1:8090
}
```

In this example, set `"origin": "https://dashboard.example.com"`, `"staticListen": "127.0.0.1:8090"`, and `"staticOrigin": "https://sites.example.com"`. The static listener requires the configured external Host header.

Import a static project with an `index.html`, open its Deployment tab, and publish. The deployment snapshots ordinary files with relative public links under `/p/<project-id>/`; rollback switches to the previous verified snapshot. Publish only files intended for public access. Static projects on the configured hosting listener share an origin.

## Monitor an existing application

Open a registered project's Health tab and set its listening port and a plain HTTP path such as `/healthz`. The application must be reachable at `127.0.0.1` on the VPS. OppsAi checks every 30 seconds. Two consecutive failures create an incident and a successful response resolves it.

## Managed workloads and project domains

The installer leaves both capabilities off until they are configured. Use the [Track D integration guide](tracks/D-projects.md) to provision the dedicated rootless Podman account and the optional Caddy project server. The dashboard reports these capabilities after checking their backends.
