#!/usr/bin/env bash
# Builds discard their patched module copies. Prepare a fresh, authenticated
# copy for each suite instead of globbing an artifact tree for a stale modfile.
set -euo pipefail
scratch=$(mktemp -d "$RUNNER_TEMP/dzc-test-module.XXXXXXXX")
trap 'rm -rf -- "$scratch"' EXIT
modfile=$(dist/dzc-dev mygo prepare "$scratch" | jq -er '.modfile')
test -f "$modfile"
go -C frontends/dzc-surface test -mod=readonly -modfile="$modfile" -timeout 4m -count=1 -v "$@"
