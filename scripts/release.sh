#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
OPPS_BUILD_OS=linux OPPS_BUILD_ARCH=amd64 OPPS_BUILD_NAME=opps-linux-amd64 ./scripts/build.sh
OPPS_BUILD_OS=linux OPPS_BUILD_ARCH=arm64 OPPS_BUILD_NAME=opps-linux-arm64 ./scripts/build.sh
cp installer/systemd/opps-ai.service dist/
(
  cd dist
  shasum -a 256 opps-linux-amd64 opps-linux-arm64 opps-ai.service > SHA256SUMS
)
