# DezirClip for GNOME Wayland

[中文说明](../../docs/wayland-experimental.md#gnome-扩展)

On Wayland, the [core clipboard protocol](https://wayland.freedesktop.org/docs/html/apa.html#protocol-spec-wl_data_device) follows keyboard focus. DezirClip uses ext or wlr Data Control when the compositor offers it. On GNOME Shell 46–51 without Data Control, this optional extension lets DezirClip record **new** copies from other applications. Both MyGo Native and Tauri use the same extension.

Enabling it lets code running in GNOME Shell read your clipboard. Leave it disabled if you prefer **Save current clipboard** in the focused window. Copying out of DezirClip still needs focus. The extension grants no shortcut, input injection, or screen capture permissions.

## Install for your account

Update DezirClip first. Older builds such as v0.3.0-beta.14 have no receiver for this extension. Use your desktop account without sudo. Choose one command for your installation.

| Installation | Command |
| --- | --- |
| MyGo Native | `python3 /usr/lib/DezirClip-MyGo/gnome-shell/install.py` |
| Tauri | `python3 /usr/lib/DezirClip/gnome-shell/install.py` |
| Repository checkout | `python3 integrations/gnome-shell/install.py` |
| Packaged extension ZIP | `gnome-extensions install dezirclip@qiyuanhuakai.github.io.shell-extension.zip` |

Sign out and back in, then run `gnome-extensions enable dezirclip@qiyuanhuakai.github.io`. GNOME must allow user extensions. To update an installed copy, use `--force` when installing and sign out and back in again.

Keep DezirClip running and copy a new line in another application. Check the history and the Wayland details in **Settings → About**. The manual button disappears when the listener connects. If the button stays visible, check `gnome-extensions info dezirclip@qiyuanhuakai.github.io`, your version of DezirClip and the package path below. A running service reports its listener state as `capture_owner` in `dzc service status --json`.

- Run `gnome-extensions disable dezirclip@qiyuanhuakai.github.io` to restore manual capture.
- Run `gnome-extensions uninstall dezirclip@qiyuanhuakai.github.io` to remove the extension.
- To build a ZIP only, run `python3 integrations/gnome-shell/install.py --archive dezirclip@qiyuanhuakai.github.io.shell-extension.zip`. Choose an unused file name.

## AppImage

Mount paths vary. Use a trusted DezirClip AppImage and extract it in a new, empty directory. Register the exact executables for this version. For Tauri, use `DezirClip` in place of `DezirClip-MyGo`.

```sh
/path/to/DezirClip-MyGo.AppImage --appimage-extract
python3 squashfs-root/usr/lib/DezirClip-MyGo/gnome-shell/install.py --appdir squashfs-root --force
```

Sign out and back in, then enable the extension as above. Repeat after replacing the AppImage. The extracted directory is only needed during registration.

## What the extension reads

The extension ignores PRIMARY, password hints and clipboard contents present before activation. It drops Mutter's saved copies when an owner exits, since they can lose privacy markers. It does not keep history. When a listener is present, it sends only the new offer's sequence and MIME types directly to that client. DezirClip applies its capture settings and privacy rules before requesting data. Each request refers to one offer and writes to a bounded, anonymous memory file. A stale owner, a timeout or a failed transfer discards the result. Neither side sends clipboard bodies as D-Bus messages.

DezirClip checks that the extension and the connected Wayland compositor are the same GNOME Shell process. The extension accepts a single subscriber, using the session bus process identity and the running executable. Installed paths are `/usr/bin/dezirclip`, `/usr/bin/dzc-service` and `/usr/lib/DezirClip-MyGo/dzc-service`. AppImages require a matching executable digest and path suffix. This check does not authenticate the application that supplied a clipboard item. App-specific filters cannot infer that identity.

An explicit seat selection, denied Data Control access or disabled capture prevents automatic fallback to the extension. Add `gnome_clipboard` to `DEZIRCLIP_DISABLE_LINUX_SERVICES` before starting the host to turn off this integration separately.

## Integration check

On a Linux test machine with GNOME Shell, GTK 4, PyGObject, GNOME Extensions, Xvfb, XTest, D-Bus and bubblewrap, point the test at a directory with matching `dzc` and `dzc-service` binaries. GNOME Shell 49+ also needs Mutter Devkit, PipeWire and WirePlumber. On Fedora 43 the devkit is in [`mutter-devel`](https://packages.fedoraproject.org/pkgs/mutter/mutter-devel/fedora-43.html). Fedora 44 and 45 use `mutter-devkit`. The desktop checks use an adjacent desktop executable, AT-SPI and a private display. The tests create a disposable profile and their own session bus. They never use the current user's clipboard.

```sh
python3 scripts/tests/gnome-clipboard.py --cli /path/to/dzc
python3 scripts/tests/gnome-clipboard.py --cli /path/to/dzc --appimage
python3 scripts/tests/gnome-clipboard.py --cli /path/to/dzc --desktop dzc-desktop
python3 scripts/tests/gnome-clipboard.py --cli /path/to/dzc --desktop dezirclip
```

Pass `--image NAME` to use a local disposable Docker image with these tools and a `test` account instead. The AppImage test uses an AppDir layout and verifies rejection of an unregistered executable.
