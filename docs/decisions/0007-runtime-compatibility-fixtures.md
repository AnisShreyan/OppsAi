# ADR 0007 — Shared runtime compatibility fixtures

**Status** Accepted

**Date** 2026-12-11

## Context

A future Rust edition needs evidence that it can use the shared configuration, frontend, and persisted data before any runtime selection or migration is exposed.

## Decision

Keep versioned fixture inputs and expectations in `contracts/fixtures`. Use an implementation-independent Python runner against a built executable and temporary SQLite files. Seed historical data by applying the shared SQL migrations through the fixture's source version and recording those versions in the shared ledger. Validate upgrades through the executable's ordinary startup path. Exercise a SQLite backup in a separate private data directory.

## Consequences

The fixture suite verifies the current Go reference and provides a repeatable gate for a future Rust binary. Cross-runtime backup compatibility, exclusive migration, and rollback require tests against both implementations before enabling runtime switching.
