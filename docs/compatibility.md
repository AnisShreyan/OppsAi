# Compatibility

| Environment | Verified coverage |
| --- | --- |
| Ubuntu 24.04 ARM64, fresh systemd VM | Signed installation, Chrome login and real xterm session, file and project operations, verified restart recovery and replay rejection, HTTP and deployment incidents, static rollback, backup, reinstall, and data-preserving uninstall |
| Debian 13 ARM64, fresh systemd VM | Signed installation, login, nonroot PTY, file and project operations, HTTP and deployment incidents, verified recovery, static rollback, backup, and data-preserving uninstall. A signed test upgrade preserved projects and rejected equal versions and downgrades |
| Ubuntu 24.04 AMD64, emulated Linux container | Both compiled binaries launched. A native fresh-host systemd installation remains a release gate |
| macOS ARM64 | Backend development, frontend type checking and embedding, release configuration, cross compilation |
| Other Linux distributions and init systems | Compatibility unverified |

The management agent requires systemd for unit operations. The filesystem backend uses race-resistant Linux descriptor resolution and detects the protected syscall configuration used by the packaged units. Node.js is needed to build the dashboard assets.
