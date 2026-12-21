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
| GET /api/overview, WS /api/overview/ws | `{hostname,distribution,uptimeSeconds,logicalCPUs?,cpuPercent,ramPercent,ramUsed,ramTotal,diskPercent,diskUsed,diskTotal,networkReceived,networkSent,runningServices,projects,activeIncidents,sampledAt}`. Sizes and network counters are bytes. Unavailable counters are null. `logicalCPUs` counts logical CPUs available to the dashboard process. `sampledAt` is the RFC 3339 collection time, null before the first sample. Stream frames can repeat a cached sample. Use distinct sample times for rates |
| GET /api/files?path=. | Array of `{name,path,type,size,mode,modifiedAt}`, directories are `directory` |
| GET /api/files/content?path= | Stream file, optional `download=1` |
| PUT /api/files/content?path= | Raw file bytes |
| POST /api/files/operations | `{action,path,destination,mode}`; action mkdir, create, rename, move, copy, delete, chmod |
| WS /api/terminal/ws?path=. | Binary input/output. Text control messages `{type:"resize",cols,rows}` |
| GET /api/services | Array of `{name,status,pid,enabled,kind}` |
| GET /api/services/{name}/logs | `{logs:string}` |
| POST /api/services/{name}/actions | `{action}`; start, stop, restart, enable, disable |
| GET /api/projects | Array of `{id,name,path,runtime,createdAt}` |
| GET /api/projects/capabilities | `{empty,import,clone,deploy,domains,workloads,ai,deploymentJobs}` |
| GET /api/projects/discover | Array of `{name,path,runtime}` for workspace directories |
| GET /api/projects/inventory | Running workload array of `{name,kind,status,pid?,projectPath?,stack?,ports?}`. Workspace paths are relative. |
| POST /api/projects/draft | `{kind,brief}` → `{files:[{path,content}]}`. Kind is `static`, `container`, `stack`, or `compose`. |
| POST /api/projects/draft/jobs | Same input as `/projects/draft`. Returns 202 with `{id}` immediately. A session owns its job. |
| GET /api/projects/draft/jobs/{id} | 202 with `{status:"generating"}` while running. On completion returns the draft or its provider error. Completed results remain available for up to 10 minutes while the server is running. |
| DELETE /api/projects/draft/jobs/{id} | 204. Cancels an active job or discards its stored result. |
| POST /api/projects/draft/save | `{name,path,kind,files:[{path,content}]}` → 201 project object (with `deploymentQueued?` and `deployError?`) |
| POST /api/projects | `{name,path,method,repository}`; empty, import, clone |
| GET /api/projects/{id} | Project object |
| GET /api/projects/{id}/rag | Optional `?q=`. Bounded workspace retrieval index `{searchMode,indexedFiles,totalBytes,totalChunks,truncated,query,chunks:[{path,startLine,endLine,score,snippet}]}`. |
| POST /api/projects/{id}/build | `{prompt,model?,effort?,query?}` → `{summary,model?,usage?,searchMode,context,files:[{path,action,status,content,currentContent?}]}` for operator review. |
| POST /api/projects/{id}/build/apply | `{files:[{path,action,content}]}` → `{applied,runtime,files:[string],deploymentQueued?,deployError?}` inside the project workspace. |
| GET /api/incidents | Array of `{id,title,severity,status,summary,firstSeen,lastSeen,service?}` |
| POST /api/services/{unit}/recovery-incident | No request body. Rechecks a failed allowlisted systemd unit through the agent and opens or refreshes an incident. Returns `{id,service}` for recovery planning. |
| POST /api/incidents/{id}/recovery | `{diagnose?: boolean, model?: string, effort?: string, logQuery?: string}` → `{id,incidentId,service,action,observedStatus,evidence,risk,expiresAt,diagnosis?,logEvidence?,logStatus?}` for a restart. An AI recommendation of `observe` has no `id` or `expiresAt`. AI diagnosis retrieves up to 60 recent redacted journal entries (12,000 characters) matching the optional case-insensitive log filter (512 bytes max) for the allowlisted unit. The response includes the retrieved evidence and retrieval status. Model and reasoning effort apply to AI diagnosis. Omitting them uses the provider defaults. An empty object requests the manual plan. |
| POST /api/incidents/{id}/recovery/{planId}/approve | `{confirmed:true}` → `{status:"verified",service,observedStatus,verifiedAt}` after observed recovery |
| GET /api/recovery/process/rag | `?name=&kind=&status=&pid=&ports=&projectPath=&manageable=&q=` → hybrid BM25 + vector RAG index `{searchMode,indexedDocs,totalBytes,totalChunks,truncated,query,chunks,capabilities}` combining live unit/workload logs, SQLite incidents, health checks, audit events, host inventory, repair catalog, and linked project files. |
| POST /api/recovery/process/diagnose | `{name,kind,status,pid?,ports?,projectPath?,manageable?,query?,prompt?,model?,effort?}` → `{id?,service,kind,action,executable,observedStatus,diagnosis,risk?,commands?,checkCommand?,repair?,expiresAt?,searchMode,ragChunks,logEvidence?,logStatus?,projectId?}`. Selects only from typed actions valid for the process (`catalog_repair`, `systemd_restart`, `systemd_start`, `worker_repair`, `workload_restart`, `workload_deploy`, or `observe`). |
| POST /api/recovery/process/{planId}/approve | `{confirmed:true}` → `{status:"verified",service,observedStatus,verifiedAt,liveUrl?}` after executing the approved typed action and verifying recovery. |
| GET /api/ai/status | `{available,connected,inferenceVerified,personalAccountAvailable,accountType?,pendingLogin?,loginError?,reason?}` |
| GET /api/ai/usage | ChatGPT buckets `[{limitId,limitName?,primary?,secondary?}]`. Windows have `usedPercent`, `windowDurationMins`, and `resetsAt` in Unix seconds, where available. 409 for an ineligible account or when the provider is busy. |
| GET /api/ai/models | Available Codex models `[{id,model,displayName,description,isDefault,defaultReasoningEffort,supportedReasoningEfforts}]`. 409 when disconnected or busy. |
| POST /api/ai/personal/start | 200 with `{verificationUrl,userCode}` |
| POST /api/ai/personal/cancel | 204 |
| POST /api/ai/connect | `{apiKey}` → 204 |
| POST /api/ai/disconnect | 204 |
| POST /api/ai/turn | `{prompt,threadId?,model?,effort?}` → NDJSON `thread`, `delta`, `tool`, and `usage` events, terminating with `done` or `error`. Chat IDs are valid for the current provider connection. |
| POST /api/ai/cancel | 204 |

