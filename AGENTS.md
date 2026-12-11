# Opps AI contributor instructions

- Read this file, [PROJECT_STATUS.md](PROJECT_STATUS.md), [the architecture](docs/ARCHITECTURE.md), and the relevant domain documentation before modifying the project. Inspect Git status and preserve existing user changes.
- Understand existing implementations before adding new ones. Reuse established code and follow the Go, Svelte, TypeScript, and SQLite stack. Keep the modular monolith small and avoid duplicate functionality, unnecessary dependencies, and empty packages.
- Implement one coherent task at a time. Write appropriate tests, run relevant validation, and record actual results and unresolved issues. Never mark unimplemented or unverified features complete.
- Update affected project documentation, [the feature matrix](docs/FEATURE_MATRIX.md), and [PROJECT_STATUS.md](PROJECT_STATUS.md) before finishing. Record architectural changes in [ADRs](docs/decisions).
- Preserve unrelated files. Keep shared OpenAPI, SQL, and configuration language independent so a future Rust edition can implement them.
- Prioritize security and performance. Keep the web process unprivileged, bound work, and treat imported operational data as untrusted. Measure performance before making performance claims.
