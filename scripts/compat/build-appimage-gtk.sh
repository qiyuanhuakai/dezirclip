#!/usr/bin/env bash
# Run only inside the Jammy builder. Use Ubuntu's patched sources, never
# install Noble binary packages or replace the system GTK/GLib.
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"
printf '%s\n' 'deb-src https://archive.ubuntu.com/ubuntu noble main universe' \
    'deb-src https://archive.ubuntu.com/ubuntu noble-updates main universe' \
    'deb-src https://archive.ubuntu.com/ubuntu noble-security main universe' > sources.list
sources=(-o Dir::Etc::sourcelist="$work/sources.list" -o Dir::Etc::sourceparts=-)
apt-get "${sources[@]}" update -qq
apt-get "${sources[@]}" source --only-source meson glib2.0 wayland wayland-protocols gtk4 pipewire

# libspa is header-only. The Rust bindings use the newer raw video flags,
# while the actual PipeWire client and every runtime library must link on Jammy.
cp -a pipewire-[0-9]*/spa/include/spa/. /usr/include/spa-0.2/spa/
prefix=/opt/dzc-gtk
mkdir -p "$prefix/bin" "$prefix/doc"
ln -s "$work"/meson-[0-9]*/meson.py "$prefix/bin/meson"
export PATH="$prefix/bin:$PATH"
export PKG_CONFIG_PATH="$prefix/lib/pkgconfig:$prefix/share/pkgconfig"
export LD_LIBRARY_PATH="$prefix/lib"

build() {
    local name=$1
    shift
    local src=( "$work/$name-"[0-9]*/ )
    meson setup "$name-build" "${src[0]}" --prefix="$prefix" --libdir=lib \
        --wrap-mode=nodownload --buildtype=release -Doptimization=2 -Dstrip=true "$@"
    meson compile -C "$name-build"
    meson install -C "$name-build" --no-rebuild
    install -Dm644 "${src[0]}debian/copyright" "$prefix/doc/$name/copyright"
    dpkg-parsechangelog -l"${src[0]}debian/changelog" -S Version > "$prefix/doc/$name/version"
}

build glib2.0 -Dtests=false -Dintrospection=disabled -Dman-pages=disabled -Ddocumentation=false
build wayland -Dtests=false -Ddocumentation=false
build wayland-protocols -Dtests=false
build gtk4 -Dintrospection=disabled -Dvulkan=enabled -Dprint-cups=disabled -Dmedia-gstreamer=disabled \
    -Dbuild-tests=false -Dbuild-testsuite=false -Dbuild-examples=false -Dbuild-demos=false -Dman-pages=false
pkg-config --atleast-version=4.14 gtk4
pkg-config --atleast-version=2.76 glib-2.0
bash /tmp/build-mygo-gtk4-layer-shell.sh "$prefix/layer-shell"
unlink "$prefix/bin/meson"
