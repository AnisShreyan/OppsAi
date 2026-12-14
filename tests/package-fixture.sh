#!/usr/bin/env bash
# Build a signed local fixture with a one-use signing key. No network or host changes.
set -euo pipefail
umask 077
if (( $# < 1 || $# > 3 )) || [[ $# == 3 && $3 != --lifecycle ]]; then
  printf 'Usage: %s NEW_FIXTURE_DIRECTORY [amd64|arm64] [--lifecycle]\n' "$0" >&2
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

openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$fixture/signing.key" 2>/dev/null
openssl pkey -in "$fixture/signing.key" -pubout > "$fixture/signing.pub"
mkdir -- "$fixture/payload"
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -o "$fixture/payload/oppsai-agent" ./cmd/oppsai-agent

package_version() {
  local version=$1 directory=$2
  local archive=oppsai_${version#v}_linux_$arch.tar.gz
  mkdir -p -- "$directory/payload"
  bash scripts/render-installer.sh "$fixture/signing.pub" "$directory/payload/install.sh" "$version"
  cp -- packaging/systemd/*.service packaging/config.json "$directory/payload/"
  if [[ $directory != "$fixture" ]]; then
    cp -- "$fixture/payload/oppsai-agent" "$directory/payload/"
  fi
  if [[ $version == v0.1.0-alpha.2 ]]; then
    # The package is validly signed, but the dashboard cannot activate.
    sed 's|^ExecStart=.*|ExecStart=/bin/false|' packaging/systemd/oppsai.service > "$directory/payload/oppsai.service"
    cp -- "$fixture/upgrade/payload/oppsai" "$directory/payload/"
  else
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -tags frontend -ldflags="-X main.version=$version" -o "$directory/payload/oppsai" ./cmd/oppsai
  fi
  (
    cd -- "$directory"
    COPYFILE_DISABLE=1 tar --no-xattrs -czf "$archive" -C payload oppsai oppsai-agent oppsai.service oppsai-agent.service config.json install.sh
    sha256sum -- "$archive" > checksums.txt
    openssl dgst -sha256 -sign "$fixture/signing.key" -out checksums.txt.sig checksums.txt
  )
}

package_version v0.1.0-alpha "$fixture"
if [[ ${3:-} == --lifecycle ]]; then
  package_version v0.1.0-alpha.1 "$fixture/upgrade"
  package_version v0.1.0-alpha.2 "$fixture/broken"
fi
