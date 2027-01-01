# DezirClip 1.0 compatibility contract · 1.0 长期兼容约定

[中文速查](#中文速查) · [Maintenance](MAINTENANCE.md) · [Platform limits](README.md#compatibility)

**0.5.0 is the stable baseline for 1.0.** The public contract below is frozen for the 1.0 line. Existing profiles, commands and integrations must keep working across maintenance updates. A fix may reject malformed data, refuse an unauthorized operation or require renewed OS permission. Document any such change and test recovery before release. A new field is compatible only where the existing contract allows it.

## Profiles and upgrades

| Starting point | Path to Native 1.0 |
| --- | --- |
| New install | Create a format 25 profile. Follow the system language. New clipboard captures stay in memory until persistent storage is enabled. |
| Native 0.3.3 | Direct upgrade. Keep a backup and the OS key. Create and verify a format 24 recovery snapshot before the transaction to 25. Earlier Native users first move to 0.3.3. |
| Tauri 0.3.3 | Stop its login item, quit completely, back up and [install Native manually](README.md#upgrade-from-03). Tauri stays on its own channel. |
| Native 0.4.4 or 0.5.0 | Direct upgrade from either release. Keeping format 25 avoids another migration. Installing 0.5.0 first is optional for 0.4.4 users. |
| Release candidate | Preserve the update preference. Stable never downgrades a newer installed candidate. Preview selects the newer compatible release across the two Native indexes. |

These are supported paths to qualify. See [0.5 verification](docs/verification-v0.5.md) for completed tests. Each 1.0 candidate and final build needs its own evidence.

- **Directories.** Windows and Linux honor `DEZIRCLIP_DB_PATH` then the legacy `TIEZ_DB_PATH` alias when the first variable is unset. Otherwise preserve portable `data/` next to the executable, a valid `datapath.txt` redirection, then installed defaults, in that order. Keep legacy discovery and the desktop choice when two existing profiles conflict. Never merge those folders automatically. See [default paths](docs/cli.md#数据库路径与退出码). On macOS keep the complete `~/Library/Application Support/DezirClip` directory including `profile` and the login keychain.
- **Recovery.** Restore a verified snapshot to a **path that does not exist**. Choose an existing writable parent outside the snapshot. The recovery tool creates the destination. Keep the live profile, external files and OS key separate. Returning to 0.3.3 requires the original format 24 snapshot. Replacing a binary cannot downgrade a database. [Recovery procedure](docs/data-safety.md#recovery)
- **Backups.** Preserve `dezirclip-export-v2` JSON and password-protected backup import/export. Keep imports of `dezirclip-export-v1` and `tiez-export-v1`. Reject unsupported versions, wrong passwords and damaged input before replacement. Preserve text, HTML, image bytes, tags, pin order and OCR. File and video references and external resources in HTML still need their original files. Merge may replace a matching ID. Replace removes existing rows including pinned and tagged ones. Use [documented exports](docs/data-safety.md) for moving history between machines.

## Commands and integrations

| Interface | Stable behavior |
| --- | --- |
| [Windows and Linux CLI](docs/cli.md) | Preserve documented commands, positional arguments, options, defaults and output modes. Exit 0 on success, 1 on operational failure or canceled/empty selection, 2 on argument errors, 130 on an interrupted watch. A successful query with no rows can return an empty array. |
| Machine output | `list --json` and `search --json` return arrays, `get --json` returns an object, `watch --json` emits one record per line. Preserve documented field names, types, units, optionality and omissions. `--metadata` omits the body but may expose private previews. `get --raw` adds no newline. Preserve MIME bytes and keep diagnostics off machine stdout. Ignore unknown optional fields where allowed. |
| [Integrations](integrations/README.md) | Preserve shell insertion, `pick`, `tui`, Rofi script mode and OSC 52. Retired script filenames are outside the contract. The macOS DMG includes offline theme and recovery helpers only. |
| [Read-only MCP](docs/cli.md#原生只读-mcp) | Preserve stdio JSON-RPC negotiation, argument bounds and results for `clipboard_list`, `clipboard_search` and `clipboard_get`. List/search return metadata. Get returns bounded text and a truncation flag. Filter encrypted and sensitive-tagged records before pagination and on direct lookup. Untagged private text can still appear. No write, paste or command execution. |

## Local Protocol v1

The [public method table](protocol/README.md#public-v1-methods), [wire schemas](protocol/schema) and [interoperability fixtures](protocol/fixtures/messages.json) define the published subset. Preserve framing, request IDs, required fields, bounds, error codes, authorization and event semantics. Start with `hello`, match the major version and negotiate capabilities. A schema or a requested role alone grants no access. Refresh state after reconnecting. Never replay a write or paste when its outcome is unknown.

## Themes, settings and signed updates

- **Themes.** Keep [V3 JSON, `.dezirotheme` and `.dzctheme`](docs/THEMES.md), existing IDs, offline resources, layout choices, validation limits and material fallbacks. Keep the V2 portable recipe and V1 CSS import paths. Retain original sources, as some CSS effects cannot be reproduced by the native renderer.
- **Settings.** Preserve documented keys, types, enum spellings, defaults for fresh profiles and meanings in the [settings catalog](protocol/settings.catalog.json). Keep explicit empty shortcuts, language, capture and privacy rules, quick paste layout, theme and update channel when upgrading. Obsolete WebView values may remain unused. Change settings through supported interfaces.
- **Updates.** Keep [Native indexes](docs/updater.md) at `updater-channels/native-stable.json` and `updater-channels/native-preview.json`, with `version`, `notes`, `mygo_platforms` and per-target URL and signature. Keep the existing trust key and signature format, verify bytes and target identity, and reject wrong platforms, equal versions and downgrades. Leave legacy `stable.json` and `preview.json` isolated. AppImage embeds its own architecture and channel for external zsync updates. Changing the in-app channel leaves that metadata intact.

## Release dependency baseline

| Component | Reviewed version |
| --- | --- |
| MyGo | `v1.0.0-beta.17` with the [isolated patch manifest](frontends/dzc-surface/internal/buildinfo/mygo-toolkit.json) |
| MoeGo | `v0.1.0-alpha.6` in the desktop, Go client and developer tools |
| Deziro UI | `ui-native` and `ui-presets` both at `v0.10.5` |

[Version checks](tools/internal/version/maintenance.go) compare the direct requirements and their module checksums. A necessary maintenance change must update the reviewed set together and requalify existing consumers. Applications and helpers ship as a matched build.

Private desktop RPCs, process bootstrap, internal grants, storage tables, rendering, FFI and the bundled native module ABI, code generation, diagnostic wording and CI job names may evolve. They are outside the public integration boundary.

## 中文速查

**以 0.5.0 为基线冻结 1.0 系列的公开行为。** 维护更新须保留现有数据、命令及集成的用法。修正非法输入、权限越界或系统权限失效时，说明影响及恢复方式。各版本的实测范围以对应发行验收记录为准。

- **升级与数据**　0.4.4 和 0.5.0 可分别直升 1.0，数据库沿用格式 25。0.3.3 Native 先生成并验证格式 24 快照，再事务升级。更早的 Native 先升到 0.3.3。Tauri 需停用旧自启、退出并[手动迁移](README.zh-CN.md#从-03-升级)。回退到 0.3.3 要将原快照恢复到快照以外、尚不存在的路径。父目录需已存在且可写，请保留原系统密钥。
- **路径与备份**　Windows 和 Linux 依次识别显式数据库路径、旧变量、便携目录、有效重定向和安装目录，保留旧目录发现与冲突选择。macOS 使用固定资料目录。保持 `dezirclip-export-v2` 及加密备份读写，兼容导入 `dezirclip-export-v1` 与 `tiez-export-v1`。图片随备份保存，外部文件需单独保留。合并可能覆盖同 ID 记录，替换会清空原记录。见[数据安全](docs/data-safety.md)。
- **命令与协议**　保留 [CLI 参数、退出码、JSON 字段、逐行事件和原始输出](docs/cli.md)，以及三个只读 MCP 工具的权限、过滤与结果。Protocol v1 以[公开方法表](protocol/README.md#public-v1-methods)和协商结果为准。连接中断要重新握手，避免重放结果不明的操作。
- **外观与设置**　保留八套主题 ID、V3 文件与两种资源包、V1/V2 导入、设置键及类型。保留用户主动清空的热键、隐私规则、快贴布局和通道偏好。保留 Native 签名验证、分架构更新、AppImage 增量源及旧桌面索引隔离。
- **维护边界**　锁定上表的 MyGo、MoeGo 和 Deziro UI 组合。内部 RPC、FFI、渲染实现和存储细节允许调整。涉及依赖变动时需复核摘要并重新验证公开行为。见[维护政策](MAINTENANCE.md#维护范围)。
