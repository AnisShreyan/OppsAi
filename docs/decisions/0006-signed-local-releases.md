# ADR 0006 — Signed local Linux releases

**Status** Accepted

**Date** 2026-12-11

## Context

The installer must authenticate the executable and systemd unit before privileged installation. An update can expose the database to a new schema before its readiness check completes.

## Decision

Verify a detached OpenSSL SHA-256 signature over the artifact manifest with an independently obtained PEM public key. Stage the local bundle privately before verifying the architecture-specific binary and unit. Pin the public key in root-owned release metadata. The installer runs with root authority and the application unit runs with its existing dedicated account.

Serialize maintenance with a host lock. Stop the current unit before copying its binary and SQLite state to a root-owned snapshot. Mark the snapshot complete before atomically replacing the executable. Check both listener ownership and readiness before committing. Keep one prior release for an explicit rollback. A pending snapshot supports retry after an interrupted or unsuccessful update.

## Consequences

Automatic and explicit recovery restore the binary and database as a pair. Rollback reverts state changes after the snapshot. Uninstall preserves the account, data, trust key, and backup so a verified reinstall can reuse them. Signing key custody, public hosting, and distribution packaging are separate release work.
