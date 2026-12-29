# DezirClip 0.4 验证记录

[v0.4.0-rc.1](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.4.0-rc.1) 是 [v0.4 规格](specs/spec-v0.4.md) 的首个候选版。升级前请先做加密备份。数据库从 24 迁移到 25 后，0.3.3 无法直接打开。回退时请[恢复到新目录](data-safety.md#recovery)。

## RC.1 公开包实测

[首次发布](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51993392561)从工作流启动至 Native Preview 核验完成共 17 分 21 秒，包含排队时间。全部目标首次通过。[发行清单](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.4.0-rc.1/dezirclip-candidate.json)对应提交 `ff5d65f4`。逐一下载并对照 33 个附件的 SHA-256，另验证了 10 份桌面更新签名。桌面只发布 MyGo Native，无 Tauri、Flatpak 和 Windows 便携 ZIP。

| 范围 | 使用发布文件复核的结果 |
| --- | --- |
| 版本与通道 | 两条稳定通道保持 0.3.3。在独立 X11 会话中，0.3.3 Native x64 AppImage 选择 Preview 后查到并安装 RC.1。重启保留合成历史，文件与公开包逐字节相同。0.3.3 Tauri 在两个通道都显示迁移指引，保留旧库。 |
| Windows | x64 在标签工作流中从 0.3.3 升级。[ARM64 另行核对原始发行清单并使用两个公开安装包](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52047229222)。两种架构均通过九项检查，覆盖 Unicode 目录、安装、升级、启动、重装、卸载、资料保留、占用保护及中断恢复。[较早的 ARM64 检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51995555855)从 0.2.0 开始。 |
| Linux | x64、ARM64 的 DEB 和 RPM 及 x64 的 Arch 包通过升级与卸载后资料保留检查。Arch 的起点由 0.3.3 DEB 重打包，核对了与原 Arch 包一致的三个可执行文件。另通过 Sway 1.9 的九项检查及 Fedora 44 GNOME 50 隔离账户中的扩展授权、后台记录、停用回退和无托盘操作。 |
| AppImage | 核对两种架构的内嵌更新地址与 `.zsync`。在 x64 上给 AppImageUpdate 显式指定各架构的预览地址，从 0.3.3 分别重建 x64 和 ARM64 的 RC.1，与公开包逐字节相同。每份复用约 1.2 MiB。GitHub 匿名访问曾限流，重试后成功。外部工具会提示缺少内嵌 GPG 签名，应用内更新独立校验 `.sig`。 |
| macOS | Intel 与 Apple Silicon 的 DMG 均通过启动、同包 helper、更新验签与回退、托盘、快贴、预览及窗口重建检查。使用临时签名，未经 Apple 公证。 |
| 主题 | 用 Windows 与 Linux x64 发行包分别生成 40 张离线预览。两端互读 Iris 的 `.dezirotheme` 和 `.dzctheme`，导出后逐字节核对原件。 |

## 从双桌面迁移

| 0.3 入口 | 0.4 入口与处理 | 本轮证据 |
| --- | --- | --- |
| Tauri 更新 | 0.3.3 停在原通道，关于页说明手动迁移。先备份、停用旧自启再退出，核对目录后主动安装 Native。 | 在独立 X11 会话中用已发布的 0.3.2 Tauri AppImage 检查、取消、再安装 0.3.3。重启后核对同版本、历史、迁移提示和 Preview。 |
| MyGo Native 更新 | 先装 0.3.3，再选择 Native Preview。独立索引按同一平台、架构和安装类型选择文件。 | 同样从 0.3.2 Native 更新至 0.3.3。两版均比对升级后 AppImage 与公开文件的 SHA-256。见 [0.3.3 发行](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51934303561)、[通道约定](updater.md)。 |
| AppImage 外部更新 | 正式版 Native 查询同架构的正式发布，预览版使用对应架构的预览地址。Tauri 固定为最后一版。 | 0.3.3 的四个 AppImage 均验证内嵌信息与同名 `.zsync`。用 AppImageUpdate 实际读取 x64 文件，使用显式更新地址将没有元数据的 0.3.2 Native 重建为 0.3.3 并逐字节对照。 |
| 备份、历史、标签、设置、附件和密钥 | 沿用资料目录。Windows 和 Linux 有歧义时列出路径与记录数。读取格式 24 的库前检查可用性，先留存快照，事务迁移到 25。 | 公开 Windows 0.3.3 CLI 建库，0.4 读取、校验快照。旧版拒绝打开 25，恢复到新目录后旧版读回原记录。用合成数据对照密文、附件与收藏摘要、置顶、标签、旧 CSS、空快捷键、粘贴方式、启动设置与资料标识，验证拒绝覆盖已有恢复目录。Linux 长路径下用真实 0.3.3 DEB 重现迁移错误，修复后原库可搜，保留一份快照。另有事务回滚、附件、权限和密钥失败的自动测试。见[恢复步骤](data-safety.md#recovery)。 |
| 主窗口、搜索、设置、快贴、预览、截图和隐私 | 由 MyGo Native 调用原有 Host 及平台适配。自动粘贴受目标和权限约束。保留复制兜底与手动入口。 | 见下表。Tauri 专属 React 页面、CSS 和 WebView 构建退出。更新签名仍在发行工具中复用原签名格式。 |
| 开发和命令行接口 | Windows 和 Linux 保留本地 CLI、TUI、MCP 和 Service。Mac 包内有受限的离线主题及恢复工具。 | [CLI 文档](cli.md)、[构建与发布](ci.md)。独立 CLI 不包含渲染器。预览须安装配套桌面。 |

## 开发阶段的可复核证据

[源码检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51989116539)覆盖 Rust、Go、翻译、端到端边界和打包规则。安装包演练使用一次性签名凭据，真实发行包由标签工作流重新构建、签名和读回。

| 环境 | 观察方法与结果 |
| --- | --- |
| Windows x64、ARM64 | [构建](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51983810460)与[运行验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51985035094)使用 `8e6bb9c4`。两套 NSIS 均完成 Unicode 目录下的安装、从签名 0.3.3 升级、启动、重装、占用和中断恢复、卸载与资料保留。 |
| Linux x64、ARM64 | 同轮通过 AppImage 和系统包内启动器的历史页、后台身份检查。两种架构的 DEB、RPM 及 x86_64 Arch 包从 0.3.3 安装、升级、重装、卸载后保留资料。[旧系统检查](../scripts/compat/test-appimages.sh)在 Ubuntu 22.04 断网环境运行实际 AppImage、离线 Iris、界面与服务。DEB、RPM 和 Arch 仍需要系统提供 GTK 4.14 以上版本。 |
| X11，无合成器 | 在独立 Xvfb、Openbox 与合成数据中拖窗、反向滚动、调节预览透明度、重复收放。窗口位置改变后尺寸保持 544 × 704。四次收放未增生渲染进程。开启空闲销毁后重新唤出得到新进程，关闭后保留原进程。检查列表、单环、双环外形与透明区。模拟旧版更新交接后继续占用搜索和两种粘贴键 0.9 秒，修复前 0/3、修复后 3/3 注册。 |
| Wayland | 隔离 Sway 1.9、wlr 与 Layer Shell 下运行[现有桌面检查](../scripts/native-wayland-fixture/README.md)。`a8679fc3` 的 9 个入口检查通过，覆盖历史、搜索、快捷操作、截图入口与目录迁移。报告 SHA-256 为 `2add11d1bd54022d904e0e9a550be7270bbf84bf44501fa8eaf7fe69e28ed7a7`。 |
| GNOME | 在禁用网络的 Fedora 43（GNOME Shell 49.1）和 Fedora 44（GNOME Shell 50.0，`c51f8059`）的 Mutter Devkit 会话中运行[扩展验收](../scripts/tests/gnome-clipboard.sh)。通过安装前确认、取消、下次登录激活、自动记录、禁用后手动记录、即时恢复、隐藏后捕获、无托盘重新打开和退出。只在临时账户启用扩展。 |
| macOS | [两种架构的 DMG 演练](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51985444312)使用隔离资料，检查同包 helper、剪贴板格式、粘贴与无目标时复制、菜单栏多语言和重建后的点击、悬浮与固定预览的连续拖动、快贴、截图取消、空闲销毁与唤出。安装和更新另验签名、窗口就绪、回退及篡改拒绝。应用使用临时签名，未经 Apple 公证。 |

## 布局、绘制和离线资源包

- [Deziro UI 0.9.0](https://github.com/qiyuanhuakai/deziro-ui/actions/runs/51948504948) 经公开包回读。[0.9.1](https://github.com/qiyuanhuakai/deziro-ui/actions/runs/51988980591) 修复分段选项长短标签并排时的多余换行。Windows 和 Linux 均用公开的两个 Go 模块，未替换为本地开发目录。应用与独立消费者均能使用通用包。`TestNativeSkinPackages` 比较八套主题的明暗模式，更换包、配方与模式 ID 后，用 MyGo 比较历史页和设置页的 32 组像素。另验控件、材质、轮廓、透明度和独立 ID 的一致性。
- [Iris](../design/iris) 不继承内置主题。用同一工程分别打包、验证、导入和导出 `.dezirotheme` 与 `.dzctheme`。测试包括超过单次消息上限的文件、切换授权代次、重复 ID、缺失或错误资源、非法路径、重复槽位、无效表达式与回退。导入默认不启用。授权导出可逐字节读回原件，布局可独立重置。
- 调整宽度验证列数、锚点、选择、焦点和折叠动作。宽度在 980、412、941、402 DIP 间切换时，双栏和侧栏内编辑中的数字继续保留，光标可接着输入。隐私授权、删除、取消和关闭仍由应用控制。
- [主题指南](THEMES.md)包含固定时间点、宽屏、窄屏、高缩放、静态和无模糊示例。离线导出每组十个场景、两种明暗模式，共 40 张图。交互预览在错误编辑后保留上一次有效画面，修复文件后可重载。合成数据用于验证控件和回退，实际系统玻璃由桌面端检查。
- 0.3.3 可读取从十个模板生成的 V2 兼容副本。新 V3 可选字段超出旧解析能力时应先查看转换损失。旧 CSS 可导入并保留已有原件，但旧库未保存的字节无法恢复。

## 受限容器短测

本次使用 [RC.4 保留的短测脚本](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.0-rc.4/scripts/performance/native-quick.sh)。在同一台机器上顺序运行断网的独立容器。镜像 `sha256:8a2ff5ab850217cf5cfecc46309a9d1f6baf8534f08c50e8fa63158804c222bf`，2 个逻辑 CPU，2 GiB，Xvfb 1280 × 900，软件渲染，平白浅色标准列表。每版使用同一份 1,000 条文本与 20 张图片的副本，预热一次，连续五轮，首尾均隐藏静置 10 秒。每轮检查指定内容与缩略图，均成功，始终保留一个渲染进程。

| 指标 | 冻结基线 0.3.2 | [初测包 7e925a58](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51970113556) | 差值 | 备注 |
| --- | ---: | ---: | ---: | --- |
| 唤出中位数，ms | 271.91 | 293.23 | +21.32 | 最慢 339.40 与 555.05。中位数未超过 27.19 ms 复核线，单次慢唤出仍值得留意。 |
| 搜索中位数，ms | 453.55 | 286.29 | −167.26 | 最慢 470.85 与 337.09。缩短了连续输入后的等待。 |
| 缩略图中位数，ms | 378.68 | 373.61 | −5.07 | 最慢 411.61 与 400.59。差值低于 20 ms 采样间隔，按持平记录。 |
| 静置匿名内存，MiB | 169.17 | 173.90 | +4.73 | 从预热增长 16.56 与 20.33。两版均连续增长，触发一次复核。 |

按 cgroup v2 的 `memory.stat` 读取 `anon`，包含后台、渲染和测试桌面。限制图片缓存并在持续隐藏后归还空闲内存。[仅复核内存](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51973596365)使用 `67c0f4de`。两版最终为 168.42 和 149.16 MiB，差值 −19.26 MiB，从预热增长 5.16 和 11.69 MiB。候选包各次取样为 137.47、154.88、162.25、168.74、163.40、164.38、149.16 MiB，未再连续上涨。初测 70 秒，复核 76 秒，共 146 秒。镜像准备、编译、下载、安装与其它功能测试均在计时之外。数据只描述这两次容器对照，不代表最终标签、低配实机、GPU、输入延迟或电池表现。

## 仍需实机核对

本轮不把历史版本的实测沿用到新包。Windows 跨屏缩放和拔屏、真实文件重命名框及中文输入法组合、Narrator 全流程，Fedora GNOME 与 KWin 用户登录会话的实际门户授权，macOS 13、用户设备更新后的系统权限和多屏环境仍需按设备检查。Sway 无法证明 GNOME 默认就有后台记录能力。请按[平台说明](../README.zh-CN.md#wayland-上需要另装什么)启用可选依赖。
