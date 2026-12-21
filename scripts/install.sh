#!/usr/bin/env bash
# Installs a signed OppsAi release on a systemd-based Debian or Ubuntu host.
set -euo pipefail
umask 077
export LC_ALL=C
unset TAR_OPTIONS

default_version=v0.1.0-alpha
release_base=${OPPSAI_RELEASE_BASE:-https://github.com/AnisShreyan/OppsAi/releases/download}
local_release_dir=${OPPSAI_RELEASE_DIR:-}
lib_dir=/usr/local/lib/oppsai
config_dir=/etc/oppsai
unit_dir=/etc/systemd/system
wants_dir=$unit_dir/multi-user.target.wants
state_dir=/var/lib/oppsai
shell_home=/var/lib/oppsai-shell
project_parent=/srv/oppsai
project_dir=$project_parent/projects
cli_path=/usr/local/bin/oppsai
lock_dir=/run/oppsai-installer
update_pending=$lib_dir/.update-pending
update_permit=/run/oppsai-update-activation
work_dir=
release_stage=
link_stage=
release_stage_record=
activation_allowed=
release_members=(oppsai oppsai-agent oppsai.service oppsai-agent.service config.json install.sh)

fail() {
  printf 'OppsAi installer: %s\n' "$*" >&2
  exit 1
}

cleanup() {
  if [[ -n $activation_allowed ]]; then rm -f -- "$update_permit"; fi
  if [[ -n $work_dir ]]; then rm -rf -- "$work_dir"; fi
  if [[ -n $release_stage ]]; then rm -rf -- "$release_stage"; fi
  if [[ -n $link_stage ]]; then rm -rf -- "$link_stage"; fi
  if [[ -n $release_stage_record ]]; then rm -f -- "$release_stage_record"; fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

version_valid() {
  [[ $1 =~ ^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(-(alpha|beta|rc)(\.(0|[1-9][0-9]{0,8}))?)?$ ]]
}

detect_platform() {
  [[ $(uname -s) == Linux ]] || fail 'Linux is required.'
  [[ -f /etc/os-release ]] || fail 'Cannot identify this Linux distribution.'
  # /etc/os-release is supplied by the trusted host operating system.
  local ID=''
  source /etc/os-release
  case $ID in ubuntu|debian) ;; *) fail 'This alpha targets Debian and Ubuntu.' ;; esac
  case $(uname -m) in
    x86_64) platform=linux_amd64 ;;
    aarch64|arm64) platform=linux_arm64 ;;
    *) fail 'This alpha supports AMD64 and ARM64 builds.' ;;
  esac
}

require_tools() {
  local tool
  for tool in "$@"; do command -v "$tool" >/dev/null || fail "Install the required tool '$tool' and retry."; done
}

