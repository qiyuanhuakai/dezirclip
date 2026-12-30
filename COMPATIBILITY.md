# Compatibility contract · 兼容约定

This document describes the 0.5 transition line. It covers user data and externally supported interfaces. It applies to MyGo Native on Windows, Linux and macOS. Standalone `dzc` targets Windows and Linux. The app bundle on macOS includes the offline theme and recovery helper. [Installation and platform limits](README.md#compatibility) may differ by package and desktop session.

## Profiles and upgrades

| Starting point | Supported path |
| --- | --- |
| New install | A fresh profile uses format 25. Language follows the system. Existing profiles keep saved preferences. |
| 0.3.3 Native | Quit all clients. Keep a backup and the OS key. Upgrading format 24 creates a verified recovery snapshot before the transaction to 25. |
| 0.3.3 Tauri | Disable its login item and quit the app. Back up and install Native manually. If prompted, choose the profile by location and row count. Keep both originals. Earlier 0.3 users should first move to 0.3.3. |
| 0.4.4 Native | Upgrade directly. Format 25 is unchanged. No second format migration is required. |
| Preview | Select Preview to receive candidates. Switching back to Stable leaves the installed version in place until a higher compatible release becomes available. |

A database downgrade is unsupported. To return to 0.3.3, verify the original format 24 snapshot and restore it to a **new directory** with the original OS key available. Keep the active profile separate. Restoring an application binary and recovering data are separate operations. See [recovery](docs/data-safety.md#recovery).

- **Directory selection.** Windows and Linux honour `DEZIRCLIP_DB_PATH` and the legacy `TIEZ_DB_PATH` alias. Otherwise an existing portable `data/` beside the executable takes precedence over the configured `datapath.txt` location and the installed default. See [paths](docs/cli.md#数据库路径与退出码). On macOS keep `~/Library/Application Support/DezirClip/profile` and the surrounding application data directory.
- **Backups.** Use documented export/import commands. Images travel with the backup. Files, videos and references outside HTML remain external. Merge can replace an existing ID. Replace also removes pinned and tagged rows. Keep a separate encrypted export and its password. A database snapshot and an exported history have different scopes.
- **Settings.** [The settings catalog](protocol/settings.catalog.json) lists supported keys and value types. Existing shortcuts, intentional empty bindings, language, privacy settings, quick paste layout and theme IDs retain their meanings. Obsolete WebView and renderer-selection values may remain in old profiles and are ignored. Write settings through the application.
- **Themes.** [V3 JSON, .dezirotheme, .dzctheme and V1/V2 imports](docs/THEMES.md) retain the published file formats. Legacy CSS conversion is limited. Keep original theme sources and resources separately. Use the matching desktop and helper for offline preview.

## Command and protocol boundaries

| Surface | Contract |
| --- | --- |
| [CLI](docs/cli.md) | Published commands, options, raw and MIME output, JSON and line-oriented event records. Parse fields by name and accept additional optional fields. Exit 0 indicates success, 1 an operation failure or empty selection, 2 an argument error and 130 an interrupted watch. Preserve stdout separately from diagnostics. |
| [Integrations](integrations/README.md) | Shell insertions, `pick`, `tui`, Rofi script mode, OSC 52 and `mcp`. Replace direct calls to retired adapter files once. Older published archives are unchanged. |
| [Read-only MCP](docs/cli.md#原生只读-mcp) | `clipboard_list` and `clipboard_search` return metadata. `clipboard_get` returns bounded content. Sensitive tags and encrypted records are filtered. Connected clients remain responsible for their own retention and handling. |
| [Local Protocol v1](protocol/README.md) | Published envelopes, version negotiation, permissions, documented public methods, errors and frame limits. A method appearing in the [wire schemas](protocol/schema) alone does not make it a public SDK. Use capabilities and the minimum grant needed. |
| [Signed updates](docs/updater.md) | `native-stable.json` and `native-preview.json` are distinct from legacy indexes. Verify payload signatures, versions and targets. The updater does not switch processors or substitute another desktop. Standard AppImage metadata stays tied to the build's own channel. |

Private desktop methods, helper bootstrap and grants, internal SQLite layout, generated code organization, render trees, the bundled native module ABI, diagnostic logs, build commands and release job names are implementation details. Keep application files from a single build together. See [maintenance](MAINTENANCE.md) and [privacy](PRIVACY.md).

## 中文速查

0.5 沿用数据库格式 25，0.4.4 可直接升级。0.3.3 Native 会先生成可校验的格式 24 快照，再事务升级。Tauri 停留在兼容版，需要退出、停用旧自启并手动安装 Native。回到旧版须将升级前的快照恢复到新目录，保留原系统密钥。[备份、旧目录与恢复](docs/data-safety.md)和[更新通道](docs/updater.md)分别说明数据与程序回退。

公开兼容范围包括[设置键](protocol/settings.catalog.json)、目录选择、[主题文件](docs/THEMES.md)、[命令行参数、退出码与机器输出](docs/cli.md)、三个只读 MCP 工具、本地 Protocol v1 的公开接口和签名更新。私有桌面调用、内部数据库结构、随包模块 ABI、诊断文本和开发工具不作为第三方接入契约。请使用同一构建的成套文件。
