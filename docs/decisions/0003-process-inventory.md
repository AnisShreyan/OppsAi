# ADR 0003 — Read-only process inventory

**Status** Accepted  
**Date** 2026-12-11

## Context

The local dashboard needs a read-only view of process IDs, names, states, CPU usage, and resident memory on macOS and Linux.

## Decision

Use one direct, fixed invocation of the OS `/bin/ps` per request under the existing `server:read` permission and inspection concurrency limit. Request only PID, state, CPU percentage, resident memory, and the OS process name. Sort by PID and return bounded pages from each live snapshot.

## Alternatives and reasons

Separate per-process calls can require multiple operating system reads per row. The pinned gopsutil release also starts a process status command for each macOS process. One invocation collects the required columns together and limits subprocess creation.

## Consequences

The process inventory requires the OS `ps` utility. The Linux target uses procps. Each sample has a three-second timeout and an 8 MiB output limit. CPU percentage follows the operating system's accounting window. [Linux ps manual](https://man7.org/linux/man-pages/man1/ps.1.html) · [macOS ps manual](https://keith.github.io/xcode-man-pages/ps.1.html)
