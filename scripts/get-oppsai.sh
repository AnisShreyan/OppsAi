#!/usr/bin/env bash
# Keep all work inside main so a truncated download cannot start setup.
set -euo pipefail

main() {
  local archive=oppsai_0.1.0-alpha_linux_test.tar.gz
  local digest=ed0eea08ae037512513706169874e6404c6e9298d4fc50c596125b87d04ecf0e
  local url=https://github.com/AnisShreyan/OppsAi/releases/download/v0.1.0-alpha
  local arch tool
  local -a elevate=()
  export PATH=/usr/sbin:/usr/bin:/sbin:/bin
  unset TAR_OPTIONS
  umask 077
  case "${1:-}" in
    ''|--verify-only) ;;
    *) echo 'Usage: bash get-oppsai.sh [--verify-only]' >&2; exit 2 ;;
  esac
  echo 'OppsAi v0.1.0-alpha | Disposable test VPS only'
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
  work=$(mktemp -d /tmp/oppsai.XXXXXXXXXX)
  trap 'rm -rf -- "$work"' EXIT
  cd "$work"
  echo "[1/3] Downloading the GitHub release for Linux $arch (35 MiB)..."
  curl --disable -fSL --progress-bar --proto '=https' --proto-redir '=https' \
    --connect-timeout 15 --retry 2 -o "$archive" "$url/$archive"
  echo '[2/3] Checking the pinned SHA-256, installer and signed package...'
  printf '%s  %s\n' "$digest" "$archive" | sha256sum -c -
  tar -xzf "$archive" --strip-components=1
  openssl dgst -sha256 -verify test.pub -signature install.sh.sig install.sh
  OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh --verify-only v0.1.0-alpha "linux_$arch"
  if [[ ${1:-} == --verify-only ]]; then echo 'Verification complete. Nothing installed.'; return; fi
  echo '[3/3] Installing dashboard and agent. Enter your sudo password if prompted.'
  echo 'Choose a dashboard username and a password of at least 12 bytes. Password input is hidden.'
  "${elevate[@]}" env OPPSAI_RELEASE_DIR="$PWD" bash ./install.sh
  echo 'On your workstation, replace USER@VPS with your SSH login and leave this tunnel open:'
  echo 'ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8088:127.0.0.1:8088 USER@VPS'
  echo 'Open http://127.0.0.1:8088 and sign in with your dashboard account.'
}

main "$@"
