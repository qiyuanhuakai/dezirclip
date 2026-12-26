# CI 验证范围与发布基线

本页沿用 DZC-ARCH-001 的 C0 验收结构，记录以 `ba0ad71f7b9d8caddac45d0bc5588254a8273482`（`v0.2.0`）为基线的当前工作流。后续修改 workflow 时应同时更新本页。

**正常 tag 发布调用候选源码验收，不构建或发布 Flatpak。** 手动 full、日常开发检查和 tag 发布是不同路径。以下“执行”描述配置选中的步骤。

## 触发与任务范围

入口见 [CI 工作流](../.github/workflows/ci.yml) 和 [Release 工作流](../.github/workflows/release.yml)。实例数按矩阵展开后的实际 job 计算，不计被跳过的模板或复用工作流的外层名称。

| 入口 | 当前要求的任务 | 覆盖限制 |
|---|---|---|
| `master` push / 任意 PR | 前端、Rust 与 Go 开发检查，特定路径变更时增加历史 MyGo 安装验收 | 开发检查随正常 PR 和 push 自动执行 |
| 手动 `mode=development` | 开发检查及历史 MyGo 安装验收 | 手动触发缺少可靠 diff 基线，历史安装器按需执行规则要求运行 |
| 手动 `mode=full`（未指定专项时的默认模式） | 开发检查、历史 MyGo 安装验收、四目标桌面和当前 Windows x64 MyGo 安装验收、四目标 standalone、六场景 NSIS、两个 Flatpak | Windows ARM64 的桌面和 standalone 任务是交叉构建 |
| `mode=source-acceptance` 或 Release 复用调用 | 前端、Rust 与 Go 开发检查，Linux / Windows x64 的源码、真实客户端和桌面验收，写出绑定候选提交和 attempt 的凭据 | Linux x64 包含隔离 Sway 下的两端原生界面操作。正常 tag 的独立打包和最终包验收按下文执行 |
| 手动触发 Release 的 `mode=verify-source-candidate` | 指定分支提交走正式 tag 使用的同一源码验收 | 仅有读取源码和 Actions 的权限，输出验收记录和准入凭据 |
| 手动触发 Release 的 `mode=verify-standalone-candidate` | 指定分支提交走正式 tag 使用的四目标 CLI 归档构建和解包验收 | 上传四份 CI 归档及校验文件，使用源码已声明的版本 |
| 手动触发 Release 的 `mode=verify-release-builds` | 正式 Release 的四目标双桌面、兼容 CLI 构建及包内容检查 | 各桌面作业使用独立临时签名密钥，按本轮固定 artifact ID 核对候选版本对应的归档、签名和校验文件 |
| 手动触发 Release 的 `mode=verify-rehearsed-runtime` | 复用同一分支上已通过的打包预演产物运行原生验收 | Windows x64、Windows ARM64 和 Linux 两种架构下载原 run/attempt 的固定归档。Windows x64 从 `v0.2.0-rc5` 升级，Windows ARM64 从 `v0.2.0` 升级 |
| `v*` tag push | draft、四目标 standalone、四目标双桌面构建与验收、候选封存、公开与通道同步 | 以本页“正常 tag 发布”部分的实际门槛为准 |

桌面专项同时运行轻量的前端工具契约步骤。生成检查、前端安装、单测和构建仍随开发、全量和源码准入模式执行。

历史 MyGo 安装验收使用 **alpha.9 已发布 payload + 当前 checkout 的安装器源码**，实际检查该版本的 WebView 主窗口、原生面板、粘贴和安装周期。PR 和推送会比较 CI/Release workflow、MyGo 安装器、打包、测试夹具、进程凭据和图标等路径，缺少可靠基线时也执行。手动 `development` 检查当前源码。可用 `legacy-mygo-installer` 单独重放历史安装验收，`full` 仍包含该项。[历史 payload 准备器](../scripts/package-published-mygo.py)

| 专项模式 | 当前执行范围 |
|---|---|
| `darwin-native` | macOS ARM64 文件、IPC、签名对端、持久化 profile、Swift 会话及可供最低版本复验的签名探针 |
| `native-file-drag` | Linux x64 和 Windows x64 原生文件拖放、目标互动及现有截图验收 |
| `historical-windows-memory` | 固定 alpha.8 / alpha.9 的 Windows 内存比较 |
| `legacy-mygo-installer` | 用当前安装器处理已发布的 MyGo alpha.9 组件，实际验证旧版窗口、粘贴和安装周期 |
| `mygo-package` | Windows x64 当前 MyGo 候选安装、运行验收和安装包归档 |
| `linux-release-inputs` | Linux x64 桌面检查后生成绑定源码和产物身份的构建输入 |
| `windows-performance` | 构建 Windows 比较用产物，对同一份产物执行功能验收和 ABBA 采样 |
| `windows-crash` | 选择 `windows_crash_target=service-startup` 或 `surface`。只有 `surface` 可选 `windows_crash_build_profile=debug` |

