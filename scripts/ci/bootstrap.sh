#!/usr/bin/env bash
set -euo pipefail
exe=dist/dzc-dev
if [[ "${RUNNER_OS:-}" == Windows ]]; then exe+=.exe; fi
mkdir -p dist
CGO_ENABLED=0 GOWORK=off go -C tools build -mod=readonly -o "../$exe" ./cmd/dzc-dev
"$exe" guard install "$RUNNER_TEMP/dzc-guard"
printf '%s\n' "$RUNNER_TEMP/dzc-guard" >> "$GITHUB_PATH"
