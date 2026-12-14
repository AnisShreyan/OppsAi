#!/usr/bin/env bash
# Provision a fresh native Linux VM, exercise systemd across a boot, and stop it.
set -euo pipefail

if [[ $# != 2 ]]; then
  printf 'Usage: %s SIGNED_FIXTURE_DIRECTORY LIMA_TEMPLATE_OR_YAML\n' "$0" >&2
  exit 2
fi

fixture=$(cd -- "$1" && pwd)
template=$2
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
if [[ ! -f $fixture/payload/install.sh && ! -f $fixture/install.sh ]]; then
  printf 'The signed fixture must include a rendered installer.\n' >&2
  exit 2
fi

run_dir=$(mktemp -d "${OPPSAI_TEST_TMPDIR:-/tmp}/oppsai-f-XXXXXXXX")
guest=${run_dir##*/}
export LIMA_HOME=$run_dir/lima
mkdir -- "$LIMA_HOME"
printf 'Disposable VM logs and disk: %s\n' "$LIMA_HOME"

cleanup() {
  local status=$?
  if (( status != 0 )); then
    limactl shell --workdir /var/tmp "$guest" sudo journalctl \
      -u oppsai.service -u oppsai-agent.service --no-pager -n 100 || true
  fi
  limactl stop "$guest" || true
}
trap cleanup EXIT

limactl start --yes --timeout=5m --name="$guest" --mount-none --containerd=none "$template"
limactl copy --backend=scp -r "$fixture" "$source_dir/linux-smoke.py" "$guest:/var/tmp/"
for phase in before-reboot after-reboot; do
  limactl shell --workdir /var/tmp "$guest" sudo env OPPSAI_DISPOSABLE_TEST=1 \
    python3 -u linux-smoke.py "${fixture##*/}" --phase "$phase"
  if [[ $phase == before-reboot ]]; then
    limactl stop "$guest"
    limactl start --yes --timeout=5m "$guest"
  fi
done
