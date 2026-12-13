# Track F. Installation and release

Own scripts, service units, compatibility tests, GoReleaser, and CI. Keep the dashboard loopback-only on first startup and use a controlling TTY for setup. Verify a detached signature over the release manifest and check the selected archive's digest. Test idempotence and a data-preserving uninstall on a disposable systemd host. Stage drafts only after the CI jobs pass and authorized release signing keys are configured.