Windows x64 桌面验收会对实际打包使用的 MyGo 副本执行[设置页滚轮测试](../scripts/tests/mygo-settings-wheel.mjs)。测试只调整输入时钟，模拟一帧等待显示期间收到滚轮事件。展开「关于」后，在六套主题、三种竖版窗口尺寸和三个指针位置核对从顶部和底部反向滚动的距离。可在 Windows 上运行 `pnpm run desktop:mygo:build` 后执行 `node scripts/tests/mygo-settings-wheel.mjs`。升级至已包含 [MyGo #3043](https://github.com/egoist/mygo/pull/3043) 的版本时移除对应的时间修正补丁，保留回归测试。

[MyGo macOS 工作流](../.github/workflows/macos-mygo.yml) 在相关分支变更和手动触发时生成可下载的 `release-desktop-darwin-<arch>-<attempt>`。正常 tag 发布通过同一工作流构建，桌面上传等待两个架构成功。只有手动确认的预览版可按下文流程略过 macOS。应用只带 MyGo 和同包 Rust helper。独立 CLI 和 Tauri 保持四个目标。MyGo 更新清单另含 `darwin-x86_64` 和 `darwin-aarch64`。

[打包脚本](../scripts/bundle-macos.sh) 在 Intel 和 Apple 芯片托管机上分别构建，先签 helper 再签应用。只读挂载 DMG 后检查签名、架构、版本和提交。使用临时钥匙串和独立配置启动 DMG 中复制出的应用。分支使用一次性签名密钥，发布任务使用正式更新密钥。Ubuntu 上传任务再读取 HFS+ 内的两个 Mach-O 和 Info.plist。只有 GitHub 托管机执行会写系统剪贴板的界面验收。

- [应用内验收](../frontends/dzc-surface/cmd/dzc-desktop/verify_darwin.go) 检查系统复制、搜索、悬停和固定预览、快速粘贴、顺序队列、字体切换与应用列表。测试会在历史窗口显示后切换至[独立 AppKit 编辑器](../scripts/macos-paste-editor.swift)，向历史卡片发送窗口内的按下和释放事件。有辅助功能权限时核对编辑器实际收到的文本，再撤销目标检查手动复制。无权限时核对系统剪贴板和复制提示。顺序粘贴会在退出隐私模式后立即复制，确认第一条新内容只入队一次、之前的私密内容不进入历史。快速粘贴会复核编辑器收到了几次文本、已消费的选择凭据是否被拒绝，并确认列表和双环都不抢焦点。列表需要显示主题材质，点击搜索框后应获得键盘焦点。双环不得留下整块矩形玻璃或阴影。日志会注明运行器实际走过的路径。
- [菜单栏测试](../frontends/dzc-surface/cmd/dzc-desktop/verify_menu_darwin.go) 在应用内派发左键、右键和 Control 点击事件，核对简中、繁中、英文及跟随系统时的五项菜单标题，在图标重建前后分别通过可见的状态栏按钮隐藏和重新显示窗口，并从重建后的原生菜单执行「设置」项，核对窗口焦点和八个设置分区。
- 截图样件由 AppKit 在内存中绘制。验收覆盖图片投递、原始授权过期后的拒绝、内存与持久历史中的自动和手动 Vision 识别、复制结果、来源图标、拖放文件及撤回导出权限。
- 标签页验收从外部编辑器切到未激活的历史面板，点击「显示所有隐藏内容」，核对受保护记录确实经过授权读取，再切回编辑器检查遮盖。普通复制不写入猜测的应用名，旧版排除名单恢复前不会记录测试文本。使用更新器的启动管道打开测试副本，在进入设置前核对权限提示与实际 Host 结果。更新测试另行核对权限状态组合、确认与取消、重置命令范围及签名身份。验收不授予或重置系统权限，也不覆盖 macOS 13 实跑、真实屏幕取景、实体鼠标或首次授权弹窗。

应用代码签名与 DMG 更新签名独立。[签名步骤](../scripts/sign-macos-app.sh) 默认使用临时签名。若要为后续发布保持同一身份，在 GitHub Actions 的仓库机密中同时配置 `MACOS_DEVELOPER_ID_P12`（Developer ID Application 证书及私钥的加密 P12，以 Base64 编码）、`MACOS_DEVELOPER_ID_PASSWORD`（导出密码）和 `MACOS_TEAM_ID`（十位团队 ID）。仅标签发布的签名步骤会收到这些值。配置不完整、证书无效或团队不匹配都会中止签名。分支构建继续使用临时签名。工作流不执行 Apple 公证。

Darwin 专项上传 `darwin-probe-<attempt>`。归档内的 Swift 探针和正式 Rust helper 与 macOS 托管任务实际运行的二进制相同。随附回执记录提交、运行次数、系统版本、目标版本和每个文件的 SHA-256。复验可用 `ditto -x -k DezirClipHostProduction.zip <dir>` 解包，再用 `codesign --verify --deep --strict` 和回执核对。GitHub 已停止提供 macOS 13 托管运行器，最低版本运行证据来自实际 macOS 13 主机。 [GitHub runner 退役公告](https://github.com/actions/runner-images/issues/13046)

每次手动触发只接受一个模式。Release 统一传 `mode=source-acceptance`。脚本迁移期间，`mode=auto` 继续接受一个旧专项开关。旧 `full_validation` 只在未选择专项时决定默认范围，`false` 选择 development。旧输入供已有专项调用迁移。命名模式和旧专项开关同时出现时，前置任务会拒绝请求。

结果汇总通过 GitHub Actions 的任务记录核对固定清单。每个必需矩阵实例和所列的关键步骤都要实际成功，缺失、跳过、取消和失败分别显示。普通 CI 的部分重跑沿用 GitHub 认定的同一 run 最新结果。手动候选源码验收限定当前 attempt。标签发布部分重跑时，源码汇总会记录沿用的成功任务 ID 和原 attempt，封存时再次与 GitHub 的记录比对。

使用 `gh workflow run release.yml --ref <branch> -f mode=verify-source-candidate` 验收分支候选。提交 `e6e0bf53` 从触发到凭据任务完成用时 14 分 36 秒，为首次运行。按本轮记录核对了 44 项必需结果、Linux 和 Windows x64、提交、run 和 attempt。凭据 artifact ID 为 `15276564469`，ZIP SHA-256 为 `f6181d1437628d0ffe6aea96d0cb1dc9c020fd50421234cd36db863c368bb90c`。发布层的 12 项任务全部跳过，包括最终包构建、封存及通道同步。 [Release 源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46178076606)

使用 `gh workflow run release.yml --ref <branch> -f mode=verify-standalone-candidate` 核对分支候选的独立 CLI 归档。复用正式发布的 package-only 作业，构建后实际解包验证。Linux 两个架构各在三种发行版中运行，Windows x64 执行隔离 CLI 场景，并从可运行的解包程序读出 BuildInfo 核对源码提交和目标。Windows ARM64 核对架构、静态 CRT 和二进制内嵌提交。正式 tag 直接核对源码版本与标签一致后再构建。

使用 `gh workflow run release.yml --ref <branch> -f mode=verify-release-builds` 验收指定提交的完整打包。桌面构建从源码读取候选版本，签名步骤使用存放于各 runner 临时目录中的密钥。产物在 `desktop-rehearsal-*` 命名下上传。只读汇总作业按本次 attempt 的 8 个 producer artifact ID 读回，验证测试签名、文件集合及包内程序的架构、内嵌提交和哈希，输出 `release-build-rehearsal.json`。正式 tag 的上传任务核对 release 产物名称和生产签名，并拒绝带预演凭据的包。安装升级、草稿上传与读回、候选封存和通道发布继续使用各自的正式验收门槛。

使用 `gh workflow run release.yml --ref <branch> -f mode=verify-rehearsed-runtime -f release-run-id=<run> -f release-run-attempt=<attempt>` 在同一分支验收原打包预演的最终字节。先核对原 run 的工作流、提交和成功的 producer，再按 artifact ID 下载验签凭据及测试包。Windows x64 安装、升级、重装、卸载并用 UI Automation 核对主窗口。Linux 双架构运行实际 X11 桌面以及包管理器事务，x64 直接安装原预演的 Arch 包。报告携带原生产 run 和当前验收 run 的身份。

tag 源码准入的 Tauri 任务会恢复可用的 Rust 缓存，跳过本 tag 独占缓存的保存步骤。手动源码准入实跑中，Windows 桌面任务最后的 Rust 缓存保存耗时 1 分 46 秒。跨 tag 的缓存访问范围见 [GitHub 缓存说明](https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching#restrictions-for-accessing-a-cache)。 [手动源码准入](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46122651572)

能运行原生测试的桌面作业用一次 Cargo 构建产出配套 CLI、Service 和本次任务需要的验收程序。Rust／Go 通信、采集租约、媒体首帧、Windows 异常日志和 Service 模式粘贴各自执行。Windows x64 的 `source-acceptance` 关闭这轮开发和测试构建的调试符号，独立 Windows 崩溃诊断继续按原方式生成符号。

PR 更新和新的 master push 会取消同组旧 CI。手动 full 不适用该取消条件。Windows ABBA、Darwin 专项和候选源码验收各用自己的并发组。普通开发检查和手动 `mode=development` 使用开发组，可以在同一分支的 ABBA 采样期间执行。普通日常检查的耗时目标仍为 10 分钟以内；排队、外部下载和真实原生验收耗时须分别记录，超时或取消不能算成功。

Darwin 专项以 macOS 13.0 为 Swift 和 Rust 的编译目标。签名后核对包的 `LSMinimumSystemVersion`、启动器与内嵌 helper 的 ARM64 架构，以及两份 Mach-O 的 macOS 最低版本。实际运行使用 GitHub 托管 macOS 26 ARM64。macOS 13 实跑需要独立环境。 [GitHub 托管镜像范围](https://github.com/actions/runner-images) [Rust Darwin 部署目标](https://doc.rust-lang.org/rustc/platform-support/apple-darwin.html)

### 源码工具与平台验收分工

| 条件 | 主执行位置 | 执行边界 |
|---|---|---|
| 翻译键与 MyGo 嵌入译文 | Frontend 的 i18n 检查 | 核对三语词典和实际签入的 MyGo JSON。开发检查与发布源码准入共用这一入口。原生构建继续核对嵌入文件 |
| 可移植的打包、发布恢复、Flatpak 验证器和诊断脚本契约 | 前端任务的共享工具检查 | 同一轮运行一次。Standalone 保留归档 ABI、解包与实际运行验收。Flatpak 保留实际包的安装和运行验证 |
| 归档格式、资源和校验器的纯测试 | Frontend 的可移植工具检查 | 跨平台样本集中验证一次。Windows PowerShell 归档和 Linux 的 DEB 解包与资源暂存仍在对应桌面任务实际执行 |
| 真实 SQLite 夹具、Rust 构建身份和平台打包工具 | Linux、Windows 可执行的桌面任务 | 保留对应 Python、SQLite、Rust 工具。Linux 私有挂载、凭据拒绝用例及各自平台的打包检查都须实际通过 |
| Windows NSIS 卸载钩子夹具 | 当前 MyGo 包的打包验收 | 安装 NSIS 后必跑，零用例或跳过视为失败 |
| Windows MyGo Native 测试安装包 | Windows x64 桌面任务 | 复用本轮原生验收的 Go 可执行文件，暂存后核对实际 BuildInfo 和构建证明的 SHA-256。Rust CLI、Service 仍按 release profile 构建 |
| Windows WebView 环境恢复 | Windows 开发任务和六场景 NSIS | 开发任务直接调用共享 PowerShell helper，使用真实进程环境测试缺失、空值、文本和失败。完整 NSIS 验收继续检查原 GUI 生命周期和升级 |
| Standalone Companion 归属 | Tauri 桌面任务 | CLI 与 Service 一次构建。Tauri 测试和实际 Desktop 链接前后核对两个可执行文件的 SHA-256 |
| Tauri Web 前端与原生构建 | Frontend、Windows 原生 Surface、`full` 和 `source-acceptance` 的 Linux x64 Wayland 及 Linux release-inputs 专项 | Frontend 保留生产 Web 构建与浏览器检查。会打开实际 WebView 的桌面任务构建嵌入资源。Windows Surface 和 Linux Wayland 验收复用 `--all-targets` 随备份集成测试产出的 `custom-protocol` 可执行文件，核对 Cargo 产物记录和 SHA-256 |
| Windows 原生剪贴板和阻塞 UI 的中键钩子 | Windows 桌面任务 | 真实剪贴板用例在同一测试进程串行执行。中键钩子复用 MyGo 库验收使用的 Go 测试程序，并确认用例实际通过 |
| Linux 原生剪贴板、输入和快捷键 | Linux Rust 开发任务 | 复用当轮 Cargo JSON 中的 Platform 单测程序，在私有 Xvfb/DBus 中执行。精确核对 15 项实际结果，包含 XFixes 服务器重启和无合成器的 Wayland 建连取消 |
| Wayland 原生剪贴板 | `source-acceptance` 与 `full` 的 Linux Rust 核心测试 | 复用同次 Cargo 测试产生的 Platform 单测程序、正式 CLI 和锁定版本的协议 XML。在关闭 XWayland 的独立 Sway 中检查 MIME 读写、所有权生命周期、断连和能力缺失，保留脱离用户会话的验收日志 |
| Wayland 双桌面交互 | `full` 和 `source-acceptance` 的 Linux x64 桌面任务 | 复用本轮 Tauri、MyGo、CLI 和 Service，构建私有虚拟指针夹具。验收标题栏拖动与贴边、真实文件拖入、预览、唤回搜索、顺序粘贴，以及双环快贴在三条边上的收起、焦点归还和原位展开。截图启动器在独立 D-Bus 会话中验证全屏冷启动、驻留区域截图和禁用设置，模拟门户只提供截图接口。日志附有两个桌面的真实进程与输入哈希 |

## 测试入口与证据种类

主入口在 `ci.yml`；下表区分源码契约、真实客户端、原生行为和最终包。脚本名字含 `native` 或 `performance` 本身不证明执行了原生操作或性能测量。

| 类别 | 当前主入口与对象 | 结果含义 |
|---|---|---|
| 前端、生成一致性和工具纯逻辑 | `frontend`：i18n、版本、Surface tokens、协议生成、CSS、Node/Python fixture 与发布逻辑检查；`pnpm run test:unit`、前端 build | Vitest 发现 `src` 下的测试。原有生产 WebView 检查通过模拟桌面事件核对键盘选择、显示顺序及快贴布局写入顺序。实际窗口另有原生验收 |
| Rust 业务与客户端 | `rust-development`：Linux/Windows 各跑 `core-tests` 和 `desktop-check` | 前者使用 workspace/all-targets 和 CLI/Service 的 `native-screen` feature，后者执行桌面 `cargo check` |
| Go 客户端和 UI 逻辑 | `go-development` 在 Linux 和 Windows 分别运行 `clients/go` 和 `frontends/dzc-surface` 的 `go test ./...`，并按 [`GO_CONTROLLER_CASES`](../scripts/ci_policy.py) 核对同轮用例结果 | `c9834d80` 的源码验收在两平台各核对了 72 个必需场景，包含历史与编辑、数据目录迁移、更新和截图。Native 和 presets 使用组件库的锁定版本。PNG 用于渲染诊断。 [源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/47719925959) |
| 真实 CLI / TUI | 日常 Windows `core-tests` 将工作区测试生成的普通 `dzc.exe` 交给 ConPTY。full 的 standalone integrations 使用隔离 ABI 产物 | 核对 Cargo 产物的入口、目标、`native-screen` feature 和文件 SHA-256。ConPTY 零用例或跳过会失败；Windows ARM64 按 static-only 验证 |
| 桌面配套 CLI 与 SQLite | `tauri` 可执行目标使用本次构建的 CLI 执行 `scripts.ci_contracts cli` | CLI 和链接组件版本均匹配 checkout，BuildInfo 提交匹配本次指定 SHA。版本与 BuildInfo、Schema 24 跨连接读写，以及 Schema 24 和旧库的造数用例共四项，每项须实际通过一次。源码验收汇总检查这一步 |
| 真实 Host 客户端 | `tauri` 可执行目标在本次 CLI/Service 构建后运行 `test-local-host.py` 和 `test-local-clients.py` | 单独保存 CLI/MCP 报告，覆盖授权、撤销、显式持久化确认和 Host 停止后拒绝回退 |
| 桌面与原生 OS | full/源码验收/对应专项的 `tauri` 按矩阵运行真实 harness。Linux x64 的 full 与源码验收同时覆盖 X11 和隔离 Wayland | Wayland 步骤核对测试产出的 Tauri 程序摘要，并保存两端的窗口、拖动、粘贴、截图、备份与数据迁移结果。Windows ARM64 为交叉构建 |
| 安装与升级 | `native-windows-upgrade` 六场景；历史 `mygo-installer`；当前 MyGo installer 的专项步骤 | 来源与构建形态见下文，不能互换成正式候选证据 |
| standalone 最终 archive | [standalone-cli.yml](../.github/workflows/standalone-cli.yml)：隔离构建、依赖/架构检查、解包及适用平台运行 | Linux 还在 AlmaLinux 8、Ubuntu 22.04、Debian 12 运行；Windows ARM64 只做 static-only |
| Flatpak 最终环境 | [flatpak.yml](../.github/workflows/flatpak.yml)：Linux x64/ARM64，构建并经 `verify-flatpak.py` 验证后导出 | 在 org.gnome.Platform runtime 验证 OCR/paste；是 full 的验收 artifact，当前 tag 不发布 |
| 性能与诊断 | `scripts/performance/tests` / frontend 的比较器与 fixture 单测；手动性能或崩溃入口 | 工具单测、崩溃诊断与真实性能测量分别报告，不互相代替 |

Linux/Windows x64 的 Go 单测归开发矩阵，桌面验收保留真实 Go/Rust 客户端和原生桌面。Tauri 测试任务只运行其 Cargo 包的套件。侧车、发布路由和 NSIS 模拟环境的可移植测试由 Frontend 执行，日常与源码验收都能发现问题。Windows NSIS 样件任务继续执行平台专属脚本以及 Python、Node 的本机误运行拒绝用例。

`4182ba55` 的首次开发 CI 在 4 分 14 秒完成。Frontend 日志确认执行 353 项 Python 工具测试，并运行侧车及发布路由契约。Windows 本机误运行拒绝用例在 Linux 入口按平台跳过，并在本地 Windows 上单独通过。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46179388833)

提交 `a81310d6` 的 Windows ConPTY 验收首次执行通过全部 11 项用例，核对了工作区测试产出的 CLI 摘要。该步骤用时 84 秒。上一提交 `3b41e951` 首跑中，同一验收步骤用时 105 秒，其中独立 CLI 构建用时 19.83 秒。较早运行的 CI 汇总因历史 alpha.9 编辑器粘贴时剪贴板被占用而失败。新提交的历史安装器和汇总均通过，开发 CI 从触发到汇总结束用时 4 分 24 秒。 [优化前 ConPTY](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46174831115/job/141071146734) [历史安装器失败日志](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46174831115/job/141071146661) [优化后首轮开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46175490062)

### 更新 Deziro UI 公开依赖

beta.10 使用 v0.7.1 的公开 tgz。beta.11 使用 v0.7.2 的公开 tgz 和同版本的 Native、Presets 模块。
当前开发版使用 [v0.8.4](https://github.com/qiyuanhuakai/deziro-ui/releases/tag/v0.8.4) 的 React 归档和同版本的两个 Go 模块。三个标签指向 `f20683af11d8099e95dfefede16315e5bca04cb0`，可查阅 [Windows 和 Linux 消费者验证](https://github.com/qiyuanhuakai/deziro-ui/actions/runs/50777855352) 与 [公开下载回读](https://github.com/qiyuanhuakai/deziro-ui/actions/runs/50778830129)。

先核对组件库公开发布与独立消费者的回读结果，再在产品仓库执行以下命令。

```sh
pnpm run deps:deziro-react -- v0.8.4
pnpm install --frozen-lockfile
go -C frontends/dzc-surface get github.com/qiyuanhuakai/deziro-ui/packages/ui-native@v0.8.4 github.com/qiyuanhuakai/deziro-ui/packages/ui-presets@v0.8.4
go -C frontends/dzc-surface mod tidy
go -C frontends/dzc-surface mod verify
node scripts/generate-surface-tokens.mjs --native-source "$(go -C frontends/dzc-surface list -m -f '{{.Dir}}' github.com/qiyuanhuakai/deziro-ui/packages/ui-native)/themes" --check
node --test scripts/tests/packaging-sidecars.node.mjs
```

React 更新命令只接受发行标签，在临时目录解析同版本 GitHub Release 归档，核对下载地址、包版本与 SHA-512 完整性字段后写回。
若内置 V3 配方发生变化，按[主题同步说明](THEMES.md)更新快照。独立 CLI 根据 `crates/dzc-protocol/standalone-inputs.txt` 将 `design/themes` 一同打包。
提交 `package.json`、`pnpm-lock.yaml`、`go.mod`、`go.sum` 前核对两份 Go 模块与 React 版本一致，禁止本地替换。旧 Git SHA 与子目录校验仅用于历史版本。

### 六个 NSIS 场景的实际来源

入口是 [test-native-windows-upgrade.ps1](../scripts/test-native-windows-upgrade.ps1)。同一任务用当前源码各构建一次 alpha.1 和 alpha.2，保留 debug、无 updater 签名和 `createUpdaterArtifacts=false`。各场景使用 producer 输出的 artifact ID 下载产物，核对安装器、NSIS 输入及源码 SHA，再在独立 Windows runner 运行。共享样件与固定历史安装器的六个场景已在 [GitHub Actions](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46011542518) 通过。源代码会由版本设置器临时修改，因此 fixture 的来源标为 `modified_checkout`。 [构建脚本](../scripts/build-native-windows-fixture.ps1)

| 场景 | 当前输入与目的 |
|---|---|
| `LegacyUninstall` | 固定已发布 `0.1.20`；复现旧卸载器破坏设置/Explorer 的行为，作为历史负向基线 |
| `OldToNew` | 已发布 `0.1.20` → 当前源码生成的 alpha.2 fixture；检查迁移、GUI、卸载和设置保留 |
| `PublishedAlphaToAlpha` | 固定已发布 alpha.1 → alpha.2 fixture；核对旧版本身份/数据库 schema 后升级 |
| `OwnedUpgrade` | 同源码 alpha.1 fixture → alpha.2 fixture；检查系统设置所有权 receipt 跨升级及卸载恢复 |
| `OwnedExternalEdit` | alpha.2 fixture；取得设置所有权后模拟外部修改，卸载须保留较新的外部值 |
| `DeniedGuiUpgrade` | alpha.2 fixture；检查 GUI 升级被拒绝时的处理和 Explorer 保留 |

这些场景保护历史迁移和安装器行为，不能证明“上一受支持正式版本 → 当前已签名最终包”已经通过。当前四目标桌面 job 内的 MyGo 安装器步骤只在 `windows_x64_mygo_test_package=true` 的手动触发中可达：它的 push 分支被外围 `tauri` 条件挡住，默认 full 也不选择这个步骤。

## 正常 tag 发布

`release.yml` 并行创建 draft、构建产物与执行候选源码验收。standalone 上传等待其构建和 draft，按各构建任务的固定 artifact ID 下载四份归档，核对校验文件、绑定 draft ID 并读回已上传 asset。桌面上传按源码 SHA、任务所属轮次和 artifact ID 下载 Windows 和 Linux 四个构建归档，校验 16 份签名和 20 个文件。正常发布另校验两份 macOS DMG 和对应签名，全部检查通过后绑定 draft ID 上传。归档检查核对安装路径、可执行文件架构和适用的包元数据，并确认 Arch 二进制和 AUR 配方对应候选中的 Debian 包。Windows x64 的 Tauri 和 MyGo 安装包各交给独立 runner。验证从固定签名旧版 v0.2.0 升级、三个安装文件的 SHA-256、启动、重装、卸载和数据保留。独立封存任务按固定 artifact ID 下载源码记录、上传读回以及 Windows 和 Linux 的原生验收。封存附件绑定原 draft ID、每项资产的摘要、原 producer 及预期更新 manifest。正常 tag 的公开任务需要封存 job 成功，并独立核对原封存资产身份、签名与写入前后的远端状态。 [发布脚本](../scripts/updater-release.mjs)

上传后以四个为一组并发流式读回资产，逐项核对服务器资产 ID、字节数和 SHA-256。公开和同步前的独立校验继续执行。

Windows x64 的安装验收在本架构的两个安装包完成后即可开始，Linux 原生验收等待两个 Linux 构建。Windows ARM64 独立构建，其产物仍须通过打包预演汇总、正式上传读回和封存。Windows 和 Linux 的三个构建任务共用同一份步骤，保留四个目标各自的生产作业名称和 artifact 命名。 [GitHub Actions 共享工作流配置](https://docs.github.com/en/actions/reference/workflows-and-actions/reusing-workflow-configurations#yaml-anchors-and-aliases)

Windows 和 Linux 每个目标用一次 Cargo 构建产出 Tauri、桌面配套 CLI 和 Service，随后 Tauri 打包阶段复用已暂存的二进制，MyGo 使用相同目录。独立 CLI 下载保持原 ABI 构建边界。生产 Web bundle 的浏览器测试在源码验收执行一次。本地以同一路径构建并解包 Windows x64 NSIS 和 Linux x64 deb，两个 helper 的 SHA-256 和实际 CLI/MCP 集成通过。

历史基线 `v0.2.0` 的 tag push 首次运行，从触发到公开和更新通道同步任务完成用时 18 分 09 秒。`v0.3.0-alpha.4` 第一次运行从开始到通道同步结束用时 22 分 57 秒，总耗时 22 分 58 秒。关键路径上的 Windows x64 源码验收用时 20 分 31 秒。合并 Cargo 构建后的独立源码验收首跑用时 12 分 46 秒，其中 Windows x64 用时 12 分 08 秒。正式发布和通道同步的首跑时长仍待实测。 [v0.2.0 发布运行](https://github.com/qiyuanhuakai/dezirclip/actions/runs/45952455038) [alpha.4 发布运行](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46441824610) [后续源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/47138813537)

当前门槛保留仓库/tag/SHA/run/attempt、必需 job、资产目录及时间、签名/版本/文件名、updater 下载读回和防降级检查。恢复含 Arch 资产的候选时也核对原 Release run 的源码验收工作。只读的 `replay-windows-candidate` 已用公开签名安装包验证两个桌面从 v0.2.0-rc5 升到 v0.2.0。未创建新 release，也未切换更新通道。Linux x64 和 ARM64 已对 v0.2.0 的 AppImage、DEB 和 RPM 执行隔离启动验收。Linux 最终包检查并行启动 Ubuntu 和 Fedora 的隔离容器，用 `dpkg`、`rpm` 验证两个桌面的安装、从固定上一版本升级、重装、卸载及 profile 保留。候选封存核对这四组包管理器结果及安装后程序的哈希。只读重放使用 v0.2.0-rc5 和 v0.2.0，已在 Linux x64 和 ARM64 各通过四组原生事务和六份最终包的 X11 运行。正常 tag 使用 v0.2.0 作为基线。Linux x64 tag 验收另用无网络 Arch 容器对两份原始候选包执行 pacman 安装、升级、重装和卸载，封存核对原始归档摘要与三个已安装程序的摘要。已发布的 v0.2.0 没有 Arch 包，升级起点沿用验证过签名的 Debian 字节和同一生产配方，三个旧程序与 dpkg 实装结果逐一比对。只读重放也从已验证的 Debian 包重建当前侧的 Arch 包。[双桌面 Windows 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46040562056) [双架构 Linux 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46133365670)

### Linux AppImage 兼容性验收

从 v0.3.1 开始，x86_64 和 aarch64 在各自架构的 Ubuntu 22.04 容器中链接 Tauri、`dzc` 和 `dzc-service`。MyGo 以 CGO 关闭的方式构建。打包时只从 Ubuntu Noble 的签名源码索引取 GTK 4、GLib、Wayland 及构建依赖，在 Jammy 上重编译。MyGo 从同版本 DEB 提取程序和资源，复用 Tauri 取得的 Type 2 runtime，单独部署 GTK 4。图形库通过包内相对路径加载。DEB、RPM 和 Arch 仍按各发行版解析系统依赖。

构建容器不接收签名密钥。宿主机签名后，桌面构建任务在上传前用[独立 Jammy 环境](../scripts/compat/appimage-jammy.Dockerfile)断网运行[两个成品](../scripts/compat/test-appimages.sh)。检查整个包的 GLIBC 和 GLIBCXX 符号版本及 MyGo 的库搜索路径。每个 AppImage 都使用独立的全新配置，无参数启动，要求 30 秒内自行显示 X11 主窗口，不发送快捷键。随后核对进程实际映射的 GTK 和 GLib。后续 Ubuntu 24.04 验收另行检查合成历史渲染和包管理器操作。

### 当前发布资产集合

以 `updater-release.mjs` 的 `verifiedReleaseAssets(..., dual=true)` 为准，版本与文件名按现有规则生成；下表是格式数量说明，不是第二套文件名配置。

| 产品资产 | 架构/格式 | 文件数（含签名或 checksum） |
|---|---|---:|
| Tauri updater | Windows x64/ARM64 NSIS、Linux x64/ARM64 AppImage，各带 `.sig` | 8 |
| Tauri deb | amd64/arm64，各带 `.sig` | 4 |
| Tauri rpm | x86_64/aarch64，各带 `.sig` | 4 |
| MyGo updater | Windows x64/ARM64 NSIS、Linux x64/ARM64 AppImage，各带 `.sig` | 8 |
| MyGo deb | amd64/arm64，各带 `.sig` | 4 |
| MyGo rpm | x86_64/aarch64，各带 `.sig` | 4 |
| standalone CLI | 四目标 archive，各带 `.sha256` | 8 |
| Arch Linux x86_64 | Tauri 和 MyGo 各有一个 pacman 包和一个 AUR 配方归档 | 4 |
| MyGo macOS | Intel / Apple 芯片各一个 DMG 和对应 `.sig` | 4 |
| 合计 | 36 个桌面文件 + 8 个 standalone 文件 + 4 个 Arch 文件 | **48** |

含 Arch 打包步骤的运行必须通过该步骤并上传四项 Arch 产物。旧 dual 运行（包括已发布的 v0.2.0）使用原有 36 项合同。含 Arch 且早于 v0.3.0-alpha.4 的历史运行使用 40 项合同。自 v0.3.0-alpha.4 起，四个 RPM 各有签名，引入 macOS 构建前的发布目录接受 44 项产品资产。原 Universal ZIP 运行提供 45 项产品资产。双 DMG 运行必须提供 48 项产品资产和唯一的 `dezirclip-candidate.json`。Windows 的桌面包均为 NSIS 安装器，两个 ZIP 属于独立 CLI。产品和封存附件分别受上传 job 和封存 job 的时间约束。

### 只补跑失败的平台

这些操作适用于包含本次工作流修改的新标签。若构建或验收失败且还未封存，在原 Release 运行中选 [Re-run failed jobs](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs)，或执行 `gh run rerun "$RUN_ID" --failed`。Apple Silicon 排队后显示 Cancelled 时，可直接打开 `MyGo macOS / DMG (darwin-aarch64)` 重跑该任务，或用 `gh run rerun --job "$JOB_ID"`。用 `gh run view "$RUN_ID" --json jobs --jq '.jobs[] | {name, databaseId}'` 查询任务名称和 `databaseId`，将对应的 `databaseId` 用作 `JOB_ID`。

GitHub 会一起重跑依赖该任务的步骤。例如只补 Apple Silicon 时，Intel、Windows、Linux、独立 CLI 和源码验收不会重新编译。桌面上传、封存和发布仍要执行。若只补 Windows 或 Linux 的安装验收，则直接读取成功的构建归档。

每项输入按同一 run、同一提交、截至指定轮次最近一次执行的同名任务确定。该任务必须成功。GitHub 可能给沿用的任务分配新 ID。工作流会按执行时间、运行器和结果追溯原任务，只使用它实际生成的文件。下载使用固定 artifact ID，封存会核对来源、任务执行时间和摘要。新失败不能被旧成功覆盖。若文件过期或丢失，请补跑生成该文件的任务。已上传的同名文件内容不一致时会停止。已经封存或开始公开后，请用下文的草稿恢复或通道同步流程。

### 仅在 macOS 阻塞时发布 Windows 和 Linux 预览版

默认仍等待两份 DMG。若补跑无果，且 Windows、Linux、CLI、源码和安装验收均成功，维护者可在原运行结束后手动选择 `publish-preview-without-macos`。若只剩 Mac 排队，可以在所有其他验收通过后取消运行，等待状态结束。手动发布必须从原预览标签触发，填写原 Release 的运行 ID 和最后一轮编号。以下命令里的 `TAG` 和 `RUN_ID` 分别对应原始标签和运行 ID。

```sh
ATTEMPT="$(gh run view "$RUN_ID" --json attempt --jq .attempt)"
gh workflow run release.yml --ref "$TAG" \
  -f mode=publish-preview-without-macos \
  -f release-run-id="$RUN_ID" -f release-run-attempt="$ATTEMPT"
```

此操作会实际公开预览版。工作流只接受被 macOS 阻塞、未封存且未指定独立复核的预览草稿。它会复核原标签、提交、任务记录和 CLI 上传回执，复用原 Windows 与 Linux 制品，重新验签、读回、封存并更新 Preview。正式版、其他平台失败、旧轮次、缺失证据或已公开版本都会被拒绝。

发布说明会标明本次缺少 macOS。共 44 项产品资产，另有一份 `dezirclip-candidate.json`。MyGo 更新索引要求两种 Mac 架构成对提供，因此这一次不列出任何 Darwin 包。Mac 用户保留已装版本，下次提供双 DMG 时恢复更新。Stable 不受影响。之后如需复核或恢复，使用这次手动发布的 run ID 和 attempt。封存记录中的 `preview_without_macos` 会保留原标签运行及被略过的任务。

### 在封存前保留合格的预览版草稿

需要独立复核时，用标题恰为 `review-before-seal` 的附注预览标签。普通标签和稳定版仍自动发布。工作流从 GitHub 远程标签对象读首行并核对目标提交。检出步骤有时会把本地标签直接指向提交，不能用它判断附注内容。
原工作流照常验证源码、构建、签名、上传和运行验收。只有封存与公开任务会暂停。检查原 attempt 已成功、两项确实跳过，草稿仍未公开且已上传对应版本的完整产品资产（双 DMG 为 48 项）。
使用 `gh workflow run release.yml --ref master -f mode=resume-dual-draft -f tag=<原标签> -f release-run-id=<原运行号> -f release-run-attempt=<原尝试号>`。原始前置失败时不得恢复。

手动恢复沿用 Release 的两个双桌面入口。封存已成功时读取原凭据。如果原封存上传附件后被取消或失败，`Review interrupted release seal` 从原 attempt 下载七份成功报告，重建并读回原附件。该路径要求原源码、产品及运行验收全部成功。恢复发布器检查新复核的 job、artifact ID、摘要、时间及原附件身份，并将两次运行分别记入同步回执。证据重建使用 GET 请求。如果原 run 成功、两项发布任务都被跳过，且原源码准入、所有打包、上传读回和原生验收均成功，独立 job 可从原七份报告封存同一草稿。恢复发布前再次核对该 job 的成功状态、封存时间、资产 ID 及摘要。 [GitHub Releases API](https://docs.github.com/en/rest/releases/releases#list-releases)

手动 `verify-published-seal` 接收已公开版本的 `tag`、原 `release-run-id` 和
`release-run-attempt`。只读任务按原始 artifact ID 下载七份报告及封存回执，以同一封存代码
重算候选附件，核对公开资产的字节、摘要、ID 和上传时间。通过后保留 `verified-published-seal` 回执。
[Alpha.6 托管复核](https://github.com/qiyuanhuakai/dezirclip/actions/runs/47423118049)

手动 `replay-release-recovery` 使用同样三个输入，先复核已公开的候选，再把证据用于
托管 runner 的隔离目录。封存子进程写完候选附件后退出，通道子进程移开旧索引后退出。
后续进程从磁盘状态恢复，核对原附件和原报告 ID，复用暂存索引并验证另一条通道。
任务只需要 `actions: read` 和 `contents: read`，回执为
`release-recovery-rehearsal` artifact。

### 恢复时的证据有效期

恢复预检先确认操作与 Release 状态匹配。已公开的版本可以同步通道，仍为草稿的版本可以核对原前置后恢复发布。预检只读取远端资料，并在下载前检查原封存使用的构建归档（双 DMG 版十份、无 macOS 的预览版八份）、七份验收报告以及成功封存时的原回执。各份材料都要属于成功的原任务。发布任务仍会复核封存附件的 ID、内容和产品资产。

恢复期限是预检时 GitHub 返回的 `expires_at` 中最早的时间。GitHub 如果提前删除了任一份必需材料，会立即停止恢复。`v0.3.0-alpha.4` 的 16 份材料在只读核对时均可用，记录的到期时间为 2027-02-28 14:41:45 UTC。这是该次运行的时间，后续运行使用各自的保留策略。 [GitHub Actions 产物 API](https://docs.github.com/en/rest/actions/artifacts)

封存前允许补跑失败平台。封存后恢复严格使用该轮已固定的任务和文件，不能用更新轮次的成功结果补写旧封存。已经封存的历史版本仍按其原有凭据复核。

### 当前发布验证级别

| 对象 | 当前正常 tag 路径的证据 | 尚不能据此声称 |
|---|---|---|
| standalone Linux x64/ARM64 | archive 解包、真实 CLI/历史操作，以及三个 Linux runtime 执行 | 全部桌面/GUI 行为已验证 |
| standalone Windows x64 | 解包后的 CLI 真实运行与验包 | 完整源码和 integrations 已运行；`package-only=true` 会跳过它们 |
| standalone Windows ARM64 | 架构、依赖与静态 CRT 等 static-only 检查 | 在 ARM64 Windows 上运行过 |
| Tauri 和 MyGo Linux | x64 和 ARM64 的 AppImage、DEB、RPM 实际启动、渲染历史和验证 Service。DEB、RPM 验证安装、升级、重装、卸载与数据保留。x64 另验收两种 Arch 包 | 其他 Linux 桌面环境和未覆盖交互的实际表现 |
| Tauri 和 MyGo Windows x64 | 独立 runner 检查安装文件、升级、启动、重装、卸载和数据保留。MyGo 另检查锁定文件和安装中断恢复 | 完整的原生交互和硬件兼容性 |
| Tauri 和 MyGo Windows ARM64 | 正常 tag 检查交叉编译产物的架构、文件和签名。独立重放与打包预演另在 ARM64 Windows 验证安装、升级、启动、重装、卸载和数据保留 | 正常 tag 的同次 ARM64 原生运行及完整输入验收 |
| 两桌面的 updater 资产 | 四目标 updater 文件的签名、版本/文件名及下载读回 | 每个非 updater 出货资产已有同等内容与构建 hash 绑定 |

`package-only=true` 仍会构建、验包并运行适用的 CLI/runtime。Windows ARM64 的 standalone
打包仍使用交叉构建和静态校验。静态 CRT 契约属于 standalone CLI，桌面/helper 按各自的
依赖契约检查。

发布 desktop job 将 release profile 覆盖为 thin LTO、codegen-units=8；根 Cargo 默认是 full LTO、codegen-units=1。比较性能、缓存或产物身份时须记录生效配置，同 SHA 不等于同字节。

## beta.11 真实草稿恢复

[beta.10](https://github.com/qiyuanhuakai/dezirclip/actions/runs/49009562498)走正常发布流程。以下记录对应 [v0.3.0-beta.11](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.0-beta.11)，时间均为北京时间 2026-12-13。

1. [标签运行](https://github.com/qiyuanhuakai/dezirclip/actions/runs/49070309527)第 1 次尝试对应产品提交 `d39c521a`。源码、四目标打包、上传读回和运行验收全部通过。当时的检出步骤丢失了本地标签的附注，因此封存照常开始。确认真实草稿 `480110214` 收到 44 项产品和候选附件后，主动取消了[正在执行的封存任务](https://github.com/qiyuanhuakai/dezirclip/actions/runs/49070309527/job/150945776086)。GitHub 记录封存于 13:25:08 中断，原发布任务也取消。未重跑原 attempt。
2. [首次独立复核](https://github.com/qiyuanhuakai/dezirclip/actions/runs/49071546785)成功重建附件。发布器发现三个被跳过的构建任务在矩阵展开前同名，拒绝发布。草稿保持未公开。[工具修复](https://github.com/qiyuanhuakai/dezirclip/commit/4bafb44d9570e1b85283979b978a4da2183cf24b)固定了两个单目标任务名，同时改为从远端读取附注。任务身份唯一性检查保持不变。
3. [独立复核任务](https://github.com/qiyuanhuakai/dezirclip/actions/runs/49071767040/job/150946769705)从原 attempt 下载七份报告，重建并逐字节核对[候选附件](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.3.0-beta.11/dezirclip-candidate.json)。附件 ID 为 `873189748`，SHA-256 为 `95709c52a9d187b927930a36383eca9cf82d06f2b39e341b189f6bbb21664ea8`。复核回执 artifact ID 为 `16658522541`。
4. [恢复发布任务](https://github.com/qiyuanhuakai/dezirclip/actions/runs/49071767040/job/150946909521)核对上述身份后于 13:29:23 公开原草稿，13:29:36 验证 [Preview](https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/preview.json) 同步。公开前后 45 项资产的 ID、大小、摘要和更新时间一致。18 个桌面包齐全，两个 ZIP 均为独立 CLI，无 Flatpak。回读八项桌面更新 URL 和签名、四个 CLI 校验文件，Stable 仍为 v0.2.0 且字节未变。

本次真实恢复覆盖封存附件上传后的中断。封存前按附注主动暂停的路径有远程标签回读和自动测试，尚未在另一份真实草稿上单独执行。通道替换中途的中断仍以隔离演练为依据。

## 运行验收范围与后续边界

| 项目 | 定位与解释 |
|---|---|
| Wayland 双桌面手动验收 | 可以在本机用两个桌面的可执行文件运行同一隔离脚本，也可同时运行剪贴板协议矩阵或选择其他合成器。Linux 原生截图专项验证 X11 三种色深和 Wayland 截图门户的被动探测。 [运行说明](../scripts/native-wayland-fixture/README.md) |
| 组件和桌面验收 | [当前完成表](architecture-remaining-work.md#当前完成表2026-12-13北京时间)区分本次标签的验证、历史平台证据和本轮取消的性能对照。 |

源码准入、共享 NSIS 样件和 Windows x64 最终包验收已接入。双 DMG 产品目录包含 48 项，还有一份 `dezirclip-candidate.json` 封存凭据。正常 tag 对 Windows ARM64 产物执行交叉构建与静态校验。

手动 `replay-windows-arm64` 使用托管 ARM64 Windows 重放两套公开签名安装包从
`v0.2.0` 到 `v0.3.0-alpha.6` 的安装、升级、启动、重装和卸载，并核对旧数据。
这项重放使用独立的只读工作流调用。手动 `verify-rehearsed-runtime` 还会在 Windows x64、
Windows ARM64 和两种 Linux 架构上，验收 `verify-release-builds` 同一 run 和 attempt
的候选归档。传入 `release-run-id` 和 `release-run-attempt` 即可关联对应凭据。
Windows ARM64 使用原生 runner，升级起点为 `v0.2.0`。
[Alpha.6 安装包重放](https://github.com/qiyuanhuakai/dezirclip/actions/runs/47414362732)
· [候选归档运行验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/47723299807)

## 名称消费者、产物命名与仓库外设置

- 发布 verifier 以 job 显示名称作精确匹配：当前 `dualReleaseJobs`、以及历史 `fullSourceJobs`、`nativeReleaseJobs`、`releaseGateJobs`、`optionalReleaseJobs` 均在 `updater-release.mjs`。改名、复用前缀、skip 规则或新增后置 job 时要同步该消费者及 [updater-release.node.mjs](../scripts/tests/updater-release.node.mjs)、[packaging-sidecars.node.mjs](../scripts/tests/packaging-sidecars.node.mjs) 等连接契约，不能把所有 skipped 一概视为通过。
- `ci.yml` 的复用验收 artifact 使用 `acceptance-cli-*`、`acceptance-flatpak-*`；正常 Release 的 standalone 使用 `release-cli-<attempt>-<target>`，通过固定 ID 下载。当前正常 tag 没有 `release-flatpak-*` 生产者。
- Release 菜单已退役 alpha.2 草稿恢复和 alpha.9 MyGo 安装器补传。当前双桌面恢复绑定原 tag、run ID 和 attempt。旧身份收集和 Windows 升级工作流从固定提交离线复核。当前 Release 通过包成员校验与各平台原生验收取得身份及升级凭据。历史发布同步仍按原成功任务与附件身份核对升级凭据。 [历史身份复核](release-identities.md) [历史 Windows 升级复核](release-windows-upgrade.md) [alpha.2](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0-alpha.2) [alpha.9](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0-alpha.9)
- 2026-11-28 UTC 读取仓库 API，`master` 没有经典分支保护或适用规则集。仓库规则集列表包含父级规则集时仍为空。Actions 已启用，仓库默认 workflow token 为只读，禁止 workflow 自动批准 PR。仓库没有配置 deployment environment。统一的计划与实际结果汇总由 [CI policy](../scripts/ci_policy.py) 实施。组织 runner 配额及未来设置变化需单独核对。

## 耗时与验证记录

此前文档记录的 [运行 42557275483](https://github.com/qiyuanhuakai/dezirclip/actions/runs/42557275483) 中，Windows Tauri 约 19.4 分钟、Flatpak x64 约 14.8 分钟，但整次运行失败；[PR 运行 42560409914](https://github.com/qiyuanhuakai/dezirclip/actions/runs/42560409914) 记录为 2026-11-09 04:11:27–04:16:45 UTC，约 5 分 18 秒且全部成功。这些保留为历史记录，本次未重新查询其 API，也不是当前基线完整 CI/Release 的成功耗时证明。

当前基线可对照 [v0.2.0 正式发布](https://github.com/qiyuanhuakai/dezirclip/actions/runs/45952455038) 和 [Arch、X11 修复分支开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/45984601736)。正式版首次运行从启动到 Stable 生效为 18 分 01 秒。修复分支的手动基础 CI 通过，涵盖 7 个基础实例和历史 MyGo 安装器。
