#!/usr/bin/env bash
# Enable OppsAi's dedicated rootless Podman worker on a systemd VPS.
set -euo pipefail

if (( EUID != 0 )) || [[ $(ps -p 1 -o comm=) != systemd ]]; then
  printf 'Run this command as root on a systemd host.\n' >&2
  exit 1
fi
systemd_version=$(systemctl --version | awk 'NR == 1 { print $2 }')
if (( systemd_version < 254 )); then
  printf 'The OppsAi build worker requires systemd 254 or newer.\n' >&2
  exit 1
fi

agent=oppsai-agent.service
fragment=$(systemctl show "$agent" -p FragmentPath --value)
dropin=/etc/systemd/system/oppsai-agent.service.d/90-project-workloads.conf
if [[ ! -f $fragment ]]; then
  printf 'Install the OppsAi management agent first.\n' >&2
  exit 1
fi
current=$(systemctl show "$agent" -p ExecStart --value)
if [[ $current == *--deploy-user=* && ! -f $dropin ]]; then
  printf 'The management agent already has a workload worker configured.\n'
  exit 0
fi
# Preserve the installed options. Leave independently customized units to the operator.
if [[ ! -f $dropin && -n $(systemctl show "$agent" -p DropInPaths --value) ]]; then
  printf 'The agent has custom drop-ins. Add the worker to the existing configuration using the Track D guide.\n' >&2
  exit 1
fi
exec_start=$(sed -n 's/^ExecStart=//p' "$fragment")
if [[ $exec_start != '/usr/local/lib/oppsai/current/oppsai-agent '* || $exec_start == *$'\n'* ]]; then
  printf 'Expected the packaged OppsAi agent ExecStart.\n' >&2
  exit 1
fi

podman_already_installed=false
if command -v podman >/dev/null; then
  podman_already_installed=true
fi
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends podman catatonit uidmap slirp4netns fuse-overlayfs dbus-user-session containernetworking-plugins
if [[ $podman_already_installed == false ]]; then
  systemctl disable --now podman.socket podman.service podman-auto-update.timer podman-restart.service
fi

worker=oppsai-deploy
worker_home=/var/lib/oppsai-deploy
if ! id "$worker" >/dev/null 2>&1; then
  useradd --create-home --home-dir "$worker_home" --user-group --shell /usr/sbin/nologin "$worker"
fi
worker_uid=$(id -u "$worker")
worker_gid=$(id -g "$worker")
if [[ $(getent passwd "$worker" | cut -d: -f6) != "$worker_home" || $worker_uid == 0 || $worker_gid == 0 ]]; then
  printf 'Expected a dedicated OppsAi deployment user and private home.\n' >&2
  exit 1
fi
if ! grep -q "^$worker:" /etc/subuid || ! grep -q "^$worker:" /etc/subgid; then
  printf 'The deployment user needs subordinate UID and GID ranges.\n' >&2
  exit 1
fi
install -d -m 0700 -o "$worker" -g "$worker" "$worker_home" "$worker_home/.config" "$worker_home/.config/systemd" "$worker_home/.config/systemd/user"

runtime=/run/oppsai-deploy-engine
printf 'd %s 0700 %s %s -\n' "$runtime" "$worker" "$worker" > /etc/tmpfiles.d/oppsai-deploy-engine.conf
systemd-tmpfiles --create /etc/tmpfiles.d/oppsai-deploy-engine.conf

runuser -u "$worker" -- tee "$worker_home/.config/systemd/user/oppsai-podman.service" >/dev/null <<'UNIT'
[Unit]
Description=Rootless Podman API for OppsAi workloads

[Service]
ExecStart=/usr/bin/podman system service --time=0 unix:///run/oppsai-deploy-engine/podman.sock
Restart=on-failure
RestartSec=2s
UMask=0077

[Install]
WantedBy=default.target
UNIT

loginctl enable-linger "$worker"
systemctl start "user@$worker_uid.service"
as_worker=(runuser -u "$worker" -- env "XDG_RUNTIME_DIR=/run/user/$worker_uid" "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$worker_uid/bus")
"${as_worker[@]}" systemctl --user daemon-reload
"${as_worker[@]}" systemctl --user enable --now oppsai-podman.service

cat > /etc/systemd/system/oppsai-deploy-ready.service <<UNIT
[Unit]
Description=Wait for OppsAi's rootless deployment sockets
Wants=user@$worker_uid.service
After=systemd-tmpfiles-setup.service user@$worker_uid.service

[Service]
Type=oneshot
ExecStart=/usr/bin/bash -ec 'for ((i=0; i<30; i++)); do if test -S /run/user/$worker_uid/bus && test -S $runtime/podman.sock; then exit 0; fi; sleep 1; done; exit 1'
TimeoutStartSec=35
UNIT

install -d -m 0755 "$(dirname "$dropin")"
cat > "$dropin" <<UNIT
[Unit]
Wants=oppsai-deploy-ready.service
After=oppsai-deploy-ready.service

[Service]
ExecStart=
ExecStart=$exec_start --deploy-user=$worker --deploy-socket=$runtime/podman.sock --deploy-build-bus=/run/oppsai-agent/build-bus
ReadWritePaths=$worker_home
BindReadOnlyPaths=/run/user/$worker_uid/bus:/run/oppsai-agent/build-bus
UNIT

systemctl daemon-reload
systemctl start oppsai-deploy-ready.service
test "$(cd / && "${as_worker[@]}" /usr/bin/podman --remote --url "unix://$runtime/podman.sock" info --format '{{.Host.Security.Rootless}}')" = true
systemctl restart "$agent"
systemctl is-active "$agent"
