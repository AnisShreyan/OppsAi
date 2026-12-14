#!/usr/bin/env bash
set -euo pipefail
umask 077
export LC_ALL=C

if [[ $# != 2 && $# != 3 ]]; then
  printf 'Usage: %s RELEASE_TAG TRUSTED_PUBLIC_KEY [HTTPS_RELEASE_BASE]\n' "$0" >&2
  exit 2
fi

tag=$1
trusted_key=$2
base=${3-https://github.com/AnisShreyan/OppsAi/releases/download}
if ! [[ $tag =~ ^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(-(alpha|beta|rc)(\.(0|[1-9][0-9]{0,8}))?)?$ ]]; then
  printf 'Use an exact OppsAi release tag.\n' >&2
  exit 2
fi
if ! [[ $base =~ ^https://[^/?#@[:space:]]+(/[^?#[:space:]]*)?$ ]]; then
  printf 'Use an HTTPS release base without credentials, a query, or a fragment.\n' >&2
  exit 2
fi

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
fingerprint=$(bash "$source_dir/release-key-fingerprint.sh" "$trusted_key")
printf 'Trusted release key SHA-256: %s\n' "$fingerprint"
bundle=$(mktemp -d)
trap 'rm -rf -- "$bundle"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

fetch() (
  local file=$1 max_blocks=$2
  ulimit -f "$max_blocks"
  curl --disable --globoff --proto '=https' --proto-redir '=https' --tlsv1.2 \
    --fail --silent --show-error --location --max-redirs 5 --connect-timeout 10 --max-time 180 \
    --output "$bundle/$file" -- "${base%/}/$tag/$file"
)

fetch install.sh 256
fetch install.sh.sig 8
openssl dgst -sha256 -verify "$trusted_key" -signature "$bundle/install.sh.sig" "$bundle/install.sh"
fetch checksums.txt 64
fetch checksums.txt.sig 8
openssl dgst -sha256 -verify "$trusted_key" -signature "$bundle/checksums.txt.sig" "$bundle/checksums.txt"
for arch in amd64 arm64; do
  fetch "oppsai_${tag#v}_linux_$arch.tar.gz" 262144
done
bash "$source_dir/verify-packages.sh" "$tag" "$bundle" "$bundle/install.sh"
printf 'Verified the HTTPS bootstrap and both archives for %s.\n' "$tag"
