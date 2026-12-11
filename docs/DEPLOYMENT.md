# Deployment

Target Ubuntu 22.04 LTS and Debian 12 or later supported releases on AMD64 and ARM64. `make release` produces locally built Linux binaries with SHA-256 checksums. Installation acceptance requires running each tested distribution and architecture in a disposable environment.

Runtime and locally signed release lifecycle checks passed on Ubuntu 24.04.5 LTS and systemd 255 in a virtualized ARM64 guest and a QEMU-emulated AMD64 guest. The lifecycle used temporary signing keys and verified installation, update, rollback, interrupted recovery, and removal and reinstall. To repeat it, copy the installer, `scripts/test-release-linux.py`, and two distinct unsigned release bundles to a fresh disposable Linux VM and run `sudo python3 scripts/test-release-linux.py --disposable-vm /path/to/first /path/to/second`. The script signs the test bundles inside the VM. [Verification results](../PROJECT_STATUS.md#verification-and-measurements)

Keep the current service on loopback. Production signing key custody, artifact hosting, and broader distribution coverage remain release checks. [Installation](INSTALLATION.md) · [Release checklist](RELEASE_CHECKLIST.md)
