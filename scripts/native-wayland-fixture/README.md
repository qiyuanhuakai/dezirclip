# Private Wayland acceptance tests

These tools exercise synthetic CLIPBOARD data inside a private headless compositor. They never attach to the caller's display, session bus, HOME or database. They are functional checks, not performance measurements or a claim of full native desktop support.

The default invocation only prints preparation metadata. Execution requires an explicit `--execute`, Linux with bubblewrap/user namespaces, and a new `/tmp/dezirclip-*` output directory. Do not run the Rust native tests directly against a user's graphical session. All reports and failed attempts remain in their output directories.

## Build the negative protocol fixture

Install development tools providing `cc`, `pkg-config`, `wayland-scanner`, `wayland-server` and the official staging ext-data-control XML. No Cargo development dependency or clipboard command line utility is used.

```sh
python3 scripts/build-wayland-protocol-fixture.py \
  --output /tmp/dezirclip-protocol-fixture-unique
# Inspect the preparation metadata, then use the same arguments with --execute.
```

The builder records the input C/XML hashes, actual compiler/scanner/server versions, command arguments, logs and output hash in `build.json`. The generated service advertises deliberately missing interfaces or immediately finishes the data device. It does not own a selection or return clipboard data. These cases test client failure handling, not compositor permission UI.

## Build native test inputs

Use a separate target and at most two build jobs. Clear inherited graphical environment variables so ordinary unit tests cannot discover WSLg or a user's desktop.

```sh
env -u DISPLAY -u WAYLAND_DISPLAY -u WAYLAND_SOCKET -u DBUS_SESSION_BUS_ADDRESS \
  XDG_SESSION_TYPE=x11 CARGO_BUILD_JOBS=2 CARGO_TARGET_DIR=/tmp/dezirclip-wayland-target \
  cargo test -p dzc-platform --lib --locked --message-format=json > /tmp/dezirclip-platform.jsonl
env -u DISPLAY -u WAYLAND_DISPLAY -u WAYLAND_SOCKET -u DBUS_SESSION_BUS_ADDRESS \
  XDG_SESSION_TYPE=x11 CARGO_BUILD_JOBS=2 CARGO_TARGET_DIR=/tmp/dezirclip-wayland-target \
  cargo build -p dzc-cli --no-default-features --bin dzc --locked --message-format=json > /tmp/dezirclip-cli.jsonl
```

Extract the `compiler-artifact.executable` for target names `dzc_platform` and `dzc` from these JSON streams; do not guess a cached target path. Supply the resulting absolute files:

```sh
python3 scripts/test-native-wayland.py \
  --test-binary /absolute/compiler-artifact-platform-test \
  --cli /absolute/compiler-artifact-dzc \
  --compositor /usr/bin/sway --swaymsg /usr/bin/swaymsg \
  --protocol-fixture /tmp/dezirclip-protocol-fixture-unique/protocol-fixture \
  --expected-protocol wlr --output /tmp/dezirclip-wayland-matrix-unique
# Inspect the preparation metadata, then use the same arguments with --execute.
```

The controller starts its own compositor, waits for an actual Sway IPC response, verifies the negotiated protocol, runs the native tests and standalone CLI MIME round trips, then terminates its own compositor to check disconnect cleanup. It also runs the generated negative server. Inputs, runtime files and the controller are hashed before and after. A failed test or changed input fails the matrix; no automatic retry selects a later successful sample.

Disconnect readiness failures, wait timeouts and normal exits all write `disconnect.result.json` and a structured case with the exact command, phase, limits and final child exit status. Its stdout/stderr stream directly to files before the wait begins. A timeout still fails the matrix and stops only the owned test process; it cannot disappear from the case list.

## Desktop startup

Add `--desktop-dir /absolute/path/to/desktop-binaries` to the same command to test both desktop editions. Put the Linux `dezirclip`, `dzc-desktop`, and `dzc-service` executables from the candidate in that directory and pass the matching `dzc` with `--cli`. The compositor must also expose the wlr virtual pointer protocol. The host needs `dbus-run-session`, the desktop runtime libraries, and the Python GI bindings for GTK 3 and AT-SPI 2.

