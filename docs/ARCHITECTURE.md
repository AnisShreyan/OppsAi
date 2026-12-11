# Architecture

The Go edition is a modular monolith. `cmd/opps` opens the database, applies migrations, wires HTTP and the asset handler, and shuts down on signals. `internal/config` validates environment settings. `internal/api` owns HTTP policy and serialization. `internal/auth` owns administrator, setup token, and session behavior. `internal/server` reads host metrics through gopsutil and enumerates local interfaces through Go's network package. The server snapshot is collected on request under the existing inspection concurrency limit. `internal/database` manages SQLite and typed SQL queries.

The Vite development server proxies the API to Go. The overview route loads its dashboard module after authentication. The release build stages Vite output and shared SQL under their respective Go packages, then embeds them into the executable. Frontend builds and copied assets are ignored. Generated sqlc source is tracked for review and reproducible builds.

Opening the Processes panel requests a paginated snapshot under `server:read`. A fixed invocation of `/bin/ps` collects the process rows under the host inspection concurrency limit. See [ADR 0003](decisions/0003-process-inventory.md).

Opening Listening sockets requests the local TCP listening table under the same permission and concurrency limit. The collector reads procfs on Linux and uses the system `netstat` on macOS. See [ADR 0004](decisions/0004-local-listening-sockets.md).

Opening Linux services requests a read-only systemd inventory under the same inspection limit. Two fixed `systemctl` listing commands supply runtime and unit file states. Selecting a service refreshes its inventory entry and reads a fixed set of systemd properties for a loaded unit. See [ADR 0005](decisions/0005-systemd-service-inventory.md).

First-run setup exposes dashboard discovery preferences for the existing local inventory sources. The backend advertises available sources through the session response and persists the selection in the same write that completes setup. The dashboard uses the saved selection to decide which inventory panels to mount. See [ADR 0002](decisions/0002-loopback-identity.md).

Shared SQL, contracts, and runtime fixtures live above both language implementations. The compatibility runner verifies a built executable through its CLI, HTTP API, and SQLite files. Future modules include projects, discovery, processes, systemd, Docker, Git, deployments, monitoring, logs, incidents, terminal, filesystem, DNS, networking, managed databases, AI, MCP, knowledge search, automation, jobs, backups, notifications, permissions, audit, and updates. Introduce each package when it owns implementation behavior. A future privileged helper will use a narrow authenticated local protocol.

The Rust edition has an independent Axum service and uses bundled SQLite through rusqlite. Its build embeds the shared frontend, migrations, and adapted SQLite query bindings. It uses the same migration ledger and advisory migration lock as Go. [Rust edition](RUST_EDITION.md)
