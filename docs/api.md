# OppsAi alpha contracts

Module `github.com/AnisShreyan/OppsAi`. All API paths start with `/api`. Except health, login and session lookup, requests require a session. Mutations other than login require the session's `X-CSRF-Token` and same-origin access. Browser WebSocket handshakes must have the configured origin. Responses are JSON unless documented, with errors shaped as `{"error":"message"}`. Successful commands without data return 204.

| Endpoint | Input or response |
| --- | --- |
| GET /healthz | `{status:"ok",version}` |
| POST /api/login | `{username,password}` → session response |
| GET /api/session | `{username,csrf,expiresAt,onboarding}`, 401 when signed out |
| POST /api/logout | 204 |
| PUT /api/username | `{currentPassword,username}` → new session |
| PUT /api/password | `{currentPassword,newPassword}` → new session |
| GET /api/sessions | Array of `{id,createdAt,expiresAt,current}` |
| DELETE /api/sessions/{id} | 204 |
| GET/PUT /api/settings | `{dashboardName,onboarding,hostname,version}`; update accepts only `dashboardName,onboarding` |
| GET /api/audit | Array of `{action,target,outcome,at}` |
| GET /api/overview, WS /api/overview/ws | `{hostname,distribution,uptimeSeconds,cpuPercent,ramPercent,diskPercent,networkReceived,networkSent,runningServices,projects,activeIncidents}`; unavailable counters are null |
| GET /api/files?path=. | Array of `{name,path,type,size,mode,modifiedAt}`, directories are `directory` |
| GET /api/files/content?path= | Stream file, optional `download=1` |
| PUT /api/files/content?path= | Raw file bytes |
| POST /api/files/operations | `{action,path,destination,mode}`; action mkdir, create, rename, move, copy, delete, chmod |
| WS /api/terminal/ws?path=. | Binary input/output. Text control messages `{type:"resize",cols,rows}` |
| GET /api/services | Array of `{name,status,pid,enabled,kind}` |
| GET /api/services/{name}/logs | `{logs:string}` |
| POST /api/services/{name}/actions | `{action}`; start, stop, restart, enable, disable |
| GET /api/projects | Array of `{id,name,path,runtime,createdAt}` |
| GET /api/projects/capabilities | `{empty,import,clone,deploy,domains}` |
| GET /api/projects/discover | Array of `{name,path,runtime}` |
| POST /api/projects | `{name,path,method,repository}`; empty, import, clone |
| GET /api/projects/{id} | Project object |
| GET /api/incidents | Array of `{id,title,severity,status,summary,firstSeen,lastSeen,service?}` |
| POST /api/incidents/{id}/recovery | `{diagnose?: boolean}` → `{id,incidentId,service,action,observedStatus,evidence,risk,expiresAt,diagnosis?}` for a restart. An AI recommendation of `observe` has no `id` or `expiresAt`. An empty object requests the manual plan. |
| POST /api/incidents/{id}/recovery/{planId}/approve | `{confirmed:true}` → `{status:"verified",service,observedStatus,verifiedAt}` after observed recovery |
| GET /api/ai/status | `{available,connected,inferenceVerified,personalAccountAvailable,accountType?,pendingLogin?,loginError?,reason?}` |
| POST /api/ai/personal/start | 200 with `{verificationUrl,userCode}` |
| POST /api/ai/personal/cancel | 204 |
| POST /api/ai/connect | `{apiKey}` → 204 |
| POST /api/ai/disconnect | 204 |
| POST /api/ai/turn | `{prompt,threadId?}` → NDJSON `thread`, `delta`, and `tool` events, terminating with `done` or `error`. Chat IDs are valid for the current provider connection. |
| POST /api/ai/cancel | 204 |

Linux file paths are relative to the configured workspace root. Track C handlers are mounted under the authenticated /api group. The model receives bounded diagnostic observations and an aggregate metrics tool. Agent and terminal operations remain in the application and management agent. Unsupported routes can return 501 with a specific reason and the frontend must leave unsupported mutations disabled.

The assistant uses one account per OppsAi instance. `accountType` is `chatgpt` or `apiKey` when connected. `inferenceVerified` is true once the active connection completes an inference turn. `personalAccountAvailable` indicates local runtime availability. OpenAI enforces account eligibility and device-code authorization. While authorization is pending, `pendingLogin` contains the verification URL and one-time code from the start response. It expires after at most 15 minutes. If sign-in fails, `loginError` carries a user-facing message. Starting another login or connecting an API key replaces the current assistant connection. Disconnect signs out and clears the stored ChatGPT credentials.