Linux file paths are relative to the configured workspace root. Track C handlers are mounted under the authenticated /api group. The model receives bounded diagnostic observations and an aggregate metrics tool. Agent and terminal operations remain in the application and management agent. Unsupported routes can return 501 with a specific reason and the frontend must leave unsupported mutations disabled.

The assistant uses one account per OppsAi instance. `accountType` is `chatgpt` or `apiKey` when connected. `inferenceVerified` is true once the active connection completes an inference turn. `personalAccountAvailable` indicates local runtime availability. OpenAI enforces account eligibility and device-code authorization. While authorization is pending, `pendingLogin` contains the verification URL and one-time code from the start response. It expires after at most 15 minutes. If sign-in fails, `loginError` carries a user-facing message. Starting another login or connecting an API key replaces the current assistant connection. Disconnect signs out and clears the stored ChatGPT credentials.

The live inventory reports active systemd units, running Docker containers from the trusted host socket, managed Podman containers with project labels, processes observed in the workspace or attached to a TCP listener, and TCP listeners the agent can see. Process and container visibility depends on the host and available engines. An unknown listener can expose a port without enough metadata to infer an application name or HTTP route.

Project generation returns bounded text files for review. Saving publishes a new workspace directory and registers it atomically where possible. A directory conflict preserves its current contents. Source is reviewed and saved separately from deployment. Static projects use snapshot publishing, containers and stacks use the managed workload adapter, and exported Compose files are workspace source.

## Runtime configuration

Default config path `/etc/oppsai/config.json`, override with `--config`. JSON keys `listen` (default `127.0.0.1:8088`), `origin` (default `http://127.0.0.1:8088`), `database` (`/var/lib/oppsai/oppsai.db`), `workspace` (`/srv/oppsai/projects`), `agentSocket` (`/run/oppsai-agent/agent.sock`). TLS may terminate at a trusted reverse proxy over the loopback listener. Optional `autoRestartUnits` defaults to an empty list and accepts up to eight exact systemd service names from the management agent allowlist. See [Track E integration](tracks/E-diagnostics.md). Installer runs CLI as service user `oppsai`. CLI form `oppsai COMMAND --config PATH`; setup and password-reset prompts use /dev/tty. Agent CLI coordinates flags with track C.

