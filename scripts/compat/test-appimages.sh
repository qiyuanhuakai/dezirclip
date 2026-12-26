#!/usr/bin/env bash
# Exercise the actual signed bytes in a separate, offline Ubuntu 22.04 image.
set -euo pipefail
export LC_ALL=C

if [[ ${1:-} == session ]]; then
    image=$2
    export GDK_BACKEND=x11 APPIMAGE_EXTRACT_AND_RUN=1
    openbox --sm-disable >openbox.log 2>&1 &
    gtk=4
    # Use the actual AppImage entry and a path with spaces. These operations
    # must finish without ever opening the user's clipboard profile.
    (
        export DEZIRCLIP_DB_PATH="$PWD/no-profile/clipboard.db"
        "$image" --dzc theme init --template iris --directory -o "Iris project"
        "$image" --dzc theme pack "Iris project" -o "Iris sample.dzctheme"
        "$image" --dzc theme preview "Iris sample.dzctheme" --mode light --scene history \
            --width 1050 --time-ms 2400 -o "Iris preview"
        test -s "Iris preview/light-history.png"
        test -s "Iris preview/preview.json"
        test ! -e "$PWD/no-profile"
    )
    # A fresh, ordinary launch must present the main window without input.
    # A working shortcut can otherwise mask a desktop that starts hidden.
    deadline=$((SECONDS + 30))
    "$image" >desktop.log 2>&1 &
    app=$!
    trap 'kill "$app" 2>/dev/null || :; cat desktop.log' EXIT
    while (( SECONDS < deadline )); do
        kill -0 "$app" || exit 1
        if window=$(xdotool search --onlyvisible --name '^DezirClip$' | head -1) && [[ -n $window ]]; then
            pid=$(xdotool getwindowpid "$window")
            grep -m1 -F "/usr/lib/libgtk-$gtk.so." "/proc/$pid/maps"
            grep -m1 -F '/usr/lib/libglib-2.0.so.0' "/proc/$pid/maps"
            sleep 1
            kill -0 "$app"
            xwininfo -id "$window" | grep -F 'Map State: IsViewable'
            exit 0
        fi
        sleep 0.25
    done
    echo "No visible DezirClip window within 30 seconds of launching $image without arguments" >&2
    exit 1
fi

cd /tmp
[[ $(getconf GNU_LIBC_VERSION) == 'glibc 2.35' ]]
dpkg-query -W libgtk-4-1 libglib2.0-0
for variant in DezirClip-MyGo; do
    files=( /packages/"${variant}_"*.AppImage )
    [[ ${#files[@]} == 1 ]]
    work=$(mktemp -d)
    (
        cd "$work"
        image="$PWD/$(basename "${files[0]}")"
        install -m755 "${files[0]}" "$image"
        echo "Checking $(sha256sum "$image")"
        test -s "${files[0]}.zsync"
        "$image" --appimage-updateinfo | grep -F DezirClip-MyGo
        "$image" --appimage-extract >/dev/null
        if find squashfs-root -iname "libwebkit*" -o -iname "libgtk-3*.so*" | grep .; then exit 1; fi
        if [[ $variant == DezirClip-MyGo ]]; then
            readelf -Wd squashfs-root/usr/lib/DezirClip-MyGo/dzc-desktop |
                grep -F '(RUNPATH)' | grep -F '[$ORIGIN/..:$ORIGIN]'
        fi
        find squashfs-root -type f -exec file -N -F '|' {} + >types
        mapfile -t elf < <(sed -n '/| ELF /s/|.*//p' types)
        (( ${#elf[@]} > 0 ))
        readelf -WV "$image" "${elf[@]}" >versions
        for limit in GLIBC_2.35 GLIBCXX_3.4.30; do
            family=${limit%_*}
            highest=$( { echo "$limit"; grep -oE "${family}_[0-9.]+" versions || :; } | sort -Vu | tail -1 )
            [[ $highest == "$limit" ]] || { echo "$variant exceeds $limit: $highest" >&2; exit 1; }
        done
        if grep -q 'GLIBC_ABI_DT_RELR' versions; then echo "DT_RELR requires glibc 2.36" >&2; exit 1; fi
        export HOME=$PWD/home XDG_RUNTIME_DIR=$PWD/run
        mkdir -m 700 "$HOME" "$XDG_RUNTIME_DIR"
        timeout 90 xvfb-run -a dbus-run-session -- bash /test-appimages.sh session "$image"
    )
done
