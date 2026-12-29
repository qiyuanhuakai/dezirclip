#!/usr/bin/env bash
set -euo pipefail
packages=(libpipewire-0.3-dev libgbm-dev libx11-dev libxi-dev libxrandr-dev libxtst-dev libdbus-1-dev
  libegl-dev libwayland-dev libfontconfig1-dev libfreetype-dev libgtk-4-1 pkg-config)
case "$1" in
  desktop)
    packages+=(xvfb xauth dbus-x11 openbox xclip x11-utils pulseaudio pulseaudio-utils
      at-spi2-core gnome-keyring tesseract-ocr tesseract-ocr-eng ffmpeg
      gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav libgtk-3-dev
      bubblewrap xdg-utils fonts-noto-cjk sway wtype wl-clipboard zsh fish
      librsvg2-dev wayland-protocols libgl1-mesa-dri)
    ;;
  rust) packages+=(xvfb xauth dbus-daemon) ;;
  package) packages+=(zsync rpm cpio squashfs-tools libarchive-tools patchelf) ;;
  runtime) packages=(bubblewrap zsync rpm cpio squashfs-tools libarchive-tools xvfb xauth
      dbus-x11 at-spi2-core xclip openbox libgtk-4-1 fonts-noto-cjk xdg-utils
      libpipewire-0.3-0 libgstreamer1.0-0 gstreamer1.0-plugins-base gstreamer1.0-plugins-good) ;;
  *) exit 2 ;;
esac
network=(-o Acquire::Retries=2 -o Acquire::http::Timeout=15 -o Acquire::https::Timeout=20)
install_libraries() {
  sudo apt-get "${network[@]}" "$@" update -qq &&
    sudo apt-get "${network[@]}" "$@" install -y --no-install-recommends "${packages[@]}"
}
# Prefer the primary Ubuntu mirror on amd64. Keep the image's ports list on Arm.
source_list=/etc/apt/sources.list.d/ubuntu.sources
if [[ $(uname -m) == x86_64 && -f $source_list ]]; then
  fast="$RUNNER_TEMP/native.sources"
  sed -E -e 's|^URIs: .*apt-mirrors[.]txt.*$|URIs: https://archive.ubuntu.com/ubuntu/|' \
    -e 's|^URIs: https?://([^/ ]+[.])?archive[.]ubuntu[.]com/ubuntu/?[[:space:]]*$|URIs: https://archive.ubuntu.com/ubuntu/|' \
    -e 's|^URIs: http://security[.]ubuntu[.]com/ubuntu/?[[:space:]]*$|URIs: https://security.ubuntu.com/ubuntu/|' "$source_list" > "$fast"
  if install_libraries -o "Dir::Etc::sourcelist=$fast" -o Dir::Etc::sourceparts=-; then exit 0; fi
fi
install_libraries
