# ADR 0004 — Local listening sockets

**Status** Accepted  
**Date** 2026-12-11

## Context

The local dashboard needs a read-only inventory of listening TCP bind addresses and ports on macOS and Linux.

## Decision

Read `/proc/net/tcp` and `/proc/net/tcp6` on Linux. On macOS, run one fixed invocation of the system `netstat` with numeric output. Filter the source records to TCP `LISTEN` state and return the local address, family, and port under `server:read`. Apply the existing inspection concurrency limit, timeout, and output bounds.

## Alternatives and reasons

Process-level descriptor enumeration would increase the work and permissions needed to retrieve bind addresses. Linux socket diagnostics provide a newer kernel interface with a separate protocol. Procfs supplies the fields this milestone needs through an unprivileged file read. Both platform sources report the local socket table directly. [Linux kernel socket table](https://docs.kernel.org/networking/proc_net_tcp.html) · [macOS netstat manual](https://keith.github.io/xcode-man-pages/netstat.1.html)

## Consequences

The view reflects the network namespace and visibility of the running server. Linux reports socket family through separate IPv4 and IPv6 tables. macOS can additionally distinguish dual-stack sockets. UDP and Unix-domain inventory remain separate features.
