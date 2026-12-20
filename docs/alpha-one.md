## OppsAi v0.1.0-alpha.1

Linux AMD64 and ARM64 test prerelease. Keeps the Codex session on rejected requests, retries a temporary 502 on the read-only status check and retries invalid administrator passwords. Does not resolve every upstream gateway failure.

### Update a managed v0.1.0-alpha VPS

Take a VPS snapshot first. Pause project writes, close active terminals and allow space for backups. Run over SSH with sudo and Python 3.

```sh
update=$(curl --disable -fsSL --proto '=https' --proto-redir '=https' https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.1/update-alpha.sh) && sudo bash -c "$update" oppsai
```

The updater verifies the full archive, saves configuration and workspace backups in /var/backups, then uses the managed installer to snapshot SQLite, switch versions and verify both services. Keep the backup paths printed during installation. The dashboard restarts. In-memory API keys must be reconnected. Visit the same URL and confirm your settings and projects. If activation fails, follow [recovery instructions](https://github.com/AnisShreyan/OppsAi/blob/main/docs/install.md#recover-a-failed-or-interrupted-upgrade).

Use the [current README](https://github.com/AnisShreyan/OppsAi#one-command-installation) for fresh installations. The bundled documentation predates this release. The archive uses a one-use test key.

Archive SHA-256 `3a94e4a2d460ce9a737da0e3f67ae99dc91a4717ec5dab19ce87f67c1ca626e9`
