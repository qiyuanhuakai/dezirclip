<img src="./docs/images/icon-512x512.png" alt="" width="64" height="64">

# DezirClip

**[Download 0.5.1](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.1)** · [Release notes](docs/releases/v0.5.1.md#dezirclip-051-in-english) · [Compatibility](COMPATIBILITY.md)

Upgrading from 0.5.0, 0.4.4 or a 0.5 candidate? Check for updates under **Settings → About**. Choose **Stable** to receive only official releases. Your existing history, shortcuts and settings carry over. [Upgrading from 0.3](#upgrade-from-03) takes an extra step.

<a id="english"></a>

**English** · [简体中文](./README.zh-CN.md)

DezirClip is a local clipboard manager for Windows, Linux, and macOS. Search text, images, links, and files you copied earlier. Pin frequently used items, organize them with tags, and paste them back into the app you're using.

[Download the stable release](https://github.com/qiyuanhuakai/dezirclip/releases/latest) · [All releases and previews](https://github.com/qiyuanhuakai/dezirclip/releases) · [Linux installation guide](./docs/LINUX_INSTALL.md)

## Interface language

DezirClip defaults to **Follow system**. Chinese locales use Simplified or Traditional Chinese, including Traditional Chinese for Taiwan, Hong Kong, and Macao. Other locales and unrecognized settings use English. Upgrading preserves your previous language choice.

Open **Settings → Appearance → Language** to choose English, 简体, 繁體, or Follow system. If you change your system language, quit and reopen DezirClip. On Linux, the first nonempty value of `LC_ALL`, `LC_MESSAGES`, and `LANG` determines the language.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/images/iris-dark-en.png">
  <img src="./docs/images/iris-light-en.png" width="830" alt="English clipboard history in the optional Iris layout, with a search field, side navigation and three columns of cards">
</picture>

*The optional [Iris sample](./docs/THEMES.md) shows sample entries over a simulated background. The standard history opens as a list.*

## Upgrade from 0.3

1. **Back up first.** Export a backup under Settings → Data Management, record the current data folder and keep the original files and system key. Before installing a replacement manually, quit the old app from the tray or menu bar.
2. **MyGo Native** users on 0.3.2 or earlier should first upgrade to [0.3.3](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3). From 0.3.3, choose **Stable** under Settings → About and check for updates. You can go directly to 0.5.1. The app creates a recovery snapshot before migrating database format 24 to 25.
3. **Tauri** ends at [0.3.3](./docs/releases/v0.3.3.md). Disable its auto-start before quitting. Manually install the matching **MyGo** package. Tauri will never download Native as an update. Run only one edition at a time.
4. If prompted, compare folders and counts before selecting your history. Check protected entries, attachments, tags, shortcuts and settings. Keep the pre-upgrade copy. **0.3 cannot open the upgraded database.** [Recover into a new directory](./docs/data-safety.md#recovery) before going back.

## Download and install

Choose the stable release for everyday use, or a **Pre-release** to try new features. Expand **Assets** and choose your operating system and processor. Desktop downloads include `MyGo` in the filename. The names `amd64`, `x86_64`, and `x64` refer to the same architecture, as do `aarch64` and `arm64`.

| System | Download | Installation |
| --- | --- | --- |
| Windows | `setup.exe` for your processor | Run the installer and follow the prompts. |
| macOS | `*_aarch64.dmg` for Apple silicon or `*_x86_64.dmg` for Intel | Open the DMG, drag `DezirClip.app` to Applications, eject the disk image and launch the installed app. |
| Debian, Ubuntu, and derivatives | `.deb` | Open in Software Center or run `sudo apt install ./package.deb` with the downloaded filename. |
| Fedora, openSUSE, and other RPM distributions | `.rpm` | Use your distribution's software center or package manager. |
| Other compatible Linux distributions | `.AppImage` | Make the file executable and launch it. If it fails to mount, check FUSE or use a distribution package. |
| Arch Linux x86_64 | `.pkg.tar.zst` when available | Run `sudo pacman -U ./package.pkg.tar.zst` with the downloaded filename. |

ZIP and TAR.GZ downloads starting with `dzc-` contain the standalone command-line tool. For the desktop app, choose a file from the table. [Linux commands and troubleshooting](./docs/LINUX_INSTALL.md)

<a id="linux-dependencies"></a>

## Compatibility

- **Windows** has x64 and ARM64 installers. The native UI runs without WebView2.
- **Linux AppImages** target glibc 2.35 or newer and include GTK 4.14 and GLib 2.80. Use this format on Ubuntu 22.04 or Debian 12 to keep the distribution libraries intact.
- **Linux DEB, RPM and Arch packages** use the distribution's libraries and require **GTK 4.14 or newer**. The [standalone CLI](./docs/dzc-standalone.md) has a separate glibc 2.28 baseline.
- **macOS** targets macOS 13 and later. macOS 13 still needs testing on hardware. The app is ad hoc signed and has not been notarized by Apple. Gatekeeper may block it.
- **Other platforms** have no mobile or 32-bit packages.

### Using DezirClip on macOS

- **Show history** with a left click on the menu bar icon or `⌘⇧V`. Click again to hide it. Right-click or Control-click for settings, Quick Paste and Quit. Menu labels follow the app language.
- **Paste into an app** by selecting its input field and clicking a history card. You can search in DezirClip first. If search takes focus, the selection goes back to the original app. Selecting another app before clicking a card changes the destination. Automatic paste needs **Privacy & Security → Accessibility**, available from the menu bar. If permission or a target is missing, the card is copied for manual paste with `⌘V`.
- **Preview and reuse** entries by hovering over a card or pinning its preview. Quick Paste offers a list, a single ring and a double ring. Change its layout and shortcut in **Settings → Tools**.
- **Capture a region or the main display** from Tools. Allow Screen Recording when prompted. Apple Vision recognizes text locally, including images kept only in memory. Clipboard formats include text, HTML with a text alternative, PNG, JPEG, TIFF and local file URLs.

You may see a Keychain prompt at first launch. Closing the window keeps capture running. Liquid Glass uses the system glass material on macOS 26 and falls back to system blur on earlier releases.

**If automatic paste stops after an update**, macOS may still show a checkmark for the previous ad hoc build. Check **Settings → Clipboard → Accessibility · ⌘V**. If access looks enabled but pasting fails, choose **Renew access…** and confirm. Allow DezirClip in System Settings, then quit from the menu bar and reopen the app. If the reset fails, remove the old entry under Accessibility and add DezirClip from Applications again. Keep your history and Keychain intact.

macOS cannot reliably identify which app wrote to the clipboard. Ordinary copies have no source app label or icon, and app exclusions are hidden. If an older profile contains rules to ignore or protect copies from specific apps, automatic recording pauses. Review the rules or clear the previous list from history. Resume only if you accept that copies from any app may be recorded.

Use keyboard shortcuts on macOS. Imported middle-click bindings stay in your profile but are inactive. The data folder is fixed. Move your data with backup export and import. The DMG includes [offline authoring and recovery commands](#command-line). The full CLI, terminal picker, MCP server and automatic skill installer are available on Windows and Linux.

When upgrading from beta.13 or an older ZIP build, quit the app and replace it manually once. The DMG builds support automatic checks and confirmed installation in Settings → About. Install in a writable `/Applications` or `~/Applications` folder before updating.

If the history key is unavailable after updating, keep the original data folder and login keychain. Check that the macOS prompt names `dzc-darwin-host` and `org.dezirclip.history-key.v1`. Choose Always Allow only if you trust this build. If you moved the original data, quit the app, back up both folders separately and restore the entire original `~/Library/Application Support/DezirClip` folder. Keep files from different histories separate.

### Linux X11 and Wayland

DezirClip runs on X11 and native Wayland. Some Wayland features depend on your desktop environment.

#### What do I need to install on Wayland?

Check **Settings → About → Build details** first. Most desktops already include portals and accessibility services. Install only what you need.

| Feature | What to install or enable | How to check or work around a limitation |
| --- | --- | --- |
| Background capture | Desktops with Data Control need no extra software. On GNOME Shell 46–51, install the optional **DezirClip extension** from the app as described below. | Copy new text in another app. Without a listener, use **Save current clipboard** in the focused window. |
| GNOME top bar icon | Install and enable [AppIndicator](https://extensions.gnome.org/extension/615/appindicator-support/). Desktops with a tray usually need nothing extra. | Check the top right corner and turn off **Hide tray icon** in General Settings. |
| Global shortcuts and screenshots | Use `xdg-desktop-portal` with the backend for your desktop listed below. Approve the desktop prompts. | Try a screenshot in Tools. If global shortcuts are unavailable, bind the commands shown in Settings to desktop shortcuts. |
| Automatic and sequential paste | Minimal desktops may need `at-spi2-core` and accessibility enabled. The target editor must support AT-SPI. | Focus the destination field before clicking a card. Paste manually if prompted. |
| Half rings, docking and following the pointer | Requires [Layer Shell](https://github.com/wmww/gtk4-layer-shell) support. The Native package includes the GTK 4 Layer Shell library. | Stock GNOME lacks the protocol. Installing a library alone cannot add it. Use a full ring or the list. |
| OCR | Fedora uses `tesseract`, `tesseract-langpack-eng` and `tesseract-langpack-chi_sim`. Debian and Ubuntu use `tesseract-ocr`, `tesseract-ocr-eng` and `tesseract-ocr-chi-sim`. | Retry the OCR engine check in **Settings → Tools**. The same packages apply on X11. |
| Video thumbnails | Install an FFmpeg package that provides the `ffmpeg` command and a decoder for the video format. | If a frame cannot be decoded, open the file in a video player. |
| Open files, folders and links | Minimal sessions may need `xdg-utils` and a default app for the file type. | Check that the desktop can open the same file or link. |
| Install DEB or RPM updates from the app | Requires a running desktop authentication agent and `pkexec` (Debian/Ubuntu package `pkexec`, Fedora `polkit`). DEB uses `apt-get`. RPM uses `dnf5`, `dnf` or `zypper`. | If unavailable, download the matching package from [Releases](https://github.com/qiyuanhuakai/dezirclip/releases). AppImage updates do not require these tools. |

**Check a shortcut after saving it.** The desktop may ask for permission or choose different keys. Settings shows the assigned keys when they differ and flags unconfirmed shortcuts. Check your desktop’s keyboard settings if a shortcut has no effect.

**Choose a portal backend for your desktop.** GNOME uses `xdg-desktop-portal-gnome`, KDE Plasma uses `xdg-desktop-portal-kde`, Hyprland uses `xdg-desktop-portal-hyprland`, and COSMIC uses `xdg-desktop-portal-cosmic`. On Sway and labwc, [`xdg-desktop-portal-wlr`](https://github.com/emersion/xdg-desktop-portal-wlr) handles screenshots but does not provide global shortcuts. On niri, keep your distribution’s session portal configuration. Install only the backend for your session. Interfaces vary by backend and version.

**App exclusions and icons.** On Wayland, DezirClip cannot reliably identify the source app, show its icon or match rules by source. To prevent unintended recording, any entry in the app exclusion list under Privacy pauses automatic capture. Clear that list only if you want to capture from all apps. Neither the tray nor the clipboard extension changes this limitation.

**Fedora Workstation and other GNOME desktops** · On GNOME Shell 46–51, choose **Auto-record → Install and enable** in the main window. The desktop app includes the extension. It can read new copies from other apps and is off by default. No terminal, downloads or administrator access are needed.

If you see **Sign-in needed**, save your work and sign out of GNOME, then sign back in. You can still use **Save current clipboard** until DezirClip connects. Manage the extension in **Settings → Clipboard → GNOME background capture**. [Setup and AppImage updates](./integrations/gnome-shell/README.md)

**Tray icons on GNOME** · Reopen DezirClip from the app launcher and use **Settings → General Settings → Quit DezirClip** to exit. To show tray icons, open [Extension Manager](https://flathub.org/apps/com.mattjakeman.ExtensionManager), search for [AppIndicator](https://extensions.gnome.org/extension/615/appindicator-support/) under **Browse** and enable it. This works independently of clipboard capture.

[Full Wayland compatibility notes](./docs/wayland-experimental.md)

## Everyday use

1. Open DezirClip and copy as usual. New profiles show the main window by default. Upgrades preserve your **Silent Start** setting.
2. Open history from the tray or press `Ctrl+Alt+V` on Windows and Linux, or `⌘⇧V` on macOS. Search for an entry, pin it, or add a tag.
3. Press `Alt+C` (`⌥C` on macOS) for Quick Paste. Use the arrow keys to select, `Enter` to confirm, and `Esc` to dismiss. Change the shortcut or switch between the list and ring layouts in Settings.
4. To keep new clipboard history after you quit, turn on **Settings → Clipboard → Persistent Storage**. Fresh profiles keep new captures in memory by default. Upgrades preserve your choice. To move saved history to another computer, export an encrypted backup and import it there.

In **Quick Paste**, select a type below the search field to narrow the list. Select it again to clear the filter without losing the search text. The single ring previews the highlighted entry in the center. In the double ring, choose a type on the inner ring to see its most recent entries on the outside. **1** is the newest entry in the current ring. Drag the center to the left, right or top edge to dock the ring. Click the arrow to collapse it and hover over the handle to expand it.

To share text or a link as a QR code, right-click the entry and choose **QR code**. The code preserves the original text, including case. Click the code to enlarge it. Dense codes may temporarily expand the window. Click again or press `Esc` to return. You can also copy the SVG and display it at a larger size.

Choose among eight built-in themes or import an offline theme. **Cove** has frosted panels and round controls. **Folio** uses opaque surfaces, ruled rows and square checkboxes. You can restore the standard layout while keeping a theme’s colors.

[Download Airpost Express](https://raw.githubusercontent.com/qiyuanhuakai/dezirclip/v0.5.1/design/Airpost-Express.dzctheme) to try a numbered compact list, a settings directory and up to three columns of history. Open **Settings → Appearance → Import theme**, select the theme and choose **Use this layout**. Multi-column layouts fill the shortest column first in both compact and regular modes.

[Custom themes](./docs/THEMES.md#english) · [Privacy and data safety](./docs/data-safety.md)

The shortcuts above apply to new installations and reset settings. Upgrading preserves your saved bindings, including previous defaults.

### Choose how to paste

Open **Settings → Clipboard → Paste Scheme**. The default, **Auto**, chooses one action based on the app, content, and available permissions. If delivery is uncertain, check the destination before trying again. DezirClip will not send a second paste.

- **Paste with shortcut** writes to the clipboard and sends the system shortcut or your own key combination. Press Enter to save a custom shortcut.
- **Text insertion** sends plain text directly to the editor and leaves the clipboard intact. Choose simulated typing to adjust the delay between keystrokes. Images, files, and formatted text still use the clipboard.
- **Special paste** invokes a paste action supported by the destination. Available choices depend on desktop capabilities and permissions.

Auto uses **⌘V** on macOS and usually **Ctrl+V** on Windows and Linux. Some terminals expect **Ctrl+Shift+V**. If Quick Paste already uses that combination, Auto avoids sending it. Change the Quick Paste shortcut if your terminal needs it. Auto leaves the Linux mouse selection (PRIMARY) alone. If there is no compatible route, paste manually from the clipboard.

To save a paste method for one app, select a method and search the open apps under **Save for an app**. Selecting an app saves the method immediately. Use the pencil to enter a filename or macOS bundle ID such as `notepad.exe` or `com.apple.TextEdit` manually and press Enter. Then switch back to your usual method. Wayland lists only apps it can identify. Previous Game Mode settings migrate to simulated typing.

On macOS, enable **Settings → General Settings → Release renderer on idle** and choose a delay of 5–3600 seconds. The menu bar, shortcuts, and clipboard capture stay active. DezirClip rebuilds the main window the next time you show it.

### Updates

Choose **Stable** or **Preview** under **Settings → About**. Stable offers official releases only. Preview selects the newer version across both channels. Switching back to Stable leaves a newer installed preview in place until there is a higher stable release. Native 0.4.4 users can skip the 0.5 series when moving to 1.0. See the [upgrade and recovery contract](COMPATIBILITY.md#profiles-and-upgrades).

Windows NSIS installations, writable Linux AppImages and macOS apps copied from the DMG to a writable Applications folder support in-app updates. DEB and RPM updates use the system package manager. Supported builds can start that process in the app and ask for system authorization. For Arch and other manual installations, download a matching package from Releases.

**AppImageUpdate** reads the update information embedded in the AppImage. Stable AppImages follow stable releases for the same CPU. Preview builds follow the Native preview feed. The companion `.zsync` file is for update tools. Changing the in-app channel leaves the embedded information unchanged.

## Command line

**Windows and Linux** ship the full `dzc` tool. You can also download the [standalone CLI](./docs/dzc-standalone.md). AppImage users can run `./your.AppImage --dzc theme --help` with the actual filename. To find an entry in your terminal, run either command.

```bash
dzc search "keyword"
dzc pick
```

**macOS** includes offline theme authoring and profile recovery in the app bundle. For example, run `"/Applications/DezirClip.app/Contents/Helpers/dzc" theme --help`. Import and export installed themes in the desktop settings.

[CLI guide](./docs/cli.md) · [Shell, SSH, and agent integrations](./integrations/README.md)

## Support

**1.0 maintenance.** 0.5.1 is the recommended stable version while 1.0 is prepared. The [public compatibility contract](COMPATIBILITY.md) covers profiles, backups, commands and integrations. Starting with 1.0.0 final, updates focus on bugs, security, data integrity and required OS compatibility. [Report a bug](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml) with synthetic data.

[Privacy](PRIVACY.md) · [Report a vulnerability privately](SECURITY.md) · [Maintenance policy](MAINTENANCE.md) · [Build and release](docs/ci.md)

## License

DezirClip is licensed under [GPL-3.0](./LICENSE) and is derived from [jimuzhe/tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard).
