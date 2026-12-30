#!/usr/bin/env bash
# Run from the checkout root. Only the caller on the host signs the results.
set -euo pipefail
tools=${DZC_GTK_SDK:-${XDG_CACHE_HOME:-$HOME/.cache}/dezirclip-gtk-0.4.4}
common=(--rm --user "$(id -u):$(id -g)" -e HOME=/tmp -e APPIMAGE_EXTRACT_AND_RUN=1)
case "${1:-}" in
    helpers)
        target=$(rustc --print host-tuple)
        [[ $target == "$DZC_TARGET" && $target == "$(uname -m)-unknown-linux-gnu" ]]
        sysroot=$(rustc --print sysroot)
        cargo=${CARGO_HOME:-$HOME/.cargo}
        mkdir -p "$cargo/registry" "$cargo/git"
        docker run "${common[@]}" \
            -v "$PWD:$PWD" -w "$PWD" -v "$sysroot:$sysroot:ro" \
            -v "$PWD/dist/dzc-dev:/usr/local/bin/dzc-dev:ro" \
            -v "$cargo/registry:/cargo/registry" -v "$cargo/git:/cargo/git" \
            -e PATH="$sysroot/bin:/usr/local/bin:/usr/bin:/bin" \
            -e CARGO_NET_OFFLINE -e CARGO_BUILD_JOBS -e CARGO_PROFILE_RELEASE_LTO -e CARGO_PROFILE_RELEASE_CODEGEN_UNITS \
            -e DZC_TARGET -e DZC_BUILD_REVISION -e CI=true \
            "${DZC_APPIMAGE_BUILDER:?Missing Jammy SDK}" dzc-dev guard run bash scripts/compat/build-appimage.sh inside-helpers
        ;;
    inside-helpers)
        mkdir -p "$HOME/.cargo"
        ln -s /cargo/{git,registry} "$HOME/.cargo/"
        dzc-dev build --helpers-only --target "$DZC_TARGET"
        ;;
    mygo)
        deb=$(realpath "$2")
        dest=$(realpath "$3")
        test -x "$tools/runtime" && test -f "$tools/appdir/usr/lib/libgtk-4.so.1"
        docker run "${common[@]}" --network=none -v "$deb:/tmp/mygo.deb:ro" \
            -v "$PWD/dist/dzc-dev:/dzc-dev:ro" \
            -v "$dest:/output" \
            -v "$tools:/tools:ro" -v "$PWD/scripts/compat:/scripts:ro" \
            "${DZC_APPIMAGE_BUILDER:?Missing Jammy SDK}" /dzc-dev guard run bash /scripts/build-appimage.sh inside-mygo
        ;;
    inside-mygo)
        cd /tmp
        ARCH=$(uname -m)
        export ARCH
        case $ARCH in x86_64) label=amd64 ;; aarch64) label=aarch64 ;; *) exit 1 ;; esac
        version=$(dpkg-deb -f mygo.deb Version | tr "~" "-")
        export OUTPUT="/output/DezirClip-MyGo_${version}_${label}.AppImage"
        dpkg-deb -x mygo.deb AppDir
        # Adding an ELF section after linking can corrupt a Go executable.
        readelf -d AppDir/usr/lib/DezirClip-MyGo/dzc-desktop | grep -F '[$ORIGIN/..:$ORIGIN]'
        # Only the private dependency allowlist has prelinked relative RUNPATHs.
        # No LD_LIBRARY_PATH leaks into launched applications.
        cp -a /tools/appdir/. AppDir/
        cat > AppDir/AppRun <<'RUN'
#!/bin/sh
set -eu
base="$(dirname "$(readlink -f "$0")")"
export XDG_DATA_DIRS="$base/usr/share:${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
# Preserve the mount until the CLI and its matching preview renderer exit.
if [ "${1-}" = --dzc ]; then
    shift
    exec "$base/usr/lib/DezirClip-MyGo/dzc" "$@"
fi
exec "$base/usr/bin/dezirclip-mygo" "$@"
RUN
        chmod +x AppDir/AppRun
        ln -s usr/share/applications/DezirClip-MyGo.desktop AppDir/DezirClip-MyGo.desktop
        ln -s usr/share/icons/hicolor/128x128/apps/dezirclip-mygo.png AppDir/dezirclip-mygo.png
        ln -s dezirclip-mygo.png AppDir/.DirIcon
        desktop-file-validate AppDir/DezirClip-MyGo.desktop
        offset=$(stat -c %s /tools/runtime)
        [[ $offset == "$(/tools/runtime --appimage-offset)" ]]
        mksquashfs AppDir payload.squashfs -noappend -all-root -no-xattrs -comp zstd -b 131072 -no-progress
        cat /tools/runtime payload.squashfs > "$OUTPUT"
        cmp -n "$offset" /tools/runtime "$OUTPUT"
        chmod +x "$OUTPUT"
        test -x "$OUTPUT"
        ;;
    *) echo "usage: $0 helpers | mygo DEB OUTPUT_DIR" >&2; exit 2 ;;
esac
