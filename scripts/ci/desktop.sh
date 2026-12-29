#!/usr/bin/env bash
set -euo pipefail
bin="artifacts/dzc-desktop/$(rustc --print host-tuple)"
dist/dzc-dev build --debug
cargo build --locked -p dzc-core --features fixture --example profile_fixture
desktop() { dist/dzc-dev test desktop --desktop-dir "$bin" --scenario "$1"; }
if [[ $DZC_CI_MODE == native-file-drag ]]; then
  desktop x11-drag
  exit 0
fi
cargo build --locked -p dzc-platform --features ipc --example ipc_protocol_fixture \
  --example video_preview_fixture --example release_receipt_preseed
dist/dzc-dev test unit --scenario gtk-patch
dist/dzc-dev test integration --desktop-dir "$bin"
desktop offline-preview,x11-platform,x11-service,x11-idle,x11-preview,x11-wake,x11-settings,x11-drag,x11-protection,x11-focus,x11-hotkeys,x11-middle,x11-canvas,linux-screenshots
export DZC_GTK_SDK="$RUNNER_TEMP/gtk-layer"
dist/dzc-dev appimage sdk --target "$DZC_TARGET" --out "$DZC_GTK_SDK"
desktop wayland-platform,wayland-history,wayland-ring,wayland-settings,wayland-search,wayland-sequence,wayland-privacy,wayland-docking,wayland-items,wayland-edit,wayland-qr,wayland-ocr,wayland-screenshot,wayland-region,wayland-drop
