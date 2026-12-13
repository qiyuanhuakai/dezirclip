<img src="./docs/images/icon-512x512.png" alt="" width="64" height="64">

# DezirClip

DezirClip 是一款本地剪贴板管理器。Windows 和 Linux 提供 **MyGo Native** 和 **Tauri** 两个桌面版本，macOS 提供 **MyGo Native** 预览版。复制过的文字、图片、链接和文件可以从历史中搜索、置顶、加标签，再粘贴回正在使用的应用。

[下载正式版](https://github.com/qiyuanhuakai/dezirclip/releases/latest) · [查看所有版本和预览版](https://github.com/qiyuanhuakai/dezirclip/releases) · [Linux 安装指南](./docs/LINUX_INSTALL.md) · [English](#english)

## 选择桌面版本

| | MyGo Native | Tauri |
| --- | --- | --- |
| 界面预览 | ![MyGo Native 版的剪贴板历史](./docs/images/readme-mygo-native.png) | ![Tauri 版的剪贴板历史](./docs/images/readme-tauri.png) |
| 桌面界面 | 使用 Go 原生绘制 | 使用系统 WebView |
| 下载时怎么认 | 文件名含 `MyGo`，Arch 包名为 `dezirclip-mygo-bin` | 文件名为 `DezirClip`，Arch 包名为 `dezirclip-bin` |
| Windows | x64、ARM64 的 NSIS 安装包 | x64、ARM64 的 NSIS 安装包 |
| Linux | x64、ARM64 的 AppImage、DEB 和 RPM | x64、ARM64 的 AppImage、DEB 和 RPM |
| macOS | Universal 应用，含 Apple 芯片和 Intel 两种架构 | 暂未提供 |

上图使用同一主题和示例数据。两个版本都可以访问当前系统用户的同一份本地剪贴板历史。选择一个适合系统环境的版本安装即可。

## 下载与安装

日常使用可选正式版。想体验新功能时，在发布页选择标有 **Pre-release** 的预览版。展开发布页的 **Assets**，按系统、架构和桌面版本选择安装包。`amd64`、`x86_64` 和 `x64` 指同一架构，`aarch64` 和 `arm64` 也指同一架构。

| 系统 | 下载内容 | 安装方式 |
| --- | --- | --- |
| Windows | 对应架构的 `setup.exe` | 双击运行安装向导 |
| macOS | `DezirClip-MyGo_<版本>_universal.app.zip` | 解压后将 `DezirClip.app` 拖入「应用程序」。更新时退出应用并替换旧版。 |
| Debian、Ubuntu 及衍生版 | `.deb` | 用软件中心打开，或运行 `sudo apt install ./下载的文件.deb` |
| Fedora、openSUSE 等 RPM 发行版 | `.rpm` | 用发行版的软件中心或包管理器安装 |
| 其他兼容的 Linux 发行版 | `.AppImage` | 赋予执行权限后运行。无法挂载时检查 FUSE，或改用对应的发行版安装包。 |
| Arch Linux x86_64 | 发布页中对应版本的 `.pkg.tar.zst`（如有） | 运行 `sudo pacman -U ./下载的文件.pkg.tar.zst` |

发布页中以 `dzc-` 开头的 ZIP 或 TAR.GZ 是独立命令行工具。桌面安装请选上表中的文件。 [安装命令和 Linux 排错](./docs/LINUX_INSTALL.md)

<a id="linux-dependencies"></a>

## 兼容性

- **Windows** 提供 x64、ARM64 安装包。Tauri 需要 Microsoft Edge WebView2。系统缺少运行库时可从微软下载安装。 [WebView2 下载](https://developer.microsoft.com/zh-cn/microsoft-edge/webview2/)
- **Linux Tauri** 需要 GTK 3 和 WebKitGTK 4.1。
- **Linux MyGo Native** 在采用 MyGO `v1.0.0-beta.2` 的版本中需要 **GTK 4.14 或更高版本**。Ubuntu 22.04、Debian 12 的默认 GTK 低于这个要求。安装旧版时请查看对应版本的发布说明。
- **发行版基线** Linux 桌面包基于 Ubuntu 24.04 构建。独立 `dzc` 的 Linux 兼容范围单独列在 CLI 安装指南中。 [独立 CLI 兼容性](./docs/dzc-standalone.md)
- **macOS** 编译目标为 macOS 13 及以上。已在 macOS 26 的 Apple 芯片环境验证启动。Intel 与最低系统版本仍待实机验证。预览包使用临时签名，未经 Apple 公证，系统可能阻止打开。
- **其他平台** 暂无移动端和 32 位系统安装包。

### macOS 使用说明

用菜单栏图标或 `⌘⇧V` 显示和隐藏历史窗口。关闭窗口后应用继续记录剪贴板，在菜单栏选择 **Quit DezirClip** 即可退出。

自动粘贴需要「系统设置 → 隐私与安全性 → 辅助功能」授权，可从菜单栏的 **Accessibility…** 打开。未授权时可复制条目，再在目标应用中按 `⌘V`。首次使用时请留意钥匙串访问提示。当前支持文本、带纯文本的 HTML、PNG 和本地文件地址。截图、OCR、独立快速粘贴面板和应用内安装更新暂未提供。

### Linux X11 与 Wayland

两个桌面版本均支持 X11 和原生 Wayland。Wayland 下的部分操作取决于你的桌面环境。

| 功能 | Wayland 所需支持 |
| --- | --- |
| 后台记录剪贴板 | 合成器提供 Data Control。缺少时可在 DezirClip 获得焦点后使用手动记录。 |
| 全局快捷键与截图 | 桌面提供相应门户。快捷键门户不可用时，可按设置页提示绑定桌面自定义命令。 |
| 屏幕边缘贴靠与双环半环 | 合成器提供 Layer Shell。 |
| 快速粘贴 | 选中的内容会复制到剪贴板。目标应用无法自动粘贴时，可手动粘贴。 |

[完整 Wayland 兼容性说明](./docs/wayland-experimental.md)

## 日常使用

1. 打开 DezirClip，然后照常复制内容。应用在运行时记录剪贴板。
2. 从托盘或已配置的快捷键打开历史。用搜索框查找记录，常用内容可以置顶或加标签。
3. 使用快速粘贴的默认快捷键 `Ctrl+Shift+V`。列表中用方向键选择，按 `Enter` 确认，按 `Esc` 关闭。可以在设置中修改快捷键或切换双环布局。
4. 在设置中调整主题、隐私规则或导出备份。更换电脑时，可以先导出备份，再到新电脑导入。历史保存在本机。

[自定义主题](./docs/THEMES.md) · [隐私与数据安全](./docs/data-safety.md)

### 更新

在设置的「关于」中可选择 Stable（正式版）或 Preview（预览版）。Windows NSIS 和可写的 Linux AppImage 支持应用内安装更新。DEB 和 RPM 通过系统包管理器安装。在支持的版本中，可以从应用内发起更新，再由系统请求授权。Arch 和其他手动安装场景可以从发布页下载对应版本的同类安装包更新。

## 命令行

桌面版附带 `dzc`，也可在发布页下载独立 CLI。想在终端查找剪贴板历史，可以从这两条命令开始。

```bash
dzc search "关键词"
dzc pick
```

[CLI 用法](./docs/cli.md) · [Shell、SSH 和 Agent 集成](./integrations/README.md)

## English

DezirClip is a local clipboard manager with two desktop editions. **MyGo Native** uses a Go-rendered interface and has `MyGo` in its download filenames. **Tauri** uses the system WebView and has standard `DezirClip` filenames. Both editions access the same local clipboard history for the current user.

Choose a Windows x64 or ARM64 installer, or a Linux x64 or ARM64 AppImage, DEB, or RPM. Windows Tauri requires WebView2. Linux Tauri requires GTK 3 and WebKitGTK 4.1. Linux MyGo Native builds using MyGO `v1.0.0-beta.2` require GTK 4.14+. On Wayland, background capture, shortcuts, screenshots, and edge docking depend on the compositor and available desktop portals.

On **macOS**, download `DezirClip-MyGo_<version>_universal.app.zip` and drag the extracted app to Applications. The preview targets macOS 13+ and includes Apple silicon and Intel binaries. Startup has been tested on macOS 26 on Apple silicon. The app is ad hoc signed and not notarized, so Gatekeeper may block it. Use the menu bar or `⌘⇧V` to show history. Automatic paste requires Accessibility access. Without it, copy an item and use `⌘V`. Quit the app before updating it manually.

[Stable downloads](https://github.com/qiyuanhuakai/dezirclip/releases/latest) · [All releases](https://github.com/qiyuanhuakai/dezirclip/releases) · [Linux installation](./docs/LINUX_INSTALL.md)

## 许可证

DezirClip 采用 GPL-3.0 许可证，源自 `jimuzhe/tiez-clipboard`。 [许可证](./LICENSE) · [上游项目](https://github.com/jimuzhe/tiez-clipboard)
