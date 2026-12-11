#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ -n ${OPPS_DATA_DIR:-} && $OPPS_DATA_DIR != /* ]]; then
  export OPPS_DATA_DIR="$PWD/$OPPS_DATA_DIR"
else
  export OPPS_DATA_DIR="${OPPS_DATA_DIR:-$PWD/.data}"
fi

if [[ ${1:-} == setup ]]; then
  cd implementations/go
  exec go run ./cmd/opps setup
fi

if [[ ${1:-} == backend ]]; then
  cd implementations/go
  exec go run ./cmd/opps serve
fi

scratch="$(mktemp -d)"
backend=""
frontend=""
cleanup() {
  if [[ -n $frontend ]]; then kill "$frontend" 2>/dev/null || true; wait "$frontend" 2>/dev/null || true; fi
  if [[ -n $backend ]]; then kill "$backend" 2>/dev/null || true; wait "$backend" 2>/dev/null || true; fi
  rm -rf "$scratch"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
(cd implementations/go && go build -trimpath -o "$scratch/opps" ./cmd/opps)
OPPS_VITE_PROXY=1 "$scratch/opps" serve &
backend=$!
node frontend/node_modules/vite/bin/vite.js frontend &
frontend=$!
while kill -0 "$backend" 2>/dev/null && kill -0 "$frontend" 2>/dev/null; do sleep 1; done
if kill -0 "$backend" 2>/dev/null; then wait "$frontend"; else wait "$backend"; fi
