#!/usr/bin/env bash
# Build a signed local fixture with a one-use signing key. No network or host changes.
set -euo pipefail
umask 077
if [[ $# != 1 && $# != 2 ]]; then
  printf 'Usage: %s NEW_FIXTURE_DIRECTORY [amd64|arm64]\n' "$0" >&2
  exit 2
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
case ${2:-$(uname -m)} in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) printf 'Unsupported test platform.\n' >&2; exit 1 ;;
esac
fixture=$1
mkdir -- "$fixture"
fixture=$(cd -- "$fixture" && pwd)
trap 'rm -f -- "$fixture/signing.key"' EXIT

mkdir -- "$fixture/payload"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$fixture/signing.key" 2>/dev/null
openssl pkey -in "$fixture/signing.key" -pubout > "$fixture/signing.pub"
bash scripts/render-installer.sh "$fixture/signing.pub" "$fixture/payload/install.sh"
cp -- packaging/systemd/*.service packaging/config.json "$fixture/payload/"
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -tags frontend -ldflags='-X main.version=v0.1.0-alpha' -o "$fixture/payload/oppsai" ./cmd/oppsai
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -o "$fixture/payload/oppsai-agent" ./cmd/oppsai-agent

archive=oppsai_0.1.0-alpha_linux_$arch.tar.gz
(
  cd -- "$fixture"
  COPYFILE_DISABLE=1 tar --no-xattrs -czf "$archive" -C payload oppsai oppsai-agent oppsai.service oppsai-agent.service config.json install.sh
  sha256sum -- "$archive" > checksums.txt
  openssl dgst -sha256 -sign signing.key -out checksums.txt.sig checksums.txt
)
