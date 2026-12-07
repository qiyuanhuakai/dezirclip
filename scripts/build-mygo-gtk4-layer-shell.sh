#!/usr/bin/env bash
set -euo pipefail

# Noble has GTK 4.14 but does not package gtk4-layer-shell. Build the
# same upstream release on both architectures and retain its license.
output=${1:?usage: build-mygo-gtk4-layer-shell.sh OUTPUT_DIRECTORY}
version=1.3.0
sha256=1ebb01ab14e98afd1727f68f64981c37bd23305b1f131f5667c02b94cf593192
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
archive="$work/gtk4-layer-shell.tar.gz"
source="$work/gtk4-layer-shell-$version"

curl --fail --silent --show-error --location --connect-timeout 10 --max-time 30 --retry 2 --retry-max-time 60 \
  --output "$archive" \
  "https://codeload.github.com/wmww/gtk4-layer-shell/tar.gz/refs/tags/v$version"
printf '%s  %s\n' "$sha256" "$archive" | sha256sum --check --strict
tar -xzf "$archive" -C "$work"
meson setup "$work/build" "$source" --buildtype=release \
  -Dexamples=false -Ddocs=false -Dtests=false -Dintrospection=false -Dvapi=false
meson compile -C "$work/build"
install -Dm644 "$work/build/src/libgtk4-layer-shell.so.0" "$output/libgtk4-layer-shell.so.0"
install -Dm644 "$source/LICENSE" "$output/gtk4-layer-shell.LICENSE"
