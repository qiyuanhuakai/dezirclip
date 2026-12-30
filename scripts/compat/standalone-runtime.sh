#!/usr/bin/env bash
set -euo pipefail
if command -v dnf >/dev/null 2>&1; then
    . /source/scripts/compat/almalinux8-repositories.sh
    rpm -q dbus-libs libgcc >/dev/null || almalinux_dnf install -y dbus-libs libgcc >/dev/null
else
    . /source/scripts/compat/apt-runtime-repositories.sh
    install_runtime_apt_packages libdbus-1-3 libgcc-s1 >/dev/null
fi
getconf GNU_LIBC_VERSION
/dzc-dev guard run /dzc-dev --root /source verify package "$1" --revision "$2"
