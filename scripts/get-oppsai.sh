#!/usr/bin/env bash
# Keep all work inside main so a truncated download cannot start setup.
set -euo pipefail

valid_domain() {
  local label='[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'
  [[ ${#1} -le 253 && $1 =~ ^($label\.)+[a-z]{2,63}$ ]]
}

nginx_site() {
  cat <<SITE
server {
    listen 80;
    listen [::]:80;
    server_name $1;
    return 301 https://$1\$request_uri;
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name $1;
    if (\$host != $1) { return 421; }
    ssl_certificate /etc/letsencrypt/live/$1/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/$1/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    location / {
        proxy_pass http://127.0.0.1:8088;
        proxy_http_version 1.1;
        proxy_set_header Host $1;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For \$remote_addr;
        proxy_set_header Upgrade \$http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 3600s;
    }
}
SITE
}

configure_nginx() {
  set -euo pipefail
  cd /
  local domain=$1 config=/etc/oppsai/config.json site=/etc/nginx/conf.d/oppsai.conf
  valid_domain "$domain" || exit 1
  [[ -f $config && ! -L $config && ! -e $site && ! -L $site ]] ||
    { echo "Missing dashboard config or existing $site. No changes made." >&2; exit 1; }
  apt-get update
  apt-get install -y nginx python3-certbot-nginx
  umask 077
  backup=$(mktemp -d /etc/oppsai/.proxy.XXXXXXXX)
  trap 'rm -rf -- "$backup"' EXIT
  cp -p "$config" "$backup/original"
  cp -p "$config" "$backup/new"
  python3 - "$backup/new" "$domain" <<'PY'
import json, sys
path, domain = sys.argv[1:]
with open(path) as f:
    config = json.load(f)
if config.get("listen") != "127.0.0.1:8088" or config.get("origin") != "http://127.0.0.1:8088":
    sys.exit("Existing custom dashboard settings detected. Configure the proxy manually.")
config["origin"] = "https://" + domain
with open(path, "w") as f:
    json.dump(config, f, indent=2)
    f.write("\n")
PY
  nginx -T > "$backup/nginx"
  if grep -Fiq -- "$domain" "$backup/nginx"; then
    echo 'Domain already appears in Nginx configuration. Review it manually.' >&2
    exit 1
  fi
  systemctl enable --now nginx
  certbot certonly --nginx --cert-name "$domain" -d "$domain" --keep-until-expiring \
    --deploy-hook 'systemctl reload nginx'
  nginx_site "$domain" > "$backup/site"
  # Activate only after obtaining the certificate. Restore loopback on failure.
  rollback() {
    trap - EXIT
    echo "HTTPS setup failed. Restoring loopback. Backup: $backup/original" >&2
    rm -f "$site"
    cp -p "$backup/original" "$config"
    systemctl restart oppsai
    nginx -t && systemctl reload nginx
  }
  ln "$backup/site" "$site"
  trap rollback EXIT
  nginx -t
  mv "$backup/new" "$config"
  systemctl restart oppsai
  systemctl reload nginx
  for attempt in {1..10}; do
    if curl --disable -fsS --noproxy '*' --max-time 5 \
      --resolve "$domain:443:127.0.0.1" "https://$domain/healthz" | grep -q '"ok"'; then
      break
    fi
    (( attempt < 10 )) || exit 1
    sleep 1
  done
  trap - EXIT
  rm -rf -- "$backup"
  echo "Open https://$domain/ and sign in with your dashboard account."
}

detect_project_domain() {
  python3 - "$1" <<'PYDOMAIN'
import ipaddress, json, sys
from urllib.parse import urlsplit
with open(sys.argv[1]) as file:
    config = json.load(file)
dashboard = urlsplit(config.get("origin", ""))
existing = urlsplit(config.get("staticOrigin", ""))
def public_https(origin):
    if origin.scheme != "https" or not origin.hostname or origin.port not in (None, 443):
        return False
    try:
        ipaddress.ip_address(origin.hostname)
        return False
    except ValueError:
        return "." in origin.hostname
if not public_https(dashboard):
    sys.exit("Configure a dashboard HTTPS hostname first or specify --project-hosting HOSTNAME.")
if public_https(existing) and existing.hostname != dashboard.hostname:
    print(existing.hostname)
else:
    print("projects." + dashboard.hostname)
PYDOMAIN
}

configure_project_hosting() {
  set -euo pipefail
  cd /
  local domain=${1:-} config=/etc/oppsai/config.json
  local site=/etc/nginx/conf.d/oppsai-projects.conf backup listener
  [[ -f $config && ! -L $config && ! -L $site ]] || return 1
  if [[ -z $domain ]]; then domain=$(detect_project_domain "$config"); fi
  echo "Projects hostname: $domain"
  valid_domain "$domain" || { echo 'Enter a valid projects hostname.' >&2; return 1; }
  if ! getent ahosts "$domain" >/dev/null; then
    echo "Add a DNS A/AAAA record for $domain pointing to this VPS, or a CNAME to the dashboard hostname. Then rerun --project-hosting." >&2
    return 1
  fi
  umask 077
  backup=$(mktemp -d /var/backups/oppsai-projects.XXXXXXXX)
  cp -p "$config" "$backup/original"
  cp -p "$config" "$backup/new"
  listener=$(python3 - "$backup/new" "$domain" <<'PYCONFIG'
import ipaddress, json, sys
from urllib.parse import urlsplit
path, domain = sys.argv[1:]
with open(path) as file:
    config = json.load(file)
if urlsplit(config.get("origin", "")).hostname == domain:
    sys.exit("Use a different hostname from the dashboard.")
listener = config.get("staticListen") or "127.0.0.1:8090"
def loopback_endpoint(value):
    try:
        host, port = value.rsplit(":", 1)
        if host.startswith("[") and host.endswith("]"):
            host = host[1:-1]
        address = ipaddress.ip_address(host)
        if not address.is_loopback or not port.isascii() or not port.isdigit() or not 1 <= int(port) <= 65535:
            raise ValueError
        return address, int(port)
    except (ValueError, AttributeError):
        sys.exit("Project listener must use an explicit loopback IP and port.")

address, port = loopback_endpoint(listener)
for other in (config.get("listen"), config.get("projectListen")):
    if other and loopback_endpoint(other)[1] == port:
        sys.exit("Project listener conflicts with another OppsAi listener.")
# Use the validated canonical address in the generated Nginx upstream.
upstream = f"[{address}]:{port}" if address.version == 6 else f"{address}:{port}"
origin = config.get("staticOrigin", "")
if origin and origin != "https://" + domain:
    previous = urlsplit(origin)
    if previous.hostname not in ("localhost", "127.0.0.1", "::1"):
        sys.exit("Existing custom project hostname requires manual configuration.")
config["staticListen"] = listener
config["staticOrigin"] = "https://" + domain
config["sharedProjectOrigin"] = False
with open(path, "w") as file:
    json.dump(config, file, indent=2)
    file.write("\n")
print(upstream)
PYCONFIG
  )
  apt-get update
  apt-get install -y nginx python3-certbot-nginx
  nginx_site "$domain" | sed "s|proxy_pass http://127.0.0.1:8088;|proxy_pass http://$listener;|" > "$backup/site"
  if [[ -e $site ]]; then
    cmp -s "$site" "$backup/site" || { echo "Existing $site differs. Review manually." >&2; return 1; }
    cp -p "$site" "$backup/previous-site"
  else
    nginx -T > "$backup/nginx"
    if grep -Fiq -- "$domain" "$backup/nginx"; then
      echo 'Projects hostname appears in an existing Nginx configuration.' >&2
      return 1
    fi
  fi
  systemctl enable --now nginx
  certbot certonly --nginx --cert-name "$domain" -d "$domain" --keep-until-expiring \
    --deploy-hook 'systemctl reload nginx'
  rollback_projects() {
    trap - EXIT
    echo "Project hosting setup failed. Restoring configuration from $backup." >&2
    if [[ -f $backup/previous-site ]]; then
      cp -p "$backup/previous-site" "$site"
    else
      rm -f -- "$site"
    fi
    cp -p "$backup/original" "$config"
    systemctl restart oppsai
    nginx -t && systemctl reload nginx
  }
  trap rollback_projects EXIT
  install -m 0644 "$backup/site" "$site"
  nginx -t
  mv "$backup/new" "$config"
  systemctl restart oppsai.service
  systemctl reload nginx
  for attempt in {1..10}; do
    # The project listener intentionally returns 404 at its root.
    local status
    status=$(curl --disable -sS --noproxy '*' --max-time 3 --resolve "$domain:443:127.0.0.1" -o /dev/null -w '%{http_code}' "https://$domain/" || true)
    if [[ $status == 404 ]] && runuser -u oppsai -- /usr/local/bin/oppsai doctor --config "$config"; then
      trap - EXIT
      echo "Project links use https://$domain/p/PROJECT_ID/. Configuration backup: $backup"
      return
    fi
    sleep 1
  done
  exit 1
}

configure_bubblewrap() {
  local profile=/etc/apparmor.d/bwrap-userns-restrict
  local packaged=/usr/share/apparmor/extra-profiles/bwrap-userns-restrict
  local restricted=/proc/sys/kernel/apparmor_restrict_unprivileged_userns
  apt-get update
  apt-get install -y bubblewrap
  if [[ -r $restricted && $(cat "$restricted") == 1 ]]; then
    apt-get install -y apparmor-utils
    if [[ ! -f $profile ]]; then
      apt-get install -y apparmor-profiles
      if [[ ! -f $profile ]]; then
        [[ -f $packaged && ! -L $profile ]] || {
          echo 'The distribution Bubblewrap AppArmor profile is unavailable.' >&2
          return 1
        }
        install -m 0644 "$packaged" "$profile"
      fi
    fi
    apparmor_parser -r "$profile"
  fi
  if [[ -x /usr/local/bin/bwrap && ! /usr/local/bin/bwrap -ef /usr/bin/bwrap ]]; then
    echo 'A different Bubblewrap at /usr/local/bin/bwrap takes precedence. Review that binary before retrying.' >&2
    return 1
  fi
  runuser -u oppsai -- /usr/bin/bwrap --unshare-user --unshare-net \
    --ro-bind / / /usr/bin/true
}

apply_release_update() {
  set -euo pipefail
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin
  local updater digest
  updater=$(curl --disable -fsSL --proto '=https' --proto-redir '=https' \
    https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.15/update-alpha.sh)
  # Check the downloaded file before evaluating it. Command substitution strips
  # trailing newlines, so restore the release script's final newline here.
  digest=398941fe93d4cbdf57554a580fa9f481d8853aa4d820272c4442213317d16492
  printf '%s\n' "$updater" | sha256sum | awk -v expected="$digest" '$1 == expected { ok=1 } END { exit !ok }'
  bash -c "$updater" oppsai
}

configure_shared_hosting() (
  set -euo pipefail
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin
  umask 077
  local helper
  helper=$(mktemp)
  trap 'rm -f -- "$helper"' EXIT
  curl --disable -fsSL --proto '=https' --proto-redir '=https' --retry 2 \
    https://raw.githubusercontent.com/AnisShreyan/OppsAi/94c50bb998bb19b64ab463aa876de10cecd893f9/scripts/enable-shared-project-hosting.sh \
    -o "$helper"
  printf '%s  %s\n' '73ef6489d1b31f9690f3047af2500deb0f406fed4eae71db76e71a00f239003d' "$helper" | sha256sum -c -
  bash "$helper"
)

update_dashboard() {
  local config=/etc/oppsai/config.json
  apply_release_update
  if [[ -f $config ]] && { [[ -x /usr/local/bin/codex || -x /usr/bin/codex ]] ||
      python3 -c 'import json,sys; sys.exit(not json.load(open(sys.argv[1])).get("codexBinary"))' "$config"; }; then
    configure_bubblewrap
    systemctl restart oppsai.service
    for attempt in {1..15}; do
      if runuser -u oppsai -- /usr/local/bin/oppsai doctor --config "$config"; then return; fi
      sleep 1
    done
    return 1
  fi
}

install_codex() {
  set -euo pipefail
  cd /
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin
  unset TAR_OPTIONS
  local config=/etc/oppsai/config.json binary digest name
  [[ -f $config ]] && id oppsai >/dev/null || { echo 'Install OppsAi first.' >&2; exit 1; }
  apt-get update
  apt-get install -y python3
  configure_bubblewrap
  binary=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("codexBinary") or "")' "$config")
  if [[ -z $binary ]]; then
    binary=/usr/local/bin/codex
    if [[ ! -e $binary && ! -L $binary && -x /usr/bin/codex ]]; then binary=/usr/bin/codex; fi
  fi
  if [[ $binary == /usr/local/bin/codex && ! -e $binary && ! -L $binary ]]; then
    case $(uname -m) in
      x86_64) name=codex-x86_64-unknown-linux-musl
        digest=a2342a8f7f68f088be30620ccfe9cb84162c93a6b56177855961cda3ed6be392 ;;
      aarch64|arm64) name=codex-aarch64-unknown-linux-musl
        digest=0b99526c185a4425fe96a2214fb7b6a6a7f7c1471883b7afbebe97e15e83e79e ;;
      *) exit 1 ;;
    esac
    umask 077
    tmp=$(mktemp -d /var/tmp/oppsai-codex.XXXXXXXX)
    trap 'rm -rf -- "$tmp"' EXIT
    curl --disable -fSL --progress-bar --proto '=https' --proto-redir '=https' \
      --connect-timeout 15 --retry 2 -o "$tmp/cli.tar.gz" \
      "https://github.com/openai/codex/releases/download/rust-v0.172.0/$name.tar.gz"
    printf '%s  %s\n' "$digest" "$tmp/cli.tar.gz" | sha256sum -c -
    tar -xOzf "$tmp/cli.tar.gz" "$name" > "$tmp/codex"
    install -o root -g root -m 0755 "$tmp/codex" "$binary"
  fi
  case "$binary" in
    /home/*|/root/*|/run/user/*) echo 'ProtectHome hides this executable. Use a system-wide codexBinary path.' >&2; exit 1 ;;
  esac
  if [[ $binary != /* ]] || ! runuser -u oppsai -- "$binary" app-server --help >/dev/null; then
    echo "Cannot start $binary as oppsai. Check codexBinary in $config and executable permissions." >&2
    exit 1
  fi
  systemctl restart oppsai.service
  for attempt in {1..15}; do
    if runuser -u oppsai -- /usr/local/bin/oppsai doctor --config "$config"; then
      echo "Codex App Server command available at $binary. Refresh the dashboard and reconnect."
      return
    fi
    sleep 1
  done
  echo 'Dashboard health check failed. Inspect journalctl -u oppsai.service.' >&2
  exit 1
}

# Archive the existing managed installation before initializing a clean one.
archive_installation() {
  set -euo pipefail
  cd /
  local base=/usr/local/lib/oppsai backup item worker=oppsai-deploy worker_uid
  [[ -f $base/.managed && ! -L $base && $(cat "$base/.managed") == oppsai-managed-v1 ]] ||
    { echo 'Expected a managed OppsAi installation.' >&2; return 1; }
  [[ ! -e $base/.update-pending ]] ||
    { echo 'Resolve the pending database recovery before resetting.' >&2; return 1; }

  umask 077
  backup=$(mktemp -d /var/backups/oppsai-clean.XXXXXXXX)
  echo "Archiving existing OppsAi installation in $backup."
  systemctl stop oppsai.service oppsai-agent.service
  if id "$worker" >/dev/null 2>&1 && [[ -S /run/oppsai-deploy-engine/podman.sock ]]; then
    worker_uid=$(id -u "$worker")
    [[ $(getent passwd "$worker" | cut -d: -f6) == /var/lib/oppsai-deploy && $worker_uid != 0 ]] ||
      { echo 'Unexpected deployment account.' >&2; return 1; }
    runuser -u "$worker" -- env "XDG_RUNTIME_DIR=/run/user/$worker_uid" \
      podman --remote --url unix:///run/oppsai-deploy-engine/podman.sock stop --all
    runuser -u "$worker" -- env "XDG_RUNTIME_DIR=/run/user/$worker_uid" \
      "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$worker_uid/bus" \
      systemctl --user disable --now oppsai-podman.service
  fi

  systemctl disable oppsai.service oppsai-agent.service
  if [[ -f /etc/systemd/system/oppsai-deploy-ready.service ]]; then
    systemctl stop oppsai-deploy-ready.service
  fi
  # Keep the management marker and dedicated service accounts so the installer
  # recognizes the VPS and recreates its private default paths.
  for item in /etc/oppsai /var/lib/oppsai /var/lib/oppsai-shell /srv/oppsai \
      "$base/releases" "$base/current" /usr/local/bin/oppsai \
      /etc/systemd/system/oppsai.service /etc/systemd/system/oppsai-agent.service \
      /etc/systemd/system/oppsai.service.d /etc/systemd/system/oppsai-agent.service.d \
      /etc/systemd/system/oppsai-deploy-ready.service \
      /etc/nginx/conf.d/oppsai.conf /etc/nginx/conf.d/oppsai-projects.conf; do
    if [[ -e $item || -L $item ]]; then
      install -d -m 0700 "$backup$(dirname "$item")"
      mv -- "$item" "$backup$item"
    fi
  done
  systemctl daemon-reload
  if command -v nginx >/dev/null && systemctl is-active --quiet nginx; then
    nginx -t
    systemctl reload nginx
  fi
  echo "Previous settings, database, project files, Nginx sites and binaries are archived in $backup."
}

download_workload_setup() {
  local output=$1
  local url=https://raw.githubusercontent.com/AnisShreyan/OppsAi/585f8163d49b43857df02983f2ff2d676bcc38f2/scripts/enable-project-workloads.sh
  local digest=3bded2ee446b4de73ea6f61acd0d064ba93c0484e90dd32521642b88a36459aa
  curl --disable -fsSL --proto '=https' --proto-redir '=https' \
    --connect-timeout 15 --retry 2 -o "$output" "$url"
  printf '%s  %s\n' "$digest" "$output" | sha256sum -c -
  bash -n "$output"
}

install_workload_setup() (
  local script=$1 attempt
  cd /
  echo 'Installing Podman, rootless networking/storage and project build dependencies...'
  "${elevate[@]}" bash "$script"
  "${elevate[@]}" env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends git python3
  for attempt in {1..15}; do
    if "${elevate[@]}" runuser -u oppsai -- /usr/local/bin/oppsai doctor; then break; fi
    [[ $attempt -lt 15 ]] || exit 1
    sleep 1
  done
  # Use the same protected, read-only capability request as the dashboard.
  "${elevate[@]}" runuser -u oppsai -- python3 - <<'PYWORKLOAD'
import json, socket, struct
with open("/etc/oppsai/config.json") as config_file:
    config = json.load(config_file)
request = json.dumps({"op": "workload", "workload": {"action": "capabilities"}}).encode()
with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as agent:
    agent.settimeout(10)
    agent.connect(config.get("agentSocket") or "/run/oppsai-agent/agent.sock")
    agent.sendall(struct.pack(">I", len(request)) + request)
    with agent.makefile("rb") as response:
        header = response.read(4)
        if len(header) != 4:
            raise SystemExit("Deployment capability check returned no response.")
        size, = struct.unpack(">I", header)
        if not 0 < size <= 2 * 1024 * 1024:
            raise SystemExit("Invalid deployment capability response.")
        reply = json.loads(response.read(size))
workload = reply.get("workload")
if reply.get("error") or not isinstance(workload, dict) or workload.get("failure") or "result" not in workload:
    raise SystemExit("The management agent could not verify the rootless deployment engine. Inspect oppsai-agent logs.")
PYWORKLOAD
  echo 'Rootless Podman deployment engine is ready.'
)

main() {
  local archive=oppsai_0.1.0-alpha.15_linux_test.tar.gz
  local digest=86f78b11c071405a812a1679593345579a8b297bb97a6dd3249b0d0721325046
  local url=https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha.15
  local arch tool
  local -a elevate=()
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin
  unset TAR_OPTIONS
  umask 077
  case "${1:-}" in
    ''|--verify-only|--codex-only|--update|--project-hosting|--clean-install|--workloads-only) ;;
    *) echo 'Usage: bash get-oppsai.sh [--verify-only|--codex-only|--update|--project-hosting [HOSTNAME]|--clean-install|--workloads-only]' >&2; exit 2 ;;
  esac
  echo 'OppsAi v0.1.0-alpha.15 | Disposable test VPS only'
  [[ $(uname -s) == Linux && -r /etc/os-release ]] || { echo 'Use Ubuntu 24.04 or Debian 13.' >&2; exit 1; }
  . /etc/os-release
  case "$ID:${VERSION_ID:-}" in
    ubuntu:24.04|debian:13) ;;
    *) echo 'Use Ubuntu 24.04 or Debian 13.' >&2; exit 1 ;;
  esac
  case $(uname -m) in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo 'An AMD64 or ARM64 CPU is required.' >&2; exit 1 ;;
  esac
  if [[ ${1:-} != --verify-only ]]; then
    [[ -d /run/systemd/system ]] || { echo 'Boot the VPS with systemd first.' >&2; exit 1; }
    [[ -t 0 ]] || { echo 'Reconnect using ssh -t for interactive setup.' >&2; exit 1; }
    if (( EUID != 0 )); then elevate=(sudo); fi
  fi
  for tool in curl openssl sha256sum tar gzip awk grep mktemp "${elevate[@]}"; do
    command -v "$tool" >/dev/null || { echo "Missing $tool. Follow Prepare the Linux host in the README." >&2; exit 1; }
  done
  local codex_setup answer
  if [[ ${1:-} == --project-hosting ]]; then
    [[ $# -le 2 ]] || { echo 'Usage: --project-hosting [HOSTNAME]' >&2; return 1; }
    if [[ $# == 1 ]]; then
      "${elevate[@]}" bash -c "$(declare -f configure_shared_hosting); configure_shared_hosting"
      return
    fi
    "${elevate[@]}" bash -c "$(declare -f valid_domain nginx_site detect_project_domain configure_project_hosting); configure_project_hosting \"\$1\"" oppsai "${2:-}"
    return
  fi
  if [[ ${1:-} == --update ]]; then
    "${elevate[@]}" bash -c "$(declare -f configure_bubblewrap apply_release_update update_dashboard); update_dashboard"
    return
  fi
  codex_setup="$(declare -f configure_bubblewrap install_codex); install_codex"
  if [[ ${1:-} == --codex-only ]]; then
    "${elevate[@]}" bash -c "$codex_setup"
    return
  fi
  work=$(mktemp -d /tmp/oppsai.XXXXXXXXXX)
  trap 'rm -rf -- "$work"' EXIT
  cd "$work"
  # Fetch and verify the runtime bootstrap before touching an existing install.
  if [[ ${1:-} != --verify-only ]]; then
    download_workload_setup "$work/enable-project-workloads.sh"
  fi
  if [[ ${1:-} == --workloads-only ]]; then
    install_workload_setup "$work/enable-project-workloads.sh"
    return
  fi
  echo "[1/3] Downloading the GitHub release for Linux $arch (35 MiB)..."
  curl --disable -fSL --progress-bar --proto '=https' --proto-redir '=https' \
    --connect-timeout 15 --retry 2 -o "$archive" "$url/$archive"
  echo '[2/3] Checking the pinned SHA-256, installer and signed package...'
  printf '%s  %s\n' "$digest" "$archive" | sha256sum -c -
  tar -xzf "$archive" --strip-components=1
  openssl dgst -sha256 -verify test.pub -signature install.sh.sig install.sh
  OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh --verify-only v0.1.0-alpha.15 "linux_$arch"
  if [[ ${1:-} == --verify-only ]]; then echo 'Verification complete. Nothing installed.'; return; fi
  if [[ ${1:-} == --clean-install ]]; then
    "${elevate[@]}" bash -c "$(declare -f archive_installation); archive_installation"
  fi
  echo '[3/3] Installing dashboard and agent. Enter your sudo password if prompted.'
  echo 'Choose a dashboard username and a password of at least 12 bytes. Password input is hidden.'
  local domain
  "${elevate[@]}" env OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh
  install_workload_setup "$work/enable-project-workloads.sh"
  read -rp 'Install Codex CLI and bubblewrap for the optional assistant? [y/N] ' answer
  if [[ ${answer,,} == y || ${answer,,} == yes ]]; then
    "${elevate[@]}" bash -c "$codex_setup" || echo 'Codex setup failed. Retry with --codex-only.' >&2
  fi
  echo 'Nginx HTTPS setup requires a DNS name pointing to this VPS and public ports 80 and 443.'
  echo 'This installs Nginx and Certbot and requests a public certificate from Let’s Encrypt.'
  while true; do
    read -rp 'Dashboard domain (example: panel.example.com, Enter for SSH only): ' domain
    domain=${domain,,}
    [[ -z $domain ]] && break
    if valid_domain "$domain"; then
      "${elevate[@]}" bash -c "$(declare -f valid_domain nginx_site configure_nginx); configure_nginx \"\$1\"" oppsai "$domain"
      echo 'Publishing projects through the existing dashboard HTTPS hostname.'
      "${elevate[@]}" bash -c "$(declare -f configure_shared_hosting); configure_shared_hosting"
      return
    fi
    echo 'Enter a DNS hostname without a scheme, port or path.'
  done
  echo 'On your workstation, replace USER@VPS with your SSH login and leave this tunnel open:'
  echo 'ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8088:127.0.0.1:8088 USER@VPS'
  echo 'Open http://127.0.0.1:8088 and sign in with your dashboard account.'
}

main "$@"
