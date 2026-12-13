# Working on OppsAi

- Read [PLAN.md](PLAN.md), [TASKS.md](TASKS.md), and [docs/api.md](docs/api.md) before changing a shared contract.
- Keep HTTP routes in their owning modules. Mount application data and actions inside the authenticated Chi API group.
- Run the dashboard, terminal shell, and management agent under their distinct identities. The agent accepts enumerated operations over its protected Unix socket.
- Keep provider tools advisory and read-only. Use the typed management path, fresh approval, and actual verification for a proposed service recovery.
- Keep tests that start system services or install packages inside disposable Linux environments.
- Use `npm --prefix web ci`, `npm --prefix web run check`, `npm --prefix web run build`, `go test -tags frontend ./...`, and `go vet -tags frontend ./...` before changing release status.
- Record specific commands, results, and environment limits in [PROGRESS.md](PROGRESS.md).
