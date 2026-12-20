# OppsAi

OppsAi is a self-hosted Linux VPS management panel. The Go dashboard embeds a SvelteKit frontend and stores settings, sessions, projects, incidents, and audit events in SQLite. A separate agent handles restricted Linux operations over a Unix socket.

The current target is **v0.1.0-alpha**. See the [release readiness report](docs/release-readiness.md), [compatibility matrix](docs/compatibility.md), and [security model](docs/security.md).

## Dashboard features

| Area | What you can do |
| --- | --- |
| Overview | Monitor host resources, network activity, and incidents. |
| Projects | Discover workspace folders and visible VPS workloads. Create an empty project, import a folder, or clone an HTTPS Git repository. |
| Create with AI | Generate and review a static site, web app, API, managed multi-service stack, or Docker Compose source. Save the files into a new project. |
| Deployment | Publish static snapshots or launch Dockerfile-based apps and managed stacks on a configured rootless Podman host. Verify the release and roll back from the dashboard. |
| Services, files and terminal | Inspect services, manage allowlisted units, edit workspace files, and open an unprivileged shell. |
| Codex | Connect ChatGPT or an OpenAI API key for advisory assistance. View ChatGPT usage windows and reset times in Settings and the assistant. |

Managed stacks support one HTTP app and up to three companion containers with per-release ephemeral storage. Compose source requires a separate runtime. See the [project API and runtime requirements](docs/api.md#managed-project-releases).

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

The same guide describes how to verify the official bootstrap before running it once the signed release is public.

The dashboard works without an AI connection. See [assistant setup](docs/assistant.md) for the optional Codex App Server and API-key workflow.
