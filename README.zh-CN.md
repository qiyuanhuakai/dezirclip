<img src="./docs/images/icon-512x512.png" alt="" width="64" height="64">

# DezirClip

**[下载 0.5.1 正式版](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.1)** · [本次变化](docs/releases/v0.5.1.md) · [兼容范围](COMPATIBILITY.md#中文速查)

0.5.0、0.4.4 和 0.5 候选版可在「设置 → 关于」检查更新，升级会保留历史、快捷键和设置。只想接收正式版，请选择 Stable。仍在使用 0.3 的用户请先阅读[升级步骤](#从-03-升级)。

[English](./README.md) · **简体中文**

DezirClip 是一款适用于 Windows、Linux 和 macOS 的本地剪贴板管理器。复制过的文字、图片、链接和文件可以从历史中搜索、置顶、加标签，再粘贴回正在使用的应用。

[下载正式版](https://github.com/qiyuanhuakai/dezirclip/releases/latest) · [查看所有版本和预览版](https://github.com/qiyuanhuakai/dezirclip/releases) · [Linux 安装指南](./docs/LINUX_INSTALL.md)

## 界面语言

首次启动默认选择 **跟随系统**。简体中文环境显示简体中文，繁体中文环境（包括台湾、香港和澳门）显示繁体中文。其他语言环境或无法识别的环境显示英文。升级会保留已手动选择的语言。

在 **设置 → 界面设置 → 语言** 中可以切换到简体中文、繁体中文或 English，随时可改回「跟随系统」。更改系统语言后请退出并重新启动 DezirClip。Linux 按 `LC_ALL`、`LC_MESSAGES`、`LANG` 的顺序读取第一个非空值。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/images/iris-dark-zh.png">
  <img src="./docs/images/iris-light-zh.png" width="830" alt="Iris 主题的中文剪贴板历史，带搜索框、侧边导航和三列卡片">
</picture>

*上图是可选的 [Iris 示例主题](./docs/THEMES.md)，使用示例条目和模拟背景。默认布局按列表显示历史。*

## 从 0.3 升级

1. **先备份。** 在「设置 → 数据管理」导出备份，记下当前数据目录，保留原文件和系统密钥。手动更换安装包前，请从托盘或菜单栏完全退出旧版。
2. **MyGo Native** 0.3.2 及更早版本请先升级到 [0.3.3](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3)。在 0.3.3 的「设置 → 关于」选择 Stable，检查更新即可直升 0.5.1。应用会先生成恢复快照，再将数据库格式从 24 升至 25。
3. **Tauri** 最后一版为 [0.3.3](./docs/releases/v0.3.3.md)。退出前先关闭旧版登录自启，手动安装同系统和架构的 **MyGo** 包。Tauri 不会自动换装 Native。请勿同时运行两版。
4. 若提示选择数据目录，先核对路径和条目数。打开后检查受保护条目、附件、标签、快捷键和设置。请保留升级前的副本。**0.3 无法读取升级后的数据库**，回退前请先[恢复到新目录](./docs/data-safety.md#recovery)。

## 下载与安装

日常使用可选正式版。想体验新功能时，在发布页选择标有 **Pre-release** 的预览版。展开发布页的 **Assets**，按系统、架构选择文件名含 `MyGo` 的桌面安装包。`amd64`、`x86_64` 和 `x64` 指同一架构，`aarch64` 和 `arm64` 也指同一架构。

| 系统 | 下载内容 | 安装方式 |
| --- | --- | --- |
| Windows | 对应架构的 `setup.exe` | 双击运行安装向导 |
| macOS | Apple 芯片选 `*_aarch64.dmg`，Intel 选 `*_x86_64.dmg` | 打开 DMG，将 `DezirClip.app` 拖入「应用程序」，推出磁盘映像后启动。 |
| Debian、Ubuntu 及衍生版 | `.deb` | 用软件中心打开，或运行 `sudo apt install ./下载的文件.deb` |
| Fedora、openSUSE 等 RPM 发行版 | `.rpm` | 用发行版的软件中心或包管理器安装 |
| 其他兼容的 Linux 发行版 | `.AppImage` | 赋予执行权限后运行。无法挂载时检查 FUSE，或改用对应的发行版安装包。 |
| Arch Linux x86_64 | 发布页中对应版本的 `.pkg.tar.zst`（如有） | 运行 `sudo pacman -U ./下载的文件.pkg.tar.zst` |

发布页中以 `dzc-` 开头的 ZIP 或 TAR.GZ 是独立命令行工具。桌面安装请选上表中的文件。 [安装命令和 Linux 排错](./docs/LINUX_INSTALL.md)

<a id="linux-dependencies"></a>

## 兼容性

- **Windows** 提供 x64、ARM64 安装包，使用原生界面，无需 WebView2。
- **Linux AppImage** 要求 glibc 2.35 或更高版本，自带 GTK 4.14 和 GLib 2.80。Ubuntu 22.04 和 Debian 12 推荐使用此格式，无需替换系统库。
- **Linux DEB、RPM 和 Arch 包**使用发行版的图形库，需要 **GTK 4.14 或更高版本**。[独立 CLI](./docs/dzc-standalone.md) 的 glibc 基线为 2.28。
- **macOS** 编译目标为 macOS 13 及以上。macOS 13 仍待实机验证。应用使用临时签名，未经 Apple 公证，系统可能阻止打开。
- **其他平台** 暂无移动端和 32 位系统安装包。

### macOS 使用说明

- **显示历史**　左键点菜单栏图标，或按 `⌘⇧V`。再次点击可隐藏。右键或按住 Control 点击可打开设置、快速粘贴或退出。菜单文字跟随应用语言。
- **粘贴到其他应用**　选中输入框后，可以先在 DezirClip 里搜索。即使搜索框拿到了焦点，点卡片也会回到原应用粘贴。若在点卡片前主动切到其他应用，则以新应用为目标。自动粘贴需要「隐私与安全性 → 辅助功能」授权，可从菜单栏打开。未授权或没有可用目标时，点卡片会复制内容，可手动按 `⌘V` 粘贴。
- **预览与快速粘贴**　悬停卡片可查看详情，也可以固定预览。快速粘贴支持列表、单环和双环，在「设置 → 工具」中切换布局和快捷键。
- **截图与文字识别**　在「工具」中截取选区或主屏幕，按提示允许屏幕录制。Apple Vision 在本机识别图片文字，仅保存在内存里的图片也能识别。剪贴板支持文本、带纯文本的 HTML、PNG、JPEG、TIFF 和本地文件地址。

首次启动时可能出现钥匙串访问提示。关闭窗口后应用会继续记录剪贴板。液态玻璃主题在 macOS 26 上使用系统玻璃材质，旧系统回退到系统模糊效果。

macOS 无法可靠确认哪个应用写入了系统剪贴板。普通复制记录不显示来源应用或图标，也不提供按应用排除的设置。若旧配置中有按应用忽略或保护的规则，自动记录会暂停。可从历史页查看旧规则或清除旧名单。仅在接受所有应用的复制内容都可能被记录时恢复。

macOS 上请使用键盘全局快捷键。导入的鼠标中键绑定会保留，但不会触发。数据目录固定，可通过备份导出和导入迁移。DMG 内含[离线主题和恢复工具](#命令行)。完整 CLI、终端选择器、MCP 服务及自动安装创作指南的功能目前限 Windows 和 Linux。

从 beta.13 及更早的 ZIP 版升级时，先退出应用并手动替换一次。DMG 版在「设置 → 关于」中支持自动检查和确认安装。请使用可写的 `/Applications` 或 `~/Applications` 目录，不要从挂载的 DMG 内更新。

**更新后点卡片不能自动粘贴**　临时签名更新后，系统可能仍显示旧版已获授权。在「设置 → 剪贴板设置 → 辅助功能 · ⌘V」中检查状态。若系统已勾选但仍然无效，选择「重新授权…」，确认后在系统设置中重新允许 DezirClip，再从菜单栏退出并重新打开应用。若重置失败，在「辅助功能」列表中移除旧条目，重新添加「应用程序」中的 DezirClip。无需删除历史或钥匙串。

更新后若提示无法读取历史密钥，请保留原数据目录和登录钥匙串。核对系统提示中的 `dzc-darwin-host` 和 `org.dezirclip.history-key.v1`，信任当前版本后选择「始终允许」。若已将旧数据移出，请退出应用，分别备份新旧目录后恢复原来的完整 `~/Library/Application Support/DezirClip` 目录。不要混用两份历史库的文件。

### Linux X11 与 Wayland

DezirClip 支持 X11 和原生 Wayland。Wayland 下的部分操作取决于你的桌面环境。

#### Wayland 上需要另装什么？

先在「设置 → 关于 → 构建详情」查看当前桌面提供的能力。大部分桌面已预装门户和辅助功能服务，缺哪项再补哪项。

| 想使用的功能 | 需要安装或启用的内容 | 怎样验证或替代 |
| --- | --- | --- |
| 后台自动记录 | 支持 Data Control 的桌面无需另装。GNOME Shell 46–51 可在应用内安装下文的 **DezirClip 扩展**。 | 在其他应用里新复制一段文字。没有监听时，可在主窗口点「保存当前剪贴板」。 |
| GNOME 顶栏托盘 | 安装并启用 [AppIndicator](https://extensions.gnome.org/extension/615/appindicator-support/)。已有托盘的桌面通常无需另装。 | 查看右上角，并确认「常规设置 → 隐藏托盘图标」已关闭。 |
| 全局快捷键、区域和全屏截图 | 需要 `xdg-desktop-portal` 和适合当前桌面的后端，按系统提示授权。见下方列表。 | 在「工具」试一次截图。若桌面不提供全局快捷键，可把设置页所示命令绑定到系统快捷键。 |
| 自动粘贴、顺序粘贴 | 精简桌面可能要补装 `at-spi2-core` 并启用辅助功能。目标输入框也要支持 AT-SPI。 | 先选中目标输入框再点卡片。目标不可用时，按提示手动粘贴。 |
| 双环半环、贴边收起、跟随鼠标 | 需要桌面支持 [Layer Shell](https://github.com/wmww/gtk4-layer-shell)。Native 安装包随附 GTK 4 Layer Shell 库。 | GNOME 默认不提供这一协议，单装库不能开启贴边。仍可用全环和列表。 |
| OCR 文字识别 | Fedora 安装 `tesseract`、`tesseract-langpack-eng`、`tesseract-langpack-chi_sim`。Debian／Ubuntu 安装 `tesseract-ocr`、`tesseract-ocr-eng`、`tesseract-ocr-chi-sim`。 | 在「设置 → 工具 → OCR 引擎状态」重试。X11 也使用这些包。 |
| 视频缩略图 | 安装提供 `ffmpeg` 命令且支持相应视频格式的 FFmpeg 包。 | 无法解码时，可用播放器打开原文件。 |
| 打开文件、文件夹和链接 | 精简桌面可能需要补装 `xdg-utils`，并设置对应的默认应用。 | 先在桌面中试着打开相同的文件或链接。 |
| 在应用内安装 DEB 或 RPM 更新 | 需要运行桌面认证代理，并安装 `pkexec`（Debian／Ubuntu 包名为 `pkexec`，Fedora 为 `polkit`）。DEB 使用 `apt-get`，RPM 使用 `dnf5`、`dnf` 或 `zypper`。 | 缺少这些工具时可从[发布页](https://github.com/qiyuanhuakai/dezirclip/releases)下载对应安装包。AppImage 更新无需这些工具。 |

**保存快捷键后请留意桌面授权提示。** 桌面可能分配其他组合键。设置页会显示改派后的按键，尚未获确认的快捷键也会有提示。若按键无效，请检查系统的键盘设置。

**选择桌面门户后端**　GNOME 使用 `xdg-desktop-portal-gnome`，KDE Plasma 使用 `xdg-desktop-portal-kde`，Hyprland 使用 `xdg-desktop-portal-hyprland`，COSMIC 使用 `xdg-desktop-portal-cosmic`。Sway、labwc 等桌面可用 [`xdg-desktop-portal-wlr`](https://github.com/emersion/xdg-desktop-portal-wlr) 提供截图，它不提供全局快捷键。niri 请保留发行版随会话提供的门户配置。按当前桌面选择，无需全部安装。不同后端和版本提供的接口各异。

**应用排除与来源图标**　Wayland 下无法可靠识别复制来源，不能自动显示来源图标或按来源匹配规则。为避免误记，「隐私设置」中的应用排除列表非空时会暂停自动记录。仅在愿意记录所有应用时清空列表。安装托盘或剪贴板扩展不会改变这项限制。

**Fedora Workstation 等 GNOME 桌面** · 在 GNOME Shell 46–51 上，点击主窗口的「自动记录 → 安装并启用」。桌面版已内置扩展，无需终端、额外下载或管理员权限。扩展可以读取其他应用中新复制的内容，默认关闭。

如果显示「待重新登录」，请先保存工作，再注销并重新登录 GNOME。连接成功前仍可点「保存当前剪贴板」。在「设置 → 剪贴板设置 → GNOME 后台记录」中可以取消启用或停用扩展。[启用说明与 AppImage 更新](./docs/wayland-experimental.md#gnome-扩展)

**GNOME 托盘图标** · 可从应用列表再次打开 DezirClip，在「设置 → 常规设置」中选择「退出 DezirClip」。要显示托盘图标，请在[扩展管理器](https://flathub.org/apps/com.mattjakeman.ExtensionManager)的「浏览」页搜索并启用 [AppIndicator](https://extensions.gnome.org/extension/615/appindicator-support/)。托盘和剪贴板记录可以分别启用。

[完整 Wayland 兼容性说明](./docs/wayland-experimental.md)

## 日常使用

1. 打开 DezirClip，然后照常复制内容。新配置默认显示主窗口，升级时会保留已有的「静默启动」设置。
2. 从托盘打开历史，或在 Windows 和 Linux 上按 `Ctrl+Alt+V`，在 macOS 上按 `⌘⇧V`。用搜索框查找记录，常用内容可以置顶或加标签。
3. 按 `Alt+C`（macOS 上为 `⌥C`）打开快速粘贴。列表中用方向键选择，按 `Enter` 确认，按 `Esc` 关闭。可以在设置中修改快捷键或切换列表和环形布局。
4. 如需退出后保留新复制的内容，请打开「设置 → 剪贴板设置 → 持久化存储」。新配置默认在内存中保留本次会话的记录，升级时保留已有设置。换电脑时，可以先导出加密备份，再到新电脑导入。

在**快速粘贴**列表中，点击搜索框下的类型标签可筛选记录。再次点击同一标签可清除筛选，保留搜索词。单环在中心预览当前选中项。双环在内环选类型，外环显示该类型最近的记录。**1** 代表当前环里最新的一条。拖动圆心到屏幕左侧、右侧或顶部即可贴边，点击箭头收起，鼠标移到拉手上即可展开。

要把文字或链接分享为二维码，右键点击记录，选择「二维码」。扫码得到的内容保留原文和大小写。点击二维码即可放大，密集的二维码可能临时扩大窗口。再次点击或按 `Esc` 返回。也可以复制 SVG 放大显示。

可以切换八套内置主题，也可导入离线主题。**澄湾**使用磨砂背景和圆形工具键，**折页**使用不透明纸面、分隔线和方形勾选框。喜欢某套主题的配色时，可以单独把布局恢复为标准样式。

[下载「航邮 · 特快」主题包](https://raw.githubusercontent.com/qiyuanhuakai/dezirclip/v0.5.1/design/Airpost-Express.dzctheme)，在「设置 → 界面设置 → 导入主题」中选择文件。选中主题后点击「应用此布局」，即可使用带编号的紧凑卡片、设置目录和最多三列的历史。多列布局在紧凑和普通模式下都会优先填入最短的一列。

[自定义主题](./docs/THEMES.md) · [隐私与数据安全](./docs/data-safety.md)

以上快捷键适用于全新安装和恢复默认设置。升级会保留原有绑定，包括旧版默认值。

### 选择粘贴方式

在 **设置 → 剪贴板设置 → 粘贴方案** 中选择。默认的「自动」会根据应用、内容和可用权限选择一次操作。若无法确认结果，请先检查目标输入框，DezirClip 不会再尝试另一种方式。

- **快捷键粘贴** 先写入剪贴板，再发送系统默认或自定义组合键。输入自定义组合键后按回车保存。
- **模拟输入（文本插入）** 把纯文本送入输入框，保留剪贴板原文。选择「模拟键盘输入」后可以调节按键间隔。图片、文件和保留格式的富文本仍需剪贴板。
- **特殊逻辑粘贴** 使用目标应用支持的粘贴操作。可用选项随系统权限和桌面环境变化。

「自动」在 macOS 上优先用 **⌘V**，在 Windows 和 Linux 上通常用 **Ctrl+V**。部分终端需要 **Ctrl+Shift+V**。如果快贴已占用这个组合键，「自动」会避开它。可以改绑快贴热键，让终端使用原来的组合键。「自动」不会使用 Linux 鼠标选区（PRIMARY）。没有适用的方式时，请从剪贴板手动粘贴。

要为某个应用单独设置，先选好粘贴方案，在「为应用保存此方案」中搜索已打开的应用，选中即保存。也可点击铅笔，输入程序文件名或 macOS 应用标识，例如 `notepad.exe` 或 `com.apple.TextEdit`，按回车保存。保存后可切回日常方案。Wayland 只列出能识别的应用。原来的「游戏模式」会迁移为模拟键盘输入。

macOS 用户可在 **设置 → 常规设置 → 闲置释放渲染线程** 中开启自动释放，设置隐藏后等待的秒数（5–3600）。菜单栏、快捷键和剪贴板记录继续运行，下次显示时会重建主窗口。

### 更新

在「设置 → 关于」中可选择 Stable（正式版）或 Preview（预览版）。Stable 只接收正式版，Preview 会在两条通道中选择较新的版本。切回 Stable 后若本机版本更高，会保留当前版本，直到有更新的正式版。计划升级 1.0 的 0.4.4 Native 用户可跳过 0.5 系列。详见[升级与恢复约定](COMPATIBILITY.md#中文速查)。

Windows NSIS、可写的 Linux AppImage 和从 DMG 安装到可写「应用程序」目录的 macOS 版支持应用内安装更新。DEB 和 RPM 通过系统包管理器安装。在支持的版本中，可以从应用内发起更新，再由系统请求授权。Arch 和其他手动安装场景可以从发布页下载对应版本的同类安装包更新。

**AppImageUpdate** 按 AppImage 内嵌的更新信息工作。正式版跟踪同架构正式版，预览版跟踪 Native 预览版。配套的 `.zsync` 文件供更新工具读取。切换应用内通道不会改写内嵌信息。

## 命令行

**Windows 和 Linux** 桌面版附带完整的 `dzc` 命令行工具，发布页也提供[独立 CLI](./docs/dzc-standalone.md)。使用 AppImage 时，将 `./your.AppImage --dzc theme --help` 中的文件名换成实际名称即可调用随包工具。在终端查找历史可以运行以下任一命令。

```bash
dzc search "关键词"
dzc pick
```

**macOS** 应用内附有离线主题创作和数据恢复工具。运行 `"/Applications/DezirClip.app/Contents/Helpers/dzc" theme --help` 查看命令。已安装主题的导入导出请使用桌面设置页。

[CLI 用法](./docs/cli.md) · [Shell、SSH 和 Agent 集成](./integrations/README.md)

## 支持

**1.0 维护计划**　1.0 准备期间，日常使用推荐 0.5.1 正式版。[公开兼容约定](COMPATIBILITY.md#中文速查)涵盖资料、备份、命令和集成。从 1.0.0 正式版开始，更新聚焦缺陷、安全、数据完整性和必要的系统兼容修复。请使用合成数据[反馈问题](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml)。

[隐私与权限](PRIVACY.md#本地数据和权限) · [私下报告漏洞](SECURITY.md#私下提交漏洞) · [维护政策](MAINTENANCE.md#维护范围) · [构建和发布](docs/ci.md)

## 许可证

DezirClip 采用 GPL-3.0 许可证，源自 `jimuzhe/tiez-clipboard`。 [许可证](./LICENSE) · [上游项目](https://github.com/jimuzhe/tiez-clipboard)
