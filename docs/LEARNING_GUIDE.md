# Learning guide

Use local disposable data for exercises. Planned modules are referenced by their roadmap area.

| Topic | Why and where | Go packages | Exercise | Official material |
| --- | --- | --- | --- | --- |
| Go fundamentals | CLI parsing, errors, interfaces, and HTTP wiring in `cmd/opps` | `errors`, `fmt`, `os` | Add a table test for invalid CLI invocations | [Go tutorials](https://go.dev/doc/tutorial/) |
| Go concurrency | Bounded host sampling and coordinated shutdown in `internal/api` | `sync`, channels | Saturate the sample limit with concurrent tests | [Go concurrency](https://go.dev/tour/concurrency/1) |
| Context and cancellation | Stop work when a request disconnects in API and database code | `context`, `os/signal` | Verify a cancelled request releases the metric slot | [context](https://pkg.go.dev/context) |
| HTTP APIs | Versioned wire contracts and security middleware in `internal/api` | `net/http`, `encoding/json` | Assert errors preserve the response request ID | [net/http](https://pkg.go.dev/net/http) |
| Linux systems programming | Platform-specific inspection and privileged process boundaries in server and planned helper | `runtime`, `golang.org/x/sys/unix` | Compare host-metric fixture results on Linux and macOS | [Linux man-pages](https://www.kernel.org/doc/man-pages/) |
| Process management | Restart and cancellation semantics for future deployments | `os/exec`, `os/signal` | Time-limit a harmless local subprocess and confirm it exits | [os/exec](https://pkg.go.dev/os/exec) |
| Filesystem operations | Private state paths and scoped workspace reads | `os`, `io/fs`, `path/filepath` | Test that a fixture symlink cannot escape a permitted root | [os.Root](https://pkg.go.dev/os#Root) |
| Networking | Loopback listener and future networking inventory | `net`, `net/netip` | Compare accepted and rejected address strings in a table test | [net/netip](https://pkg.go.dev/net/netip) |
| SQLite | Local transactions, indexed expiration, and migrations in `internal/database` | `database/sql`, Goose, modernc SQLite | Reopen a database after setup and verify persistence | [SQLite transactions](https://www.sqlite.org/lang_transaction.html) |
| Docker Engine API | Future read-only container inventory | Docker/Moby SDK, `net/http` | Decode a fixed container-list response in a mock HTTP server | [Engine API](https://docs.docker.com/reference/api/engine/) |
| systemd | Service supervision and future unit inspection | `os/exec` or systemd D-Bus client | Validate the example unit in a disposable Linux VM | [systemd.service](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html) |
| WebSocket and SSE | Future terminals and streaming status | `net/http`, candidate coder/websocket | Write an SSE fixture that closes when its context is cancelled | [WHATWG server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html) · [WebSocket RFC](https://www.rfc-editor.org/rfc/rfc6455) |
| Codex integration | Future provider connection, chat events, and approvals | `os/exec`, `encoding/json` | Parse documented event fixtures with a mocked process | [Codex App Server](https://learn.chatgpt.com/docs/app-server) |
| MCP | Future typed infrastructure tool interface | Official MCP Go SDK | Define a read-only mock tool with independent allow/deny tests | [MCP introduction](https://modelcontextprotocol.io/docs/getting-started/intro) |
| RAG | Future project-scoped retrieval and FTS ranking | `database/sql`, SQLite FTS5 | Compare search ranking on an approved sample corpus | [SQLite FTS5](https://www.sqlite.org/fts5.html) |
| Security | Identity, secrets, and privileges in authentication and future helper | `crypto/rand`, `crypto/subtle`, x/crypto | Force token expiration and ensure it cannot be replayed | [Go security](https://go.dev/security/) |
| Testing | Handler, database, and lifecycle validation | `testing`, `net/http/httptest` | Run the CLI setup race fixture under the race detector | [testing](https://pkg.go.dev/testing) |
| Performance profiling | Startup, idle usage, and request budgets | `testing`, `runtime/pprof` | Compare allocation counts in readiness benchmarks | [Go diagnostics](https://go.dev/doc/diagnostics) |
| Binary distribution | Embedded assets, checksums, and future signed Linux releases | `embed`, `crypto/sha256` | Build both Linux architectures and compare their artifact sizes | [embed](https://pkg.go.dev/embed) |
