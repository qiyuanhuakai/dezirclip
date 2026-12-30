# 桌面更新与 0.3 升级

DezirClip 0.4 起仅发行 MyGo Native 桌面版。更新保留同一系统、架构与安装形式。应用内检查和外部 AppImage 工具各自使用独立的更新信息。切换其中一项不会改写另一项。

## 从 0.3 升级

1. 在旧版中确认数据目录，导出备份，关闭旧版登录自启并完全退出。退出前等待正在运行的导入、移动或更新完成。主窗口的关闭键可能只是隐藏窗口。
2. 仍用 0.3.2 或更早的 Native 时，先升至 [0.3.3](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3)。新版 Native 已改用独立索引。在 0.3.3 的「设置 → 关于」选择 Stable，检查并安装 0.4.4。要试用 0.5.0 RC.4，可从 Native 0.3.3、0.4.4、RC.1、RC.2 或 RC.3 选 Preview 直接升级。0.4.4 至 0.5 沿用格式 25。
3. 仍用 Tauri 时，最后一个桌面版本为 0.3.3。查看迁移提示，主动下载同架构 Native 安装包。选择自己要使用的资料来源。不要同时启动两个版本或将两个历史目录合并覆盖。
4. 首次启动检查选定来源、条目数、标签、受保护记录、快捷键和主题。完成后再决定是否卸载旧版。发生密钥不可读、目录占用、磁盘不足或备份校验失败时，保留原资料和错误信息。先排除原因，再重试。

数据库升级后禁止使用旧程序直接打开新库。若需回退，先退出所有实例，将升级前备份恢复到独立的空目录。原有密钥仍须可用。详见[数据安全](data-safety.md)、[历史恢复与离线工具](cli.md)和[用户迁移步骤](../README.zh-CN.md#从-03-升级)。

## 谁读取哪份更新信息

固定位置在 [updater-channels](https://github.com/qiyuanhuakai/dezirclip/releases/tag/updater-channels) 的附件中。下表的文件名区分大小写。

| 客户端 | Stable | Preview 另读 | 取包字段 |
| --- | --- | --- | --- |
| Tauri 和 0.3.2 及更早版本的 Native | `stable.json` | `preview.json` | Tauri 用 `platforms`，旧 Native 用 `mygo_platforms` |
| Native 0.3.3 起 | `native-stable.json` | `native-preview.json` | `mygo_platforms` |

0.3.3 兼容版同时提供旧 Stable 和新 Native Stable。旧索引保留最后一次兼容发布。0.4 起只推进对应的 Native 索引，`platforms` 留空。不要将 Native 的地址填回旧索引的 Tauri 字段。旧预览索引的版本可能低于 0.3.3，Preview 客户端同样会检查 Stable。

Stable 拒绝预发布。Preview 在有效的正式版、预览版中取较新的版本。比较使用 SemVer 优先级，相同版本、仅构建元数据有别或更低的版本均不会安装。切回 Stable 无需降级。当前版本未设置通道时，预发布默认使用 Preview，正式版默认使用 Stable。用户保存的选择优先。macOS 两个架构必须成对，完全不含 Darwin 的索引按该平台尚未发布处理。

## 应用内操作

在「设置 → 关于」手动检查，阅读版本和发布说明，点击安装并再次确认。自动检查默认关闭，开启后由常驻进程定期检查，每个通道在 24 小时内只自动尝试一次。手动检查可提前进行。自动检查无需下载安装包，也不会自行确认安装。关闭主界面会保留常驻进程的下载，完整退出将中止进行中的下载。

| 当前安装 | 更新方式 |
| --- | --- |
| Windows NSIS | 验证目标版本和签名，再启动匹配架构的安装程序。覆盖升级保留 Win+V 和剪贴板设置。卸载会按[系统设置归属记录](specs/windows-installer-safety.md)恢复未被用户改动的值。若恢复程序缺失，可先覆盖安装同一版本再卸载。 |
| 可写 AppImage | 检查包和目录可写，验证下载内容、版本与启动能力。支持窗口就绪确认的版本在新主窗口显示后清理旧包。若新程序提前退出则尝试恢复。 |
| 只读 AppImage | 可检查。先移到可写目录，或在发布页手动下载替换。 |
| DEB / RPM | 识别已安装的类型后下载对应的已签名包，交给系统安装，按桌面提示授权。无法识别或授权被拒时可手动更新同类包。 |
| Arch、解包文件、未受支持的安装 | 用原包管理器或发布页更新。 |
| macOS DMG | 把应用复制到可写的应用程序目录再更新。使用对应 CPU 的 DMG。更新后若自动粘贴失效，在剪贴板设置中重新检查辅助功能并按提示重新授权。 |

程序先检查发布仓库、版本、文件名、架构和签名信息，安装前验证实际字节。系统安装和本地数据库迁移有各自的失败恢复流程。更新 GUI 会同步替换随包工具，独立下载的 `dzc` 由使用者另行更新。

## AppImage 标准更新

从 0.3.3 开始，x86_64 和 ARM64 的 AppImage 分别在 ELF 的 `.upd_info` 中嵌入更新信息，发布同名的 `.AppImage.zsync`。文件名架构段分别为 `amd64`、`aarch64`。每个控制文件指向对应标签下的完整 AppImage。

| 发布形式 | 嵌入的更新源 |
| --- | --- |
| Native 正式版 | `gh-releases-zsync`，查找最新正式发布中同架构的 `DezirClip-MyGo_*_<arch>.AppImage.zsync` |
| Native 预览版 | `zsync`，读取 `updater-channels` 下的 `DezirClip-MyGo-preview-<arch>.AppImage.zsync` |
| Tauri 0.3.3 | `zsync`，固定在 0.3.3 的 Tauri 文件上，避免跨桌面换装 |

安装了 [AppImageUpdate](https://github.com/AppImageCommunity/AppImageUpdate) 后，可以先读取信息，再检查外部工具提供的更新。把 `image` 改为自己的文件路径。

```sh
image=./DezirClip-MyGo_0.4.4_amd64.AppImage
"$image" --appimage-updateinformation
appimageupdatetool --check-for-update "$image"
```

应用内切到 Preview 不会把正式版文件的嵌入更新地址改为预览版。外部工具的增量更新和应用内签名验证是不同流程。需要应用内签名安装时，使用「关于」页。0.3.2 及更早的文件缺少标准信息，需要先使用应用内升级或手动安装。

## 维护者入口

- [版本管理、制品、复核与通道恢复](ci.md)
- [通道策略](../crates/dzc-host/src/update.rs)、[客户端检查](../frontends/dzc-surface/cmd/dzc-desktop/updater.go)、[发布验证](../tools/internal/release)
- [0.3.3 的双桌面历史合同](https://github.com/qiyuanhuakai/dezirclip/blob/v0.3.3/docs/updater.md)
