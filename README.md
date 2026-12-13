# OppsAi

OppsAi is a self-hosted Linux VPS management panel. The Go dashboard embeds a SvelteKit frontend and stores settings, sessions, projects, incidents, and audit events in SQLite. A separate agent handles restricted Linux operations over a Unix socket.

The current target is **v0.1.0-alpha**. See the [release readiness report](docs/release-readiness.md), [compatibility matrix](docs/compatibility.md), and [security model](docs/security.md).

## Build from source

Requirements are Go 1.27.5 and a Node.js version compatible with the locked frontend dependencies. The CI configuration uses Node.js 24. Production needs the embedded Go binaries and the Linux prerequisites in the [installation guide](docs/install.md).

```sh
npm --prefix web ci
npm --prefix web run check
npm --prefix web run build
go test -tags frontend ./...
CGO_ENABLED=0 go build -tags frontend -o dist/oppsai ./cmd/oppsai
CGO_ENABLED=0 go build -o dist/oppsai-agent ./cmd/oppsai-agent
```

Compile on Linux or set `GOOS=linux` and `GOARCH=arm64` or `amd64` for the build commands. `go test ./...` runs backend tests from a checkout before building the frontend.

## Install a test package

Follow the [installation guide](docs/install.md) to build a signed fixture and install it on a disposable Ubuntu or Debian systemd host. Open the loopback dashboard through SSH port forwarding and sign in using the administrator account created on the VPS.

The intended distribution command becomes usable when the public bootstrap and signed release are configured.

```sh
curl -fsSL https://oppsai.com/install.sh | bash
```

The dashboard works without an AI connection. See [assistant setup](docs/assistant.md) for the optional Codex App Server and API-key workflow.
