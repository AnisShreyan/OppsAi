# ADR 0002 — Loopback administrator setup

**Status** Accepted  
**Date** 2026-12-11

## Context

First-run identity needs secure bootstrap and repeatable testing before remote access or provider integration.

## Decision

Use a CLI-issued short-lived token, Argon2id passwords, and persisted opaque sessions. Require a numeric loopback listener and exact browser Host and Origin checks. Keep the initial state machine to one administrator.

## Alternatives and reasons

A public setup wizard or credentials supplied through environment variables would expand the first-run attack surface. CLI token output ties initial authorization to service-user access while preserving browser setup.

## Consequences

The setup CLI and server share a private data directory. Remote access and role management need separate designs. Local recovery uses the service user's access to this directory. A reset replaces the password and revokes sessions in one transaction. Login checks the verified hash again as part of inserting the session.

Browser password changes verify the current password outside the write transaction. The conditional update checks both the verified hash and the active session before replacing the password and revoking every session in the same transaction.

Authentication mutations commit with their audit event in the private SQLite database. The audit schema limits event content to timestamps and fixed action, outcome, and reason codes.

The singleton account has a persisted `administrator` or `viewer` role. Existing accounts keep administrator privileges after migration. Each authenticated request checks a specific permission against the current stored role. Browser password changes also compare that role in the write transaction. The local service account retains authority for CLI recovery.

First-run identity creation and setup review have separate completion states. Token validation leaves the token usable until administrator creation. The review uses an administrator session for host information and security details, and the completion write checks that session and role. Upgraded accounts retain direct dashboard access.

Local discovery choices control which optional inventory panels the dashboard displays. The completion statement saves them only when transitioning setup from pending to complete. A skipped selection or an existing account uses the dashboard defaults. API inventory access is governed by `server:read`. AI provider setup stays skippable until a provider module is available.
