# DezirClip

适用于 Windows、Linux X11 和原生 Wayland 的本地剪贴板工作台。保存、搜索和恢复剪贴板历史，也能通过 `dzc` 把同一份数据接入终端、启动器和 Agent。

本项目派生自 [jimuzhe/tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard)。剪贴板监听、历史存储和隐私授权由本地 Rust 服务负责。Tauri 使用系统 WebView，MyGo Native 使用 Go 绘制桌面界面。两个桌面版本与 `dzc` 可在同一用户环境下访问同一份历史。

桌面发行同时提供 Tauri 和 MyGo Native。Windows x64 / ARM64 提供 NSIS 安装包，Linux x64 / ARM64 提供 AppImage、deb 和 rpm。Arch Linux x86_64 可下载 `dezirclip-bin`（Tauri）或 `dezirclip-mygo-bin`（MyGo Native）的 `.pkg.tar.zst`，使用 `sudo pacman -U <文件名>` 安装。同一发行还附有包含 `PKGBUILD` 和 `.SRCINFO` 的配方归档。Stable 和 Preview 支持 Windows NSIS 和 Linux AppImage 应用内更新，系统软件包沿用原安装方式更新。

[下载发布版本](https://github.com/qiyuanhuakai/dezirclip/releases) · [CLI 文档](./docs/cli.md) · [终端与 MCP 集成](./integrations/README.md) · [Linux 安装指南](./docs/LINUX_INSTALL.md) · [English](#english)

## 安装

需要图形界面时，从 Releases 下载 Windows 安装包或 Linux deb/AppImage/rpm。仅使用脚本、SSH 或终端工具时，可下载独立 `dzc`，不必运行桌面主程序。

| 独立 CLI 压缩包 | 平台 |
| --- | --- |
| `dzc-VERSION-windows-x86_64.zip` | Windows x64 |
| `dzc-VERSION-windows-aarch64.zip` | Windows ARM64 |
| `dzc-VERSION-linux-x86_64.tar.gz` | Linux x64 |
| `dzc-VERSION-linux-aarch64.tar.gz` | Linux ARM64 |

`VERSION` 对应发布版本号。每个独立压缩包包含真正的 `dzc` 二进制、许可证、说明、完整的集成运行文件目录 `integrations/`、CLI Skill `skills/dzc-cli/` 和主题构建 Skill `skills/dezirclip-theme/`，不含开发测试文件；对应 `.sha256` 文件用于校验下载。

自 `v0.1.21-beta.1` 起，Linux 独立 CLI 的 x86_64 / aarch64 包在对应架构的 AlmaLinux 8 环境中编译、链接，基线降至 glibc 2.28+，并在 AlmaLinux 8、Ubuntu 22.04、Debian 12 中验证实际压缩包；仍动态依赖系统的 D-Bus 和 GCC 运行库（Ubuntu / Debian 包名为 `libdbus-1-3`、`libgcc-s1`）。压缩包附带 `COMPATIBILITY.json`，记录真实二进制的校验值和动态依赖。这是 GNU/glibc 构建，不是 musl 或 Alpine 原生包。Windows 独立 CLI 静态链接 MSVC 运行库，无需另装 Visual C++ 运行库或 WebView2。此基线仅适用于独立 CLI；Linux 桌面包仍在 Ubuntu 24.04 构建，保留 X11、WebKitGTK 4.1 及各自运行库要求，详见 [CLI 安装说明](./docs/dzc-standalone.md)和 [Linux 指南](./docs/LINUX_INSTALL.md)。

已发布附件保持原样：`v0.1.20` / `v0.1.20-alpha.3` 的 Linux 独立包仍要求 glibc 2.35+；`v0.1.20-alpha.1` / `alpha.2` 仍要求 glibc 2.39+。alpha.1 / alpha.2 旧 Windows 包缺少 `VCRUNTIME140.dll` 时需安装匹配架构的 [Microsoft Visual C++ v14 运行库](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)：[x64](https://aka.ms/vc14/vc_redist.x64.exe) / [ARM64](https://aka.ms/vc14/vc_redist.arm64.exe)。

`dzc pick/tui/mcp` 与 Shell 初始化入口自 `v0.1.20-alpha.2` 起提供。较旧发布包请使用各自随包说明；运行 `dzc --help` 可确认当前二进制支持的命令。

解压后将二进制目录加入 `PATH`；也可在适配器中用 `DZC_BIN` 指定完整路径。例如：

```powershell
# Windows，按实际解压目录修改；仅影响当前会话
$env:Path = "C:\Tools\dzc;$env:Path"
$env:DZC_BIN = 'C:\Tools\dzc\dzc.exe'
dzc --version
```

```bash
# Linux，假设解压到 ~/tools/dzc
export PATH="$HOME/tools/dzc:$PATH"
export DZC_BIN="$HOME/tools/dzc/dzc"
dzc --version
```

桌面安装也附带 `dzc`，可在设置中查看实际路径。同一宿主机用户环境中的普通独立 CLI 默认共享历史；Flatpak 沙箱默认目录独立，AppImage 挂载路径也不适合永久加入 `PATH`。具体用法见 [CLI 安装说明](./docs/cli.md#安装与路径)。更换机器不会自动获得另一台机器的历史，路径覆盖与可携式安装的区别见 [数据库路径说明](./docs/cli.md#数据库路径与退出码)。

## 桌面端能做什么

- 本地 SQLite 历史，支持文本、富文本、图片、文件、代码、URL、标签和置顶。
- 快速粘贴浮层、多组快捷键、区域截图、OCR 图片搜索、文本转换和备份导入导出。固定视频预览后可在小窗播放本地视频文件，支持的编码取决于系统解码器。
- 六套内置主题为云母、亚克力、平白（FlatWhite）、液态玻璃、科幻和复古。支持导入导出 CSS 主题包。Tauri 提供 WebView 的闲置回收与 GPU 设置，MyGo Native 可按应用设置回收闲置主窗口。
- 新捕获的文本保留首尾空白和原始换行，预览与搜索单独规范化；X11 优先使用 XFixes，必要时回退到包含图片的轮询。
- “设置 → 剪贴板设置 → 不记录这些应用”可排除后续来源应用捕获，每行一个完整应用名、可执行文件名或路径，忽略大小写，可省略 `.exe`，离开输入框后生效。已有历史不受影响，无法识别的来源不能可靠排除。

复制内容后，用配置的全局快捷键打开历史。Quick Paste 默认快捷键为 `Ctrl+Shift+V`，用 ↑/↓ 选择、Enter 粘贴、Esc 关闭。捕获需要主程序运行；仅打开 CLI 不会启动后台桌面监听。

从 `v0.3.0-alpha.2` 起，两种桌面版均可在原生 Wayland 中启动并使用历史界面。后台监听需要 Data Control，全局快捷键使用桌面提供的门户，快贴选择后通过剪贴板交付。项目不提供云同步。 [Wayland 兼容性](./docs/wayland-experimental.md)

## 标签与自定义主题

进入标签页时自动选中第一个标签。宽窗口使用侧栏，窄窗口使用带搜索和创建入口的下拉栏。标签与内容滚动时自动加载。“全部可见”在当前标签中按隐私授权显示受保护内容，也可与管理模式同时使用。管理模式支持跨页全选当前搜索结果和确认批量删除。移除普通标签会保留所属记录。

设置的「外观」只提供内置主题选择和文件导入。导入包包含完整 CSS，可定义材质、形状、布局、阴影与控件状态，禁止外部资源。详见[主题指南](./docs/THEMES.md)，Agent 可使用 [dezirclip-theme Skill](./skills/dezirclip-theme/SKILL.md) 编写主题；也可从[森林示例](./skills/dezirclip-theme/assets/forest.theme.json)开始。安装包附带该 Skill，在「设置 → 工具 → Agent Skill → 主题构建」打开目录后，将整个目录复制到 Agent 的 skills 目录，即可用 `$dezirclip-theme` 请求生成完整主题包。

改造的测量范围、静态 CSS 审计和验证结果见[标签与主题性能记录](./docs/tag-theme-performance.md)。

## CLI：历史与当前剪贴板

```bash
dzc list --metadata --json --exclude-sensitive
dzc search "project" --ids
dzc get 142 --raw
dzc copy 142 --quiet
dzc clipboard read
printf 'hello\n' | dzc clipboard write -
dzc add "常用片段"
dzc tag add 142 work
dzc export backup.json
```

`list/search/get/add` 操作历史数据库，GUI 关闭时也能工作。`clipboard read/write` 操作当前系统剪贴板，`copy ID` 按记录格式复制文本、HTML、图片或文件。Linux 原生剪贴板读写需要可访问的图形会话，Wayland 还需要合成器提供 Data Control。 [CLI 文档](./docs/cli.md)

`--raw` 不补换行；`--mime image/png` 可输出图片字节；列表/搜索支持 JSON、元数据、TSV 和过滤后分页。`--exclude-sensitive` 在解密前排除已标记敏感或加密记录，无法识别所有未标记的私人内容。备份内嵌图片原始字节；文件列表、视频及 HTML 外链资源仍引用原文件。完整参数见 [CLI 文档](./docs/cli.md)。

## 选择与终端管理

安装 `dzc` 后直接运行：

```bash
dzc pick                         # 内置选择界面，Enter 复制
dzc tui                          # 搜索、预览、标签、置顶及确认后删除
dzc pick --query meeting --kind text
dzc pick --action print           # 输出原始文本，保留换行
```

`pick` 默认使用内置终端界面。已安装其他选择器时，也可选择：

```bash
dzc pick --backend fzf
dzc pick --backend dmenu
dzc pick --backend rofi
```

原生界面无需 Python、curses 或外部选择器。↑/↓ 选择，`/` 搜索，Enter 执行动作，`q` 或 Esc 退出；`p` 置顶，`t/u` 添加/移除标签，`d` 输入 `yes` 后删除。默认动作是复制；`--action print/id/insert/osc52` 可输出正文、ID、Shell 文本或发送到终端剪贴板。界面只绘制到控制终端，重定向输出可得到纯数据。

新版默认界面使用 [Ratatui](https://ratatui.rs/)：历史与预览分栏、内容类型与标签、完整行选中状态、行号和滚动条；窄终端自动改为上下布局。支持终端尺寸变化与 `NO_COLOR`。下图来自真实终端输出，使用虚构示例记录：

![dzc 默认终端界面](./docs/images/dzc-tui.png)

## Shell：按 Ctrl-G 插入当前输入行

按当前 Shell 选择一行加载；常用时将该行放入自己的启动配置：

```bash
eval "$(dzc bash)"        # Bash 5+
eval "$(dzc zsh)"         # Zsh
dzc fish | source        # Fish 3.4+
```

```powershell
dzc pwsh | Out-String | Invoke-Expression  # PowerShell 7 + PSReadLine
```

Nushell 0.116+ 使用其用户自动加载目录：

```nu
dzc nu --install ($nu.user-autoload-dirs.0 | path join dzc.nu)
# 重新打开 Nushell 后按 Ctrl-G
```

`dzc nu` 也可仅打印初始化脚本。`--install` 只写入明确指定的新 `.nu` 文件；遇到不同的已有文件会拒绝覆盖。其他 Shell 命令只打印脚本，不修改启动配置。

Ctrl-G 默认打开内置 TUI，把选中的内容插入编辑缓冲区，保留多行和末尾换行，等待用户确认。可用 `DZC_PICKER=fzf/rofi/dmenu` 切换外部选择器，用 `DZC_BIN` 指定其他 CLI。选中内容不会被当作脚本执行，取消不会改动输入行。完整说明见 [集成指南](./integrations/README.md#shell-编辑缓冲区集成)。

## SSH：把远程文本复制到本地

在支持并允许 OSC52 的本地终端连接远程主机：

```bash
ssh -t user@server
# 以下在远程执行
dzc pick --action osc52
dzc copy 142 --target osc52
printf 'remote note\n' | dzc clipboard write - --target osc52
```

OSC52 无需远程 GUI 或 `DISPLAY`，最多发送 100000 个原始 UTF-8 字节，超限报错且不截断。它只写控制终端，stdout 保持为空；不读取本地剪贴板、不自动粘贴或同步历史。成功表示序列已发送，实际写入仍由终端权限和容量决定。单层 tmux 穿透需显式添加 `--osc52-passthrough tmux`，并自行允许 tmux 的 `allow-passthrough`。原生系统剪贴板仍是默认目标。

## 只读 MCP 与 Agent Skill

MCP 客户端直接启动 `dzc mcp`：

```json
{
  "mcpServers": {
    "dezirclip": {
      "command": "/absolute/path/to/dzc",
      "args": ["mcp"]
    }
  }
}
```

Windows 将 `command` 改为实际的 `dzc.exe` 路径。服务通过 stdio 提供 `clipboard_list`、`clipboard_search`、`clipboard_get`，无网络监听。列表和搜索只返回有界元数据；正文需单独读取，敏感标签和加密记录在解密前排除。服务不提供写入、复制、删除或执行工具。

过滤依据是已有敏感标签和加密状态，不能识别所有私人内容；未标记的私人明文仍可被 Agent 读取。只有希望提供给客户端的本地数据库才应配置到 MCP，完整边界见 [数据安全说明](./docs/data-safety.md)。

直接使用 CLI 的 Agent 可安装 [`skills/dzc-cli`](./skills/dzc-cli/)。协议边界、配置和旧适配器兼容说明见 [集成指南](./integrations/README.md)。

## 开发与验证

使用 Node.js 22.12+、项目固定的 pnpm 11.0.9 和稳定版 Rust；Windows 还需 C++ 构建工具与 WebView2，Linux 构建依赖见 [安装指南](./docs/LINUX_INSTALL.md)。

```bash
pnpm install
pnpm run tauri:dev
pnpm run build
pnpm run i18n:check
pnpm run test:unit
cargo test --manifest-path src-tauri/Cargo.toml
python3 -m unittest discover -s integrations/tests -v
python3 -m unittest discover -s scripts/tests -v
pnpm run tauri:build
```

Linux 原生 release 构建后，运行 `pnpm run tauri:bundle:rpm` 补充 RPM；常规 Tauri 构建生成 deb/AppImage，Windows 继续生成 NSIS。RPM 单独使用包版本与 release 字段表达预发布顺序，应用和 CLI 的 SemVer 不变。该补充命令不接收 debug、交叉目标或其他 Tauri 参数。

桌面构建产物在 `target/release/bundle/`。只构建 CLI 可运行 `cargo build --manifest-path src-tauri/Cargo.toml --no-default-features --bin dzc --release`，无需编译桌面依赖。分发兼容包使用 Python 3.11+ 的 `scripts/build-standalone-dzc.py --platform windows-x86_64` 等参数构建，再把返回的二进制路径传给 `scripts/package-dzc.py --platform windows-x86_64 --binary 路径`；Linux 构建脚本需要 Docker，在对应架构的 AlmaLinux 8 容器中编译、链接。本机直接 Cargo 构建不会自动获得 glibc 2.28 基线。`scripts/verify-dzc-package.py 压缩包路径` 会解压后检查动态依赖、版本和独立进程间的数据持久化；`scripts/verify-dzc-linux-runtime.py 压缩包路径` 在 AlmaLinux 8、Ubuntu 22.04、Debian 12 中验证实际包。发布流程与安装命令以仓库脚本及对应版本说明为准；旧 roadmap 仅作为历史规划，不是当前功能清单。

## 许可证与来源

DezirClip 使用 GPL-3.0，源自同样使用 GPL-3.0 的 [jimuzhe/tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard)。适用的原始版权和许可证声明予以保留。

## English

The tag manager selects the first tag when opened, switches between a sidebar and a searchable dropdown, and loads more results as you scroll. Show All permits revealing protected content within the current tag under the active privacy policy. It can be used alongside batch selection. Appearance includes six built-in themes and supports imported CSS theme packages. See the [theme guide](./docs/THEMES.md) and [theme authoring Skill](./skills/dezirclip-theme/SKILL.md).

Desktop and standalone packages include `skills/dzc-cli/` and `skills/dezirclip-theme/`. Open the theme Skill from Settings → Tools → Agent Skill → Theme authoring, copy that whole folder into your Agent's skills directory, then use `$dezirclip-theme` to request a full theme package. Import the generated file from Settings → Appearance → Import theme.

DezirClip is a local clipboard workspace for Windows, Linux X11, and native Wayland. Tauri runs in the system WebView. MyGo Native renders its desktop UI in Go. Both editions and the `dzc` CLI share the local Rust history service and storage. A pinned preview can play a local video using the system's available codecs. [Upstream project jimuzhe/tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard)

Both desktop editions run on native Wayland starting with `v0.3.0-alpha.2`. Background capture uses Data Control, global shortcuts use the desktop portal, and Quick Paste copies the selected item to the clipboard. [Wayland compatibility](./docs/wayland-experimental.md)

Download Tauri or MyGo Native for Windows x64 / ARM64 (NSIS) and Linux x64 / ARM64 (AppImage, deb or rpm) from [Releases](https://github.com/qiyuanhuakai/dezirclip/releases). Arch Linux x86_64 has `dezirclip-bin` (Tauri) and `dezirclip-mygo-bin` (MyGo Native) `.pkg.tar.zst` packages for `pacman -U` and matching source recipe archives. Windows NSIS and Linux AppImage receive in-app updates through Stable and Preview. System packages use the original install method.

Standalone archives are named `dzc-VERSION-{windows,linux}-{x86_64,aarch64}` with `.zip` on Windows or `.tar.gz` on Linux. Each includes the CLI, license, matching `integrations/`, and Agent Skill. Check the accompanying `.sha256` and binary-bound `COMPATIBILITY.json`. Since `v0.1.21-beta.1`, x86_64 and aarch64 Linux standalone builds compile and link natively in AlmaLinux 8 for glibc 2.28+, with actual archives verified in AlmaLinux 8, Ubuntu 22.04 and Debian 12. System D-Bus/GCC runtime libraries are still required. Published `v0.1.20` / `v0.1.20-alpha.3` Linux CLI assets retain their glibc 2.35+ requirement. Alpha.1/alpha.2 retain glibc 2.39+. Keep CLI and adapters on matching versions.

The glibc 2.28 baseline applies only to the standalone CLI. Linux desktop packages are built on Ubuntu 24.04 and retain their desktop runtime dependencies, including X11 client libraries. Tauri uses WebKitGTK 4.1. A direct local Cargo build uses the local system's build and runtime baseline.

Add the extracted binary directory to `PATH`, or set `DZC_BIN` to its absolute path. History commands work without the GUI; native clipboard access needs an accessible desktop session. Ordinary host installations share the current user's history; Flatpak defaults are sandboxed, and AppImage mount paths are temporary. See the [CLI reference](./docs/cli.md) for stable installation paths, sandbox access and portable data locations. Archives contain all integration runtime files, excluding development tests.

```bash
dzc list --metadata --json --exclude-sensitive
dzc search "project" --ids
dzc get 142 --raw
dzc copy 142 --quiet
dzc clipboard read
printf 'hello\n' | dzc clipboard write -
```

The GUI offers history, tags, pinning, rich text, images, files, OCR search, screenshots, text transforms and themes. Quick Paste defaults to Ctrl+Shift+V. Use the arrow keys to select an item, Enter to confirm, or Esc to close. New captures preserve original whitespace and line endings. X11 uses XFixes with image-aware polling fallback. Source application exclusions block future captures when the source can be identified.

New standalone Windows builds statically link the MSVC runtime and require no extra Visual C++ runtime or WebView2. Older alpha.1/alpha.2 archives may still require the matching architecture's [Microsoft Visual C++ v14 runtime](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist). This does not change desktop installer requirements.

The following native entry points are available since `v0.1.20-alpha.2`; check `dzc --help` when using older releases. They require no Python or curses:

```bash
dzc pick                         # built-in selection, Enter copies
dzc tui                          # search, preview and manage history
dzc pick --backend fzf            # optional: fzf / dmenu / rofi
eval "$(dzc bash)"                # Bash 5+ initialization
eval "$(dzc zsh)"                 # Zsh initialization
dzc fish | source                # Fish initialization
```

PowerShell 7: `dzc pwsh | Out-String | Invoke-Expression`. Nushell 0.116+: `dzc nu --install ($nu.user-autoload-dirs.0 | path join dzc.nu)`, then restart Nu. Ctrl-G uses the built-in TUI and inserts literal text into the editing buffer, preserving newlines and waiting for confirmation. Set `DZC_PICKER` to fzf/rofi/dmenu to use an external selector. Shell output commands do not modify startup files; the explicit Nu installer refuses conflicting files.

The redesigned default TUI uses Ratatui, with history/preview panels, type badges, tags, line numbers and a responsive stacked layout on narrow terminals. It respects `NO_COLOR`; the screenshot above shows actual terminal output with synthetic records.

For SSH, use `dzc pick --action osc52` or `dzc copy ID --target osc52`. Text is written to the controlling terminal, capped at 100000 original UTF-8 bytes, without readback or history sync; success means sent. Single-layer tmux passthrough is explicit. The terminal must support and permit OSC52.

Configure MCP with the absolute `dzc` path as `command` and `["mcp"]` as `args`. It provides bounded, read-only list/search/get tools over stdio and excludes sensitive/encrypted records before decoding. Untagged private plaintext remains readable; this filter cannot identify all private content. See [data safety](./docs/data-safety.md), the [integration guide](./integrations/README.md), or install the [Agent Skill](./skills/dzc-cli/) for direct CLI use.

Build with the commands in the development section above. DezirClip and its upstream are licensed under GPL-3.0; applicable original copyright and license notices are retained.
