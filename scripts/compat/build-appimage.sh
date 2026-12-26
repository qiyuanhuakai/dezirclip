#!/usr/bin/env bash
# Run from the checkout root. Only the caller on the host signs the results.
set -euo pipefail
tools=${XDG_CACHE_HOME:-$HOME/.cache}/dezirclip-appimage
common=(--rm --user "$(id -u):$(id -g)" -e HOME=/tmp -e APPIMAGE_EXTRACT_AND_RUN=1)
case "${1:-}" in
    helpers)
        target=$(rustc --print host-tuple)
        [[ $target == "$DZC_TARGET" && $target == "$(uname -m)-unknown-linux-gnu" ]]
        sysroot=$(rustc --print sysroot)
        cargo=${CARGO_HOME:-$HOME/.cargo}
        mkdir -p "$tools" "$cargo/registry" "$cargo/git"
        docker run "${common[@]}" \
            -v "$PWD:$PWD" -w "$PWD" -v "$sysroot:$sysroot:ro" \
            -v "$(command -v node):/usr/local/bin/node:ro" \
            -v "$cargo/registry:/cargo/registry" -v "$cargo/git:/cargo/git" \
            -e PATH="$sysroot/bin:/usr/local/bin:/usr/bin:/bin" \
            -e CARGO_PROFILE_RELEASE_LTO -e CARGO_PROFILE_RELEASE_CODEGEN_UNITS \
            -e DZC_TARGET -e DZC_BUILD_REVISION -e CI=true \
            "${DZC_APPIMAGE_BUILDER:?Missing Jammy SDK}" bash scripts/compat/build-appimage.sh inside-helpers
        ;;
    inside-helpers)
        mkdir -p "$HOME/.cargo"
        ln -s /cargo/{git,registry} "$HOME/.cargo/"
        node scripts/build-native.mjs --helpers-only --target "$DZC_TARGET"
        cp -a /opt/dzc-gtk/layer-shell/. "target/$DZC_TARGET/release/"
        ;;
    mygo)
        deb=$(realpath "$2")
        dest=$(realpath "$3")
        test -x "$tools/runtime" && test -x "$tools/linuxdeploy"
        docker run "${common[@]}" --network=none -v "$deb:/tmp/mygo.deb:ro" \
            -v "$dest:/output" \
            -v "$tools:/tools:ro" -v "$PWD/scripts/compat:/scripts:ro" \
            "${DZC_APPIMAGE_BUILDER:?Missing Jammy SDK}" bash /scripts/build-appimage.sh inside-mygo
        ;;
    inside-mygo)
        cd /tmp
        prefix=/opt/dzc-gtk
        ARCH=$(uname -m)
        export ARCH
        case $ARCH in x86_64) label=amd64 ;; aarch64) label=aarch64 ;; *) exit 1 ;; esac
        version=$(dpkg-deb -f mygo.deb Version | tr "~" "-")
        export OUTPUT="/output/DezirClip-MyGo_${version}_${label}.AppImage"
        dpkg-deb -x mygo.deb AppDir
        # Adding an ELF section after linking can corrupt a Go executable.
        readelf -d AppDir/usr/lib/DezirClip-MyGo/dzc-desktop | grep -F '[$ORIGIN/..:$ORIGIN]'
        cp -a "$prefix/doc/." AppDir/usr/share/doc/
        install -Dm644 "$prefix/share/glib-2.0/schemas/gschemas.compiled" \
            AppDir/usr/share/glib-2.0/schemas/gschemas.compiled
        # linuxdeploy sets relative RUNPATHs. Keep the private GTK stack
        # out of LD_LIBRARY_PATH in applications opened by the clipboard.
        cat > AppRun <<'RUN'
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
        chmod +x AppRun
        PATH="/tools:$PATH" LD_LIBRARY_PATH="$prefix/lib" NO_STRIP=1 \
            "/tools/linuxdeploy" --appdir="$PWD/AppDir" \
            --custom-apprun="$PWD/AppRun" --deploy-deps-only="$PWD/AppDir/usr/lib/DezirClip-MyGo" \
            --library="$prefix/lib/libgtk-4.so.1" --library="$prefix/lib/libwayland-client.so.0" \
            --library="$prefix/lib/libwayland-cursor.so.0" --library="$prefix/lib/libwayland-egl.so.1"
        test -x AppDir/AppRun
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
