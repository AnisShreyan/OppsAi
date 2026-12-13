#!/usr/bin/env bash
set -euo pipefail
umask 077

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
export OPPSAI_RELEASE_DIR=$fixture
unset OPPSAI_RELEASE_PUBLIC_KEY
archive=oppsai_0.1.0-alpha_linux_amd64.tar.gz
mkdir "$fixture/payload"
for file in oppsai oppsai-agent oppsai.service oppsai-agent.service config.json install.sh; do
  printf 'Fixture %s\n' "$file" > "$fixture/payload/$file"
done
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$fixture/signing.key" 2>/dev/null
openssl pkey -in "$fixture/signing.key" -pubout > "$fixture/signing.pub"
bash scripts/render-installer.sh "$fixture/signing.pub" "$fixture/install.sh"

archive_fixture() {
  tar -czf "$fixture/$archive" -C "$fixture/payload" \
    oppsai oppsai-agent oppsai.service oppsai-agent.service config.json install.sh "$@"
}
update_checksum() { (cd -- "$fixture"; sha256sum -- "$archive" > checksums.txt); }
sign_checksum() {
  openssl dgst -sha256 -sign "$fixture/signing.key" -out "$fixture/checksums.txt.sig" "$fixture/checksums.txt"
}
verify() { bash "$fixture/install.sh" --verify-only v0.1.0-alpha linux_amd64; }
expect_failure() {
  local message=$1 output
  shift
  if output=$("$@" 2>&1); then
    printf 'Expected installer failure: %s\n' "$message" >&2
    exit 1
  fi
  if [[ $output != *"$message"* ]]; then
    printf 'Expected %s, got %s\n' "$message" "$output" >&2
    exit 1
  fi
}

archive_fixture
update_checksum
sign_checksum
verify
expect_failure 'provide a trusted PEM key' bash scripts/install.sh --verify-only v0.1.0-alpha linux_amd64

printf 'modified\n' >> "$fixture/checksums.txt"
expect_failure 'Release signature verification failed' verify

update_checksum
sign_checksum
printf 'modified\n' >> "$fixture/$archive"
expect_failure 'Release archive SHA-256 mismatch' verify

archive_fixture
update_checksum
cat "$fixture/checksums.txt" >> "$fixture/checksums-copy.txt"
cat "$fixture/checksums-copy.txt" >> "$fixture/checksums.txt"
sign_checksum
expect_failure 'signed manifest must identify the selected archive exactly once' verify

archive_fixture oppsai
update_checksum
sign_checksum
expect_failure 'Expected exactly one oppsai' verify
printf 'Installer verification passed for a valid release, missing trust root, altered manifest and archive, duplicate digest and duplicate member.\n'
