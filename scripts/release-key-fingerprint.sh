#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

if [[ $# != 1 && $# != 2 ]]; then
  printf 'Usage: %s TRUSTED_PUBLIC_KEY [EXPECTED_SHA256]\n' "$0" >&2
  exit 2
fi

# Hash the DER SubjectPublicKeyInfo so PEM line wrapping has no effect.
fingerprint=$(openssl pkey -pubin -in "$1" -outform DER | openssl dgst -sha256 -r | awk '{print $1}')
[[ $fingerprint =~ ^[0-9a-f]{64}$ ]] || exit 1
if [[ $# == 2 && $fingerprint != "$2" ]]; then
  printf 'Release public key does not match the approved SHA-256 fingerprint.\n' >&2
  exit 1
fi
printf '%s\n' "$fingerprint"
