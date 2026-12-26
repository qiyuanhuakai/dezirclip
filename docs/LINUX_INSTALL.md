# DezirClip Linux 安装指南

## 支持范围

Linux 发布包包含 x86_64 和 aarch64。Tauri 和 MyGo Native 均支持 X11 和原生 Wayland。在 Wayland 下，后台监听使用 Data Control。GNOME Shell 46–51 用户还可以从 v0.3.0-beta.15 起在主窗口选择「自动记录 → 安装并启用」，安装随包提供的可选扩展。双环贴边收展需要 Layer Shell，截图和全局快捷键需要桌面提供对应门户。参见 [Wayland 可选依赖清单](../README.zh-CN.md#wayland-上需要另装什么)和 [Wayland 兼容性](./wayland-experimental.md)。

Wayland 无法可靠识别复制来源。如果「不记录这些应用」列表非空，自动记录会暂停，窗口会显示原因。安装扩展不能解除此限制。下文有关 XFixes 和来源应用识别的说明适用于 X11。

### 在 Ubuntu 22.04 或 Debian 12 上安装

请使用 **v0.3.1 或更新的 AppImage**。可用 `getconf GNU_LIBC_VERSION` 查看系统的 glibc 版本。x86_64 和 aarch64 的两种 AppImage 都以 glibc 2.35 为基线，使用系统的 C 运行库和图形驱动。

| 版本 | AppImage 随包提供 | DEB、RPM、Arch 或本地运行所需的系统库 |
| --- | --- | --- |
| MyGo Native | GTK 4.14、GLib 2.80、Wayland 客户端库 | GTK 4.14 或更高版本 |
| Tauri | GTK 3、WebKitGTK 4.1 及相应 GLib | GTK 3 和 WebKitGTK 4.1 |

如果旧 AppImage 启动时报 `GLIBC_2.38` 或 `GLIBC_2.39`，请退出应用并手动替换为同一桌面版、同一架构的新文件，恢复执行权限后打开。保留原来的数据目录，无需升级系统 GTK 或自行替换 `libc.so.6`。下载后首次启动可以离线进行。两个版本均需本地图形会话，Wayland 的可选功能仍取决于桌面提供的协议。

独立 `dzc` 从 `v0.1.21-beta.1` 起使用 AlmaLinux 8 原生构建，基线为 glibc 2.28+，仍需 D-Bus 和 GCC 运行库。更早版本的要求见[独立 CLI 说明](./dzc-standalone.md)。

无图形会话时，`dzc list/search/get` 仍可访问数据库。`dzc clipboard read/write` 需要可访问的 X11 会话，或提供 Data Control 的 Wayland 会话。通过 SSH 使用时，命令操作进程能访问的远程图形会话。

## 安装依赖

以下为源码构建依赖，与 [README](../README.md#linux-dependencies) 保持一致。普通 deb/rpm 安装会由包管理器解析打包声明的运行依赖。Tauri 2 使用 WebKitGTK **4.1**；旧指南中的 `libwebkit2gtk-4.0-dev` 不适用。发行版基础包名参考 [Tauri 2 官方前置依赖](https://v2.tauri.app/start/prerequisites/#linux)。

### Ubuntu / Debian

```bash
sudo apt update
sudo apt install -y \
  build-essential \
  curl \
  wget \
  file \
  libssl-dev \
  libxdo-dev \
  libgtk-3-dev \
  libgtk-layer-shell0 \
  libwebkit2gtk-4.1-dev \
  libayatana-appindicator3-dev \
  librsvg2-dev \
  patchelf \
  pkg-config \
  libclang-dev \
  libpipewire-0.3-dev \
  libgbm-dev \
  libx11-dev \
  libxi-dev \
  libxrandr-dev \
  libxtst-dev \
  tesseract-ocr \
  tesseract-ocr-eng \
  tesseract-ocr-chi-sim
```

### 其他发行版

先按上述 Tauri 官方指南安装本发行版的基础开发依赖，再安装截图、X11 与 OCR 所需的对应包。重要包名区别：

| 发行版 | WebKitGTK 4.1 开发包 | 应用指示器相关包 |
| --- | --- | --- |
| Arch Linux | `webkit2gtk-4.1` | `libappindicator-gtk3` |
| Fedora | `webkit2gtk4.1-devel` | `libappindicator-gtk3-devel` |
| openSUSE | 官方指南列为 `webkit2gtk3-devel`，需确认提供 `webkit2gtk-4.1` 的 pkg-config 文件 | `libappindicator3-1` |

构建前可确认 WebKit 开发文件：

```bash
pkg-config --modversion webkit2gtk-4.1
```

`tesseract` 用于 Linux OCR，可按需求安装语言数据。X11 自动粘贴使用原生 XTest。Linux 托盘使用 StatusNotifierItem 和 D-Bus，需要桌面环境提供托盘宿主。

## 从源码构建

准备稳定版 Rust、Node.js 22.12+ 和 `package.json` 固定的 pnpm 11.0.9。当前 Vite 7 的 Node 范围为 `^20.19.0 || >=22.12.0`，Node 18 或较早的 Node 20 不满足要求；参见 [Vite 环境要求](https://vite.dev/guide/#scaffolding-your-first-vite-project)。项目已包含 Tauri CLI，无需另装全局 CLI。

```bash
git clone https://github.com/qiyuanhuakai/dezirclip.git
cd dezirclip
pnpm install
pnpm run tauri:dev
```

需要暂时关闭窗口追踪、边缘吸附和鼠标快捷键服务来排查启动问题时：

```bash
pnpm run tauri:dev:safe
```

正式构建会先构建前端与 `dzc` sidecar，再打包桌面应用：

```bash
pnpm run tauri:build
pnpm run tauri:bundle:rpm
```

产物位于 `target/release/bundle/`。首条命令生成 deb、AppImage，第二条仅在 Linux 原生 release 构建后补充 RPM，不接收 debug 或交叉目标参数。应用/CLI 保持完整 SemVer；例如 `0.2.0-alpha.1` 的 RPM 使用 Version `0.2.0`、Release `0.alpha.1`，正式版使用 Release `1`，保证预览版排在正式版之前。不要分发缺少 `dist/web` 的手工桌面构建。只需 CLI 时可运行 `cargo build --manifest-path src-tauri/Cargo.toml --no-default-features --bin dzc --release`，输出 `target/release/dzc`，无需 GTK/WebKit/PipeWire 开发依赖。本机构建仍使用本机链接环境；跨发行版分发使用 `scripts/build-standalone-dzc.py` 的 AlmaLinux 8 Docker 构建路径，以获得 glibc 2.28 基线，详见 [独立 CLI 说明](./dzc-standalone.md)。

## 安装发布包

从 [GitHub Releases](https://github.com/qiyuanhuakai/dezirclip/releases) 下载对应架构的文件。以下 `VERSION_ARCH` 是文件名占位，请替换为实际下载的文件名：

```bash
# AppImage
chmod +x ./DezirClip_VERSION_ARCH.AppImage
./DezirClip_VERSION_ARCH.AppImage

# Debian / Ubuntu
sudo apt install ./dezirclip_VERSION_ARCH.deb

# Fedora
sudo dnf install ./dezirclip_VERSION_ARCH.rpm
```

openSUSE 使用其包管理器安装 rpm。AppImage 运行依赖还取决于发行版的 FUSE 配置；若挂载失败，先按发行版说明排查，或使用 deb/rpm。`dzc` 随应用安装，位置随打包形式变化；在设置中查看 CLI 路径后加入 `PATH`，详见 [CLI 文档](./cli.md)。

### 历史 Flatpak

Flatpak 可从旧版发布页安装。常规发布提供 Tauri 和 MyGo Native 的 AppImage、deb 与 rpm。后期历史 Flatpak 已内置 OCR 与粘贴依赖，alpha.1/alpha.2 需要另外处理这些工具。

```bash
flatpak remote-add --if-not-exists --user flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak install --user ./DezirClip-VERSION-linux-ARCH.flatpak
flatpak run io.github.qiyuanhuakai.dezirclip
```

自动粘贴仍需要 X11 会话、正确的窗口焦点和支持相应快捷键的目标应用。内置工具不会授予 Wayland 输入模拟权限，也不代表完整 Wayland 支持。OCR 在沙箱内本地执行，默认使用英文和简体中文；可用 `DEZIRCLIP_OCR_LANG` 选择已安装的语言。

如需从源码复现旧包，安装 `org.gnome.Platform//50`、`org.gnome.Sdk//50`、`flatpak-builder`、Xvfb 和 X11 开发库后，运行 `pnpm run tauri:build`、`pnpm run flatpak:prepare`、`pnpm run flatpak:build`，再运行 `python3 scripts/verify-flatpak.py flatpak/build`。验证在隔离的 X11 会话中运行 OCR 和粘贴检查。

Xvfb 验证仅启动一次，准备期限仍为 15 秒；其标准错误直接保留在 CI 日志中，另记录原进程 PID、退出状态、单调耗时和最多 32 字节的 displayfd 原数据。只有完整的十进制显示号加换行且原进程仍运行才进入粘贴检查。Xvfb 与合成接收窗口均只清理原 `Popen` 对象：终止后最多等待 10 秒，必要时强杀并再等 10 秒；强杀或清理异常使验收失败，已有首个错误保持并输出清理诊断。这些诊断未证明此前 ARM64 启动失败的根因。[Python subprocess 文档](https://docs.python.org/3/library/subprocess.html)说明未消费的管道可阻塞子进程，`Popen.wait` 超时也不会自动清理子进程。

## 剪贴板捕获与内容保真

X11 优先订阅 XFixes 的剪贴板所有者变化，纯图片复制同样会触发读取。XFixes 不可用或连接失败时，回退到 100 ms 轮询；指纹包含文本、文件 URI、图片尺寸和像素，不再只检查文本。轮询仍可能漏掉两次采样间已被覆盖的短暂内容，快速连续复制也会受到来源应用和剪贴板可读取时机影响。

文本正文保留首尾空白和原始 CRLF/LF，预览、分类和搜索规范化单独进行。用 `dzc get ID --raw` 可无额外换行地读取存储正文；图片使用 `--mime image/png`。旧版本已修剪的内容无法从历史中恢复。

设置中的“不记录这些应用”对应新键 `app.excluded_source_apps`，默认空。每行填写应用名、可执行文件名或完整路径，忽略大小写并完整匹配，可省略 `.exe`；离开输入框后生效。它仅阻止后续自动捕获，不删除旧记录。来源识别优先读取剪贴板所有者的 PID，缺少时回退前台应用；权限不足或缺少 PID 时不能保证准确识别，因此不能把来源排除当作绝对隐私边界。

`dzc clipboard write` 和 `dzc copy ID` 在 X11 和提供 Data Control 的 Wayland 下由轻量后台进程持有 selection。主 CLI 返回后内容仍可粘贴，其他应用替换剪贴板时持有进程退出。

## 排错

### 启动或链接失败

检查运行时依赖和图形会话：

```bash
ldd target/release/dezirclip | grep 'not found'
printf '%s\n' "$XDG_SESSION_TYPE" "$WAYLAND_DISPLAY" "$DISPLAY"
dzc capabilities --json
pkg-config --modversion webkit2gtk-4.1
```

请在目标桌面会话的终端运行。能力报告可以确认当前是否连接原生 Wayland，以及合成器是否提供 Data Control。

### 复制成功但自动粘贴失败

在 Wayland 中，快贴会复制所选条目，可在目标应用中按 Ctrl+V 粘贴。X11 的自动粘贴需要正确焦点及目标应用支持对应的粘贴快捷键。

### 没有捕获新记录

确认未暂停监听，且来源应用不在排除列表。日志中可看到 XFixes 启动或轮询回退信息。可单独禁用 XFixes 以检查回退路径：

```bash
DEZIRCLIP_DISABLE_LINUX_SERVICES=clipboard_xfixes pnpm run tauri:dev
```

`DEZIRCLIP_DISABLE_LINUX_SERVICES=clipboard_listener` 会完全关闭剪贴板监听；变量还支持逗号分隔的 `window_tracker`、`edge_docking`、`mouse_hotkey` 和 `all`。旧名称 `TIEZ_DISABLE_LINUX_SERVICES` 仍兼容，优先使用新名称。

监听实现位于 `src-tauri/src/infrastructure/linux_api/clipboard_listener.rs`，原生剪贴板实现与来源识别分别位于同目录的 `clipboard.rs`、`window_tracker.rs`。完整接口与可选终端工具见 [CLI 文档](./cli.md)和 [集成指南](../integrations/README.md)。
