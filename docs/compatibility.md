# Compatibility

| Environment | Verified coverage |
| --- | --- |
| Ubuntu 24.04 ARM64, fresh systemd VM | Signed installation, boot persistence, signed upgrades and recovery from failed activation, password reset and session revocation, backup, reinstall, and data-preserving uninstall. Application coverage includes real xterm, file and project operations, verified service recovery, monitoring, and static rollback |
| Debian 13 ARM64, fresh systemd VM | Signed installation, boot persistence, signed upgrades and recovery from failed activation, password reset and session revocation, backup, reinstall, and data-preserving uninstall. Application coverage includes a nonroot PTY, file and project operations, verified service recovery, monitoring, and static rollback |
| Ubuntu 24.04 AMD64 | Both binaries launched in an emulated container. Native systemd acceptance passed on the earlier Track D revision. The revised Track F lifecycle remains a native release gate |
| macOS ARM64 | Backend development, frontend type checking and embedding, release configuration, cross compilation |
| Other Linux distributions and init systems | Compatibility unverified |

The management agent requires systemd for unit operations. The filesystem backend uses race-resistant Linux descriptor resolution and detects the protected syscall configuration used by the packaged units. Node.js is needed to build the dashboard assets.
