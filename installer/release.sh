#!/usr/bin/env bash
# Shared by the privileged release lifecycle entry points.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
export LC_ALL=C
umask 077

readonly unit=opps-ai.service
readonly account=opps-ai
readonly executable=/usr/local/bin/opps
readonly unit_path=/etc/systemd/system/$unit
readonly state=/var/lib/opps-ai
readonly management=/var/lib/opps-ai-release
readonly trust=$management/release-public.pem
readonly managed_unit=$management/$unit
readonly installing=$management/installing
readonly installed=$management/installed
readonly pending=$management/pending
readonly previous=$management/previous
readonly runtime=/run/opps-ai-release

stage=''
recover_on_exit=''

fail() {
  printf 'Opps AI: %s\n' "$*" >&2
  exit 1
}

exists() {
  [[ -e "$1" || -L "$1" ]]
}

preflight() {
  [[ $EUID == 0 && $(uname -s) == Linux ]] || fail 'Run as root on supported Linux.'
  [[ $(cat /proc/1/comm) == systemd ]] || fail 'A running systemd system manager is required.'
  local dependency
  for dependency in systemctl openssl sha256sum curl ss flock dpkg install mountpoint; do
    command -v "$dependency" >/dev/null || fail "Required command missing: $dependency"
  done
  local ID VERSION_ID
  # This is distribution metadata from the local operating system.
  source /etc/os-release
  case "$ID" in
    ubuntu) dpkg --compare-versions "$VERSION_ID" ge 22.04 || fail 'Ubuntu 22.04 or later is required.' ;;
    debian) dpkg --compare-versions "$VERSION_ID" ge 12 || fail 'Debian 12 or later is required.' ;;
    *) fail 'This installer supports Ubuntu and Debian.' ;;
  esac
  case "$(uname -m):$(dpkg --print-architecture)" in
    x86_64:amd64) artifact=opps-linux-amd64 ;;
    aarch64:arm64) artifact=opps-linux-arm64 ;;
    *) fail 'This installer supports AMD64 and ARM64.' ;;
  esac
  install -d -m 0700 "$runtime"
  exec {release_lock}>"$runtime/lock"
  flock -n "$release_lock" || fail 'Another Opps AI release operation is in progress.'
}

stage_bundle() {
  local bundle=$1 key=$2 name
  stage=$(mktemp -d /var/tmp/opps-ai-release.XXXXXX)
  [[ -f $key ]] || fail 'Supply a trusted PEM public key.'
  cp -- "$key" "$stage/public.pem"
  for name in SHA256SUMS SHA256SUMS.sig "$artifact" "$unit"; do
    [[ -f "$bundle/$name" && ! -L "$bundle/$name" ]] || fail "Missing regular bundle file: $name"
    cp -- "$bundle/$name" "$stage/$name"
  done
  openssl dgst -sha256 -verify "$stage/public.pem" -signature "$stage/SHA256SUMS.sig" "$stage/SHA256SUMS" >/dev/null ||
    fail 'Release manifest signature verification failed.'
  for name in "$artifact" "$unit"; do
    # Generate check input ourselves so the manifest cannot select other paths.
    awk -v name="$name" '
      NF == 2 && $2 == name && length($1) == 64 && $1 ~ /^[0-9a-f]+$/ {
        print $1 "  " name
        matches++
      }
      END { if (matches != 1) exit 1 }
    ' "$stage/SHA256SUMS" >> "$stage/selected" || fail "Expected exactly one SHA-256 digest for $name."
  done
  (cd "$stage" && sha256sum --check --strict --status selected) || fail 'Release bundle checksum verification failed.'
}

replace_file() {
  local source=$1 target=$2 mode=$3 temporary
  temporary=$(mktemp "$(dirname -- "$target")/.opps-release.XXXXXX") || return 1
  if install -o root -g root -m "$mode" -- "$source" "$temporary" &&
    sync -f "$temporary" && mv -fT -- "$temporary" "$target"; then
    sync -f "$(dirname -- "$target")"
  else
    rm -f -- "$temporary"
    return 1
  fi
}

