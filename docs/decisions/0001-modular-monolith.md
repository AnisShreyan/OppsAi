# ADR 0001 — Embedded Go modular monolith

**Status** Accepted  
**Date** 2026-12-11

## Context

Core operation should require a small, self-contained process that can run locally with existing infrastructure.

## Decision

Build one pure-Go executable with a modular HTTP backend, SQLite, and a Vite-built Svelte dashboard. Use shared SQL and OpenAPI contracts above the implementations.

## Alternatives and reasons

A separate frontend service and external database would introduce more required processes and installation configuration. A single executable simplifies deployment and preserves an independent browser protocol.

## Consequences

The production build must stage frontend and SQL assets before Go compilation. SQLite is the sole internal database and requires a private local state directory. The proposed future packages are introduced as behavior arrives.
