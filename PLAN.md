# OppsAi v0.1.0-alpha implementation plan

1. Specify the [HTTP and runtime contracts](docs/api.md), build the session and SQLite foundation, and assign the implementation tracks.
2. Integrate the embedded dashboard, typed management agent, filesystem, terminal, service discovery, and project registry.
3. Sample host metrics independently of the assistant. Store deduplicated incidents. Expose bounded diagnostic context through the Codex App Server integration.
4. Build CGO-free Linux amd64 and arm64 binaries and verify the signed package with the systemd installer on clean test hosts.
5. Determine release eligibility from [verification results](PROGRESS.md) and the [readiness report](docs/release-readiness.md).

Only features with functioning validation and a defined privilege boundary are eligible for the alpha.
