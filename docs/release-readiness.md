# Release readiness for v0.1.0-alpha

The repository contains a working private alpha. Publish after a native AMD64 installation run, security review, and configuration of the official release signing and bootstrap endpoints.

## Verified

- Signed package checks reject changes to the archive or manifest and malformed duplicate entries.
- Disposable Ubuntu 24.04 and Debian 13 ARM64 VMs passed the real systemd installation, sign-in, workspace file and project management, nonroot PTY, service restart recovery, static rollback, SQLite backup, idempotent reinstall, and data-preserving uninstall.
- Headless Chrome verified the Secure session cookie survives a reload and xterm runs real shell commands as the dedicated account on the packaged Ubuntu install.
- Project monitoring reported a local HTTP service, opened an incident after two failures, and resolved it when disabled. Failed static publication generated an incident and preserved the previously published files.
- The signed Debian test upgrade preserved project data and created a valid SQLite snapshot. Same-version and downgrade requests were rejected.
- Public Git HTTPS import passed in Ubuntu ARM64 with Git 2.43.
- Codex CLI 0.172.0 accepted initialization and a restricted ephemeral thread containing the typed diagnostic tool on Ubuntu ARM64.
- Both Linux architectures compile with CGO disabled. The AMD64 binaries launched inside an emulated Ubuntu container.

## Known limitations

- Static projects can publish or roll back a bounded snapshot through a separately configured HTTPS proxy. Node.js, Go, Python, and Dockerfile releases, environment editing, and managed Caddy domains are opt-in and require the [Track D provisioning](tracks/D-projects.md). DNS records are managed outside OppsAi. Public ACME requires site-specific acceptance.
- Discovery starts at the configured workspace and identifies project runtime markers. It does not correlate all projects with systemd, process, Docker, or proxy records.
- Git imports support shallow default branches over public HTTPS and IPv4. Some Git archive attributes can omit files. Credentials, Git submodules and LFS checkout are unavailable.
- File operations cover the authorized workspace. Ownership is displayed. Recursive copy and delete, archive extraction, and changing ownership are disabled.
- Service management covers allowlisted systemd units. Process and Docker discovery are read-only. The separate project deployment path uses a dedicated rootless Podman instance.
- Incidents cover systemd failures, discovered stopped containers, and host resource thresholds. Configured HTTPS origins are checked for invalid or expiring certificates. Project HTTP checks cover configured IPv4 loopback endpoints. Static deployment failures create incidents and a subsequent successful publication resolves them.
- The AI assistant is advisory. Systemd recovery uses an independent approved and verified restart flow. Code changes, packages, firewalls, databases, and auto-healing are disabled. Personal ChatGPT sign-in awaits an authorized remote eligibility test. Live API-key inference awaits a provisioned key.
- SMTP, email notifications, and browser-side backups and updates are disabled. SQLite backup and signed update remain CLI commands.
- Production signing credentials and the bootstrap domain have not been configured. Development fixtures use one-use local keys.
