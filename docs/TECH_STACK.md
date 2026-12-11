# Technology stack

| Layer | Selected in 0.1.0-dev | Rationale |
| --- | --- | --- |
| Language and HTTP | Go 1.27.5, `net/http`, `slog` | Standard routing, bounded HTTP operations, structured logs |
| Persistence | SQLite via modernc.org/sqlite 1.64.0, Goose 3.30.2, sqlc 1.31.1 | Embedded pure-Go driver, indexed SQL, forward migrations |
| Host inspection | gopsutil 4.26.11 | On-demand host and resource readings on macOS and Linux |
| Authentication | Argon2id from x/crypto 0.61.0 and Go crypto primitives | Password hashing and opaque tokens |
| Dashboard | Svelte 5.60.2, Vite 8.4.2, TypeScript 5.9.3, Tailwind 4.3.5 | Static output, component-level typing, compact styling |
| Component setup | shadcn-svelte registry configuration, local Button, Lucide 1.90.0, clsx and tailwind-merge | Shared, editable component source and lightweight icons |
| Tests | Go testing, Vitest 4.1.12, Playwright 1.66.0 | Backend, formatting, and real browser coverage |

The plan's TanStack tools, charts, terminal, editor, and infrastructure SDKs can be evaluated when their modules need them. Go's standard ServeMux serves the initial routes. [shadcn-svelte Vite setup](https://shadcn-svelte.com/docs/installation/vite)