`codexBinary` optionally sets the absolute path to a trusted Codex executable. The default lookup checks `/usr/local/bin/codex`, `/usr/bin/codex`, then the dashboard service's executable search path. The assistant runs on Linux under the nonroot dashboard identity. Its state directories `codex-work` and `codex-home` are beside the configured database.

`staticListen` and `staticOrigin` optionally enable a separate site listener. The default requires a distinct HTTPS hostname or loopback HTTP origin. Explicit `sharedProjectOrigin: true` allows the exact dashboard HTTPS origin with an opaque CSP sandbox and stripped credentials/response headers. Shared project URLs use `/p/{project-id}/`; browser storage, cookies and protocol upgrades are unavailable. GET/POST `/api/projects/{id}/deployment` expose bounded snapshot publication and rollback for static projects. POST accepts `{action:"deploy"|"rollback"}`. Successful responses carry `{active,previous,url,previewUrl?}`. Static snapshots can be created without a public hostname. Their authenticated preview at `/api/projects/{id}/deployment/preview/` serves HTML, styles, and media under a sandbox policy that disables scripts and forms. Public assets are available through the static listener under `/p/{project-id}/` with the configured Host header, Both static snapshots and healthy running apps are served under `/p/{project-id}/`. Applications behind this prefix should use relative browser URLs or honor `X-Forwarded-Prefix`. When `staticOrigin` uses loopback `http://localhost:<port>`, both static sites and deployed workloads are also routed via `http://{project-id}.localhost:<port>/`.

GET `/api/projects/{id}/health` returns `{enabled,status,port?,path?,httpStatus?,checkedAt?}`. PUT accepts `{port,path}`, and DELETE disables the check. The checker uses plain HTTP to 127.0.0.1, skips OppsAi listener ports and does not follow redirects.

## Managed project releases

Static projects keep the snapshot contract above. For other projects, the dashboard enables managed release controls when `GET /api/projects/capabilities` reports `workloads: true`. The Linux agent implements typed operations against a dedicated rootless Podman service.

| Endpoint | Input or response |
| --- | --- |
| GET /api/projects/{id}/deployment/job | `{status,message}`. Status is `idle`, `queued`, `running`, `ready`, or `failed`. |
| POST /api/projects/{id}/deployment/job | 202 with `{status:"queued"}`. Builds the saved project as a background job. |
| GET /api/projects/{id}/configuration | `{runtime,port,healthPath}`; derives defaults from the registered runtime until saved |
| PUT /api/projects/{id}/configuration | Same fields. Runtime is `node`, `go`, `python`, `rust`, `php`, `docker`, or `stack`. Port is 1024–65535 inside the container. The health path must be a plain absolute path. |
| GET /api/projects/{id}/environment | `{names: string[]}` |
| PATCH /api/projects/{id}/environment | `{set?: Record<string,string>,remove?: string[]}` → `{names: string[]}`. Applies to the next build and activation. `PORT` is assigned by OppsAi. |
| GET /api/projects/{id}/deployment | Managed release `{active,previous,running,verified,port?,url?}`. The host port is ephemeral and published on IPv4 loopback; `url` is included when running (`http://{id}.localhost:<port>/` under loopback `staticOrigin`, or `https://<static-host>/p/<id>/` for configured HTTPS hosting; omitted when hosting is unavailable). |
| POST /api/projects/{id}/deployment | `{action:"deploy"|"rollback"|"start"|"stop"|"restart"}` → managed release. Static projects support `deploy` and `rollback`. |
| POST /api/projects/{id}/deployment/cancel | 202 when cancellation was requested for an in-flight operation, 409 otherwise |
| GET /api/projects/{id}/deployment/logs | `{logs:string}` with bounded latest build and active application output |

Draft save and Codex apply queue deployment in SQLite. The queue is independent of the browser connection and resumes after a dashboard restart. The explicit deployment action endpoint remains synchronous. One project can mutate at a time. A managed deployment verifies an HTTP 2xx response without redirects before activating its candidate. Rollback starts and verifies the retained container, including its original runtime environment. Canceling an in-flight request aborts work before activation when the commit has not occurred. An accepted cancellation can take time to clean up.

### Multi-service stacks

