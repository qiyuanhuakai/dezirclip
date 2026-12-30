#!/usr/bin/env bash
# Build dependency-only images. Tests mount authenticated inputs read-only and
# run with the network disabled. Never copy the source tree or runner secrets.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
ctx=$(mktemp -d)
trap 'rm -rf -- "$ctx"' EXIT
cp /etc/ssl/certs/ca-certificates.crt "$ctx/dzc-apt-ca.pem"
cp "$root/scripts/compat/apt-runtime-repositories.sh" "$ctx/"
build_image() {
    docker build --tag "dzc-upgrade-$1:local" --file - "$ctx"
}
build_image dpkg <<'DOCKER'
FROM ubuntu:24.04
COPY dzc-apt-ca.pem apt-runtime-repositories.sh /run/
SHELL ["/bin/bash", "-ec"]
RUN . /run/apt-runtime-repositories.sh && install_runtime_apt_packages \
    libgtk-4-1 libgstreamer1.0-0 gstreamer1.0-plugins-base gstreamer1.0-plugins-good \
    libx11-6 libxi6 libxrandr2 libxtst6 libdbus-1-3 xdg-utils
DOCKER
build_image rpm <<'DOCKER'
FROM fedora:44
RUN dnf -y --setopt=install_weak_deps=False install \
    gtk4 dbus-libs gstreamer1 gstreamer1-plugins-base gstreamer1-plugins-good \
    libX11 libXi libXrandr libXtst xdg-utils
DOCKER
# Only the published 0.3.3 packages still declare GTK 3 and WebKitGTK.
# Exercise their actual dependency resolution, without making the clean
# candidate and 0.4.4 tests depend on a retired desktop runtime.
build_image dpkg033 <<'DOCKER'
FROM dzc-upgrade-dpkg:local
SHELL ["/bin/bash", "-ec"]
RUN . /run/apt-runtime-repositories.sh && install_runtime_apt_packages \
    libgtk-3-0t64 libwebkit2gtk-4.1-0
DOCKER
build_image rpm033 <<'DOCKER'
FROM dzc-upgrade-rpm:local
RUN dnf -y --setopt=install_weak_deps=False install gtk3 webkit2gtk4.1
DOCKER
if [[ $(uname -m) == x86_64 ]]; then
    [[ $DZC_ARCH_BUILDER_IMAGE =~ ^archlinux:base-devel@sha256:[0-9a-f]{64}$ ]]
    { echo "FROM $DZC_ARCH_BUILDER_IMAGE"; cat <<'DOCKER'
RUN printf '%s\n' 'Server = https://losangeles.mirror.pkgbuild.com/$repo/os/$arch' \
   'Server = https://london.mirror.pkgbuild.com/$repo/os/$arch' >> /etc/pacman.d/mirrorlist && \
   pacman -Syu --noconfirm --needed gtk4 xdg-utils libx11 libxi libxrandr libxtst \
     gst-plugins-base gst-plugins-good dbus
DOCKER
    } | build_image pacman
fi
