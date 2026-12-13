#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 ]]; then
  printf 'Usage: %s PUBLIC_KEY OUTPUT\n' "$0" >&2
  exit 2
fi

public_key=$1
output=$2
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
canonical_key=$(openssl pkey -pubin -in "$public_key" -pubout)
[[ $canonical_key == '-----BEGIN PUBLIC KEY-----'* ]]
[[ $(grep -Fxc '@OPPSAI_RELEASE_PUBLIC_KEY@' "$source_dir/install.sh") == 1 ]]
mkdir -p -- "$(dirname -- "$output")"
OPPSAI_RENDER_KEY=$canonical_key awk '/^@OPPSAI_RELEASE_PUBLIC_KEY@$/ {print ENVIRON["OPPSAI_RENDER_KEY"]; next} {print}' \
  "$source_dir/install.sh" > "$output"
chmod 0755 "$output"