A stack uses a root `Dockerfile` for the HTTP app and an `oppsai-stack.json` manifest such as `{"services":["worker","cache"]}`. List one to three companion names. Each companion builds from its own `services/<name>/Dockerfile` and directory. Containers share localhost within a rootless Podman pod. The primary HTTP port is the only published port, and project environment variables apply to the primary container. Use distinct ports and make the application health handler reflect readiness of any required dependencies.

A release activates after the listed containers are running and the HTTP check passes. Deployment, stop, start, restart and rollback operate on the pod. The stack adapter uses per-release ephemeral container storage and has no persistent-volume lifecycle. Compose source can be exported by the generator for use with a separate Compose runtime.

## Managed project domains

With an available Caddy route list, capabilities reports `domains: true`.

| Endpoint | Input or response |
| --- | --- |
| GET /api/projects/{id}/domain | `{host?,proxy:"caddy",status,expiresAt?}`. Status is `unconfigured`, `pending`, `dns-unverified`, or `verified`. |
| PUT /api/projects/{id}/domain | `{host}` → domain status. Requires an active healthy release and DNS addresses matching configured ingress. |
| DELETE /api/projects/{id}/domain | 204 after removing this project's managed route |

Verification checks the configured hostname against each resolved ingress address on port 443 with normal certificate trust and a request through the managed project route. Pending includes certificate issuance and any HTTPS verification failure. Caddy owns certificate issuance and renewal. DNS records are provisioned externally.

### Project retrieval

Search and build share an on-demand SQLite index. Each request scans eligible workspace text and fingerprints paths and contents before using a snapshot. The index stores snippets, term frequencies and vectors in the dashboard database, including its backups. The next successful scan reflects edits and deletions. Each project is limited to 400 files, 128 KiB per file, 2 MiB total and 2,000 chunks. Retrieval returns up to 12 passages within 40 KiB of snippet text. Empty searches prioritize project entry points. Builds default to the prompt when the query is blank.

The response field `searchMode` reports the retrieval strategy.

- `hybrid-local` combines BM25 and path matches with cosine similarity over 256-dimensional random-indexing embeddings learned from project co-occurrences. Unseen vocabulary has no local semantic signal.
- `hybrid-model` uses a configured embedding service for passage and query vectors. Set both `embeddingAddress` (for example `127.0.0.1:11434`) and `embeddingModel` (for example `nomic-embed-text`) in dashboard configuration and restart the dashboard. Supply a running loopback HTTP service implementing OpenAI-compatible `POST /v1/embeddings` with batched string inputs and indexed float vectors up to 4096 dimensions. The service receives eligible paths, snippets and search text, including the build prompt when used as a query. Unchanged passages reuse their vectors. Use a new model identifier when replacing weights.
- `keyword-fallback` indicates an embedding service failure. Keyword results remain available and subsequent requests retry embedding.

Hybrid scores combine 55% saturated lexical relevance and 45% positive cosine similarity. Scores are ranking values, not probabilities.

### Managed service repair catalog

The dashboard loads an optional root-owned JSON array from `/etc/oppsai/repair-catalog.json` at startup. The file must be readable by the dashboard and writable only by root. Restart the dashboard after editing it.

```json
[
  {
    "unit": "example.service",
    "match": "cache index is invalid",
    "command": ["/usr/local/libexec/example-rebuild-cache", "--local"],
    "check": ["/usr/local/libexec/example-check-cache", "--local"]
  }
]
```

The first entry for the managed service whose literal marker appears in the retrieved journal excerpt is offered during AI diagnosis. Both commands run as the dashboard service account with fixed arguments. Use administrator-controlled executables that can operate with that account's existing permissions. Keep commands and arguments free of secrets because the dashboard displays them.

The verification command must return exit code 1 when it detects the original fault, 0 when the fault is absent, and any other exit code when the check itself cannot complete. After approval, OppsAi requires exit code 1 before running the repair. It then requires exit code 0 and a stable active service before reporting success. The approval binds to the catalog entry and expires in the same way as a restart approval.

### Guided rootless Podman worker repair

`POST /api/recovery/podman-worker` probes the configured rootless worker, returning either a healthy result or a session-bound approval with the exact repair and probe arguments. `POST /api/recovery/podman-worker/{planId}/approve` accepts `{"confirmed":true}`. The agent rechecks the worker and restarts its fixed systemd user service only if the probe still fails. It checks that the Podman socket and user bus belong to the worker and that the remote API reports rootless operation before reporting verified recovery. This operation supports the guided worker configuration and requires its user bus to be reachable.
