#!/usr/bin/env bash
# Run only inside the Jammy builder. Use Ubuntu's patched sources, never
# install Noble binary packages or replace system libraries.
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"
printf '%s\n' 'deb-src https://archive.ubuntu.com/ubuntu noble main universe' \
    'deb-src https://archive.ubuntu.com/ubuntu noble-updates main universe' \
    'deb-src https://archive.ubuntu.com/ubuntu noble-security main universe' > sources.list
sources=(-o Dir::Etc::sourcelist="$work/sources.list" -o Dir::Etc::sourceparts=-)
apt-get "${sources[@]}" update -qq
apt-get "${sources[@]}" source --only-source pipewire

# libspa is header-only. The Rust bindings use the newer raw video flags,
# while the actual PipeWire client and every runtime library must link on Jammy.
cp -a pipewire-[0-9]*/spa/include/spa/. /usr/include/spa-0.2/spa/
