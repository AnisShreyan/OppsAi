# Release readiness for v0.1.0-alpha

The public alpha archive is for disposable test VMs only. The local Track F security review is recorded in [PROGRESS.md](../PROGRESS.md). The current release candidate still requires a passing native AMD64 lifecycle run and verification of the protected production signing workflow and bootstrap distribution. Operator settings and verification steps are in the [Track F release runbook](tracks/F-release.md#production-signing-setup). Production publication requires explicit approval.

## Verified

- Signed package checks reject changes to the archive or manifest and malformed duplicate entries.
- Disposable Ubuntu 24.04 and Debian 13 ARM64 VMs passed the real systemd installation, sign-in, workspace file and project management, nonroot PTY, service restart recovery, static rollback, SQLite backup, idempotent reinstall, and data-preserving uninstall.
- Headless Chrome verified the Secure session cookie survives a reload and xterm runs real shell commands as the dedicated account on the packaged Ubuntu install.
- Project monitoring reported a local HTTP service, opened an incident after two failures, and resolved it when disabled. Failed static publication generated an incident and preserved the previously published files.
- Track F verified cold-boot startup, a signed upgrade and failed-activation recovery, password reset with session revocation, and data-preserving uninstall on fresh Ubuntu 24.04 and Debian 13 ARM64 systemd guests. Upgrades preserved projects and rejected equal and older versions.
- Public Git HTTPS import passed in Ubuntu ARM64 with Git 2.43.
- Codex CLI 0.172.0 accepted initialization and a restricted ephemeral thread containing the typed diagnostic tool on Ubuntu ARM64. Mock App Server tests cover ChatGPT device-code login, restore, cancellation, credential cleanup, and authenticated routes with CSRF enforcement.
- Both Linux architectures compile with CGO disabled. The AMD64 binaries launched inside an emulated Ubuntu container.
- A native AMD64 Ubuntu run passed on the earlier Track D revision. Track F's packaged upgrade, recovery and reboot changes need acceptance on the current revision.

## Known limitations

- Static projects can publish or roll back a bounded snapshot through a separately configured HTTPS proxy. Node.js, Go, Python, and Dockerfile releases, environment editing, and managed Caddy domains are opt-in and require the [Track D provisioning](tracks/D-projects.md). DNS records are managed outside OppsAi. Public ACME requires site-specific acceptance.
- Discovery starts at the configured workspace and identifies project runtime markers. It does not correlate all projects with systemd, process, Docker, or proxy records.
- Git imports support shallow default branches over public HTTPS and IPv4. Some Git archive attributes can omit files. Credentials, Git submodules and LFS checkout are unavailable.
- File operations cover the authorized workspace. Ownership is displayed. Recursive copy and delete, archive extraction, and changing ownership are disabled.
- Service management covers allowlisted systemd units. Process and Docker discovery are read-only. The separate project deployment path uses a dedicated rootless Podman instance.
- Incidents cover systemd failures, discovered stopped containers, and host resource thresholds. Configured HTTPS origins are checked for invalid or expiring certificates. Project HTTP checks cover configured IPv4 loopback endpoints. Static deployment failures create incidents and a subsequent successful publication resolves them.
- The AI assistant is advisory. Systemd recovery uses a verified restart flow with explicit per-plan approval or opt-in per-unit policy. Auto-healing defaults to disabled. Personal ChatGPT device-code sign-in requires an eligible account with device-code login enabled. Live authorization and inference still require an authorized Plus or Pro account on a disposable Linux host. Live API-key inference awaits a provisioned key.
- SMTP, email notifications, and browser-side backups and updates are disabled. SQLite backup and signed update remain CLI commands.
- Production signing credentials and the bootstrap domain have not been configured. Development fixtures use one-use local keys.
