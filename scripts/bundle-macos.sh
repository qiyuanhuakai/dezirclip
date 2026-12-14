#!/usr/bin/env bash
set -euo pipefail
version=$(node -p 'require("./package.json").version')
source=$(git rev-parse HEAD)
test "$source" = "$DZC_BUILD_REVISION"
test -z "$(git status --porcelain)"
app="$RUNNER_TEMP/DezirClip.app"
output="$RUNNER_TEMP/macos-release"
mkdir -p "$app/Contents/"{MacOS,Helpers,Resources} "$output"
cp src-tauri/icons/icon.icns "$app/Contents/Resources/DezirClip.icns"
case "$DZC_MAC_TARGET:$(uname -m)" in
  darwin-aarch64:arm64) arch=aarch64 ;;
  darwin-x86_64:x86_64) arch=x86_64; export GOAMD64=v1 ;;
  *) echo 'The DMG must run on a matching native runner' >&2; exit 1 ;;
esac
target="$arch-apple-darwin"
node scripts/build-surface.mjs --desktop --target "$target"
cargo build --locked --release -p dzc-host --features darwin-helper --bin dzc-darwin-host --target "$target"
cp "artifacts/dzc-desktop/$target/dzc-desktop" "$app/Contents/MacOS/DezirClip"
cp "target/$target/release/dzc-darwin-host" "$app/Contents/Helpers/dzc-darwin-host"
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
codesign --force --sign - --options runtime --identifier io.github.qiyuanhuakai.dezirclip.mygo.host "$app/Contents/Helpers/dzc-darwin-host"
codesign --force --sign - --options runtime "$app"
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
for file in MacOS/DezirClip Helpers/dzc-darwin-host; do
  test "$(lipo -archs "$bundle/Contents/$file")" = "$(uname -m)"
done
bin="$bundle/Contents/MacOS/DezirClip"
"$bin" --build-info | jq -e --arg rev "$source" --arg ver "$version" --arg target "$target" \
  '.target == $target and .source_revision == $rev and .component_version == $ver and .source_state == "verified_checkout"'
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
fi
python3 - "$bin" <<'PY'
import os, subprocess, sys
from pathlib import Path
binary = sys.argv[1]
if os.getenv("GITHUB_ACTIONS") == "true" and os.getenv("RUNNER_ENVIRONMENT") == "github-hosted":
    root = Path(os.environ["RUNNER_TEMP"])
    result = root / "dzc-editor-result.txt"
    result.unlink(missing_ok=True)
    with subprocess.Popen([root / "dzc-paste-editor", result]) as editor:
        try:
            env = dict(os.environ, DZC_TEST_EDITOR_PID=str(editor.pid), DZC_TEST_EDITOR_OUTPUT=str(result))
            subprocess.run([binary, '--verify-bundle'], check=True, timeout=180, env=env)
        finally:
            editor.terminate()
else:
    subprocess.run([binary, '--verify-bundle'], check=True, timeout=180)
PY