require_root_directory() {
  local path=$1
  if [[ -e $path || -L $path ]]; then
    [[ -d $path && ! -L $path && $(stat -c %u -- "$path") == 0 ]] ||
      fail "Expected a root-owned directory at $path."
    local mode
    mode=$(stat -c %a -- "$path")
    (( (8#$mode & 8#022) == 0 )) || fail "Unsafe write permissions on $path."
  fi
}

require_root_file() {
  local path=$1 mode
  [[ -f $path && ! -L $path && $(stat -c %u -- "$path") == 0 ]] ||
    fail "Expected a root-owned regular file at $path."
  mode=$(stat -c %a -- "$path")
  (( (8#$mode & 8#022) == 0 )) || fail "Unsafe write permissions on $path."
}

assigned_link() {
  local path=$1 target=$2
  if [[ -e $path || -L $path ]]; then
    [[ -L $path && $(readlink -- "$path") == "$target" ]] ||
      fail "Existing $path does not belong to OppsAi."
  fi
}

install_check() {
  [[ $EUID == 0 ]] || fail 'Run this installer from a root SSH shell or through sudo.'
  require_tools awk bash cat chmod curl df dpkg flock getent grep id install ln mkdir mktemp mv openssl readlink rm runuser sha256sum stat sync systemctl tar useradd groupadd
  [[ -d /run/systemd/system ]] || fail 'The installer requires systemd as the running service manager.'
  if [[ $mode == uninstall ]]; then return; fi
  local path space
  for path in /usr/local/lib /var/lib; do
    space=$(df -Pk -- "$path" | awk 'NR == 2 {print $4}')
    [[ $space =~ ^[0-9]+$ ]] && (( space >= 524288 )) ||
      fail "At least 512 MiB of free space is required on $path."
  done
}

fetch() {
  local name=$1 max_blocks=$2
  if [[ -n $local_release_dir ]]; then
    (ulimit -f "$max_blocks"; cat -- "$local_release_dir/$name" > "$work_dir/$name")
    return
  fi
  [[ $release_base == https://* ]] || fail 'Release URLs must use HTTPS.'
  (ulimit -f "$max_blocks"; curl --disable --proto '=https' --proto-redir '=https' --tlsv1.2 \
    --connect-timeout 10 --max-time 180 --retry 2 --fail --silent --show-error --location \
    --output "$work_dir/$name" -- "${release_base%/}/$version/$name")
}

verify_release() {
  local key_path=$work_dir/release.pub
  cat > "$key_path" <<'KEY'
@OPPSAI_RELEASE_PUBLIC_KEY@
KEY
  if grep -Fxq '@OPPSAI_RELEASE_PUBLIC_KEY@' "$key_path"; then
    [[ -n ${OPPSAI_RELEASE_PUBLIC_KEY:-} && -r $OPPSAI_RELEASE_PUBLIC_KEY ]] ||
      fail 'Use the official installer with its pinned release key, or provide a trusted PEM key through OPPSAI_RELEASE_PUBLIC_KEY.'
    key_path=$OPPSAI_RELEASE_PUBLIC_KEY
  fi

  archive=oppsai_${version#v}_$platform.tar.gz
  fetch checksums.txt 64 || fail 'Could not obtain the checksum manifest.'
  fetch checksums.txt.sig 8 || fail 'Could not obtain the checksum signature.'
  openssl dgst -sha256 -verify "$key_path" -signature "$work_dir/checksums.txt.sig" \
    "$work_dir/checksums.txt" >/dev/null || fail 'Release signature verification failed.'

  local digest
  digest=$(awk -v archive="$archive" '
    $2 == archive {
      matches++
      if (NF != 2 || length($1) != 64 || $1 ~ /[^a-fA-F0-9]/) exit 2
      digest = tolower($1)
    }
    END {
      if (matches != 1 || digest == "") exit 2
      print digest
    }
  ' "$work_dir/checksums.txt") || fail 'The signed manifest must identify the selected archive exactly once.'
  fetch "$archive" 262144 || fail 'Could not obtain the release archive.'
  local checksum
  checksum=$(sha256sum -- "$work_dir/$archive")
  [[ ${checksum%% *} == "$digest" ]] || fail 'Release archive SHA-256 mismatch.'
}

unpack_release() {
  local member members=$work_dir/archive-members types=$work_dir/archive-types
  (ulimit -f 64; tar -tzf "$work_dir/$archive" > "$members") || fail 'Could not read the verified archive.'
  for member in "${release_members[@]}"; do
    [[ $(grep -Fxc -- "$member" "$members") == 1 ]] ||
      fail "Expected exactly one $member in the verified archive."
  done
  [[ $(awk 'END {print NR}' "$members") == "${#release_members[@]}" ]] ||
    fail 'Unexpected member in the verified archive.'
  (ulimit -f 64; tar -tvzf "$work_dir/$archive" > "$types") || fail 'Could not read the verified archive types.'
  [[ $(grep -c '^-' "$types") == "${#release_members[@]}" ]] ||
    fail 'The verified archive must contain only regular files.'
  for member in "${release_members[@]}"; do
    # Stream each known member to our own file. Tar never creates archive paths or links.
    (ulimit -f 262144; tar -xOzf "$work_dir/$archive" -- "$member" > "$work_dir/$member") ||
      fail "Could not read $member from the verified archive."
    [[ -s $work_dir/$member ]] || fail "$member is empty in the verified archive."
  done
}

existing_release() {
  local member
  require_root_directory "$lib_dir"
  if [[ ! -e $lib_dir ]]; then return; fi
  require_root_file "$lib_dir/.managed"
  [[ $(cat -- "$lib_dir/.managed") == oppsai-managed-v1 ]] ||
    fail "Existing $lib_dir does not belong to OppsAi."
  require_root_directory "$lib_dir/releases"
  if [[ -L $lib_dir/current ]]; then
    local target
    target=$(readlink -- "$lib_dir/current")
    current_version=${target#releases/}
    [[ $target == "releases/$current_version" ]] && { version_valid "$current_version" || [[ $mode == update && $current_version =~ ^git-[0-9a-f]{7,40}-[0-9]{14}$ ]]; } ||
      fail 'Existing release pointer is invalid.'
    require_root_directory "$lib_dir/$target"
    for member in "${release_members[@]}"; do
      require_root_file "$lib_dir/$target/$member"
    done
    [[ -x $lib_dir/current/oppsai ]] || fail 'Existing release pointer is broken.'
  elif [[ -e $lib_dir/current ]]; then
    fail 'Existing release pointer must be a symbolic link.'
  fi
}

check_managed_paths() {
  require_root_directory "$config_dir"
  require_root_directory "$project_parent"
  require_root_directory "$wants_dir"
  assigned_link "$cli_path" "$lib_dir/current/oppsai"
  local unit
  for unit in oppsai.service oppsai-agent.service; do
    assigned_link "$unit_dir/$unit" "$lib_dir/current/$unit"
    assigned_link "$wants_dir/$unit" "$unit_dir/$unit"
  done
  if [[ ! -e $lib_dir ]]; then
    local path group
    for path in "$config_dir" "$state_dir" "$shell_home" "$project_parent"; do
      [[ ! -e $path && ! -L $path ]] || fail "Existing $path does not belong to OppsAi."
    done
    for path in oppsai oppsai-shell; do
      if getent passwd "$path" >/dev/null; then fail "User $path already exists."; fi
    done
    for group in oppsai oppsai-shell oppsai-projects; do
      if getent group "$group" >/dev/null; then fail "Group $group already exists."; fi
    done
    if systemctl cat oppsai.service >/dev/null 2>&1 ||
      systemctl cat oppsai-agent.service >/dev/null 2>&1; then
      fail 'An OppsAi unit already exists outside the installer-managed paths.'
    fi
  fi
}

provision_accounts() {
  local name home
  getent group oppsai-projects >/dev/null || groupadd --system oppsai-projects
  for name in oppsai oppsai-shell; do
    home=$state_dir
    if [[ $name == oppsai-shell ]]; then home=$shell_home; fi
    getent group "$name" >/dev/null || groupadd --system "$name"
    if ! getent passwd "$name" >/dev/null; then
      useradd --system --no-create-home --home-dir "$home" --shell /usr/sbin/nologin \
        --gid "$name" --groups oppsai-projects "$name"
    fi
    [[ $(id -u "$name") != 0 && $(id -gn "$name") == "$name" ]] ||
      fail "Unexpected account for $name."
    [[ ! -L $home && ( ! -e $home || -d $home ) ]] || fail "Invalid service home $home."
    install -d -o "$name" -g "$name" -m 0700 -- "$home"
  done
  install -d -o root -g root -m 0755 -- "$project_parent"
  [[ ! -L $project_dir && ( ! -e $project_dir || -d $project_dir ) ]] ||
    fail "Invalid project directory $project_dir."
  install -d -o root -g oppsai-projects -m 2770 -- "$project_dir"
}

install_structure() {
  if [[ ! -e $lib_dir ]]; then
    install -d -o root -g root -m 0755 -- "$lib_dir"
    printf '%s\n' oppsai-managed-v1 > "$lib_dir/.managed"
  fi
  install -d -o root -g root -m 0755 -- "$lib_dir/releases" "$config_dir"
  provision_accounts

  if [[ -e $config_dir/config.json || -L $config_dir/config.json ]]; then
    require_root_file "$config_dir/config.json"
  else
    local default_config=$work_dir/config.json
    if [[ -n $current_version ]]; then default_config=$lib_dir/current/config.json; fi
    install -o root -g oppsai -m 0640 -- "$default_config" "$config_dir/config.json"
  fi
  if [[ -e $config_dir/managed-units || -L $config_dir/managed-units ]]; then
    require_root_file "$config_dir/managed-units"
  else
    printf '%s\n' '# Exact systemd unit names, one per line. Empty by default.' > "$config_dir/managed-units"
    chmod 0644 -- "$config_dir/managed-units"
  fi
}

install_release_files() {
  release_stage=$(mktemp -d "$lib_dir/releases/.stage.XXXXXXXX")
  chmod 0755 -- "$release_stage"
  install -o root -g root -m 0755 -- "$work_dir/oppsai" "$work_dir/oppsai-agent" "$work_dir/install.sh" "$release_stage/"
  install -o root -g root -m 0644 -- "$work_dir/oppsai.service" "$work_dir/oppsai-agent.service" "$work_dir/config.json" "$release_stage/"
  if [[ -e $lib_dir/releases/$version || -L $lib_dir/releases/$version ]]; then
    require_root_directory "$lib_dir/releases/$version"
    [[ ! -L $lib_dir/releases/$version ]] || fail 'Invalid staged release directory.'
    local file
    for file in "${release_members[@]}"; do
      require_root_file "$lib_dir/releases/$version/$file"
      cmp -s -- "$release_stage/$file" "$lib_dir/releases/$version/$file" ||
        fail "The existing $version release differs from its signed archive."
    done
  else
    mv -T -- "$release_stage" "$lib_dir/releases/$version"
    release_stage=
  fi
}

switch_release() {
  link_stage=$(mktemp -d "$lib_dir/.link.XXXXXXXX")
  ln -s -- "releases/$1" "$link_stage/current"
  mv -Tf -- "$link_stage/current" "$lib_dir/current"
  rmdir -- "$link_stage"
  link_stage=
}

systemd_links() {
  [[ -L $cli_path ]] || ln -s -- "$lib_dir/current/oppsai" "$cli_path" || return
  [[ -d $wants_dir ]] || install -d -o root -g root -m 0755 -- "$wants_dir" || return
  local unit
  for unit in oppsai.service oppsai-agent.service; do
    [[ -L $unit_dir/$unit ]] || ln -s -- "$lib_dir/current/$unit" "$unit_dir/$unit" || return
    # Follow the packaged WantedBy relationship without asking systemctl to enable a linked unit.
    [[ -L $wants_dir/$unit ]] || ln -s -- "$unit_dir/$unit" "$wants_dir/$unit" || return
  done
  systemctl daemon-reload
}

healthy() {
  local expected=$1 attempt report
  for attempt in {1..20}; do
    if systemctl is-active --quiet oppsai.service &&
      systemctl is-active --quiet oppsai-agent.service &&
      report=$(runuser -u oppsai -- "$lib_dir/current/oppsai" doctor --config "$config_dir/config.json" 2>/dev/null) &&
      [[ $report == "Dashboard healthy ($expected) at "* || $report == "Dashboard healthy (${expected#v}) at "* ]]; then
      return
    fi
    sleep 1
  done
  return 1
}

activate_services() {
  local action=$1
  systemd_links && systemctl "$action" oppsai-agent.service oppsai.service && healthy "$version"
}

uninstall_release() {
  [[ -e $lib_dir/.managed ]] || fail 'OppsAi was not installed by this installer.'
  local unit
  for unit in oppsai.service oppsai-agent.service; do
    if [[ -L $unit_dir/$unit ]]; then
      systemctl stop "$unit"
      rm -f -- "$unit_dir/$unit"
    fi
    rm -f -- "$wants_dir/$unit"
  done
  systemctl daemon-reload
  rm -f -- "$cli_path" "$lib_dir/current"
  rm -rf -- "$lib_dir/releases"
  printf 'OppsAi was uninstalled. Configuration, credentials, accounts and projects were preserved.\n'
}

usage() {
  cat <<'USAGE'
Usage: install.sh [--version TAG | --update TAG | --verify-only TAG PLATFORM | --uninstall --yes]

PLATFORM is linux_amd64 or linux_arm64. Verification alone does not install files.
USAGE
  printf 'The default release is %s.\n' "$default_version"
}

main() {
  local mode=install
  local version=$default_version platform= archive= current_version= backup_dir=
  case ${1:-} in
    '') [[ $# == 0 ]] || fail 'Unexpected arguments.' ;;
    -h|--help) usage; return ;;
    --version|--update) [[ $# == 2 ]] || fail 'Provide a single version tag.'; version=$2; mode=${1#--} ;;
    --uninstall) [[ $# == 2 && $2 == --yes ]] || fail 'Confirm uninstall with --uninstall --yes.'; mode=uninstall ;;
    --verify-only) [[ $# == 3 ]] || fail 'Provide a version tag and platform.'; mode=verify; version=$2; platform=$3 ;;
    *) usage >&2; exit 2 ;;
  esac
  version_valid "$version" || fail "Invalid release tag: $version"
  if [[ $mode == verify ]]; then
    case $platform in linux_amd64|linux_arm64) ;; *) fail 'Unsupported release platform.' ;; esac
    require_tools awk cat curl grep mktemp openssl rm sha256sum tar
    work_dir=$(mktemp -d)
    verify_release
    unpack_release
    printf 'Verified %s (%s).\n' "$version" "$platform"
    return
  fi

  PATH=/usr/sbin:/usr/bin:/sbin:/bin
  export PATH
  detect_platform
  install_check
  require_tools cmp rmdir sleep
  local directory
  for directory in /usr/local "${lib_dir%/*}" "${cli_path%/*}" "${config_dir%/*}" \
    "${unit_dir%/*}" "$unit_dir" "${state_dir%/*}" "${project_parent%/*}" "${lock_dir%/*}"; do
    require_root_directory "$directory"
  done
  require_root_directory "$lock_dir"
  mkdir -p -m 0700 -- "$lock_dir"
  [[ $(stat -c %a -- "$lock_dir") == 700 ]] || fail 'Unsafe permissions on installer lock directory.'
  exec 9> "$lock_dir/lock"
  flock -n 9 || fail 'Another OppsAi installer is running.'
  rm -f -- "$update_permit"
  existing_release
  check_managed_paths
  if [[ -e $update_pending ]]; then
    cat -- "$update_pending" >&2
    fail "An update requires database recovery. See the recovery instructions before removing $update_pending."
  fi
  if [[ $mode == uninstall ]]; then
    uninstall_release
    return
  fi

  work_dir=$(mktemp -d /var/tmp/oppsai-install.XXXXXXXX)
  if [[ $mode == update ]]; then
    [[ -n $current_version ]] || fail 'Install OppsAi before updating.'
    local candidate=${version#v} previous=${current_version#v} prerelease_marker='~'
    if [[ $current_version != git-* ]]; then
      dpkg --compare-versions "${candidate/-/$prerelease_marker}" gt "${previous/-/$prerelease_marker}" ||
        fail "Choose a version newer than $current_version."
    fi
  elif [[ -n $current_version ]]; then
    if [[ $mode == version && $version != "$current_version" ]]; then
      fail "OppsAi $current_version is installed. Use --update to change versions."
    fi
    version=$current_version
  fi
  if [[ $version != "$current_version" ]]; then
    verify_release
    unpack_release
  fi
  install_structure

  if [[ $version != "$current_version" ]]; then
    install_release_files
    if [[ -z $current_version ]]; then
      # Setup initializes only a missing dashboard administrator and prompts on /dev/tty.
      runuser -u oppsai -- "$lib_dir/releases/$version/oppsai" setup --config "$config_dir/config.json"
    else
      systemctl stop oppsai.service
      if ! backup_dir=$(runuser -u oppsai -- mktemp -d "$state_dir/update-backup.$current_version.XXXXXXXX") ||
        ! runuser -u oppsai -- "$lib_dir/current/oppsai" backup --config "$config_dir/config.json" --output "$backup_dir/oppsai.db"; then
        systemctl start oppsai.service || true
        fail 'Database backup failed. The update did not start.'
      fi
      printf 'Database backup saved at %s/oppsai.db.\n' "$backup_dir"
      release_stage_record=$(mktemp "$lib_dir/.update-record.XXXXXXXX")
      printf 'Previous version: %s\nPre-update snapshot: %s/oppsai.db\n' "$current_version" "$backup_dir" > "$release_stage_record"
      mv -T -- "$release_stage_record" "$update_pending"
      release_stage_record=
      sync -f -- "$update_pending"
      activation_allowed=yes
      ln -s -- "/proc/$$/fd/9" "$update_permit"
    fi
    switch_release "$version"
  fi

  local systemd_action=start
  if [[ $mode == update ]]; then systemd_action=restart; fi
  if ! activate_services "$systemd_action"; then
    if [[ $mode == update ]]; then
      systemctl stop oppsai.service oppsai-agent.service ||
        fail "Updated services failed their health check and could not be stopped. The backup is $backup_dir/oppsai.db."
      switch_release "$current_version"
      systemctl daemon-reload
      # The failed candidate may have exhausted the start budget for these unit names.
      systemctl reset-failed oppsai.service oppsai-agent.service || true
      fail "Updated services failed their health check. The previous executables are in place and OppsAi is stopped. Review the logs and restore the pre-update database from $backup_dir/oppsai.db before restarting."
    fi
    fail 'The dashboard or agent failed its health check. Inspect journalctl -u oppsai -u oppsai-agent.'
  fi

  if [[ $mode == update ]]; then
    rm -- "$update_pending"
    sync -f -- "$lib_dir"
  fi
  printf '\nOppsAi %s is running on the VPS loopback interface.\n' "$version"
  if [[ $mode != update ]]; then
    printf 'For the default listener, run: ssh -N -L 8088:127.0.0.1:8088 SSH_USER@VPS_HOST\n'
    printf 'Then open http://127.0.0.1:8088 in your browser.\n'
  fi
}

main "$@"