## Runtime configuration

Default config path `/etc/oppsai/config.json`, override with `--config`. JSON keys `listen` (default `127.0.0.1:8088`), `origin` (default `http://127.0.0.1:8088`), `database` (`/var/lib/oppsai/oppsai.db`), `workspace` (`/srv/oppsai/projects`), `agentSocket` (`/run/oppsai-agent/agent.sock`). TLS may terminate at a trusted reverse proxy over the loopback listener. Optional `autoRestartUnits` defaults to an empty list and accepts up to eight exact systemd service names from the management agent allowlist. See [Track E integration](tracks/E-diagnostics.md). Installer runs CLI as service user `oppsai`. CLI form `oppsai COMMAND --config PATH`; setup and password-reset prompts use /dev/tty. Agent CLI coordinates flags with track C.

`codexBinary` optionally sets the absolute path to a trusted Codex executable. The default lookup checks `/usr/local/bin/codex`, `/usr/bin/codex`, then the dashboard service's executable search path. The assistant runs on Linux under the nonroot dashboard identity. Its state directories `codex-work` and `codex-home` are beside the configured database.

`staticListen` and `staticOrigin` optionally enable a separate static listener and distinct HTTPS hostname. GET/POST `/api/projects/{id}/deployment` expose bounded snapshot publication and rollback for static projects. POST accepts `{action:"deploy"|"rollback"}`. Successful responses carry `{active,previous,url}`. Public assets are available only through the static listener, under `/p/{project-id}/`, with the configured Host header.

GET `/api/projects/{id}/health` returns `{enabled,status,port?,path?,httpStatus?,checkedAt?}`. PUT accepts `{port,path}`, and DELETE disables the check. The checker uses plain HTTP to 127.0.0.1, skips OppsAi listener ports and does not follow redirects.

## Managed project releases

Static projects keep the snapshot contract above. For other projects, the dashboard enables managed release controls when `GET /api/projects/capabilities` reports `workloads: true`. The Linux agent implements typed operations against a dedicated rootless Podman service.

| Endpoint | Input or response |
| --- | --- |
| GET /api/projects/{id}/configuration | `{runtime,port,healthPath}`; derives defaults from the registered runtime until saved |
| PUT /api/projects/{id}/configuration | Same fields. Runtime is `node`, `go`, `python`, or `docker`. Port is 1024–65535 inside the container. The health path must be a plain absolute path. |
| GET /api/projects/{id}/environment | `{names: string[]}` |
| PATCH /api/projects/{id}/environment | `{set?: Record<string,string>,remove?: string[]}` → `{names: string[]}`. Applies to the next build and activation. `PORT` is assigned by OppsAi. |
| GET /api/projects/{id}/deployment | Managed release `{active,previous,running,verified,port?}`. The host port is ephemeral and published on IPv4 loopback. |
| POST /api/projects/{id}/deployment | `{action:"deploy"|"rollback"|"start"|"stop"|"restart"}` → managed release. Static projects support `deploy` and `rollback`. |
| POST /api/projects/{id}/deployment/cancel | 202 when cancellation was requested for an in-flight operation, 409 otherwise |
| GET /api/projects/{id}/deployment/logs | `{logs:string}` with bounded latest build and active application output |

The mutation request remains open while working. One project can mutate at a time. A managed deployment verifies an HTTP 2xx response without redirects before activating its candidate. Rollback starts and verifies the retained container, including its original runtime environment. Canceling an in-flight request aborts work before activation when the commit has not occurred. An accepted cancellation can take time to clean up.

## Managed project domains

With an available Caddy route list, capabilities reports `domains: true`.

| Endpoint | Input or response |
| --- | --- |
| GET /api/projects/{id}/domain | `{host?,proxy:"caddy",status,expiresAt?}`. Status is `unconfigured`, `pending`, `dns-unverified`, or `verified`. |
| PUT /api/projects/{id}/domain | `{host}` → domain status. Requires an active healthy release and DNS addresses matching configured ingress. |
| DELETE /api/projects/{id}/domain | 204 after removing this project's managed route |

Verification checks the configured hostname against each resolved ingress address on port 443 with normal certificate trust and a request through the managed project route. Pending includes certificate issuance and any HTTPS verification failure. Caddy owns certificate issuance and renewal. DNS records are provisioned externally.
