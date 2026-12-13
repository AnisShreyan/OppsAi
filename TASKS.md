# Implementation tracks

| Track | Owner scope | Acceptance checks |
| --- | --- | --- |
| A. Foundation | CLI, configuration, migrations, sessions, settings, audit, API composition | First setup, repeat setup, login, password reset, session revocation, CSRF, SQLite backup |
| [B. Dashboard](docs/tracks/B-dashboard.md) | `web/` | Build, type check, embedded assets, authenticated data and actions |
| [C. Linux management](docs/tracks/C-linux.md) | Agent, terminal, files, services, platform adapters | Unix peer identity, nonroot shell, workspace confinement, exact systemd allowlist |
| [D. Projects](docs/tracks/D-projects.md) | Projects, deployment and domain adapters | Real projects, safe import, bounded operations, runtime verification |
| [E. Diagnostics](docs/tracks/E-diagnostics.md) | Monitoring, incidents, assistant, recovery | Stable incident lifecycle, typed diagnostic tool, real provider handshake, approval binding |
| [F. Release](docs/tracks/F-release.md) | Installer, packaging, release workflow, integration tests | Signature rejection, embedded binaries, disposable Linux systemd install and uninstall |

Use individual track branches and coordinate changes to shared migrations, API shapes, dependency locks, and entry points.
