# Installation

For development, follow the [README](../README.md) and [development guide](DEVELOPMENT.md). The release installer is for Ubuntu 22.04 LTS or later and Debian 12 or later on AMD64 and ARM64 with systemd as PID 1. It requires Bash, standard Linux system utilities, OpenSSL, curl, iproute2, and util-linux. The service uses TCP 8080 on loopback and runs as the dedicated unprivileged account **opps-ai**.

## Prepare a signed bundle

Use the installer scripts from a trusted source checkout. On the build machine, run:

```sh
make release
```

Send `dist/SHA256SUMS` to the authorized signer. The manifest covers both binaries and the systemd unit. On the signing machine, sign the manifest with the release private key. An RSA or ECDSA PEM key works with this command.

```sh
openssl dgst -sha256 -sign /secure/release-private.pem \
  -out SHA256SUMS.sig SHA256SUMS
```

Place the signature beside the manifest and artifacts. Obtain the public PEM key separately from the bundle through a trusted channel. The installer verifies the signature and the hashes of the machine's binary and unit before installing either file. The public key is pinned in `/var/lib/opps-ai-release` for subsequent releases and reinstalls.

## Install and set up

```sh
sudo ./installer/install.sh /path/to/signed-bundle /path/to/release-public.pem
sudo -u opps-ai env OPPS_DATA_DIR=/var/lib/opps-ai /usr/local/bin/opps setup
```

Use the printed setup token in the same machine's browser at [http://127.0.0.1:8080](http://127.0.0.1:8080). The initial installation refuses an existing unmanaged binary, service, account, or state directory. It checks readiness before reporting success.

## Update and recover

```sh
sudo ./installer/update.sh /path/to/new-signed-bundle
```

The updater requires the same signed systemd unit and a healthy installation. Schedule a maintenance window and suspend local setup or password reset commands during it. The updater stops the unit, snapshots the previous executable and private state, replaces the binary atomically, and checks that the new service owns the loopback listener and is ready. Keep enough free space for the state snapshot. State and backups must share a filesystem.

A failed update restores the previous binary and data and checks readiness. If the update process was terminated before it could recover, or automatic recovery could not finish, run:

```sh
sudo ./installer/update.sh --recover
```

To revert the last successful update, run:

```sh
sudo ./installer/update.sh --rollback
```

Rollback restores the database snapshot, including the account, sessions, and setup state as they existed before the update. Changes made since the snapshot are lost from the live database. Keep external backups for recovery beyond the latest update.

## Uninstall and reinstall

```sh
sudo ./installer/uninstall.sh
```

This stops and disables the systemd service and removes the managed unit and executable. The service account, database, public key, and backup remain available for reinstall. Use the original pinned key to reinstall from a signed bundle. The same uninstall command can clean up an interrupted initial installation.
