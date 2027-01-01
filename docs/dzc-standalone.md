# dzc 独立命令行工具

本压缩包含 Windows 或 Linux 的完整 `dzc`、匹配的可选集成和创作指南。使用本地 SQLite，无需启动桌面即可管理历史。打开旧数据前请先备份，阅读[0.3 升级和回退](./data-safety.md#recovery)。只有明确连接运行中服务的命令才会使用桌面会话。

本说明的 glibc 2.28 基线适用于 `v0.1.21-beta.1` 起的 Linux 独立包，包内附 `COMPATIBILITY.json`。已发布的资产保持原样：`v0.1.20` / `v0.1.20-alpha.3` Linux 包仍要求 glibc 2.35+，`v0.1.20-alpha.1` / `alpha.2` 仍要求 glibc 2.39+；alpha.1 / alpha.2 旧 Windows 包仍有原来的运行库要求。

新 Windows 独立 CLI 静态链接 MSVC C 运行库，无需 WebView2 或另装 Visual C++ 运行库。打包时会检查实际 PE 的普通导入和延迟导入，拒绝依赖 `VCRUNTIME`、`MSVCP` 或动态 UCRT 的产物。Windows ARM64 包由交叉编译产生，检查架构和导入表；尚未声称在 ARM64 机器上完成运行验证。

旧版 Windows 压缩包若提示缺少 `VCRUNTIME140.dll`，请安装匹配架构的 [Microsoft Visual C++ v14 运行库](https://learn.microsoft.com/en-us/cpp/windows/latest-supported-vc-redist)：[x64](https://aka.ms/vc14/vc_redist.x64.exe) / [ARM64](https://aka.ms/vc14/vc_redist.arm64.exe)，或升级至带兼容报告的新包。

解压后将 `dzc`（Windows 为 `dzc.exe`）所在目录加入 `PATH`，或直接使用完整路径：

```bash
dzc --version
dzc list --metadata --json
dzc add "hello"
dzc get latest --raw
```

同一用户的普通安装与桌面端共享默认数据库。CLI 也遵循桌面端默认数据目录里的 `datapath.txt` 自定义目录指向。若 CLI 可执行文件旁存在 `data/` 目录，则优先使用其中的 `clipboard.db`，形成该解压目录独立的可携式数据。`DEZIRCLIP_DB_PATH` 显式指定数据库时优先级最高，旧别名 `TIEZ_DB_PATH` 仅在前者未设置时使用。重复解压多个 CLI 不会自动合并多份数据库。完整位置与命令语义见 [CLI 文档](./cli.md)。

使用匹配版本的桌面端与 CLI。遇到由更新版本创建、超出当前支持范围的数据库结构时，程序会拒绝打开并要求升级，不会尝试降级或覆盖原数据。

旧 Flatpak 的数据与宿主机隔离，请从旧应用导出后再导入。从 0.4 起，AppImage 可用 `./your.AppImage --dzc theme --help` 调用随包工具。请勿把临时挂载点加入 PATH。长期使用终端、Shell 插件或 MCP 时，将本压缩包解压到固定目录。

Windows 当前会话示例：

```powershell
$env:Path = "C:\Tools\dzc;$env:Path"
$env:DZC_BIN = 'C:\Tools\dzc\dzc.exe'
dzc pick
```

原生 `dzc pick`、`dzc tui`、`dzc mcp` 和 `dzc bash/zsh/fish/nu/pwsh` 已内置于 CLI，无需 Python 或单独的脚本目录。默认选择界面和 Ctrl-G 插件使用内置 TUI。只有 `--backend fzf/dmenu/rofi` 需要对应的外部选择器。Shell 加载与 MCP 设置见 [集成指南](../integrations/README.md)。这些原生入口自 `v0.1.20-alpha.2` 起提供。0.5 起归档不再包含旧脚本。直接调用 `dzc-integrations.py` 的配置需按[迁移表](../integrations/README.md)改成 `dzc` 子命令。Rofi 脚本模式改用 `dzc rofi`，原来的 `dzc pick --backend rofi` 保持不变。

压缩包包含 [CLI 工作流](../skills/dzc-cli/SKILL.md)、[主题创作](../skills/dezirclip-theme/SKILL.md)和[旧主题样例](../skills/dezirclip-theme/assets/forest.theme.json)。要交给 Agent 使用，请复制整个对应目录。独立 CLI 支持离线创建、校验、迁移和打包。预览使用同一发行版桌面附带的 CLI。导入、导出和布局重置需连接运行中的匹配服务。详见[主题指南](./THEMES.md)。

自 `v0.1.21-beta.1` 起，Linux 独立 CLI 在对应 x86_64 / aarch64 架构的 AlmaLinux 8 容器中原生编译、链接，目标为 glibc 2.28+。CI 在 AlmaLinux 8（glibc 2.28）、Ubuntu 22.04 与 Debian 12 的干净容器中运行解压后的实际压缩包。构建不启用桌面依赖，压缩包与桌面构建使用独立目录。本机直接运行 Cargo 构建时，运行库要求取决于本机工具链和链接环境，不自动获得此基线。

独立 CLI 使用 GNU/glibc 动态链接，不承诺 Alpine 原生兼容。glibc 2.28 门槛仅针对独立 CLI。桌面随附的 `dzc` 和 `dzc-service` 跟随[桌面包的兼容基线](./LINUX_INSTALL.md)。

Linux 仍动态依赖系统的 D-Bus 库和 GCC 运行库；Ubuntu / Debian 缺失时可安装：

```bash
sudo apt-get install libdbus-1-3 libgcc-s1
```

AlmaLinux / RHEL 8 对应为 `sudo dnf install dbus-libs libgcc`。Bash 输入行集成需要 Bash 5+；AlmaLinux 8 默认的 Bash 4.4 不支持该集成，CLI、TUI 和 MCP 可照常使用。

包内 `COMPATIBILITY.json` 记录实际二进制 SHA-256、直接动态依赖、glibc 符号版本（包括弱符号）。CI 会拒绝高于 glibc 2.28 的要求或混入 GTK、WebKit、PipeWire 等桌面库。校验下载包时，先核对同名 `.sha256` 文件；兼容报告也与打包的二进制一起验证。

Linux 原生剪贴板读写需要可访问的 X11 会话，或提供 Data Control 的 Wayland 会话。在 SSH 终端中，可通过 OSC52 将远程文本复制到支持该功能的本地终端。

```bash
dzc copy 142 --target osc52
```

此操作无需远程 GUI，但不读取剪贴板或同步历史；最多 100000 个原始 UTF-8 字节。终端支持和权限仍决定是否实际写入。详见集成指南的 SSH 章节。

DezirClip 从 tiez-clipboard 派生，支持 Windows、Linux X11 和原生 Wayland，采用 GPL-3.0。压缩包内 `LICENSE` 保留适用许可证。 [上游仓库](https://github.com/jimuzhe/tiez-clipboard) · [DezirClip 仓库](https://github.com/qiyuanhuakai/dezirclip)
