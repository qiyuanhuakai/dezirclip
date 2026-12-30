# DezirClip for GNOME Wayland

[中文说明](../../docs/wayland-experimental.md#gnome-扩展)

On Wayland, the [core clipboard protocol](https://wayland.freedesktop.org/docs/html/apa.html#protocol-spec-wl_data_device) follows keyboard focus. DezirClip uses ext or wlr Data Control when the compositor offers it. On GNOME Shell 46–51 without Data Control, this optional extension lets DezirClip record **new** copies from other applications. The current MyGo Native desktop receives copies through its bundled `dzc-service`.

Enabling it lets code running in GNOME Shell read your clipboard. Leave it disabled if you prefer **Save current clipboard** in the focused window. Copying out of DezirClip still needs focus. The extension grants no shortcut, input injection, or screen capture permissions.

## Set up background capture

**Check your application exclusions first.** Wayland does not reliably identify the owner of a copy. From v0.3.0-beta.15, DezirClip pauses automatic capture while the excluded applications list is nonempty, even with this extension connected. Keep the list if you need the exclusions. Skipped copies are not imported later. See [optional Wayland dependencies](../../README.md#what-do-i-need-to-install-on-wayland).

Use a build with **Auto-record** in the main window. Older releases such as v0.3.0-beta.14 lack the receiver. MyGo Native includes the extension. The receiver still checks the legacy `/usr/bin/dezirclip` identity separately from `/usr/bin/dzc-service` and `/usr/lib/DezirClip-MyGo/dzc-service`. Portable installations pin a digest for each allowed path. Setup is offline and uses your desktop account. No terminal, Python or administrator access is required.

1. Choose **Auto-record** next to **Save current clipboard**. You can also use **Settings → Clipboard → GNOME background capture**.
2. Review the clipboard permission and choose **Install and enable**. Cancelling the prompt leaves your account unchanged.
3. If you see **Sign-in needed**, save your work, sign out of GNOME and sign back in, then open DezirClip. The app never signs you out. Until then you can save manually or select **Cancel activation** in Settings.
4. Copy something new in another app. The manual button disappears when the listener connects. Content already on the clipboard is skipped.

Select **Disable extension** in the same settings section to return to manual capture. Once GNOME recognizes the extension you can enable it again there without signing out. Use the system Extensions app to remove it. If user extensions are disabled globally, check the master switch there first. DezirClip leaves that switch and unrelated extensions alone. If the same extension ID has different contents, setup preserves the existing files and asks you to review them.

## AppImage

Use the same controls. DezirClip registers a digest of the executable in the current AppImage because its mount path changes. After an update, confirm that you trust the new build, select **Update extension** if prompted, and sign in again when requested. No extraction is necessary. The extension checks the running client's digest with the system’s `/usr/bin/sha256sum`, outside the GNOME Shell JavaScript heap. If verification fails, the client cannot subscribe.

## What the extension reads

The extension ignores PRIMARY, password hints and clipboard contents present before activation. It drops Mutter's saved copies when an owner exits, since they can lose privacy markers. It does not keep history. When a listener is present, it sends only the new offer's sequence and MIME types directly to that client. DezirClip applies its capture settings and privacy rules before requesting data. Each request refers to one offer and writes to a bounded, anonymous memory file. A stale owner, a timeout or a failed transfer discards the result. Neither side sends clipboard bodies as D-Bus messages.

DezirClip checks that the extension and the connected Wayland compositor are the same GNOME Shell process. The extension accepts a single subscriber, using the session bus process identity and the running executable. Installed paths are `/usr/bin/dezirclip`, `/usr/bin/dzc-service` and `/usr/lib/DezirClip-MyGo/dzc-service`. AppImages require a matching executable digest and path suffix. This check does not authenticate the application that supplied a clipboard item. App-specific filters cannot infer that identity.

An explicit seat selection, denied Data Control access or disabled capture prevents automatic fallback to the extension. Add `gnome_clipboard` to `DEZIRCLIP_DISABLE_LINUX_SERVICES` before starting the host to turn off this integration separately.

## Integration check

These tools are for development and release checks. To enable automatic capture on your own desktop, use [the in-app setup](../../README.md#what-do-i-need-to-install-on-wayland).

On a Linux test machine with GNOME Shell, GTK 4, GJS, GNOME Extensions, Xvfb, xdotool, SQLite CLI, D-Bus and bubblewrap, point the test at a directory with matching `dzc` and `dzc-service` binaries. GNOME Shell 49+ also needs Mutter Devkit, PipeWire and WirePlumber. On Fedora 43 the devkit is in [`mutter-devel`](https://packages.fedoraproject.org/pkgs/mutter/mutter-devel/fedora-43.html). Fedora 44 and 45 use `mutter-devkit`. The desktop checks use an adjacent desktop executable, AT-SPI and a private display. The tests create a disposable profile and their own session bus. They never use the current user's clipboard.

```sh
dist/dzc-dev test desktop --desktop-dir /path/to/bin --scenario gnome-service,gnome-desktop
```

Set `DZC_GNOME_TEST_IMAGE` to a local Docker image containing the above tools and a `test` account for a disposable, offline test. Provide `dzc-desktop` and `libdzc_native.so` beside the two Rust binaries. You can use binaries extracted from a package without installing DezirClip on the host. The test mounts them at their expected paths inside the private session.

The AppImage test uses an AppDir layout and verifies rejection of an unregistered executable. The desktop checks use two successive GNOME sessions in the same disposable account to verify first-use consent, cancellation, activation on sign-in, automatic and manual capture, reopening from the launcher, and quitting without a tray.
