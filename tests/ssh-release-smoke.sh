#!/usr/bin/env bash
# Exercise a fresh systemd host over SSH, including a real guest reboot.
set -euo pipefail

if [[ $# != 4 || $1 != --disposable ]]; then
  printf 'Usage: %s --disposable SSH_HOST FIXTURE_DIRECTORY amd64|arm64\n' "$0" >&2
  printf 'This test installs OppsAi and reboots the selected host.\n' >&2
  exit 2
fi

host=$2
fixture=$(cd -- "$3" && pwd)
arch=$4
case $arch in
  amd64) machine=x86_64 ;;
  arm64) machine=aarch64 ;;
  *) printf 'Unsupported fixture architecture: %s\n' "$arch" >&2; exit 2 ;;
esac
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
installer=$fixture/payload/install.sh

connect() {
  ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=5 \
    -o ControlPath=none -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -- "$host" "$@"
}

files=(payload/install.sh)
verify_fixture() {
  local version=$1 directory=$2
  OPPSAI_RELEASE_DIR="$fixture/$directory" bash "$installer" --verify-only "$version" "linux_$arch"
  files+=("${directory}checksums.txt" "${directory}checksums.txt.sig" \
    "${directory}oppsai_${version#v}_linux_$arch.tar.gz")
}
unset OPPSAI_RELEASE_PUBLIC_KEY
verify_fixture v0.1.0-alpha ''
verify_fixture v0.1.0-alpha.1 upgrade/
verify_fixture v0.1.0-alpha.2 broken/

connect bash -s -- "$machine" <<'PREFLIGHT'
set -eu
platform=$(uname -sm)
if [ "$platform" != "Linux $1" ] || [ "$(cat /proc/1/comm)" != systemd ] || systemd-detect-virt --container --quiet; then
  printf 'Expected a Linux %s host with systemd as PID 1. Found %s.\n' "$1" "$platform" >&2
  exit 1
fi
for tool in python3 curl openssl tar systemd-run; do command -v "$tool" >/dev/null; done
sudo -n true
if sudo -n test -e /usr/local/lib/oppsai || sudo -n test -L /usr/local/lib/oppsai || sudo -n test -e /var/lib/oppsai-smoke; then
  printf 'The disposable host already has OppsAi or prior smoke-test state.\n' >&2
  exit 1
fi
printf 'Target platform: %s, systemd PID 1\n' "$platform"
PREFLIGHT

boot_before=$(connect cat /proc/sys/kernel/random/boot_id)
[[ $boot_before =~ ^[0-9a-f-]{36}$ ]]
stage=$(connect mktemp -d /var/tmp/oppsai-release-smoke.XXXXXXXX)
[[ $stage =~ ^/var/tmp/oppsai-release-smoke\.[[:alnum:]]{8}$ ]]
printf 'Staging fixture on %s at %s\n' "$host" "$stage"

cleanup() {
  local status=$?
  if (( status == 0 )); then
    connect "rm -rf -- '$stage'"
  else
    printf 'Test failed. Inspect files at %s on %s.\n' "$stage" "$host" >&2
    connect sudo -n journalctl -u oppsai.service -u oppsai-agent.service --no-pager -n 100 || true
  fi
}
trap cleanup EXIT

connect "mkdir '$stage/fixture'"
COPYFILE_DISABLE=1 tar --no-xattrs -cf - -C "$fixture" "${files[@]}" | connect "tar -xf - -C '$stage/fixture'"
connect "cat > '$stage/linux-smoke.py'" < "$source_dir/linux-smoke.py"

smoke() {
  connect "sudo -n env OPPSAI_DISPOSABLE_TEST=1 python3 -u '$stage/linux-smoke.py' '$stage/fixture' --phase $1"
}
smoke before-reboot
printf 'Initial boot ID: %s\n' "$boot_before"
connect sudo -n systemd-run --on-active=2s --unit=oppsai-smoke-reboot /usr/bin/systemctl reboot

for attempt in {1..60}; do
  if boot_after=$(connect cat /proc/sys/kernel/random/boot_id 2>/dev/null) &&
    [[ $boot_after =~ ^[0-9a-f-]{36}$ && $boot_after != "$boot_before" ]]; then
    printf 'Rebooted boot ID: %s\n' "$boot_after"
    smoke after-reboot
    exit 0
  fi
  sleep 2
done
printf 'SSH did not report a new boot ID for %s.\n' "$host" >&2
exit 1
