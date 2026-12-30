#!/usr/bin/env bash
set -euo pipefail
source scripts/ci/replay-checkpoint.sh
flags=()
legacy=false
if [[ $ORIGINAL_TAG == v0.4.4 && ( $DZC_RELEASE_MODE == replay-windows-arm64 || $DZC_RELEASE_MODE == replay-windows-candidate ) ]]; then
  legacy=true
fi
if [[ $DZC_RELEASE_MODE == verify-release-builds || $DZC_RELEASE_MODE == verify-rehearsed-runtime ]]; then
  flags+=(--rehearsal)
fi
case "$1" in
  fetch)
    if [[ $GITHUB_EVENT_NAME == workflow_dispatch && $DZC_RELEASE_MODE != verify-release-builds ]]; then
      flags+=(--run-id "$ORIGINAL_RUN" --attempt "$ORIGINAL_ATTEMPT")
    fi
    for version in 0.3.3 0.4.4; do
      dist/dzc-dev release baseline --tag "v$version" --target "$DZC_PLATFORM" --dir "$RUNNER_TEMP/$version"
    done
    if [[ $legacy == true ]]; then exit 0; fi
    dist/dzc-dev release fetch --target "$DZC_PLATFORM" --dir "$RUNNER_TEMP/candidate" "${flags[@]}"
    ;;
  test)
    [[ -z ${GH_TOKEN:-} ]]
    if [[ $legacy == true ]]; then
      exec dist/dzc-dev release replay-windows-checkpoint --target "$DZC_PLATFORM" --tag "$ORIGINAL_TAG" \
        --run-id "$ORIGINAL_RUN" --attempt "$ORIGINAL_ATTEMPT" --dir "$RUNNER_TEMP" --out "$RUNNER_TEMP/runtime/receipt.json"
    fi
    dist/dzc-dev release attest --kind runtime --target "$DZC_PLATFORM" --dir "$RUNNER_TEMP/candidate" \
      --out "$RUNNER_TEMP/runtime/receipt.json" "${flags[@]}"
    ;;
  *) exit 2 ;;
esac
