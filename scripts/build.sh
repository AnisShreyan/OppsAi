#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root="$PWD"
npm --prefix frontend run build
ui=implementations/go/internal/web/dist
rm -rf "$ui"
mkdir -p "$ui" dist
cp -R frontend/dist/. "$ui/"
cd implementations/go
CGO_ENABLED=0 GOOS="${OPPS_BUILD_OS:-$(go env GOOS)}" GOARCH="${OPPS_BUILD_ARCH:-$(go env GOARCH)}" \
  go build -trimpath -tags embedui -ldflags="-s -w" -o "$root/dist/${OPPS_BUILD_NAME:-opps}" ./cmd/opps
