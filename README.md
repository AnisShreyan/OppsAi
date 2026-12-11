# Opps AI

Your server. Your AI. Your infrastructure.

Opps AI is a self-hosted infrastructure control plane under development. The foundation includes a loopback dashboard with first-run administrator setup, SQLite storage, health reporting, and live host resource readings.

## Run locally

Use macOS ARM64 or Linux AMD64/ARM64 with Go 1.27.5, Node.js 24 LTS, npm, Make, Bash, and Python 3. Run as your normal user.

```sh
make setup
make dev
```

In a separate terminal at the repository root, run `make setup-token`. Open the development dashboard, validate the printed token, and create an administrator. Sign in to review the local server, continue past the unavailable AI provider, and choose which supported local inventories appear on the dashboard or use the defaults. Review account permissions and finish setup to save your choices. Keep the token private. It expires after 15 minutes. [Development dashboard](http://127.0.0.1:5173) · [API health](http://127.0.0.1:8080/api/v1/health)

## Build and run the embedded dashboard

```sh
make build
./dist/opps serve
```

Open [the embedded dashboard](http://127.0.0.1:8080). For a new data directory, run `./dist/opps setup` in a second terminal using the same `OPPS_DATA_DIR`. The binary includes the dashboard and SQLite migrations. It runs with a writable private directory and requires no Node.js process, Docker, or database service.

To reset the administrator password, run `./dist/opps reset-password` as the service user in an interactive terminal with the same `OPPS_DATA_DIR` as the server. Enter the new password twice at the hidden prompts. Every session is revoked on success, and the administrator can sign in with the new password immediately.

To change a known password, sign in and select **Change password** (the key icon) in the dashboard header. Enter the current password and confirm the new one. Sign in again after the change.

Authentication audit events are stored in the private SQLite database. Use the [read-only audit query](docs/DATABASE.md#authentication-audit) to inspect recent events.

Open **Processes** on the dashboard to inspect process IDs, names, states, CPU usage, and resident memory. The panel uses the host's `/bin/ps`.

Open **Listening sockets** to inspect local TCP bind addresses, ports, and address families.

Open **Linux services** on a systemd host and select a service name to inspect its state, main PID, task count, memory use, and accumulated CPU time when systemd reports them.

`make check` runs Go and frontend checks. `make race` runs Go's race detector. `make test-e2e` runs the browser flow after Chromium is installed with `npm --prefix frontend exec -- playwright install chromium`.

The independent Rust backend can be built with `make build-rust` and verified with `make test-rust-compatibility`. It embeds the same dashboard and uses the shared SQLite migrations. [Rust build and compatibility guide](docs/RUST_EDITION.md)

## Repository

| Path | Contents |
| --- | --- |
| `implementations/go` | CLI, HTTP API, SQLite, authentication, host inspection, and embedded dashboard |
| `implementations/rust` | Independent Rust CLI and backend with embedded shared frontend and migrations |
| `frontend` | Svelte application and browser tests |
| `database` | Shared versioned SQL migrations and sqlc queries |
| `contracts` | Versioned OpenAPI and configuration schema |
| `installer` | Signed Linux release lifecycle scripts and the systemd unit |
| `docs` | Architecture, development, test, security, and release documentation |

See [project status](PROJECT_STATUS.md), [developer setup](docs/DEVELOPMENT.md), and [the roadmap](ROADMAP.md). Keep this milestone on loopback. Public installation and remote production access are future work.
