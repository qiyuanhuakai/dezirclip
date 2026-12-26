#!/usr/bin/env bash
# Run from the checkout root. Only the caller on the host signs the results.
set -euo pipefail
tools=${XDG_CACHE_HOME:-$HOME/.cache}/tauri
common=(--rm --user "$(id -u):$(id -g)" -e HOME=/tmp -e APPIMAGE_EXTRACT_AND_RUN=1)
case "${1:-}" in
    tauri)
        target=$(rustc --print host-tuple)
        [[ $target == "$TAURI_ENV_TARGET_TRIPLE" && $target == "$(uname -m)-unknown-linux-gnu" ]]
        sysroot=$(rustc --print sysroot)
        cargo=${CARGO_HOME:-$HOME/.cargo}
        mkdir -p "$tools" "$cargo/registry" "$cargo/git"
        docker run "${common[@]}" \
            -v "$PWD:$PWD" -w "$PWD" -v "$sysroot:$sysroot:ro" \
            -v "$(command -v node):/usr/local/bin/node:ro" \
            -v "$cargo/registry:/cargo/registry" -v "$cargo/git:/cargo/git" \
            -v "$tools:/tmp/.cache/tauri" -e PATH="$sysroot/bin:/usr/local/bin:/usr/bin:/bin" \
            -e CARGO_PROFILE_RELEASE_LTO -e CARGO_PROFILE_RELEASE_CODEGEN_UNITS \
            -e TAURI_ENV_TARGET_TRIPLE -e DZC_BUILD_REVISION -e CI=true \
            "${DZC_APPIMAGE_BUILDER:?Missing Jammy SDK}" bash scripts/compat/build-appimage.sh inside-tauri
        ;;
    inside-tauri)
        mkdir -p "$HOME/.cargo"
        ln -s /cargo/{git,registry} "$HOME/.cargo/"
        node scripts/prepare-tauri-sidecars.mjs --with-desktop --release --phase bundle
        dir="/usr/lib/$(gcc -print-multiarch)"
        test -f "$dir/libgtk-layer-shell.so.0"
        override=$(cat <<JSON
{"build":{"beforeBundleCommand":null},"bundle":{"createUpdaterArtifacts":false,
 "linux":{"appimage":{"files":{
 "usr/lib/libgtk-layer-shell.so.0":"$dir/libgtk-layer-shell.so.0",
 "usr/share/doc/libgtk-layer-shell0/copyright":"/usr/share/doc/libgtk-layer-shell0/copyright"
 }}}}}
JSON
)
        node node_modules/@tauri-apps/cli/tauri.js bundle --ci --target "$TAURI_ENV_TARGET_TRIPLE" \
            --features tauri/custom-protocol --config src-tauri/tauri.sidecars.json \
            --bundles deb,appimage --config "$override"
        cp -a /opt/dzc-gtk/layer-shell/. "target/$TAURI_ENV_TARGET_TRIPLE/release/"
        ;;
    mygo)
        deb=$(realpath "$2")
        dest=$(realpath "$3")
        tauri=( "target/$(rustc --print host-tuple)/release/bundle/appimage/"*.AppImage )
        [[ ${#tauri[@]} == 1 && -x ${tauri[0]} ]]
        # Reuse the same Type 2 runtime and linuxdeploy as the Tauri CLI.
        # No tool, runtime or GTK download is allowed during Native packaging.
        docker run "${common[@]}" --network=none -v "$deb:/tmp/mygo.deb:ro" \
            -v "$dest:/output" -v "$PWD/${tauri[0]}:/tmp/tauri.AppImage:ro" \
            -v "$tools:/tools:ro" -v "$PWD/scripts/compat:/scripts:ro" \
            "${DZC_APPIMAGE_BUILDER:?Missing Jammy SDK}" bash /scripts/build-appimage.sh inside-mygo
        ;;
    inside-mygo)
        cd /tmp
        prefix=/opt/dzc-gtk
        ARCH=$(uname -m)
        export ARCH
        case $ARCH in x86_64) label=amd64 ;; aarch64) label=aarch64 ;; *) exit 1 ;; esac
        version=$(dpkg-deb -f mygo.deb Version)
        export OUTPUT="/output/DezirClip-MyGo_${version}_${label}.AppImage"
        export LDAI_RUNTIME_FILE=/tmp/runtime
        head -c "$(./tauri.AppImage --appimage-offset)" tauri.AppImage > "$LDAI_RUNTIME_FILE"
        dpkg-deb -x mygo.deb AppDir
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
exec "$base/usr/bin/dezirclip-mygo" "$@"
RUN
        chmod +x AppRun
        PATH="/tools:$PATH" LD_LIBRARY_PATH="$prefix/lib" NO_STRIP=1 \
            "/tools/linuxdeploy-07333c6-$ARCH.AppImage" --appdir="$PWD/AppDir" \
            --custom-apprun="$PWD/AppRun" --deploy-deps-only="$PWD/AppDir/usr/lib/DezirClip-MyGo" \
            --library="$prefix/lib/libgtk-4.so.1" --library="$prefix/lib/libwayland-client.so.0" \
            --library="$prefix/lib/libwayland-cursor.so.0" --library="$prefix/lib/libwayland-egl.so.1" \
            --output appimage
        test -x "$OUTPUT"
        ;;
    *) echo "usage: $0 tauri | mygo DEB OUTPUT_DIR" >&2; exit 2 ;;
esac
