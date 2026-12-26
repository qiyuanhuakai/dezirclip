#!/usr/bin/env bash
set -euo pipefail
version=$(node -p 'require("./package.json").version')
source=$(git rev-parse HEAD)
test "$source" = "$DZC_BUILD_REVISION"
test -z "$(git status --porcelain)"
app="$RUNNER_TEMP/DezirClip.app"
output="$RUNNER_TEMP/macos-release"
case "$DZC_MAC_TARGET:$(uname -m)" in
  darwin-aarch64:arm64) arch=aarch64 ;;
  darwin-x86_64:x86_64) arch=x86_64; export GOAMD64=v1 ;;
  *) echo 'The DMG must run on a matching native runner' >&2; exit 1 ;;
esac
target="$arch-apple-darwin"
build_app() {
  mkdir -p "$app/Contents/"{MacOS,Helpers,Resources}
  cp packaging/icons/icon.icns "$app/Contents/Resources/DezirClip.icns"
  node scripts/build-surface.mjs --desktop --target "$target"
  cargo build --locked --release -p dzc-host -p dzc-cli --features dzc-host/darwin-helper,dzc-cli/offline-tools \
    --bin dzc-darwin-host --bin dzc-offline --target "$target"
  cp "artifacts/dzc-desktop/$target/dzc-desktop" "$app/Contents/MacOS/DezirClip"
  cp "target/$target/release/dzc-darwin-host" "$app/Contents/Helpers/dzc-darwin-host"
  cp "target/$target/release/dzc-offline" "$app/Contents/Helpers/dzc"
  python3 - "$app" "$version" "$source" <<'PY'
import plistlib, sys
app, version, revision = sys.argv[1:]
with open(app + '/Contents/Info.plist', 'wb') as file:
    plistlib.dump(dict(CFBundleExecutable='DezirClip', CFBundleName='DezirClip',
        CFBundleIdentifier='io.github.qiyuanhuakai.dezirclip.mygo', CFBundlePackageType='APPL',
        CFBundleVersion=version.split('-')[0], CFBundleShortVersionString=version.split('-')[0],
        CFBundleIconFile='DezirClip.icns', LSMinimumSystemVersion='13.0', LSUIElement=True,
        CFBundleDevelopmentRegion="en", CFBundleLocalizations=["en","zh-Hans","zh-Hant"],
        NSHighResolutionCapable=True, DezirClipCoreVersion=version, DezirClipSource=revision), file)
PY
  plutil -lint "$app/Contents/Info.plist"
  cargo run --locked --release --target "$target" -p dzc-host --features darwin-helper --example darwin_pasteboard_check
}
# Keep the signing identity out of build tools, the editor and the test app.
case "${1:-all}" in
  build) build_app; exit 0 ;;
  package) ;;
  all) build_app; bash scripts/sign-macos-app.sh ;;
  *) echo 'Expected build, package or all' >&2; exit 1 ;;
esac
codesign --verify --deep --strict "$app"
mkdir -p "$output"
dmg="$output/DezirClip-MyGo_${version}_${arch}.dmg"
stage="$RUNNER_TEMP/dmg-root"
mount="$RUNNER_TEMP/dmg-check"
mkdir "$stage" "$mount"
ditto "$app" "$stage/DezirClip.app"
ln -s /Applications "$stage/Applications"
# Limit retries to creating the new image in the runner's staging area.
# Verification, mounting, signing and actual app launch must each succeed.
for attempt in 1 2 3; do
  if hdiutil create -ov -fs HFS+ -volname DezirClip -srcfolder "$stage" -format UDZO "$dmg"; then
    break
  fi
  echo "DMG creation failed on attempt $attempt for $arch" >&2
  if [[ "$attempt" == 3 ]]; then exit 1; fi
  sleep "$((attempt * 2))"
done
hdiutil verify "$dmg"
hdiutil attach -readonly -nobrowse -noautoopen -mountpoint "$mount" "$dmg"
trap 'hdiutil detach "$mount"' EXIT
test "$(readlink "$mount/Applications")" = /Applications
bundle="$RUNNER_TEMP/checked/DezirClip.app"
ditto "$mount/DezirClip.app" "$bundle"
hdiutil detach "$mount"
trap - EXIT
codesign --verify --deep --strict "$bundle"
for file in MacOS/DezirClip Helpers/dzc-darwin-host Helpers/dzc; do
  test "$(lipo -archs "$bundle/Contents/$file")" = "$(uname -m)"
done
bin="$bundle/Contents/MacOS/DezirClip"
"$bin" --build-info | jq -e --arg rev "$source" --arg ver "$version" --arg target "$target" \
  '.target == $target and .source_revision == $rev and .component_version == $ver and .source_state == "verified_checkout"'
cli="$bundle/Contents/Helpers/dzc"
"$cli" build-info --json | jq -e --arg rev "$source" --arg ver "$version" --arg target "$target" \
  '.component == "cli" and .target == $target and .source_revision == $rev and .component_version == $ver and .source_state == "verified_checkout"'
sample=$(mktemp -d "$RUNNER_TEMP/author.XXXXXXXX")
"$cli" theme init --template iris --directory -o "$sample/src"
"$cli" theme pack "$sample/src" -o "$sample/iris.dzctheme"
"$cli" theme validate "$sample/iris.dzctheme" --json | jq -e '.valid == true'
"$cli" theme preview "$sample/iris.dzctheme" --output "$sample/preview" --mode light --scene history --width 1024 --time-ms 2400
test -s "$sample/preview/light-history.png"
"$cli" profile list --directory "$sample" --json | jq -e '.recovery == []'
saved=$(security default-keychain -d user | awk -F '"' '{print $2}')
test -n "$saved"
keychain="$RUNNER_TEMP/bundle.keychain-db"
password=$(uuidgen)
security create-keychain -p "$password" "$keychain"
trap 'security default-keychain -d user -s "$saved"; security delete-keychain "$keychain"' EXIT
security unlock-keychain -p "$password" "$keychain"
security default-keychain -d user -s "$keychain"
# Use a deterministic in-memory AppKit drawing instead of capturing runner
# windows, which would require a Screen Recording grant in the CI account.
export DZC_TEST_SCREENSHOT="$RUNNER_TEMP/dzc-recognition.png"
swift - "$DZC_TEST_SCREENSHOT" <<'SWIFT'
import AppKit
let rect = NSRect(x: 0, y: 0, width: 840, height: 140)
let image = NSImage(size: rect.size)
image.lockFocus()
NSColor.white.setFill()
rect.fill()
("DEZIRCLIP VISION 2026" as NSString).draw(at: NSPoint(x: 34, y: 36),
    withAttributes: [.font: NSFont.systemFont(ofSize: 58), .foregroundColor: NSColor.black])
image.unlockFocus()
let bitmap = NSBitmapImageRep(data: image.tiffRepresentation!)!
try bitmap.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
SWIFT
if [[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted ]]; then
  swiftc scripts/macos-paste-editor.swift -o "$RUNNER_TEMP/dzc-paste-editor"
  export DZC_TEST_MAC_APP="$bundle"
  mods=("$PWD"/artifacts/dzc-desktop/"$target"/.mygo-build-*/surface.mod)
  cd frontends/dzc-surface
  go test -modfile="${mods[0]}" -timeout 4m -count=1 -v ./cmd/dzc-desktop ./internal/desktop/native -run '^(TestMacBundleWindow|TestMacPastePermissionRowLayout|TestQR.*)$'
else
  "$bin" --verify-bundle
fi
