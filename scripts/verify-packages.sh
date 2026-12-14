#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 ]]; then
  printf 'Usage: %s RELEASE_TAG RELEASE_DIRECTORY TRUSTED_INSTALLER\n' "$0" >&2
  exit 2
fi

tag=$1
directory=$2
installer=$3
unset OPPSAI_RELEASE_PUBLIC_KEY TAR_OPTIONS
for arch in amd64 arm64; do
  OPPSAI_RELEASE_DIR=$directory bash "$installer" --verify-only "$tag" "linux_$arch"
  archive=$directory/oppsai_${tag#v}_linux_$arch.tar.gz
  tar -xOzf "$archive" install.sh | cmp - "$installer"
done
