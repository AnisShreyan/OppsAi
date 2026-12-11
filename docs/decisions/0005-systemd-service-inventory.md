# ADR 0005 — Read-only systemd service inventory

**Status** Accepted  
**Date** 2026-12-11

## Context

The Linux service view needs to show both runtime state and installed service files, including units that have yet to be loaded.

## Decision

Run fixed, noninteractive `systemctl list-units --all` and `systemctl list-unit-files '*.service'` queries for system-scope service units. The fixed pattern filters the installed-file query at the local system manager. Merge the results by unit name. The browser requests a snapshot under `server:read` when the panel opens or refreshes.

Service detail uses the same permission and checks the exact unit name against a fresh inventory. For loaded units, a fixed `systemctl show` query reads identity, status, and available process and cgroup counters. The unit name is a single argument after the option delimiter. Installed-only units use the listing result. Responses use an allowlist of fields.

## Alternatives and reasons

The systemd D-Bus API offers typed responses and would require a client library. Filesystem enumeration can show unit files but leaves runtime state unresolved. The systemctl queries give the application both sets of data using the host's systemd executable. [systemctl manual](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html)

## Consequences

Service inspection requires a local Linux systemd manager with read access for the Opps AI service account. Each inventory or detail request has one three-second deadline and each command has an 8 MiB output limit. Unit state can change between the listing and property reads. Service management remains a separate feature.
