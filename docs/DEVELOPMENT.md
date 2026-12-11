# Development

Prerequisites are Go 1.27.5, Node.js 24 LTS with npm, GNU Make, Bash, Git, and Python 3. On macOS ARM64, install command-line tools with `xcode-select --install` if needed, then install Go and Node from their official distributions. On Debian or Ubuntu, install `git make bash python3 build-essential ca-certificates` using your package manager and install current Go and Node from their official distributions. Choose the `amd64` or `arm64` downloads for your system. [Go downloads](https://go.dev/dl/) · [Node.js downloads](https://nodejs.org/en/download)

From the repository root, run `make setup` then `make dev`. Run `make setup-token` in another terminal before opening [port 5173](http://127.0.0.1:5173). Separate terminals can run `make dev-backend` and `make dev-frontend`. Restart the backend after Go edits. Vite reloads frontend source during development.

| Setting | Default | Use |
| --- | --- | --- |
| `OPPS_ADDR` | `127.0.0.1:8080` | API and embedded dashboard listener. Use the exact address in the browser. |
| `OPPS_DATA_DIR` | `.data` | SQLite and migration lock directory. Keep it private to your user. |
| `OPPS_LOG_LEVEL` | `info` | Structured log verbosity. |

Export the settings in your shell if you need overrides. `.env.example` lists defaults. Vite expects `127.0.0.1:5173` for write operations. The development targets set the matching backend override automatically.

- `make generate` regenerates Go query bindings using pinned sqlc.
- `make check` runs vet, formatting validation, Svelte checks, tests, and contract checks.
- `make build` builds `dist/opps` for the current OS and architecture.
- `make release` builds Linux binaries and a checksum manifest locally.
- `make race` needs a working platform C compiler for Go's race detector.
