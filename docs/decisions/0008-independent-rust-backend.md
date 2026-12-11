# ADR 0008 — Independent Rust backend

**Status** Accepted

**Date** 2026-12-11

## Context

The Rust edition needs a separate executable that can serve the existing frontend and read the application's portable configuration and data formats.

## Decision

Use Axum and Tokio for HTTP and rusqlite with bundled SQLite for persistence. Embed the shared dashboard and SQL at build time. Translate sqlc argument markers into native SQLite bindings and apply each shared migration under the existing advisory lock using the Goose ledger. Keep blocking SQLite and credential hashing off the HTTP executor. Implement bounded, read-only host inventory queries for macOS and Linux.

## Consequences

The Go and Rust executables build independently and run the same compatibility suite. Rust uses a separate build target and executable. Production installer selection and migration require the cross-runtime release and recovery gates.
