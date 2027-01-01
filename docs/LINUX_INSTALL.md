# DezirClip on Linux · Linux 安装指南

[English](#english) · [下载](https://github.com/qiyuanhuakai/dezirclip/releases) · [0.3 升级和回退](./data-safety.md#recovery) · [命令行](./cli.md)

## 选择安装包

先运行 `uname -m`。`x86_64` 对应 `amd64` 或 `x86_64`，`aarch64` 对应 `arm64` 或 `aarch64`。Native 桌面文件名包含 **MyGo**。`dzc-*.tar.gz` 是独立终端工具。

| 安装方式 | 要求和更新途径 |
| --- | --- |
| AppImage | glibc 2.35 起，包内自带 GTK 4.14 和 GLib 2.80。Ubuntu 22.04、Debian 12 等可优先选择。保存在有写权限的目录，使用应用内更新或 AppImageUpdate。 |
| DEB | 系统提供 GTK 4.14 或更高版本。用 `apt` 安装，应用内安装更新时需要 `apt-get` 和 `pkexec`。 |
| RPM | 同样需要 GTK 4.14 或更高版本。用 `dnf` 或 `zypper` 安装，应用内安装更新时需要可用的系统包管理器和 `pkexec`。 |
| Arch | 仅提供 x86_64 包，要求 GTK 4.14 或更高版本，用 `pacman -U` 升级。 |
| 独立 dzc | glibc 2.28 起。无桌面或不需要监控时可单独使用，见[独立包说明](./dzc-standalone.md)。 |

系统包通过包管理器安装 GTK 4、GStreamer 及 base、good 插件、X11、Xi、Xrandr、Xtst、D-Bus 与 `xdg-utils`。请保留桌面会话的密钥环和认证代理。无需为应用安装 WebKitGTK。旧系统遇到版本冲突时选 AppImage，请勿直接覆盖系统的 GTK、GLib 或 glibc。

## 安装与启动

以下示例只执行与下载文件相符的一行或一组。按实际文件名替换变量。图形应用使用日常账户启动。

```sh
image=./DezirClip-MyGo_0.5.0_amd64.AppImage
chmod +x "$image"
"$image"
```

```sh
sudo apt install ./package.deb
sudo dnf install ./package.rpm
sudo pacman -U ./package.pkg.tar.zst
```

系统包可在应用菜单打开或运行 `dezirclip-mygo`。新配置直接显示主窗口。已有配置会保留静默启动偏好，尝试已保存的全局快捷键。默认主窗口 `Ctrl+Alt+V`，快速粘贴 `Alt+C`。若安装了旧 Tauri，请先关闭其自启、备份并退出旧版，见[升级步骤](../README.zh-CN.md#从-03-升级)。

## AppImage 和标准更新

0.3.3 是更新过渡版。此前没有嵌入更新信息的文件需要先手动下载新包或使用应用内更新。0.3.3 的 Tauri AppImage 保留在最后一个 Tauri 版本，不会自动换装 Native。

从 0.4 起，`--dzc` 可直接运行 AppImage 内的匹配 CLI。一次性命令无需解包或手动安装运行时。长期终端配置、MCP 与 Shell 插件请使用固定路径的独立 CLI。请勿把临时挂载点加入永久 PATH。

```sh
"$image" --appimage-updateinfo
"$image" --dzc theme init --template iris --directory -o studio
"$image" --dzc theme pack studio -o iris.dzctheme
"$image" --dzc theme preview iris.dzctheme --language zh --scene history --mode light -o sample
```

- **应用内更新**按「设置 → 关于」的 Stable 或 Preview 选择，下载前核对平台和格式，安装前校验发布签名。可写目录中的原 AppImage 才能原地替换。
- **AppImageUpdate** 读取文件内 `.upd_info`。正式 Native 版匹配同一架构的最新正式发行文件，预览包读取固定的 Native 预览 `.zsync`。更改应用设置不会改写已下载文件。要改用另一个外部更新通道，换用该通道的 AppImage。
- `.zsync` 是增量更新描述文件，`.sig` 供签名验证。正常启动只需 `.AppImage`。外部更新器按自身规则验证文件，应用内的签名校验仅覆盖应用内安装。请在更新前退出其余实例。
- 若提示无法挂载，检查文件可执行权限和系统 FUSE 配置。也可用 `APPIMAGE_EXTRACT_AND_RUN=1 "$image"` 排查。临时解包启动不会把文件转换成系统包。

## X11 和 Wayland

在「设置 → 关于 → 构建详情」查看当前会话实际提供的能力。参阅[各桌面的可选组件](../README.zh-CN.md#wayland-上需要另装什么)和 [GNOME 扩展](../integrations/gnome-shell/README.md)。

| 情况 | 处理方法 |
| --- | --- |
| GNOME 只能手动保存 | 在设置中启用可选的后台捕获扩展。收到重新登录提示时先保存工作再注销。未启用时仍有手动入口。 |
| GNOME 没有托盘图标 | 可安装 AppIndicator 扩展。它与剪贴板捕获扩展相互独立。 |
| Wayland 快捷键、截图或贴边不可用 | 核对桌面门户及其后端。贴边需要合成器支持 Layer Shell，所需库已随包附带。 |
| 能复制，目标应用没有收到粘贴 | 先选目标编辑框。检查辅助功能和 AT-SPI 支持。失败后先确认目标输入框内容，再手动粘贴。 |
| 没有自动记录 | 检查暂停状态、隐私规则、来源排除及 Wayland Data Control 能力。X11 由剪贴板所有者变化触发。来源可能缺失，不能仅依赖来源排除保护秘密。 |
| DEB、RPM 无法安装更新 | 确认认证代理和 `pkexec` 可用。缺少权限时下载同架构、同格式的系统包手动安装。 |

OCR 可用 Tesseract 及所需语言包，视频缩略图需要能解码该格式的 FFmpeg。复制文件引用不会备份目标文件。请自行保存外部文件。用 `dzc get ID --raw` 读取原文，图片可使用 `--mime image/png`。旧 Flatpak 沙箱的数据与宿主机分开，请先用旧版导出备份。

## 从源码构建

在满足系统包基线的 Linux 桌面安装 Git、Rust、Go 1.27.3、C 编译器和 pkg-config。准备 D-Bus、X11、Xi、Xrandr、Xtst、PipeWire、GBM、Wayland、EGL、字体和 GTK 4 的开发包。完整版本与依赖安装以[当前 CI](../.github/workflows/ci.yml)及[发行构建](../.github/workflows/release.yml)为准。

```sh
go -C tools run -mod=readonly ./cmd/dzc-dev build
```

启动 `artifacts/dzc-desktop/<target>/dzc-desktop`，保留同目录下的 `dzc` 和 `dzc-service`。本机开发构建使用本机库。正式 AppImage 由[独立 Ubuntu 22.04 工具链](../scripts/compat/build-appimage.sh)构建。

<a id="english"></a>

## English

Choose the **MyGo** desktop file for `uname -m`. Use the AppImage on glibc 2.35+ systems with an older GTK. It bundles GTK 4.14 and GLib 2.80. DEB, RPM and x86_64 Arch packages require GTK 4.14+ on the host. Install these through your package manager and run `dezirclip-mygo` as a regular user. For AppImage, make the file executable and launch it from a writable folder. If mounting fails try `APPIMAGE_EXTRACT_AND_RUN=1 ./your.AppImage`.

Use `./your.AppImage --dzc theme --help` for the bundled CLI. `--appimage-updateinfo` prints the embedded update source. AppImageUpdate follows the downloaded file's channel and architecture, independent of the in-app Stable or Preview setting. The in-app installer verifies DezirClip signatures. A `.zsync` is companion metadata for external update tools. The [Wayland prerequisites](../README.md#what-do-i-need-to-install-on-wayland) cover GNOME capture and tray extensions, portals, AT-SPI and compositor features. [Read the migration steps](../README.md#upgrade-from-03) before opening a 0.3 profile in a newer version. Keep an encrypted backup and the original OS key.
