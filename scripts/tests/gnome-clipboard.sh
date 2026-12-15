#!/usr/bin/env bash
# Developer-only. Never open the caller's display, home, clipboard or D-Bus.
set -euo pipefail
die() { echo "$*" >&2; exit 1; }

launch() {
    local cli="" desktop="" prefix="" image="" bin="/usr/lib/DezirClip-MyGo"
    while (( $# )); do
        case "$1" in
            --cli) cli=$(realpath -e "$2"); shift 2 ;;
            --desktop) desktop=$2; shift 2 ;;
            --appimage) prefix=/app; shift ;;
            --image) image=$2; shift 2 ;;
            *) die "Unexpected option $1" ;;
        esac
    done
    [[ -x "$cli" && -f "$cli" ]] || die "Use --cli /path/to/dzc"
    case "$desktop" in
        dezirclip) bin=/usr/bin ;;
        dzc-desktop|"") ;;
        *) die "Use --desktop dzc-desktop or --desktop dezirclip" ;;
    esac
    local here cli_dir dir="$prefix$bin" key path
    here=$(dirname "$(realpath -e "$0")")
    cli_dir=$(dirname "$cli")
    local -a files=("$cli" "$dir/dzc" "$cli_dir/dzc-service" "$dir/dzc-service"
        "$here/gnome-clipboard.sh" /opt/verify.sh "$here/gnome-clipboard.mjs" /opt/verify.mjs)
    if [[ -n "$desktop" ]]; then files+=("$cli_dir/$desktop" "$dir/$desktop"); fi
    local -a vars=(PATH "$dir:/usr/bin:/usr/sbin" HOME /home/test XDG_SESSION_TYPE wayland
        XDG_CURRENT_DESKTOP GNOME XDG_RUNTIME_DIR /tmp/runtime GDK_BACKEND wayland
        LIBGL_ALWAYS_SOFTWARE 1 LANG C.UTF-8 GSETTINGS_BACKEND dconf NO_AT_BRIDGE 1
        DEZIRCLIP_DB_PATH /home/test/.local/share/io.github.qiyuanhuakai.dezirclip/clipboard.db)
    local -a cmd
    if [[ -n "$image" ]]; then
        cmd=(docker run --rm --pull never --network none --user test --workdir /home/test
            --shm-size 512m --entrypoint /bin/bash)
    else
        cmd=(bwrap --unshare-all --die-with-parent --new-session --clearenv
            --ro-bind /usr/share /usr/share --ro-bind /usr/libexec /usr/libexec
            --ro-bind /etc /etc --ro-bind /sys /sys --dev /dev --proc /proc --symlink usr/bin /bin
            --symlink usr/lib /lib --tmpfs /tmp --dir /run --dir /var --dir /home/test --chdir /home/test)
        if [[ "$dir" == /usr/bin ]]; then
            # A read-only bind of /usr/bin cannot accept missing mount points
            # for the Tauri package. Stage its tools without touching the host.
            cmd+=(--ro-bind /usr/bin /opt/system-bin --tmpfs /usr/bin)
            for path in /usr/bin/*; do
                case "${path##*/}" in dezirclip|dzc|dzc-service) continue ;; esac
                cmd+=(--symlink "/opt/system-bin/${path##*/}" "$path")
            done
        else
            cmd+=(--ro-bind /usr/bin /usr/bin)
        fi
        if [[ -d /usr/lib64 ]]; then cmd+=(--ro-bind /usr/lib64 /usr/lib64 --symlink usr/lib64 /lib64); fi
        for path in /usr/lib/*; do
            if [[ -e "$path" && "$path" != /usr/lib/DezirClip-MyGo ]]; then cmd+=(--ro-bind "$path" "$path"); fi
        done
    fi
    for (( i=0; i<${#files[@]}; i+=2 )); do
        path=$(realpath -e "${files[i]}")
        if [[ -n "$image" ]]; then cmd+=(-v "$path:${files[i+1]}:ro")
        else cmd+=(--ro-bind "$path" "${files[i+1]}"); fi
    done
    if [[ -z "$image" && "$dir" == /usr/bin ]]; then cmd+=(--remount-ro /usr/bin); fi
    for (( i=0; i<${#vars[@]}; i+=2 )); do
        key=${vars[i]}
        if [[ -n "$image" ]]; then cmd+=(-e "$key=${vars[i+1]}")
        else cmd+=(--setenv "$key" "${vars[i+1]}"); fi
    done
    if [[ -n "$image" ]]; then cmd+=("$image"); else cmd+=(bash); fi
    # Fit Mutter Devkit 49's 1280x800 output and window chrome at 1:1.
    # Fedora's 640x480 Xvfb default scales the picture but not AT-SPI bounds.
    exec "${cmd[@]}" -ec 'mkdir -m 700 "$XDG_RUNTIME_DIR"
        timeout --foreground 240 xvfb-run -a -s "-screen 0 1290x856x24" -e /dev/stderr \
            dbus-run-session -- bash /opt/verify.sh --isolated "$@"
        exit $?' \
        bash "$desktop" "$prefix"
}

if [[ ${1:-} != --isolated ]]; then launch "$@"; fi
[[ "$0" == /opt/verify.sh && "$HOME" == /home/test && "$PWD" == "$HOME" &&
   "$XDG_RUNTIME_DIR" == /tmp/runtime && "$XAUTHORITY" == /tmp/xvfb-run.* &&
   -n "$DBUS_SESSION_BUS_ADDRESS" && -z ${WAYLAND_DISPLAY:-} &&
   "$DEZIRCLIP_DB_PATH" == "$HOME/.local/share/io.github.qiyuanhuakai.dezirclip/clipboard.db" ]] ||
    die "Requires a disposable session"
export DBUS_SYSTEM_BUS_ADDRESS="$DBUS_SESSION_BUS_ADDRESS"
desktop=$2
prefix=$3
uuid=dezirclip@qiyuanhuakai.github.io
extension="$HOME/.local/share/gnome-shell/extensions/$uuid"
for tool in gjs gnome-shell gnome-extensions xdotool sqlite3; do command -v "$tool" >/dev/null || die "Missing $tool in test image"; done
gsettings set org.gnome.desktop.input-sources sources "[('xkb', 'us')]"
gsettings set org.gnome.mutter center-new-windows true
gsettings set org.gnome.shell disable-user-extensions false
gsettings set org.gnome.shell enabled-extensions "['other-ext@test']"
gsettings set org.gnome.shell disabled-extensions "['different-ext@test']"
if gnome-shell --help | grep -q -- '--nested'; then
    mode=--nested
else
    mode=--devkit
    pipewire >pipewire.log 2>&1 &
    for i in {1..60}; do if [[ -S /tmp/runtime/pipewire-0 ]]; then break; fi; sleep .1; done
    wireplumber >wireplumber.log 2>&1 &
fi

start_shell() {
    env -u WAYLAND_DISPLAY GDK_BACKEND=x11 gnome-shell "$mode" --wayland --no-x11 \
        --wayland-display wayland-test >shell.log 2>&1 &
    shell=$!
    export WAYLAND_DISPLAY=wayland-test
    dbus-update-activation-environment WAYLAND_DISPLAY DBUS_SYSTEM_BUS_ADDRESS
    for i in {1..180}; do
        if [[ -S /tmp/runtime/wayland-test ]] && gdbus call --session --dest org.gnome.Shell \
            --object-path /org/gnome/Shell --method org.freedesktop.DBus.Properties.Get \
            org.gnome.Shell.Extensions ShellVersion >/dev/null 2>&1; then return; fi
        kill -0 "$shell" || break
        sleep .1
    done
    die "Shell did not start"
}

stop_shell() {
    if [[ -n ${shell:-} ]]; then
        kill "$shell" || true
        wait "$shell" || true
        unset shell
    fi
}
trap 'rc=$?; if (( rc )); then tail -25 shell.log; fi; stop_shell; exit "$rc"' EXIT

expect() {
    local result
    result=$(dzc desktop-tools "gnome-clipboard-$1")
    [[ "$result" == "\"$2\"" ]] || die "Expected $1 → $2, got $result"
}

gnome-shell --version
start_shell
expect status install
[[ ! -e "$extension" ]]
gsettings set org.gnome.shell disable-user-extensions true
expect enable globally_disabled
[[ ! -e "$extension" ]]
gsettings set org.gnome.shell disable-user-extensions false
if [[ -n "$desktop" ]]; then
    gjs -m /opt/verify.mjs setup "$mode" "$desktop" "$prefix"
else
    expect enable pending_login
    expect status pending_login
    expect disable disabled
    expect status disabled
    expect enable pending_login
    expect status pending_login
fi
[[ -f "$extension/extension.js" && -f "$extension/metadata.json" ]]
[[ $(gsettings get org.gnome.shell enabled-extensions) == "['other-ext@test', '$uuid']" ]]
[[ $(gsettings get org.gnome.shell disabled-extensions) == "['different-ext@test']" ]]
echo "Account setup and cancellation passed"
stop_shell
start_shell
if [[ -z "$desktop" ]]; then
    expect status enabled
    expect disable disabled
    expect status disabled
fi
gjs -m /opt/verify.mjs capture "$mode" "$desktop" "$prefix"
echo "Isolated GNOME verification passed"
