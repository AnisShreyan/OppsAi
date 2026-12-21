# Track D. Projects and deployment

OppsAi discovers project directories one level below the configured workspace and identifies runtime manifests without running project code. Import a directory, create an empty workspace folder, or clone a shallow public HTTPS repository. The deployment configuration can select a runtime for a newly created folder or override a nonstatic project's detected runtime.

| Runtime | Build input and launch |
| --- | --- |
| Node.js | A root `package.json` and npm lockfile. Installs production dependencies with `npm ci --omit=dev` and runs `npm start` on Node.js 24. |
| Go | A root Go module with a main package. Builds with Go 1.27 and CGO disabled in a separate build stage. |
| Python | A root `app.py` and optional `requirements.txt`. Installs requirements during the Python 3.13 image build and runs `python app.py`. |
| Docker | A root `Dockerfile` with its own entrypoint or command. Compose deployment is outside this adapter. |
| Static | An `index.html` and ordinary public assets. Snapshot publication uses the distinct configured static HTTPS origin. |

Workloads must bind to `0.0.0.0` on the injected `PORT` and answer the configured HTTP health path with 2xx. Podman publishes an ephemeral IPv4 loopback port. Containers run as UID 65532 with capabilities dropped and no new privileges. Source snapshots omit hidden files other than the root `.dockerignore`, commonly sensitive filenames, node_modules, links and special files. Save runtime environment values separately. OppsAi returns variable names to the dashboard, and values are stored in its private SQLite database and in container configuration. Limit access to these stores and their backups. Application logs can contain data an application prints. The previous container and its environment stay available for verified rollback. Workload data persistence and automatic restart after host reboot are outside this adapter.

## Rootless Podman integration

On a supported, standard OppsAi installation, run `sudo bash scripts/enable-project-workloads.sh` from the checkout. It installs the runtime and the pod pause dependency, starts a dedicated rootless Podman API, and connects the protected management agent. For custom agent units, use the steps below.

1. Provision a dedicated regular Linux account, for example `oppsai-deploy`, with a private 0700 home such as `/var/lib/oppsai-deploy`, its own primary group, and subordinate UID/GID ranges. Use systemd 254 or later and cgroup v2 with controllers delegated to its user manager. Install Podman at `/usr/bin/podman` and its rootless networking and storage dependencies, including `catatonit` for pod infrastructure containers. [systemd control group delegation](https://www.freedesktop.org/software/systemd/man/latest/systemd.resource-control.html#DelegateSubgroup=)
2. Run the account's rootless Podman API as a persistent user service on a private Unix socket. For example use `podman system service --time=0 unix:///run/oppsai-deploy-engine/podman.sock` in that user's systemd service and create the 0700 runtime directory owned by that account at boot. Enable lingering for the account. Keep the socket separate from any system Podman or Docker service. The deployment worker checks the socket ownership and Podman's reported rootless status.
3. Add an `oppsai-agent.service` systemd drop-in. Preserve the shipped `ExecStart` options and add `--deploy-user=oppsai-deploy --deploy-socket=/run/oppsai-deploy-engine/podman.sock`. Add `ReadWritePaths=/var/lib/oppsai-deploy` for the worker's local state. With the shipped `ProtectHome=yes`, expose the account's user-manager socket with `BindReadOnlyPaths=/run/user/<UID>/bus:/run/oppsai-agent/build-bus` and add `--deploy-build-bus=/run/oppsai-agent/build-bus`. A per-build, delegated user service bounds CPU, memory, task count and time and lets cancellation stop the build's processes. The agent grants the child the existing shared project group for source reads. Ensure imported folders and their files are readable by that group. Keep the runner's private home and socket inaccessible to the dashboard and terminal identities.
4. Reload systemd and restart the agent. The existing static-hosting setup is independent. The project configuration, environment, operations and log controls appear when the authenticated API detects the running rootless service.

## Caddy integration

Use Caddy with its automatic HTTPS support and a protected Unix admin socket. OppsAi detects and changes only `/config/apps/http/servers/oppsai/routes` through Caddy's API. Reserve that specific route array for OppsAi. Changes require Caddy's ETag/If-Match support, and a route list with external entries is refused. Keep configuration for other sites in separate servers or a separate proxy instance. Use Caddy's persisted config on restart so managed routes survive the restart.

Provision the named HTTPS server in Caddy's JSON configuration. For example:

```json
{
  "admin": {
    "listen": "unix//run/oppsai-caddy/admin.sock",
    "origins": ["localhost"]
  },
  "apps": {
    "http": {
      "servers": {
        "oppsai": { "listen": [":443"], "routes": [] }
      }
    }
  }
}
```

Run Caddy as a separate user. Use a private socket directory and a 0077 service umask. Preserve unrelated Caddy server definitions when provisioning the dedicated server. If the existing configuration already claims the port or managed hostnames, resolve that allocation before enabling the integration. Configure ACME policies and routes using the Caddy operator workflow. [Caddy admin API](https://caddyserver.com/docs/api) · [Automatic HTTPS](https://caddyserver.com/docs/automatic-https)

Add to the agent's existing `ExecStart`:

```text
--proxy-user=caddy
--proxy-socket=/run/oppsai-caddy/admin.sock
--proxy-gateway=127.0.0.1:8090
--proxy-domain-suffix=projects.example.net
```

Add the matching settings to `/etc/oppsai/config.json` with real ingress addresses:

```json
{
  "projectListen": "127.0.0.1:8090",
  "projectDomainSuffix": "projects.example.net",
  "projectIngressAddresses": ["203.0.113.10"]
}
```

Keep the project gateway on loopback. It accepts the project identity set by the managed Caddy routes and serves no dashboard API. Use a dedicated project domain suffix outside the dashboard's site. Publish project DNS records externally, point all A and AAAA records at configured ingress, and make the applicable ACME challenge ports reachable. Keep trusted certificates and any private CA provisioning under normal operating-system trust management. Restart the agent and dashboard after configuration. The Domain tab reports verified only after TLS and the healthy project route are both observed.

## Verification

Use `tests/track-d-smoke.py` on a disposable Linux host with the dashboard, agent, static listener, and rootless engine configured. Run as a user that can write sample fixtures to the workspace. Pass the test administrator password on standard input. The optional domain arguments exercise a disposable Caddy server and its trusted local CA. The expected test static listener is `127.0.0.1:8089` for host `static.oppsai.test`. Set `OPPSAI_TEST_GIT_REPOSITORY` to a small public HTTPS repository to exercise real Git import.

```sh
OPPSAI_DISPOSABLE_TEST=1 python3 tests/track-d-smoke.py USER WORKSPACE [DOMAIN_SUFFIX ROOT_CA]
```
