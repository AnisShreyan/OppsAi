#!/usr/bin/env bash
set -euo pipefail
source "$(/usr/bin/dirname -- "$0")/release.sh"
release_main uninstall "$@"