wait_ready() {
  local attempt pid listeners
  for ((attempt=0; attempt<20; attempt++)); do
    pid=$(systemctl show -p MainPID --value "$unit") || return 1
    listeners=$(ss -H -ltnp 'sport = :8080') || return 1
    if [[ $pid =~ ^[1-9][0-9]*$ ]] && systemctl is-active --quiet "$unit" &&
      awk -v pid="$pid" '$4 == "127.0.0.1:8080" && index($0, "pid=" pid ",") { found=1 } END { exit !found }' <<< "$listeners" &&
      [[ $(curl --noproxy '*' --max-time 1 --fail --silent http://127.0.0.1:8080/api/v1/ready) == '{"status":"ready"}' ]]; then
      return 0
    fi
    sleep 0.5
  done
  return 1
}

start_release() {
  # A deliberate start of a verified release gets a fresh systemd retry budget.
  systemctl reset-failed "$unit" && systemctl start "$unit" && wait_ready
}

require_managed_unit() {
  [[ -f $trust && ! -L $unit_path ]] && cmp -s -- "$managed_unit" "$unit_path" ||
    fail 'The installed systemd unit does not match the managed release.'
  [[ $(systemctl show -p FragmentPath --value "$unit") == "$unit_path" &&
    -z $(systemctl show -p DropInPaths --value "$unit") ]] || fail 'Use the managed unit without systemd overrides.'
}

remove_installation() {
  if exists "$unit_path"; then
    [[ ! -L $unit_path ]] && cmp -s -- "$managed_unit" "$unit_path" || return 1
    systemctl disable --now "$unit" || return 1
  fi
  rm -f -- "$unit_path" "$executable" || return 1
  systemctl daemon-reload || return 1
  rm -f -- "$installing" "$installed" || return 1
  sync -f "$management"
}

restore_pending() {
  local restore
  if [[ -f $pending/snapshot-complete ]]; then
    systemctl stop "$unit" || return 1
    restore=$(mktemp -d "$pending/restore.XXXXXX") || return 1
    cp -aT -- "$pending/state" "$restore/state" || return 1
    if exists "$state"; then
      [[ -d $state && ! -L $state ]] && ! mountpoint -q "$state" || return 1
      mv -T -- "$state" "$restore/displaced" || return 1
    fi
    mv -T -- "$restore/state" "$state" || return 1
    sync -f "$state" || return 1
    replace_file "$pending/opps" "$executable" 0755 || return 1
  fi
  start_release || return 1
  # Rename out of the recovery path before deleting, so another interruption
  # cannot leave a partially deleted snapshot marked as recoverable.
  restore=$(mktemp -d "$management/recovered.XXXXXX") || return 1
  mv -T -- "$pending" "$restore/snapshot" || return 1
  sync -f "$management" || return 1
  rm -rf -- "$restore"
}

finish() {
  local status=$?
  trap - EXIT
  trap '' HUP INT TERM
  if ((status != 0)); then
    case "$recover_on_exit" in
      install)
        if remove_installation; then
          printf 'Incomplete installation removed. Private state and release trust were preserved.\n' >&2
        else
          printf 'Installation cleanup failed. Run uninstall.sh to retry it.\n' >&2
        fi
        ;;
      update)
        if restore_pending; then
          printf 'Update failed. Previous release and private state restored.\n' >&2
        else
          printf 'Recovery is pending. Run update.sh --recover to retry it.\n' >&2
        fi
        ;;
    esac
  fi
  if [[ -n $stage ]]; then rm -rf -- "$stage"; fi
  exit "$status"
}

install_release() {
  [[ ! -d $pending && ! -e $installing && ! -e $installed ]] || fail 'Use update.sh for an existing installation or uninstall.sh for an interrupted install.'
  if exists "$executable" || exists "$unit_path" ||
    [[ $(systemctl show -p LoadState --value "$unit") != not-found ]]; then
    fail 'An existing Opps AI executable or unit must be handled before installation.'
  fi
  local listeners
  listeners=$(ss -H -ltn 'sport = :8080')
  [[ -z $listeners ]] || fail 'TCP port 8080 is already in use.'
  stage_bundle "$1" "$2"
  if [[ -f $trust ]]; then
    cmp -s -- "$trust" "$stage/public.pem" || fail 'The supplied key differs from the installed trust key.'
  else
    if exists "$state" || getent passwd "$account" >/dev/null || getent group "$account" >/dev/null; then
      fail 'An unmanaged Opps AI account or state directory already exists.'
    fi
    install -d -o root -g root -m 0700 "$management"
    replace_file "$stage/public.pem" "$trust" 0600
  fi
  if ! getent passwd "$account" >/dev/null; then
    useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$account"
  fi
  [[ $(id -u "$account") != 0 && $(id -gn "$account") == "$account" ]] || fail 'Unexpected service account.'
  replace_file "$stage/$unit" "$managed_unit" 0600
  touch "$installing"
  sync -f "$management"
  recover_on_exit=install
  replace_file "$stage/$artifact" "$executable" 0755
  replace_file "$stage/$unit" "$unit_path" 0644
  systemctl daemon-reload
  require_managed_unit
  systemctl enable --now "$unit"
  wait_ready || fail 'The new service did not become ready.'
  mv -T -- "$installing" "$installed"
  sync -f "$management"
  recover_on_exit=''
  printf 'Opps AI is ready at http://127.0.0.1:8080.\n'
  printf 'For first-run setup, run sudo -u opps-ai env OPPS_DATA_DIR=/var/lib/opps-ai /usr/local/bin/opps setup.\n'
}

apply_update() {
  require_managed_unit
  [[ -f $installed && ! -d $pending ]] || fail 'Finish the pending release operation first.'
  [[ -f $executable && ! -L $executable && -d $state && ! -L $state ]] || fail 'Expected the installed binary and private state.'
  [[ $(stat -c %d "$state") == "$(stat -c %d "$management")" ]] && ! mountpoint -q "$state" ||
    fail 'Update requires state and backups on the same filesystem.'
  stage_bundle "$1" "$trust"
  cmp -s -- "$stage/$unit" "$managed_unit" || fail 'The signed unit differs from the installed unit.'
  wait_ready || fail 'The installed service must be healthy before updating.'
  mkdir -- "$pending"
  sync -f "$management"
  recover_on_exit=update
  systemctl stop "$unit"
  cp -aT -- "$state" "$pending/state"
  install -m 0700 -- "$executable" "$pending/opps"
  sync -f "$pending"
  touch "$pending/snapshot-complete"
  sync -f "$pending"
  replace_file "$stage/$artifact" "$executable" 0755
  start_release || fail 'The updated service did not become ready.'
  sync -f "$state"
  rm -rf -- "$previous"
  mv -T -- "$pending" "$previous"
  recover_on_exit=''
  sync -f "$management"
  printf 'Opps AI updated and ready. The previous binary and state are backed up.\n'
}

release_main() {
  local operation=$1
  shift
  case "$operation:$#" in
    install:2|update:1|uninstall:0) ;;
    *) fail 'Usage: install.sh RELEASE_DIR PUBLIC_KEY | update.sh RELEASE_DIR | update.sh --recover | update.sh --rollback | uninstall.sh' ;;
  esac
  preflight
  trap finish EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  case "$operation" in
    install) install_release "$@" ;;
    update)
      case "$1" in
        --recover|--rollback)
          require_managed_unit
          if [[ $1 == --rollback ]]; then
            [[ ! -d $pending && -f $previous/snapshot-complete ]] || fail 'No previous release is available for rollback.'
            mv -T -- "$previous" "$pending"
            sync -f "$management"
          fi
          [[ -d $pending ]] || fail 'No interrupted update to recover.'
          restore_pending || fail 'Recovery is pending. Run update.sh --recover to retry it.'
          printf 'Previous release is running and ready.\n'
          ;;
        *) apply_update "$1" ;;
      esac
      ;;
    uninstall)
      [[ -f $trust ]] || fail 'No managed installation was found.'
      [[ ! -d $pending ]] || fail 'Recover the pending update before uninstalling.'
      if [[ -e $installed || -e $installing ]]; then
        remove_installation || fail 'Unable to remove the managed unit.'
      fi
      printf 'Opps AI removed. Private data, release trust, and backups were preserved.\n'
      ;;
  esac
}
