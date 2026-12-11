# Deployment

Target Ubuntu 22.04 LTS and Debian 12 or later supported releases on AMD64 and ARM64. `make release` produces locally built Linux binaries with SHA-256 checksums. Installation acceptance requires running each tested distribution and architecture in a disposable environment.

Keep the current service on loopback. For production release, validate a secure access design, artifact signatures, service ownership, disk-space requirements, health checks, backups before upgrades, and recovery. The systemd template is for deployment testing. [Installation](INSTALLATION.md) · [Release checklist](RELEASE_CHECKLIST.md)
