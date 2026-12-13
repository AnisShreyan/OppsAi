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
| POST /api/incidents/{id}/recovery | `{}` → `{id,incidentId,service,action,observedStatus,evidence,risk,expiresAt}` |
| POST /api/incidents/{id}/recovery/{planId}/approve | `{confirmed:true}` → `{status:"verified",service,observedStatus,verifiedAt}` after observed recovery |
| GET /api/ai/status | `{available,connected,personalAccountAvailable,reason}` |
| POST /api/ai/connect | `{apiKey}` |
| POST /api/ai/disconnect | 204 |
| POST /api/ai/turn | `{prompt,threadId?}` → NDJSON events |
| POST /api/ai/cancel | 204 |

Linux file paths are relative to the configured workspace root. Track C handlers are mounted under the authenticated /api group. No agent or terminal capability is passed to AI. Unsupported routes can return 501 with a specific reason and the frontend must leave unsupported mutations disabled.

## Runtime configuration

Default config path `/etc/oppsai/config.json`, override with `--config`. JSON keys `listen` (default `127.0.0.1:8088`), `origin` (default `http://127.0.0.1:8088`), `database` (`/var/lib/oppsai/oppsai.db`), `workspace` (`/srv/oppsai/projects`), `agentSocket` (`/run/oppsai-agent/agent.sock`). TLS may terminate at a trusted reverse proxy over the loopback listener. Installer runs CLI as service user `oppsai`. CLI form `oppsai COMMAND --config PATH`; setup and password-reset prompts use /dev/tty. Agent CLI coordinates flags with track C.

`staticListen` and `staticOrigin` optionally enable a separate static listener and distinct HTTPS hostname. GET/POST `/api/projects/{id}/deployment` expose bounded snapshot publication and rollback for static projects. POST accepts `{action:"deploy"|"rollback"}`. Successful responses carry `{active,previous,url}`. Public assets are available only through the static listener, under `/p/{project-id}/`, with the configured Host header.

GET `/api/projects/{id}/health` returns `{enabled,status,port?,path?,httpStatus?,checkedAt?}`. PUT accepts `{port,path}`, and DELETE disables the check. The checker uses plain HTTP to 127.0.0.1, skips OppsAi listener ports and does not follow redirects.
