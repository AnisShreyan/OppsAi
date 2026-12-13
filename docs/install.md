# Installation and upkeep

Use a fresh supported Linux systemd host. Check [compatibility](compatibility.md) and [release readiness](release-readiness.md) first.

## Create and verify a local package

For a local build with archives already present in `dist/v0.1.0-alpha`, copy the target archive, manifest, signature, and the matching `install.sh` to the guest. Run `sudo env OPPSAI_RELEASE_DIR=/tmp/oppsai-release bash /tmp/oppsai-release/install.sh` if you copied them to `/tmp/oppsai-release`. These packages use a disposable local signing key.

Build the frontend using the commands in the README, then run the fixture builder. Its disposable private key stays on the build host until signing finishes and the script removes it.

```sh
bash tests/package-fixture.sh /tmp/oppsai-fixture
```

Use a fixture built for the target Linux architecture. Transfer the signed manifest, signature, archive and trusted bootstrap `payload/install.sh` to the guest. The fixture builder selects the build host's architecture by default. Pass `amd64` or `arm64` as its second argument to build for a different target.

Run the bootstrap from an attached terminal on the guest.

```sh
sudo env OPPSAI_RELEASE_DIR=/tmp/oppsai-fixture bash /tmp/oppsai-fixture/payload/install.sh
```

The installer creates system accounts and working directories, prompts for administrator credentials and starts the systemd units. Repeat installation of the same version preserves credentials and config. Usernames accept 3–64 ASCII letters and digits, plus dots, underscores, and hyphens after the first character. Passwords need at least 12 bytes.

From the client machine, forward the local port and open the dashboard in a browser.

```sh
ssh -L 8088:127.0.0.1:8088 admin@your-vps
```

Open [the local dashboard](http://127.0.0.1:8088). The initial dashboard requires a browser that accepts Secure cookies on loopback HTTP. A trusted HTTPS reverse proxy is an alternative. Configure the exact external HTTPS origin in `/etc/oppsai/config.json`, preserve the loopback application listener, and forward WebSocket upgrades.

## Service commands

```sh
oppsai status
sudo -u oppsai oppsai doctor
sudo oppsai logs
sudo oppsai restart
sudo -u oppsai oppsai password-reset
sudo -u oppsai oppsai backup --output /var/lib/oppsai/manual-snapshot.db
sudo oppsai update v0.1.0-alpha.1
sudo oppsai uninstall --yes
```

The update command requires a newer release signed by the trusted key embedded in the installed bootstrap. Before activation, upgrades stop the dashboard and create a SQLite snapshot. Failed activation returns the executable selection to its previous version and leaves services stopped for reviewed database recovery. Uninstall preserves service accounts, settings, credentials and project data.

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
