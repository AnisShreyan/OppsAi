# Security architecture

The server rejects root execution, listens only on a numeric loopback address, requires the configured Host, and checks the exact Origin on mutations. The development proxy is trusted only in the development build and only when explicitly enabled. Standard response headers constrain framing, script and style sources, content sniffing, and referrers.

The operator runs the setup command as the service user. Setup tokens expire after 15 minutes and rotate when reissued. Token consumption and administrator creation are atomic. The password verifier uses Argon2id with 19 MiB, two passes, a unique salt, and constant-time hash comparison. Attempts are limited per operation and a single hashing request of each kind can run concurrently. Sessions expire after 12 hours. Cookies are host-only, HttpOnly and SameSite=Strict. They travel over local HTTP in this edition, so keep the application on loopback and use a dedicated browser profile when sharing the host with other local applications.

The service user can reset the administrator password from an interactive terminal. The CLI confirms the password with terminal echo disabled. A signed-in administrator can also change the password from the dashboard. The password change endpoint uses the origin and session checks, rate-limits attempts, and verifies the current password. Its write checks that the verified hash is still current and that the originating session is still active. Both paths replace the Argon2id hash and revoke all sessions in one transaction. A concurrent login can create a session only while the hash it verified is current.

The authentication service writes audit events to SQLite using only database-generated IDs and timestamps and fixed action, outcome, and reason codes. Successful writes to authentication state include their audit row in the same transaction. A failed audit insert rolls back the state change. The service user's file permissions protect the local audit history. See [database documentation](DATABASE.md#authentication-audit).

## Phase 02 permissions

The service has one local account. First-run setup and migration 00003 grant that account the `administrator` role. SQLite also supports the restricted `viewer` role. The server resolves the stored role for every authenticated request and grants only the permissions listed for that role. Role administration through the application remains pending.

| Permission | Operation | Administrator | Viewer |
| --- | --- | --- | --- |
| `session:read` | Read the current session, including the role and its permissions | Yes | Yes |
| `session:revoke` | Sign out the current session | Yes | Yes |
| `password:change` | Verify the current password, change it, and revoke all sessions | Yes | Denied |
| `server:read` | Read the host snapshot, local processes, TCP listeners, systemd inventory, and service details | Yes | Yes |
| `setup:complete` | Complete first-run review and save dashboard discovery preferences | Yes | Denied |

Authenticated requests with insufficient permission return 403. The password and first-run completion writes recheck the live session and its stored role. Public health, readiness, version, first-run status, and login operations follow their existing checks. First-run token validation and administrator creation share the setup rate limit. The validator leaves the token available for creation, which consumes it. CLI setup-token issuance and password recovery use the local service account and data directory as their authority.

Remote configuration requires a designed HTTPS and cookie boundary, proxy trust policy, and verification. Avoid forwarding the service to public clients. Audit log retention, multiple accounts, and managed secret keys are planned.

Future host mutation belongs in a separate restricted helper. Require structured operations with bounded input, caller authentication, project scope, authorization, timeouts, and accountable audit records. An administrator terminal requires separate authorization. AI requests must pass the same policy as human requests and treat repository and tool data as untrusted.
