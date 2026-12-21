#!/usr/bin/env bash
# Build an offline test bundle after building web/dist.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
umask 077
export COPYFILE_DISABLE=1
unset TAR_OPTIONS OPPSAI_RELEASE_SIGNING_KEY_PEM
tag=${1:-v0.1.0-alpha.4}
[[ $tag =~ ^v0\.1\.0-alpha\.[0-9]+$ ]] || exit 2
name=oppsai_${tag#v}_linux_test
mkdir -p dist
work=$(mktemp -d dist/.package.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
bundle=$work/$name
payload=$work/payload
mkdir "$bundle" "$payload"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "$work/key" 2>"$work/key.log" || { cat "$work/key.log" >&2; exit 1; }
openssl pkey -in "$work/key" -pubout > "$bundle/test.pub"
bash scripts/render-installer.sh "$bundle/test.pub" "$bundle/install.sh" "$tag"
cp "$bundle/install.sh" packaging/config.json packaging/systemd/*.service "$payload/"
for arch in amd64 arm64; do
  export GOOS=linux GOARCH=$arch CGO_ENABLED=0
  go build -trimpath -tags frontend -ldflags="-X main.version=$tag" -o "$payload/oppsai" ./cmd/oppsai
  go build -trimpath -o "$payload/oppsai-agent" ./cmd/oppsai-agent
  archive=oppsai_${tag#v}_linux_$arch.tar.gz
  tar --no-xattrs -czf "$bundle/$archive" -C "$payload" oppsai oppsai-agent oppsai.service oppsai-agent.service config.json install.sh
  (cd "$bundle" && sha256sum "$archive" >> checksums.txt)
done
OPPSAI_RELEASE_SIGNING_KEY_PEM=$(cat "$work/key") bash scripts/sign-packages.sh "$tag" "$bundle" "$bundle/test.pub"
bash scripts/verify-packages.sh "$tag" "$bundle" "$bundle/install.sh"
cp README.md "$bundle/"
cp -R docs "$bundle/"
tar --no-xattrs -czf "$work/$name.tar.gz" -C "$work" "$name"
mv "$work/$name.tar.gz" dist/
sha256sum "dist/$name.tar.gz"
