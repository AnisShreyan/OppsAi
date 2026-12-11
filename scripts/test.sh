#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
(cd implementations/go && go test ./...)
npm --prefix frontend test