For the desktop check alone, add `--desktop-only` and omit `--protocol-fixture`. This still checks the active clipboard protocol through the real CLI. Full CI also passes `--require-layer-shell` with `--keyboard-fixture` on Linux x64. Both desktops must exercise the main window and the double ring on all three docking edges. For the ring, the fixture checks compositor geometry for the full ring, half ring and collapsed tab. It types into an independent GTK editor while the ring is tucked, hovers to expand at the same position and drags the ring back to the middle. Selecting an entry must write the expected text to the native clipboard and dismiss the ring. The Linux Rust core-tests job covers the MIME and denial cases.

With `--require-layer-shell`, the runner also starts a separate private D-Bus session with a screenshot-only portal and a generated PNG. Both desktop launchers must deliver a full frame on a cold start, deliver a pointer-selected crop through the resident instance and leave the clipboard intact when screenshots are disabled. The last case checks that the portal received no new request.

Build the CLI and Service with the same screenshot features used by desktop CI for this check.

```sh
cargo build --locked -p dzc-cli -p dzc-service --no-default-features \
  --features dzc-cli/native-screen,dzc-service/native-screen --bin dzc --bin dzc-service
```

The Layer Shell run also checks native dialogs and data directory migration for both desktops in a separate private D-Bus session. It cancels the GTK backup picker and checks that the history layer is restored. In the focused directory picker it opens Location with the virtual keyboard and verifies the exact destination in the text entry. On GTK3 it first opens Home so the chooser leaves Recent and enables directory selection. The fixture checks that the destination database and redirect remain absent until confirmation, then verifies that the restarted application displays the original history and a record written only to the destination.

The check uses the private compositor and a private D-Bus session. It seeds synthetic history in each edition's isolated profile and exercises cold launch with the default startup preference. A test tray watcher gives MyGo an available tray, covering the startup decision that would otherwise be exercised only on a desktop with a reachable shortcut or tray. The check verifies a mapped native Wayland window displaying the history, then hides it and repeats the launch. `report.json` records the native surface role, Layer Shell namespace or xdg-toplevel app ID, and process IDs to confirm reuse. Each edition has its own Wayland protocol startup log. The platform test process creates a virtual pointer only inside the private Wayland session. It hovers two real history rows, checks the matching text and the compositor-configured size of each xdg-popup, then moves into the second popup and away. Both popups must appear in order and the last popup must close. Both editions also open the history editor while a separate CLI edits the same synthetic row. The fixture verifies that the conflicting write is rejected, the current draft stays visible, and reopening allows an edit against the new body. MyGo accepts draft text through AT-SPI EditableText. The tested GTK WebKit exposes the text value through AT-SPI, so the Tauri fixture submits the loaded value while the production browser test drives typed text. For OCR, the fixture seeds a synthetic image with a stored result through Core, opens and collapses the result in both editions, then copies it from the context menu and reads the native clipboard. This exercises the stored-result path without requiring an OCR engine in the compositor session. No virtual input capability is added to either product. For Layer Shell both cases check that the Edge Docking setting is available and the follow-mouse setting is absent. The Tauri case also switches edge docking on and off, verifies both settings writes, and selects a seeded tag entry and verifies native clipboard delivery, the manual paste message and the tag view remaining open when there is no paste target. Both editions also open list Quick Paste from Settings, activate a visible history row through accessibility, and verify native CLIPBOARD delivery and dismissal when there is no paste target.

The file-drop check starts a separate GTK drag source and drags a PNG with spaces and non-ASCII characters in its name. Dropping in emoji favorites must save a favorite and preserve the clipboard text. Dropping the same file in history must make its file URI available to a separate clipboard reader.

The main-window drag check sends motion with the button press in one compositor round trip. Both windows must move before the button is released. Another round trip batches motion before and after release. Both windows must settle at the position reached when the button is released.

The desktop check also verifies that both editions open Settings on a cold `--settings` launch and reopen Settings through the same renderer after hiding the resident window.

