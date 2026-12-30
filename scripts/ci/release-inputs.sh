#!/usr/bin/env bash
# Validate before scheduling any producers. Read-only replays must not fall
# through to an empty mode (reserved for the original tag push).
set -euo pipefail
review=false
source=false
products=false
if [[ $GITHUB_EVENT_NAME == push ]]; then
  [[ -z $DZC_RELEASE_MODE && $GITHUB_REF_TYPE == tag ]]
  dist/dzc-dev version check "$GITHUB_REF_NAME"
  review=$(dist/dzc-dev release policy --tag "$GITHUB_REF_NAME")
  [[ $review == true || $review == false ]]
  source=true
  products=true
else
  [[ $GITHUB_EVENT_NAME == workflow_dispatch ]]
  source scripts/ci/replay-checkpoint.sh
  case "$DZC_RELEASE_MODE" in
    verify-source-candidate|verify-standalone-candidate|verify-release-builds)
      [[ -z $ORIGINAL_RUN && $ORIGINAL_ATTEMPT == 1 && -z $ORIGINAL_TAG ]]
      dist/dzc-dev version check
      if [[ $DZC_RELEASE_MODE != verify-standalone-candidate ]]; then source=true; fi
      if [[ $DZC_RELEASE_MODE == verify-release-builds ]]; then products=true; fi
      ;;
    verify-rehearsed-runtime|verify-published-seal|replay-release-recovery|replay-windows-candidate|replay-windows-arm64|replay-linux-runtime|resume-dual-draft|sync-dual-channel|publish-preview-without-macos)
      [[ $ORIGINAL_RUN =~ ^[1-9][0-9]+$ && $ORIGINAL_ATTEMPT =~ ^[1-9][0-9]*$ ]]
      if [[ $DZC_RELEASE_MODE == verify-rehearsed-runtime ]]; then
        [[ -z $ORIGINAL_TAG ]]
      else
        [[ $ORIGINAL_TAG =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-z]+\.[0-9]+)?$ ]]
        if [[ $ORIGINAL_TAG == v0.4.4 && ( $DZC_RELEASE_MODE == replay-windows-arm64 || $DZC_RELEASE_MODE == replay-windows-candidate ) ]]; then
          [[ $ORIGINAL_RUN == 52519931503 && $ORIGINAL_ATTEMPT == 1 ]]
        elif [[ $DZC_RELEASE_MODE != verify-published-seal && $DZC_RELEASE_MODE != replay-release-recovery ]]; then
          [[ $GITHUB_REF_TYPE == tag && $GITHUB_REF_NAME == "$ORIGINAL_TAG" ]]
          dist/dzc-dev version check "$ORIGINAL_TAG"
        fi
      fi
      ;;
    *) exit 2 ;;
  esac
fi
printf 'source=%s\nproducts=%s\nreview=%s\n' "$source" "$products" "$review" >> "$GITHUB_OUTPUT"
if [[ $review == true ]]; then
  echo "Keep the verified preview draft for independent resume-dual-draft review." >> "$GITHUB_STEP_SUMMARY"
fi
