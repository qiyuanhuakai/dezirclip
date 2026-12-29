#!/usr/bin/env bash
# Invoked only inside the offline, disposable image by dzc-dev test.
set -euo pipefail
[[ $PWD == /fixture && $HOME == /home/fixture && -f /.dockerenv &&
    -z ${DISPLAY:-} && -z ${WAYLAND_DISPLAY:-} && -n $DBUS_SESSION_BUS_ADDRESS ]]
export LANG=C.UTF-8 XDG_RUNTIME_DIR=/fixture/run XDG_SESSION_TYPE=wayland XDG_CURRENT_DESKTOP=KDE DEZIRCLIP_RUN_WAYLAND_SMOKE_TESTS=1 GTK_A11Y=atspi GDK_BACKEND=wayland MYGO_GPU=0 LIBGL_ALWAYS_SOFTWARE=1
mkdir -m700 run profile data config cache
echo 'private synthetic clipboard only' >run/dezirclip-isolated-wayland-fixture
echo 'synthetic file URI fixture' >synthetic-file.txt
# Run a user-owned copy without the optional scheduling capability.
cp /usr/bin/kwin_wayland .
./kwin_wayland --version
./kwin_wayland --virtual --no-lockscreen --no-kactivities --width 1280 --height 720 --socket wayland-fixture >/fixture/kwin.log 2>&1 &
pid=$!
trap 'kill "$pid" || true; tail -15 /fixture/kwin.log' EXIT
export WAYLAND_DISPLAY=wayland-fixture
for _ in {1..100};do [[ ! -S $XDG_RUNTIME_DIR/$WAYLAND_DISPLAY ]] || break;kill -0 $pid;sleep 0.1;done
[[ -S $XDG_RUNTIME_DIR/$WAYLAND_DISPLAY ]]
./dev test private-session wayland-desktop kwin
