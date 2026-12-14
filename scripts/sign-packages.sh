#!/usr/bin/env bash
set +x
set -euo pipefail
umask 077
export LC_ALL=C

if [[ $# != 3 || -z ${OPPSAI_RELEASE_SIGNING_KEY_PEM:-} ]]; then
  printf 'Usage: OPPSAI_RELEASE_SIGNING_KEY_PEM=... %s RELEASE_TAG RELEASE_DIRECTORY TRUSTED_PUBLIC_KEY\n' "$0" >&2
  exit 2
fi

tag=$1
bundle=$2
trusted_key=$3
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf '%s\n' "$OPPSAI_RELEASE_SIGNING_KEY_PEM" > "$work/signing.key"
unset OPPSAI_RELEASE_SIGNING_KEY_PEM
openssl pkey -passin pass: -in "$work/signing.key" -pubout > "$work/derived.pub"
openssl pkey -pubin -in "$trusted_key" -pubout | cmp - "$work/derived.pub"
bash "$source_dir/render-installer.sh" "$work/derived.pub" "$work/install.sh" "$tag"
cmp -- "$work/install.sh" "$bundle/install.sh"

# Sign only a manifest that lists the two intended Linux archives.
(
  cd -- "$bundle"
  sha256sum -- "oppsai_${tag#v}_linux_amd64.tar.gz" "oppsai_${tag#v}_linux_arm64.tar.gz"
) | sort > "$work/expected-checksums.txt"
sort -- "$bundle/checksums.txt" | cmp - "$work/expected-checksums.txt"

for file in checksums.txt install.sh; do
  openssl dgst -sha256 -sign "$work/signing.key" -out "$work/$file.sig" "$bundle/$file"
  openssl dgst -sha256 -verify "$work/derived.pub" -signature "$work/$file.sig" "$bundle/$file"
done
rm -- "$work/signing.key"
install -m 0644 -- "$work/checksums.txt.sig" "$work/install.sh.sig" "$bundle/"
