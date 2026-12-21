#!/usr/bin/env bash
# Upgrade managed preview installations in place.
set -euo pipefail

main() {
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin
  unset TAR_OPTIONS GZIP
  umask 077
  local tag=v0.1.0-alpha.15 lib=/usr/local/lib/oppsai
  local file=oppsai_0.1.0-alpha.15_linux_test.tar.gz
  local digest=ARCHIVE_DIGEST
  local arch current backup workspace
  [[ $EUID == 0 && -d /run/systemd/system ]] || { echo 'Run as root on the installed systemd VPS.' >&2; exit 1; }
  [[ ! -e $lib/.update-pending ]] || { echo 'Pending recovery. See docs/install.md before retrying.' >&2; exit 1; }
  current=$(readlink "$lib/current") || { echo 'No managed installation found.' >&2; exit 1; }
  case "$current" in
    releases/v0.1.0-alpha|releases/v0.1.0-alpha.1|releases/v0.1.0-alpha.2|releases/v0.1.0-alpha.3|releases/v0.1.0-alpha.4|releases/v0.1.0-alpha.5|releases/v0.1.0-alpha.6|releases/v0.1.0-alpha.7|releases/v0.1.0-alpha.8|releases/v0.1.0-alpha.9|releases/v0.1.0-alpha.10|releases/v0.1.0-alpha.11|releases/v0.1.0-alpha.12|releases/v0.1.0-alpha.13|releases/v0.1.0-alpha.14|releases/git-*) ;;
    releases/v0.1.0-alpha.15) echo 'Already updated.'; runuser -u oppsai -- "$lib/current/oppsai" doctor; return ;;
    *) echo "Unsupported installed version: $current" >&2; exit 1 ;;
  esac
  case $(uname -m) in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo 'Unsupported CPU.' >&2; exit 1 ;;
  esac
  work=$(mktemp -d /var/tmp/oppsai-upgrade.XXXXXXXX)
  trap 'rm -rf -- "$work"' EXIT
  if [[ $# == 1 ]]; then
    cp -- "$1" "$work/$file"
  elif [[ $# == 0 ]]; then
    curl --disable -fSL --proto '=https' --proto-redir '=https' --retry 2 --connect-timeout 15 \
      -o "$work/$file" "https://github.com/AnisShreyan/OppsAi/releases/download/$tag/$file"
  else
    exit 2
  fi
  cd "$work"
  printf '%s  %s\n' "$digest" "$file" | sha256sum -c -
  tar -xzf "$file" --strip-components=1
  openssl dgst -sha256 -verify test.pub -signature install.sh.sig install.sh
  export OPPSAI_RELEASE_DIR="$work"
  bash ./install.sh --verify-only "$tag" "linux_$arch"
  workspace=$(python3 -c 'import json; print(json.load(open("/etc/oppsai/config.json")).get("workspace") or "/srv/oppsai/projects")')
  [[ $workspace == /* && -d $workspace && $workspace != / ]] || { echo 'Check the configured workspace.' >&2; exit 1; }
  backup=$(mktemp -d /var/backups/oppsai-alpha.XXXXXXXX)
  echo "Saving settings and workspace in $backup"
  cp -a /etc/oppsai "$backup/config"
  if [[ -f /etc/nginx/conf.d/oppsai.conf ]]; then cp -p /etc/nginx/conf.d/oppsai.conf "$backup/"; fi
  tar -czf "$backup/projects.tar.gz" -C "$workspace" .
  tar -tzf "$backup/projects.tar.gz" >/dev/null
  echo 'Starting in-place upgrade. The installer will stop the dashboard and snapshot SQLite.'
  bash ./install.sh --update "$tag"
  cmp "$backup/config/config.json" /etc/oppsai/config.json
  echo "Updated to $tag. Keep the backups and verify your projects at the same dashboard URL."
}
(main "$@")