The search launcher checks start each desktop with the search field disabled in its profile. They verify focus after a cold `--search` launch and after forwarding the command to a hidden resident. The Tauri docking check also restores a parked window using this command. The test portal checks the keypad Enter and context menu triggers sent by both desktops. It activates them to open search and then history in the same renderer. The profile keeps the legacy middle-click binding next to the keyboard shortcut.

The privacy launcher starts each desktop with a saved X11 privacy shortcut. The cold `--toggle-privacy` start and the second invocation must change the same profile exactly once each. The test verifies that both launches keep the history window hidden and preserve the saved X11 shortcut.

To run the sequential-paste cases, also pass `--keyboard-fixture /usr/bin/wtype` with `--desktop-dir`. The runner hashes the supplied helper and uses it only to attach a keyboard to private Sway. Its test portal dispatches the registered shortcut, and a separate GTK editor checks text order, UTF-8, and the clipboard contents after the two deliveries.

## ext and wlr coverage

The alpha.2 functional matrix used Ubuntu24.04.4 WSL, system Sway1.9/wlroots0.17.1 for wlr v2 and a separately installed Sway1.11/wlroots0.19.0 for ext v1. For the latter, use `--expected-protocol ext`, the private `sway`/`swaymsg`, and `--library-prefix /tmp/dezirclip-private-compositor`. The prefix must contain `lib/` and a regular non-symlink file named `dezirclip-isolated-compositor-prefix` containing exactly `private synthetic clipboard only` followed by a newline. Every link is validated before regular-file filtering. Directory symlinks (including `lib` itself and in-tree aliases) are rejected; in-tree file symlinks record their link text, resolved path and target bytes, so retargeting or byte changes invalidate the evidence. Files and symlinks must remain within the prefix. This marker is an isolation guard, not an authentication mechanism. Only that prefix is mounted read-only at `/test-libs`; the test receives its `LD_LIBRARY_PATH` inside the sandbox.

The private headless build used these official release inputs, installed only into its temporary prefix:

| Input | SHA256 |
| --- | --- |
| [Wayland1.23.1](https://gitlab.freedesktop.org/wayland/wayland/-/releases/1.23.1) | `864fb2a8399e2d0ec39d56e9d9b753c093775beadc6022ce81f441929a81e5ed` |
| [Pixman0.44.2](https://cairographics.org/releases/pixman-0.44.2.tar.gz) | `6349061ce1a338ab6952b92194d1b0377472244208d47ff25bef86fc71973466` |
| [libinput1.29.2](https://gitlab.freedesktop.org/libinput/libinput/-/tags/1.29.2) | `02631a861fc6b9fb9ca6ae51cf863334e0699bf60c91c389ac420f3fa0053bdc` |
| [wlroots0.19.0](https://gitlab.freedesktop.org/wlroots/wlroots/-/tags/0.19.0) | `967f3112c82e8ea18cbdc513e22196b30ccc9fad3fb836f1cff80312c66fab96` |
| [Sway1.11](https://github.com/swaywm/sway/releases/tag/1.11) | `034ec4519326d6af5275814700dde46e852c5174614109affe4c86b2fbee062a` |

Build dependencies in that order with Meson, `--prefix` pointing to the private prefix, `--libdir lib` and `meson compile -j2`. Tests/docs/examples were disabled. wlroots was configured with `-Dxwayland=disabled -Dbackends=[] -Drenderers=[] -Dallocators=[] -Dsession=disabled -Dcolor-management=disabled -Dlibliftoff=disabled -Dxcb-errors=disabled`; its always-built headless/pixman path supplies this test. Sway used `-Dswaybar=false -Dswaynag=false -Dtray=disabled -Dgdk-pixbuf=disabled -Dman-pages=disabled -Ddefault-wallpaper=false`. The fixture's actual version output and negotiated protocol, rather than installed package names alone, establish coverage.

Windows native subscription tests and separate private Xvfb XFixes/polling checks cover the other platform paths. The matrix uses native Wayland CLIPBOARD and includes negative probes for source identity and automatic paste. The desktop portal consent and mixed XWayland cases are verified separately. [Wayland compatibility](../../docs/wayland-experimental.md)
