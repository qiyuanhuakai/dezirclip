#!/usr/bin/env bash
# Keep all downloaded executables outside the signing step.
set -euo pipefail
arch=$(uname -m)
case "$arch" in
    x86_64)
        deploy=c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d
        runtime=617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46 ;;
    aarch64)
        deploy=620095110d693282b8ebeb244a95b5e911cf8f65f76c88b4b47d16ae6346fcff
        runtime=9a72a744d221576c9347ec074243acc5c3c7568896b12714e0e82e9f0bf47900 ;;
    *) exit 1 ;;
esac
dir=${XDG_CACHE_HOME:-$HOME/.cache}/dezirclip-appimage
mkdir -p "$dir"
cd "$dir"
fetch() {
    local name=$1 sha=$2 url=$3
    if ! printf '%s  %s\n' "$sha" "$name" | sha256sum --check --status 2>/dev/null; then
        curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 --max-time 120 -o "$name.part" "$url"
        printf '%s  %s\n' "$sha" "$name.part" | sha256sum --check --strict
        mv "$name.part" "$name"
    fi
    chmod +x "$name"
}
fetch linuxdeploy "$deploy" "https://github.com/linuxdeploy/linuxdeploy/releases/download/1-alpha-20251107-1/linuxdeploy-$arch.AppImage"
fetch runtime "$runtime" "https://github.com/AppImage/type2-runtime/releases/download/continuous/runtime-$arch"
