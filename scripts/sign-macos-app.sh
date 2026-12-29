#!/usr/bin/env bash
set +x
set -euo pipefail
umask 077

app="${RUNNER_TEMP:?}/DezirClip.app"
helper="$app/Contents/Helpers/dzc-darwin-host"
cli="$app/Contents/Helpers/dzc"
library="$app/Contents/Frameworks/libdzc_native.dylib"
bundle=io.github.qiyuanhuakai.dezirclip.mygo
team=${MACOS_TEAM_ID:-}
p12=${MACOS_DEVELOPER_ID_P12:-}
password=${MACOS_DEVELOPER_ID_PASSWORD:-}
unset MACOS_TEAM_ID MACOS_DEVELOPER_ID_P12 MACOS_DEVELOPER_ID_PASSWORD

if [[ -z "$team$p12$password" ]]; then
  echo "Signing the application ad hoc. macOS permissions may need renewal after updating."
  signing=(--sign -)
else
  # Partial configuration must not turn a previously signed release into an
  # ad hoc update. Only the tag workflow supplies signing material.
  if [[ ${GITHUB_REF_TYPE:-} != tag || ! "$team" =~ ^[A-Z0-9]{10}$ || -z "$p12" || -z "$password" ]]; then
    echo "Developer ID requires a tag, password-protected P12 and matching team ID" >&2
    exit 1
  fi
  private=$(mktemp -d "$RUNNER_TEMP/dzc-sign.XXXXXXXX")
  keychain="$private/sign.keychain-db"
  cleanup() {
    /usr/bin/security delete-keychain "$keychain" >/dev/null 2>&1 || true
    rm -f "$private/identity.p12" "$keychain"
    rmdir "$private"
  }
  trap cleanup EXIT
  printf '%s' "$p12" | /usr/bin/base64 -D > "$private/identity.p12"
  unset p12
  unlock=$(/usr/bin/uuidgen)
  /usr/bin/security create-keychain -p "$unlock" "$keychain"
  /usr/bin/security unlock-keychain -p "$unlock" "$keychain"
  /usr/bin/security import "$private/identity.p12" -P "$password" -k "$keychain" -T /usr/bin/codesign >/dev/null
  unset password
  rm -f "$private/identity.p12"
  /usr/bin/security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$unlock" "$keychain" >/dev/null
  unset unlock
  identity=$(/usr/bin/security find-identity -v -p codesigning "$keychain" |
    /usr/bin/awk -v suffix="($team)\"" '/"Developer ID Application: / && index($0, suffix) {print $2}')
  if [[ ! "$identity" =~ ^[A-Fa-f0-9]{40}$ ]]; then
    echo 'Expected one valid Developer ID Application identity for this team' >&2
    exit 1
  fi
  signing=(--sign "$identity" --keychain "$keychain" --timestamp)
fi

/usr/bin/codesign --force "${signing[@]}" --options runtime --identifier "$bundle.native" "$library"
/usr/bin/codesign --force "${signing[@]}" --options runtime --identifier "$bundle.host" "$helper"
/usr/bin/codesign --force "${signing[@]}" --options runtime --identifier "$bundle.cli" "$cli"
/usr/bin/codesign --force "${signing[@]}" --options runtime --identifier "$bundle" "$app"
if [[ -n "$team" ]]; then
  issuer="anchor apple generic and certificate leaf[subject.OU] = \"$team\" and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"
  /usr/bin/codesign --verify --strict -R="identifier \"$bundle.native\" and $issuer" "$library"
  /usr/bin/codesign --verify --strict -R="identifier \"$bundle.host\" and $issuer" "$helper"
  /usr/bin/codesign --verify --strict -R="identifier \"$bundle.cli\" and $issuer" "$cli"
  /usr/bin/codesign --verify --strict -R="identifier \"$bundle\" and $issuer" "$app"
fi
