#!/usr/bin/env bash
set -euo pipefail
test "$GITHUB_ACTIONS" = true
test "$RUNNER_ENVIRONMENT" = github-hosted
test ! -e "$HOME/Library/Application Support/DezirClip/profile"
saved=$(security default-keychain -d user | awk -F '"' '{print $2}')
test -n "$saved"
keychain="$RUNNER_TEMP/install.keychain-db"
password=$(uuidgen)
security create-keychain -p "$password" "$keychain"
trap 'security default-keychain -d user -s "$saved"; security delete-keychain "$keychain"' EXIT
security unlock-keychain -p "$password" "$keychain"
security default-keychain -d user -s "$keychain"

bundle="$RUNNER_TEMP/checked/DezirClip.app"
bin="$bundle/Contents/MacOS/DezirClip"
# Exercise LaunchServices as well as the direct verification entry point.
open -n --stderr "$RUNNER_TEMP/launch-errors" "$bundle"
sleep 6
cat "$RUNNER_TEMP/launch-errors"
pid=$(pgrep -f "^$bin( |$)")
host=$(pgrep -P "$pid" -f "dzc-darwin-host")
kill -TERM "$pid"

for ((i=0;i<100;i++)); do
  if ! kill -0 "$host" 2>/dev/null; then break; fi
  sleep 0.1
done
if kill -0 "$host" 2>/dev/null; then echo "Host did not exit"; exit 1; fi
export DZC_TEST_MAC_APP="$bundle"
mods=("$PWD"/artifacts/dzc-desktop/"${DZC_MAC_TARGET#darwin-}-apple-darwin"/.mygo-build-*/surface.mod)
cd frontends/dzc-surface
go test -modfile="${mods[0]}" -timeout 4m -count=1 -v ./cmd/dzc-desktop \
  -run '^(TestMacUpdateRollback|TestSignedMacDMG|TestNativeTagBatchAndBulkRevealAreIndependent|TestNativeTagRevealRejectsRetiredPageOrSession|TestNativePrivacyExclusionsStayInlineAndCustomRulesExpand|TestNativePrivacyExclusionDraftSurvivesSettingsCloseWhileBusy|TestNativeHistoryExplainsSourceExclusionPause|TestMacCaptureRecovery.*)$'
