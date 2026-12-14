# Track F. Installation and release

Own scripts, service units, compatibility tests, GoReleaser, and CI. Keep the dashboard loopback-only on first startup and use a controlling TTY for setup. Verify a detached signature over the release manifest and check the selected archive's digest. Test idempotence and a data-preserving uninstall on a disposable systemd host. Stage drafts only after the CI jobs pass and authorized release signing keys are configured.

## Disposable installation checks

The GitHub CI matrix uses native Ubuntu 24.04 AMD64 and ARM64 runners. It exercises a signed install through a pipe, an idempotent reinstall, a same-key upgrade and failed activation, password reset with session revocation, and a data-preserving uninstall. The runner checks its native architecture and that systemd is PID 1.

Run the boot-persistence phases on a disposable Lima guest. Use the architecture that matches the guest. The driver stops and starts the guest between phases and checks the kernel boot ID before testing automatic service startup and persisted data. It stops the guest after the run and prints its state directory for diagnostics.

```sh
npm --prefix web ci
npm --prefix web run build
bash tests/package-fixture.sh /tmp/oppsai-lifecycle arm64 --lifecycle
bash tests/lima-release-smoke.sh /tmp/oppsai-lifecycle template:ubuntu-24.04
bash tests/lima-release-smoke.sh /tmp/oppsai-lifecycle template:debian-13
```

The Lima driver also accepts a GoReleaser bundle directory containing the standalone `install.sh`, manifest, signature and target archive. The test requires a fresh supported Linux guest because it provisions users and systemd services.

### Native AMD64 acceptance over private SSH

Use a fresh, disposable native AMD64 Ubuntu or Debian systemd host that you can reboot and reconnect to. The SSH target needs a trusted host key and an account that supports non-interactive SSH and `sudo -n`. Build the frontend before creating the lifecycle fixture.

```sh
bash tests/package-fixture.sh /tmp/oppsai-native-amd64 amd64 --lifecycle
bash tests/ssh-release-smoke.sh --disposable private-amd64-host /tmp/oppsai-native-amd64 amd64
```

After checking all three package signatures locally, the driver copies the signed fixtures directly to the host. It runs interactive installation under a test PTY, requests a systemd reboot, reconnects and requires a different kernel boot ID before checking automatic service startup and existing data. It then exercises upgrade, failed-activation recovery, password reset and uninstall. A failed run prints the guest's test directory and service journal for diagnosis.

## Production signing setup

In **Settings → Environments**, create `release-signing`. Choose the authorized reviewers, enable prevention of self-review, and restrict deployments to selected **tag** names matching `v*`. Configure a tag ruleset so only designated release maintainers can create these tags and existing release tags cannot be moved or deleted without authorized intervention. [GitHub environment protection rules](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments)

Use a release key approved by the repository owner and keep its recovery copy in your approved key store. The current OpenSSL signer expects a private PEM it can read without a passphrase prompt. Supply it only as the protected environment secret. Derive the public PEM and its SHA-256 fingerprint on the signing workstation.

```sh
openssl pkey -in /secure/path/oppsai-release.key -pubout -out oppsai-release.pub
bash scripts/release-key-fingerprint.sh oppsai-release.pub
```

| `release-signing` setting | Value |
| --- | --- |
| Secret `OPPSAI_RELEASE_SIGNING_KEY_PEM` | Authorized private PEM |
| Variable `OPPSAI_RELEASE_PUBLIC_KEY_PEM` | Matching public PEM, including the PEM headers |
| Variable `OPPSAI_RELEASE_PUBLIC_KEY_SHA256` | The 64 lowercase hex characters from `release-key-fingerprint.sh` |

The fingerprint is the SHA-256 of the DER SubjectPublicKeyInfo. Share the public key or its fingerprint through a trusted channel separate from the downloaded installer. Keep the key stable for ordinary updates so existing bootstraps can authenticate the next release.

## HTTPS bootstrap setup

Use the existing GitHub Releases origin `https://github.com/AnisShreyan/OppsAi/releases/download` for production. GitHub supplies TLS for that origin. The bootstrap and its signature live alongside `checksums.txt`, `checksums.txt.sig`, and the Linux AMD64 and ARM64 archives under the exact release tag. Keep all six assets from the same signed build together.

Run the read-only preflight with the independently trusted public key when those assets are reachable. It authenticates the downloaded bootstrap and manifest, then verifies both archives and that each contains the same bootstrap. Downloads and verification run without sudo.

```sh
bash scripts/verify-https-bootstrap.sh v0.1.0-alpha ./oppsai-release.pub
```

Before publication, an approved private HTTPS staging endpoint can serve the same layout for a rehearsal. Pass its base URL as the third argument. The preflight appends the tag and filename to that base and allows HTTPS redirects only. Use a disposable signing key for fixtures.

## Verify the protected workflow and stage a draft

Manually dispatch **Prepare draft release** on the approved tag from `main`, with `stage_draft` unchecked for the first validation. Both native CI jobs must succeed. GoReleaser builds the archives before the private key is available to the signer. The workflow verifies the approved fingerprint, signs and verifies both the manifest and installer, and compares the standalone installer with the archived copies. With `stage_draft` unchecked, the run ends after verification.

When separately authorized to stage a draft, enable `stage_draft`. The workflow confirms the remote tag still points to the built commit before creating a GitHub draft. Publication requires separate approval and a manual action on the draft.

See [installation and troubleshooting](../install.md) for host operations and recovery.
