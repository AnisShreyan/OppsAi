#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../implementations/go"
go test -run '^$' -bench . -benchmem ./internal/api ./internal/database
