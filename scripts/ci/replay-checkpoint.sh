# Keep parameterless installer replays independent of the candidate and of
# mutable channels. Do not fill in a partial request or change its attempt.
if [[ $DZC_RELEASE_MODE == replay-windows-arm64 || $DZC_RELEASE_MODE == replay-windows-candidate ]]; then
  if [[ -z $ORIGINAL_TAG && -z $ORIGINAL_RUN && $ORIGINAL_ATTEMPT == 1 ]]; then
    ORIGINAL_TAG=v0.4.4
    ORIGINAL_RUN=52519931503
  fi
fi
