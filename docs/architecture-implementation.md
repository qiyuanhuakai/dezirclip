# 架构整理实施记录

> 本页保留[历史架构实施记录](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/docs/architecture-implementation.md)。其中的命令、分支和目录对应当时的版本。当前开发参见[构建指南](ci.md)和[验收记录](verification-v0.5.md)。

> 本文保留双桌面时期的实施过程。0.4 只发行 MyGo Native，当前范围、证据和已知限制见 [0.4 验证记录](verification-v0.4.md)。

**更新日期：** 2026-11-27（北京时间；补充分支提交说明）

**规范：** [DZC-ARCH-001 v1.2 Final](specs/architecture-simplification.md)

**当前剩余工作：** [架构优化剩余工作](architecture-remaining-work.md)。2026-12-01 新增 [DZC-UI-001 / R5d](specs/frontend-controller-separation.md) 的工具包无关产品控制器要求；下文各批记录保留其原日期和验证范围。

**源码基线：** `1f1641a0455bfcdbc72b4ba70a24d3cb810887a9`，`0.2.0-beta.4`

**工作分支：** `refactor/architecture-phase1`

本页记录规范交付后的实际实施情况。规范中的现状统计、历史验证和发布分析仍对应冻结基线；本页的“已实现”“已检查”“未执行”分别描述代码、验证和剩余工作。第一批实现与验证记录完成于 2026-11-20；2026-11-27 按用户要求整理为提交，目标远端分支为 `refactor/architecture-phase1`。本批保留上述源码基线，合入后续主线前仍须处理适配并完成第 5 节验收。

## 1. 第一批范围与状态

| 任务 | 本批交付 | 当前状态与剩余门槛 |
|---|---|---|
| R0 | 将最终规范归档到仓库；校准 [AGENTS.md](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.0-rc.4/AGENTS.md) 的目录、依赖、运行入口、平台范围和构建说明 | 基线归档及文档校准完成；本轮未重算全仓库行数，冻结统计见规范第 2 章 |
| C0 | 重写 [CI 基线](ci.md)，核对真实触发、测试入口、六个 NSIS 场景、36 项发布资产和名称消费者 | 本地配置与文档核对完成；外部保护设置、当前完整运行耗时和成功率未核实，不能将 C0 全部验收标为完成 |
| R1 | 主题 Core API 返回事务 outcome；Tauri 主题命令使用共享 HistoryService；约束主题库提交及事件发布顺序 | 实现与两轮静态复核完成；新增 Rust 测试未运行，编译、客户端和原生验收待完成 |
| 其余任务 | R2–R8、C1–C7、M0–M4 按规范保留 | 本批未进入；CI/Release 行为及 macOS 产品支持没有因本批文档调整而改变 |

本批没有修改 workflow、Cargo/pnpm manifests 或 lockfile、协议 schema、数据库 migrations、设置键和 release profile。未进行远程 CI、安装、签名或发布操作。

## 2. R1：已实现的主题边界

### 2.1 Core 对外接口

[主题 API](../crates/dzc-core/src/api/themes.rs) 新增以下公开能力，两个 outcome 从 [api 模块](../crates/dzc-core/src/api/mod.rs) 导出：

| API / 类型 | 用途与语义 |
|---|---|
| `HistoryService::custom_themes()` | 读取完整自定义主题库 |
| `HistoryService::import_theme(ThemePackage)` | 返回 `ThemeImportOutcome { theme, themes }`；主题包含校验、规范化后的保存值，列表来自该次已提交事务 |
| `HistoryService::remove_theme_with_outcome(id)` | 返回 `ThemeRemovalOutcome { themes, active_reset }`；删除活动主题时，主题库和 `app.theme=mica` 仍在同一事务提交 |
| `HistoryService::effective_base_theme(theme)` | 非 `custom:` 值原样返回；自定义主题不存在、读取失败或内容损坏时返回 `mica`，不写入设置 |

原有 `import_theme_file()` 仍返回单个 `ThemePackage`；原有 `remove_theme()` 仍返回 `bool`。这两个接口投影新的 outcome，保留已有 CLI/Host 消费者的调用契约。

[Repository](../crates/dzc-core/src/infrastructure/repository/custom_themes.rs) 保留原来的事务、验证和回滚逻辑，将原先被丢弃的完整列表向上传递。API 不在提交后另行读取列表，因此事件使用的是本次事务结果。

### 2.2 Tauri 消费者迁移

[theme_cmd.rs](https://github.com/qiyuanhuakai/dezirclip/blob/v0.3.3/src-tauri/src/app/commands/theme_cmd.rs) 的列表、导入、删除、导出和有效 base 查询统一使用 `DbState.history_service()`。该文件不再直接使用 repository、原始连接或 `HistoryService::from_legacy_connection`。初始化和其它领域的 bridge 保留到 R6，未改变 GUI 初始化策略或 RAM session。

新增应用级 `ThemePublicationState`，由 [setup.rs](https://github.com/qiyuanhuakai/dezirclip/blob/v0.3.3/src-tauri/src/app/setup.rs) 注册为 Tauri managed state。导入和删除按以下顺序执行：

1. 导入时，文件读取和解析在阻塞任务内完成，随后才取得发布锁。
2. 发布锁覆盖 Core mutation 和 `custom-themes-changed` 完整列表事件；Core 返回时数据库锁已经释放。
3. `commit_and_publish` 返回时释放发布锁。
4. 删除活动主题时，随后沿原路径执行 `set_theme("mica")`；成功后再发 `settings-changed`。

发布锁不跨 `.await`，也不覆盖原生窗口外观操作。它只协调该 GUI 通过此入口进行的主题库修改，不声称串行化其它 Host 客户端或所有设置写入。事件发送失败仍按原有行为处理，不把已经提交的操作改成可重试的失败。

Tauri 显式映射为原有 `AppError::Validation`，保留错误类别和显示文案。命令名、前端传入参数和事件 payload 不变；新增 `State` 由 Tauri 注入。启动时缺少主题设置的 `retro` 默认值也保持原状，与自定义主题异常时的 `mica` fallback 分开。

### 2.3 测试代码

新增 3 个 Core inline tests，覆盖完整事务快照、规范化结果、旧文件导入返回值、失败不改主题库/选择、活动删除 fallback、旧 bool 接口及损坏库的有效 base 回退。现有 2 个 repository tests 加强完整列表断言；已有事务失败触发器继续覆盖主题库和 fallback 回滚。

新增 2 个 Tauri inline tests，使用真实 Core 内存库和标准库线程/channel：

- `theme_publication_preserves_commit_order_while_a_publisher_is_paused`：暂停首次事件发布，确认数据库可以读取、发布锁仍阻止后续 GUI 提交，并检查发布顺序。
- `theme_publication_does_not_emit_failed_mutations_or_change_error_kind`：失败不发事件、不改变错误类别/文案，随后有效操作仍可完成。

没有增加 Rust dev-dependencies 或测试框架。这些 Rust 测试尚未执行，静态复核不能代替编译和运行结果。

## 3. C0：已修正的 CI 文档

[docs/ci.md](ci.md) 现在按实际配置区分日常、手动 full 和正常 tag 发布，明确以下事项：

- 日常 7 个基础 job，加按路径选择的历史 MyGo installer；手动默认 full 展开为 24 个实例。
- 正常 tag 发布不调用完整源码 CI，也不发布 Flatpak；当前精确集合是 36 个资产。
- 历史/合成 NSIS fixture、当前最终包、纯逻辑 fixture、真实性能和原生执行是不同证据。
- Windows ARM64 当前是交叉构建及静态检查，不能记为原生执行成功。
- CLI 环境变量缺失、原生测试直接 return、未接入的 Host/Wayland 验收、当前候选和恢复链仍有缺口。
- `source-acceptance`、36+1 资产规则、冻结候选和恢复状态机属于 C1–C7 后续实施；本批没有将它们接入发布。

job 显示名称、artifact 前缀、旧恢复流程消费者及外部保护配置的未知项已列出，供后续改 workflow 时同步处理。

## 4. 本批实际验证

以下命令在 2026-11-20 的实施工作区运行，均从仓库根目录执行；不沿用规范第 13 章的历史测试计数。2026-11-27 提交前只复核改动范围及补丁空白，未重复运行产品测试。

| 检查 | 实际结果 | 能证明的范围 |
|---|---|---|
| `node --test scripts/tests/packaging-sidecars.node.mjs` | 24 项：23 通过、0 失败、1 跳过 | 打包/sidecar 契约的 fixture 检查；不是真实最终安装包验收 |
| `python3 -B -m unittest discover -s scripts/tests -p test_privacy_window_permissions.py -v` | 1 项通过 | 现有隐私窗口权限静态检查 |
| `python3 -B scripts/generate-protocol.py --check` | exit 0 | 当前协议生成一致性 |
| `git diff --check` | 通过 | 已跟踪改动的补丁空白检查 |
| 文档链接及改动范围检查 | 31 个相对链接有效，9 个预期文件有变更，无额外文件 | 文档可定位；新文档无行尾空白；本批修改范围一致 |
| API 调用点、State 注册、事务结果、锁/借用边界静态复核 | 未发现阻断项 | 代码审查结论，不是 Rust 编译或运行结论 |

跳过的 Node 用例为 `native acceptance refuses local execution before any product operation`，其条件是 `process.platform !== "win32"`；当前 Linux 环境未执行该 Windows 用例。不能把 24 项全部记为通过。

本环境可用 Python 3.12.14、Node 24.22.3；未找到 `cargo`、`rustc`、`rustup`，也没有项目 `node_modules`。因此本批没有运行 Rust 编译/测试、前端测试/构建、Tauri 原生窗口或真实安装/发布验收。

## 5. R1 剩余验收

在具备仓库要求的 Rust 工具链、桌面系统依赖及既有构建输入的环境中，先执行：

```bash
cargo test --locked -p dzc-core --lib
cargo test --locked -p dezirclip --no-default-features --features desktop --bin dezirclip app::commands::theme_cmd::tests -- --nocapture
```

必须在输出中确认 3 个新增 Core 主题测试、2 个原有 repository 主题测试和 2 个 Tauri 发布测试实际运行。Tauri 过滤命令应匹配并执行 2 个测试；零匹配、skip、early return 或仅 `cargo check` 均不能代替运行验收。现有平台所需的其它测试继续按 [CI 基线](ci.md) 和规范执行。

随后在当前支持的 Windows/Linux 客户端检查：主题列表、合法/非法/重复导入、导出内容、删除非活动和活动主题、失败时数据及选择不变，以及连续/并发操作的完整列表事件顺序。活动删除还需观察实际窗口外观与 `theme-changed` / `settings-changed` 顺序。此项不能仅用内存库的 publication helper 测试替代。

上述检查通过并记录实际 source revision、feature/profile、平台和结果后，才可将 R1 标为完成。当前不具备宣称性能改善、编译通过或原生行为等价的运行证据。

## 6. 维护量、回退与后续顺序

本批 5 个 Rust 文件相对固定基线净增 283 个物理行；按各文件首个 inline test module 边界计，55 行在测试模块前，228 行位于测试模块中，包含空行和注释。这是新增 outcome、发布顺序保护和回归测试的成本，不是产品 SLOC 或性能测量。收益是主题消费者退出数据库内部访问，不能以本批净行数宣称仓库已缩小。

没有数据库、协议或设置格式迁移。回退本批代码不需要转换用户数据；提交前可按本页列出的文件撤回本批改动，提交后用对应变更提交的 revert，并保留用户之后产生的独立修改。无需删除数据库或重置配置。

下一步先完成 R1 运行验收；随后按规范推进 R3 路径/依赖闭包以及 C1/C2 的真实测试状态与执行范围。R4 CLI/Service 拆分须等 R3 和打包契约准备完成。Swift/macOS 继续以 M0 的真实系统操作切片为起点，本批没有增加空平台实现或新的发行承诺。

## 7. 在 v0.2.0 上继续实施

接手以正式版 `ba0ad71f7b9d8caddac45d0bc5588254a8273482` 为产品基线，保留随后独立验证的 X11 更新检查、快速粘贴布局和 Arch 打包改动。规范继续说明原始设计与冻结基线，本节记录当前迁移和证据。

- **R1 主题边界**。迁移 Core 事务结果和 Tauri 的发布顺序保护，兼容原 CLI/Host 接口。Windows Rust 1.99.1 下 Core 单元测试 483 项通过。Windows 和 Linux Rust 1.99.1 下 `desktop` debug 二进制的两项发布顺序测试分别通过。
- **R1 原生窗口验收**。Windows 11 WebView2 和 Linux X11 WebKitGTK 使用 `ff90ce4b` 的本地 debug 桌面、生产 React bundle 和临时 profile，通过实际 Tauri bridge 运行同一场景。两次并发有效导入发布按提交顺序排列的完整主题列表。非法与重复导入被拒绝，库和当前选择保持。导出 JSON 使用预期 ID 和原 CSS。删除非活动主题后活动选择保持；删除活动主题时依序观察到主题库事件、`theme-changed` 与 `settings-changed`，并确认原生窗口内 React 的 `theme-custom` 切回 `theme-mica`、数据库保存 Mica。Windows 使用隔离的可执行文件旁数据目录和 WebView2 配置。
- **R3 路径闭包**。早期 WebView 探针和 CLI 共用 Core 的重定向和 profile 选择算法，保留空 portable 目录、当前重定向与旧身份目录并存、普通文件目标三处差异。CLI 直接使用公开路径 API。仍需验证只读 GPU 探针的 SQLite/WAL 行为，并迁出其余 CLI 跨入口依赖。
- **C0/C1**。CI 文档已按 v0.2.0 和 Arch 发布分支校准。Windows ConPTY 入口明确构建当前 CLI，零测试和 skip 会失败。可运行的桌面矩阵使用同一份实际 CLI/Service 执行 Host 客户端、BuildInfo 和 Schema 24 实际写入与种子数据测试。后面三项在 Windows 和 Linux 本地各通过一次。Linux Tauri 套件在 Xvfb 中运行，修复截图边界测试缺少显示器的问题，本地为 270 通过、3 项明确 ignored。其余原生 opt-in 和发布源准入继续按规范推进。
- **C2 桌面专项矩阵**。按请求选择完整矩阵、Linux x64、Windows x64 或两者的并集。仅请求 Windows 性能比较时会选择其 Windows x64 前置验收。独立诊断入口沿用既有规则，完整的场景计划与结果汇总仍待接入。
- **R3 更新策略归属**。Host 的离线模块为 Tauri 更新和 MyGo 通过 CLI 的索引检查提供同一份版本、平台、文件名和签名元数据规则。网络、安装和退出协调仍由对应桌面入口处理。
- **R3 CLI 依赖**。启动项、CLI PATH、技能和目录定位实现归入已有 Platform crate，CLI 和 Tauri 直接使用。CLI 的主题、历史 DTO、受保护标签、密文格式识别和有界读取直接走 Core 的窄入口。仍有备份/附件、测试数据库、日志入口和 CLI 专属 terminal/OSC52 模块需迁移。Windows 与 Linux PATH 测试分别通过 6 和 7 项，Windows 登录项测试和桌面类型检查通过。
- **R3 CLI 旧数据库接口**。附件读取走 Core，原生诊断直接写标准错误。MCP 与备份测试创建隔离的旧版 SQLite 文件，再由和实际 CLI 相同的公开 API 打开。保留密文排除、分页、预览边界、图片原始字节和备份失败时旧文件保护的覆盖。Windows 和 Linux 分别通过 90 项 CLI 测试。CLI 的 terminal/OSC52 源文件会随 R4 一起移动。
- **R2b 字符目录**。React 直接读取 `assets/catalogs/emoji.json`，Go 独立构建时内嵌自己目录中的生成副本。CI、MyGo 打包逐字节计算 SHA-256，现有内容及顺序保持。Tauri 和 MyGo Web 前端生产构建、Tauri 打包目录搜索、31 项字符单元测试和 Linux Go 桌面包测试已通过。主题目录仍待迁移。
- **R4 CLI 与 Service 的包边界**。两个可执行文件分别由 `dzc-cli` 和 `dzc-service` 生产。Tauri 的打包配置通过 `externalBin` 各登记一份，独立 CLI 也使用自己的 Cargo 包与既有 ABI 构建目录。Windows x64 NSIS 和 Linux x64 deb 本地 debug 包各解出一份 CLI 和 Service，SHA-256 与暂存记录一致，进程由解包后的 CLI 找到旁边的 Service，实际 CLI/MCP 验收通过。Windows 两个 helper 的图标资源也已读取验证。Windows 与 Linux 的独立 CLI/Service 套件通过，实际 Service 的无 WebView 验收两边各执行一次。待 GitHub 复核交叉构建和后续正式包流程。
- **C0 版本与性能 fixture**。版本脚本在独立 fixture 中只需要版本解析与需要更新的文件，测试从 Cargo 清单获取完整工作区成员。Windows 性能 fixture 校准了受审查的输入清单哈希。Linux 本地包装测试运行 427 项，16 项在本地环境按既有条件跳过。
- **R5a Profile 入口**。Go 的 profile 查询和打开数据目录使用 application 包，宿主的 Shell 调用通过函数传入。同名绑定的签名及 53 项公开方法保持。Linux Go 模块测试通过，React Library 的集成用例通过实际 Rust Service 读取 profile，并与临时数据目录核对。其余控制器和 WebView 页面验收随 R5 继续。
- **R2a 更新偏好目录**。自动检查与更新通道的设置标识、标签和通道选项由 `protocol/settings.catalog.json` 生成至 Rust、Go、React 和 wire schema。Core 显式保留 view mutation 与隐私 epoch 检查，两项在空库均不预写，旧配置字符串读取与按已安装版本选择通道照旧。Windows/Linux Core 回归、Rust/Go wire fixture、Go 桌面测试与 React 类型和更新策略测试通过。
- **R5b 类型化 Profile 与事件入口**。应用通过明确的 profile 能力读取并打开数据目录，两种宿主适配器保留各自原有调用。MyGo 的事件和隐私状态中使用的 wire 类型由协议生成，现有运行时权限校验保留。Tauri 和 MyGo Web 生产构建、Tauri WebView 启动冒烟、Linux Go 桌面测试及三语更新文案生成检查通过。
- **R6 自定义背景**。Tauri 查询背景改走共享 HistoryService，保留文件读取前后两次选择检查。Windows 和 Linux 测试用公开 Core 设置 API 写入实际 PNG 路径，核对读取字节，并验证切换选择后的旧资源请求会被拒绝。
- **R2b 内置主题目录**。`design/themes.json` 登记原有六种主题的顺序、标签、配套 CSS 入口、默认主题及 Windows 原生材质。Core 与 MyGo 使用生成值，React 读取目录，构建校对固定 Deziro UI 的主题 ID、CSS 和三语标签。CSS、采样 presets 和许可证仍由原组件包提供。Windows/Linux 各通过八项 Core 主题测试，Windows 三项材质计划、Linux Go 模块及 React 主题包检查通过。
- **R3 早期 GPU 探针**。启动时先尝试取得 SQLite 主文件现有锁，Core 仅查询已检查点的只读数据库，不初始化或恢复数据库。活跃写入、未清理的 journal/WAL/SHM 或不支持锁时保留 false fallback。Linux 取得排他锁需要可写描述符，探针本身没有写操作。Windows/Linux 各通过三项测试，覆盖缺库、无效库、旧库、正常关闭的 WAL、并发 writer 和原有布尔值。
- **C4 WebView 验收测试**。Windows 原生升级验收调用独立的 CDP 页面查找函数。现有 fake clock 用例现在直接调用同一个函数，覆盖拒绝、超时、预算用尽、到期后响应和正常响应。移除 Python 读取源码并用 `node -e` 间接运行的入口，Windows 本地成功执行七项 Node 用例和八项其余 Python 检查。
- **R6 快贴和更新设置**。Tauri 从同一次 Core 读取取得列表/环形布局及扇区数量，保留旧设置值的回退规则。自动检查仅在明确开启后调度，原有通道偏好和分通道时间戳由窄 Core API 访问。Windows/Linux 桌面类型检查与更新设置回归通过，Windows 验证了快贴读取缺省值和无效旧值。

### 启动设置与候选产物

- Tauri 通过 Core 的桌面启动接口装配原有数据库、仓库与缓存，并通过类型化设置读取窗口尺寸、置顶和启动偏好。Windows 和 Linux 的实际 SQLite 测试验证原有 WAL、默认值、旧配置、保存窗口大小及游戏模式回退。尚有其它命令使用 legacy bridge。
- 两端 React Web 构建共用隐私状态。MyGo 兼容桥直接读取会话状态，避免桥接与会话生命周期之间的循环依赖。TypeScript 和 18 项隐私测试通过。
- 四个独立 CLI 归档和桌面包按 artifact ID 下载，绑定固定 draft 并按远端 asset ID 读回。共享 NSIS 样件的六个 Windows 场景已通过 GitHub Actions，其中 LegacyUninstall 继续使用固定的历史公开安装器。完整出货包验收、发布封存与中断恢复仍待完成。
- 快贴布局的键、可选值和标签进入共享设置目录，Core、MyGo 和 React 使用相同的列表。Host 实际写入/读回、Go 测试与 React 类型检查通过。
- MyGo Native 将设置保存与显示会话分开。更新通道、开关、窗口置顶和卡片固定可就地更新，表情页签保留导航并为内容区添加过渡。Linux X11 以实际程序和隔离 profile 验证了这四类操作，Windows/Linux 的 Go 套件通过。

- **R6 旧桌面仓库边界**。Tauri 的数据路径迁移、快贴条目回查、表情资源写入、设置重置和旧敏感记录修复统一走现有 Core API。Linux 验证 Core 492 项测试与 Tauri 测试目标类型检查。配置重置失败会回滚，敏感历史修复可安全重试。
- **C5 独立 Windows 最终包验收**。一次只读重放同时覆盖已发布签名 Tauri 和 MyGo 的 v0.2.0-rc5 → v0.2.0。验收检查旧设置和历史记录、三个实际安装文件的 SHA-256、启动、重装及卸载。发布器将两个验收报告和该次打包产物绑定到固定 draft。此处证据范围为 Windows x64 和该升级组合。 [Windows 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46040562056)
- **Darwin 预备验收**。macOS 26 ARM64 runner 用临时签名的 Swift 程序启动实际 Rust helper。Swift 在发送首帧前核对有效 UID、内核 PID、audit token 对应的运行签名和预期二进制身份。helper 核对启动者 PID，持有独占采集租约并在主线程写入系统剪贴板。Swift 从另一进程读回同一文本。helper 在隔离的 Keychain 写入、重开、读回和删除试验凭据。Core 的 FIFO、符号链接和路径替换测试也通过。原型使用已有帧格式与合成响应。生产 Host Desktop grant、主线程调度、发行签名和常驻权限尚未验收。 [Darwin 实测](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46047626597)
- **R6 快贴显示与粘贴设置**。Tauri 的快贴辅助窗口通过 Core 的一次读取取得语言、配色模式、透明度和基础主题。自定义主题只在选中时读取。粘贴热路径改用现有队列配置 API。Linux 通过 9 项配置回归测试和 Tauri 测试目标的类型检查。

- **C5 Linux 最终包运行**。使用 GitHub 发布资产 ID、摘要、Tauri 签名和固定的历史 RPM 摘要读取 v0.2.0。Linux x64 本地隔离 X11 会话实际启动 Tauri 和 MyGo 的 AppImage，以及两种 DEB/RPM 所带的启动入口。六个包都显示了独立 CLI 写入的测试历史，随包 CLI 和 Service 的 BuildInfo 通过核对，并确认了实际运行的程序哈希。AppImage 使用其原生解包运行入口。GitHub 托管 x64 和 ARM64 实例也分别通过六个包的同一套检查。Tag 发布现在按不可变 artifact ID 收集本次候选报告，并在公开发布和更新通道同步前逐一核对所有 Linux 二进制包及其成员哈希。报告校验通过合成发布记录覆盖缺包、摘要、来源和测试失败。实际 tag 路径、Arch 原生安装、DEB/RPM 安装、重装和卸载仍待验证。 [Linux 双架构验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46103511034)

- **R6 Tauri 共享装配**。删除旧的 `DbState` 适配器。Tauri 在启动时按原有桌面 SQLite 初始化政策创建一个 `HistoryService`，各命令和 Embedded Host 复用同一组仓库、缓存和既有 RAM session。设置读写和桌面路径选择走 Core，保留旧值默认规则、数据库错误文案和窗口侧效果。Linux Core 单测默认配置 493 项通过，含现有桌面适配配置 494 项通过。Linux X11 Tauri 测试 272 项通过，3 项按原规则忽略。Windows x64 编译了桌面测试目标。独立的备份格式和部分存储测试仍使用原 legacy 导出。

- **R6 Tauri 退出旧 Core 兼容层**。Tauri 的产品入口和测试使用公开 Core API，备份检查继续支持既有文件格式入口。搜索、队列、备份和历史测试保留真实存储和权限边界，Windows 迁移使用旧版 SQLite 文件中的真实 DPAPI 字段。Linux Core 单测 496 项通过，Linux X11 Tauri 269 项通过、3 项忽略，备份集成 9 项通过。Windows 的 DPAPI 迁移回归通过。无兼容特性的独立 Platform IPC 样件也已在 Linux 编译通过。

- **R6/R7a Core 兼容出口退役**。删除现行 `legacy-bridge`、仓库重导出与仅供桥接使用的方法。捕获性能适配器使用公开 `HistoryService`、`CaptureStore` 和类型化设置，独立 SQLite 连接只验证合成数据。Windows 分别以旧单包基线 `802808b` 和拆分后的 `90ba9960` 运行三个真实适配器，各核对六种新建、去重和加密转换场景。拆分基线的复验使用已删除兼容层的当前 Core。Linux Core 496 项通过，独立 IPC 样件编译通过。功能验收未采集性能样本。

- **C7 历史发布入口退役**。远端确认 alpha.2 的原 release 早已公开，alpha.9 的 MyGo 安装器也已具备 GitHub 资产摘要。删除两项手动菜单及对应 jobs，保留历史验收材料和最新版的 tag、双桌面恢复及更新通道入口。YAML 校验覆盖 11 个发布任务的依赖，打包与 updater 两套 Node 测试 146 项通过。 [alpha.2](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0-alpha.2) [alpha.9](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0-alpha.9)

- **C6 双桌面更新通道恢复**。首次创建草稿时写入候选归属，staging 名绑定候选、manifest 内容和旧 active 的资产 ID 与哈希。恢复可复用原 staging 或已激活的同一资产，拒绝归属未知的草稿、staging 及缺失 active 的未识别状态。在离线 GitHub API 模型中分别中断产品公开、草稿创建、上传、备份改名、激活和草稿公开，原 run 的成功前置仍受既有检查。126 项 updater 测试通过。取消的原 run 准入和独立候选封存仍待接入。

- **M2 Swift 握手与帧约束**。Swift package 从现有 JSON Schema 生成握手 DTO 和传输上限。macOS 26 ARM64 托管运行通过有界读写、取消、嵌套、非法权限、整数边界以及缺失和 null 的区分。签名 Swift helper 在核对实际 Rust 进程身份后使用这套握手，并验证实例和权限。Host 响应来自原型。历史、订阅、snapshot 和生产 grant 仍在后续范围。 [Darwin 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46111989195)
- **C5/C6 候选冻结与发布恢复**。正常发布先在独立 job 封存 40 项产品和固定名称的候选附件。附件绑定原 release ID、原源码验收及构建/验收/上传 artifact、各产品上传截止时间和待发布通道摘要。公开任务核对成功封存 job 的资产 ID 与 hash。恢复任务从原成功封存 job 按 ID 下载凭据，在全部原前置均成功的情况下可继续 publisher 取消后的发布。离线模拟验证上传响应丢失与原字节复用、错误 producer、额外附件、不同截止时间及取消门槛。独立复核被取消的封存 job 与真实 tag 链仍待验证。

- **M1 Darwin Keychain**。签名 Rust helper 使用显式选定的隔离文件型 Keychain，为新 profile 创建密钥。普通读写只读取既有密钥。Core 保存并重新读取真实 SQLite 敏感条目，核对授权前后的可见性。Keychain 锁定后，已保护条目的读取会报告不可用，新的敏感写入会失败。版本化 Keychain 密文和既有 Linux AES-GCM 共享 codec，Linux 格式以固定向量核对。Windows DPAPI 的既有格式保持。发行 helper 的 Keychain 访问控制和 profile ID 持久化仍需实测。 [Darwin 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46114265742) [Apple Keychain 实现说明](https://developer.apple.com/documentation/technotes/tn3137-on-mac-keychains)
- **R6 Host 原生导出撤销边界**。将进程级原生文件撤销交给 Service 和 Tauri 的适配器显式实现。合成 Host 各自注入撤销行为，避免并行测试中的一次隐私切换删除另一个测试的临时附件。Linux 三轮 Host 套件均通过各 87 项，原有独立 Go 客户端用例仍按条件跳过。Linux Core 498 项和 Platform 183 项通过，Tauri 测试目标通过类型检查，Windows Host 与 Platform 测试目标通过类型检查。

- **M1 Darwin 共享 Host 路由**。macOS 26 ARM64 在真实 Unix socket 上运行与 Windows、Linux 相同的 Host、Core 和帧协议。验收写入实际 SQLite 历史，读取事件及正文快照，拒绝无授权的 Desktop 角色和另一条已授权连接读取原快照，验证复制请求到达注入的剪贴板适配器，并核对撤销后的连接权限。窗口粘贴、字体枚举、快捷键等平台操作按目标开放。Swift 已单独验证签名 helper 和系统剪贴板，Swift 连接真实 Host 的签名启动链仍待验证。Linux Host 88 项通过，1 项需预构建 Go 客户端。Windows 本地 84 项通过，4 项需要独占采集所有权的用例因现有桌面进程占用而未纳入复核。 [Darwin 共享 Host 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46117245223)

- **M2 Swift 历史与事件 DTO**。从同一套 Schema 生成历史页、事件、快照、复制参数和错误类型。macOS 专项对提交 `093aaa7a` 跑完 47 项适用于 Darwin 的 Host 测试，另有 1 项需要预构建 Go 客户端。Swift 的 11 项测试覆盖共享整数和长度上限、未知字段、缺失和 null 的区分。Signed helper 的剪贴板、Keychain 和部分读取取消验收也通过。Swift 会话、同连接快照组装和签名 Swift 客户端访问实际 Host 的验收仍待接入。 [Darwin 专项验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46117837911)

- **M2 Swift 会话与真实 Host**。提交 `397ba3e6` 的 macOS 26 ARM64 专项通过 15 项 Swift 测试和 47 项 Host 测试。临时签名的 Swift 探针从继承管道取得短期 Desktop grant，核对实际 helper 的代码签名，同一用户的其他进程无法通过父进程限制。隔离 SQLite profile 中的实际历史通过内联快照和多分块快照读回。事件长轮询在独立连接取消并重连，复制请求在该轮询期间写入并从系统剪贴板读回。旧隐私 epoch 和已撤销的 grant 被拒绝，关闭继承管道会排空 Host。单测还验证响应关联、分块界限、重新同步信号和复制回执丢失。两个 Rust 样件复用一次 Cargo 构建。发行 helper 的启动配置、签名权限和持久 profile 仍需验收。 [Darwin 端到端验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46119015783)

- **M1 Darwin 持久 profile**。提交 `655fd501` 把私有目录、独占写入锁、SQLite 身份和 Keychain 账户绑定到同一 profile。启动时核对已保存的加密身份凭据，数据库或密钥错配会阻止 Host 启动。筹备中的 profile 保留原 UUID，首次启动被中断后可用原账户继续。锁驻留在数据目录，直到 helper 排空请求。macOS 26 ARM64 上两个独立启动的临时签名 helper 用同一 Keychain 读回加密 SQLite 条目。隔离测试还拒绝并发路径别名、丢失和错误密钥、缺失或符号链接的身份文件、以及替换的数据库。独立的签名 Swift 端到端步骤再次通过真实系统剪贴板、授权、撤销和关闭验收。Linux 通过 88 项 Host 与 183 项 Platform 测试，各有 1 项按既有条件忽略。Windows 通过 Host、Platform 测试目标与样件的编译检查。发行签名和最终 launcher 的 Keychain ACL 仍需验收。 [Darwin 持久化与 Swift 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46121528525)

- **C2 CI 模式与结果核对**。集中解析命名模式及迁移期旧开关，昂贵任务前拒绝互斥请求。Windows Surface 性能模式直接使用本次比较产物完成原生功能前置，Service 启动堆栈与 Surface 崩溃各有独立模式。汇总核对必需 job、矩阵实例和关键步骤，源码准入绑定当前 attempt，Release 兼容明确跳过的诊断任务。手动源码准入首次用时 15 分 31 秒，双 x64 目标和源码凭据均已核对。以该次 GitHub 任务记录复核扩展后的 32 项必需结果。Darwin 命名模式通过；互斥请求只执行计划和汇总；旧 Darwin 开关的受控取消不会留下准入凭据。保留的全量模式尚未在这组改动上实跑，tag 的缓存保存调整也尚无发版计时。
  [源码准入](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46122651572) [Darwin 专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46122917991) [非法组合](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46122651145) [取消检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46123190428)

- **C3 合并重复构建和测试**。在并行的 Frontend job 执行一次可移植工具契约。各平台仍使用实际二进制运行 BuildInfo、独立归档和 SQLite 验收，Linux 保留私有挂载与凭据隔离负控。一次 Cargo 调用生成 CLI 和 Service，随后验证 Tauri 构建前后的两个文件哈希。Windows 将 5 项真实剪贴板测试合为一次串行调用，并复用已构建的 Go 测试程序验证中键钩子。原源码准入首次运行 15 分 31 秒，修正后的 `8a4c2e89` 首次运行 12 分 29 秒。Windows 剪贴板步骤从 40 秒降到 13 秒。整体差值也包含缓存影响，两次 Windows Rust cache 保存步骤分别为 106 秒和 0 秒。已下载后一次准入凭据，核对 SHA、run/attempt、双 x64 目标及 GitHub 记录中的 42 项必需结果。tag 的首轮发布耗时仍待实测。 [源码准入实跑](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46124948797)
- **C3 当前 Windows MyGo 安装包**。`d7d64c59` 的专项在托管 Windows x64 运行 4 项真实 NSIS 钩子用例，随后验证当前安装器的恢复、升级、文件锁、卸载和重装。产物以 artifact ID `15255544468` 留在该次测试运行。 [安装包专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46125125204)
- **C4 直接验证真实实现**。Windows 点击规划的 11 个用例直接导入运行时模块，另保留 75 项注入 OS 的测试。PowerShell 开发检查使用实际进程环境验证缺失、空值、文本和值恢复失败。当前 NSIS 的原 GUI 与升级测试仍由六场景验收。退役无人调用的 `test:e2e` 和 `@playwright/test`，保留 Playwright 的生产 WebView 冒烟。本地生产构建和实际 Chromium 页面设置、字符目录搜索通过。 [PowerShell 托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46128671130)
- **C2/C4 全量矩阵复核**。`d7d64c59` 的四平台桌面、四份 standalone、两架构 Flatpak、六项 NSIS 和开发任务实际通过。历史 alpha.9 验收把已发布的 WebView 窗口当成当前 Native 窗口，因此原运行和汇总失败。`a8675bf9` 的 Windows 托管复验执行了普通及非 ANSI 路径的真实安装、粘贴、升级、文件锁、卸载与重装，两个路径都通过。 [首轮全量矩阵](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46127684498) [历史包复验](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46128671130)
- **R3 GPU 启动读探针**。Windows 和 Linux x64 各运行 3 项 Tauri 启动探针测试。新增父进程持有无 sidecar 的 SQLite 读取事务、子进程执行真实探针的检查，父测试核对子用例确实执行。释放锁后同一个数据库恢复正常读值。原有坏库、回滚事务、活跃 WAL、已 checkpoint WAL 和文件字节完整性检查均通过。
- **C1 Linux 原生测试执行门槛**。默认 Rust 单测显式忽略需图形隔离环境的用例。Linux 开发任务从同轮 Cargo 输出取得 Platform 测试程序，在私有会话重新执行 15 项精确用例，缺显示、隔离标记或成功记录均失败。WSL 实际通过工作区套件及全部 15 项，包括强制重启私有 Xvfb 后的捕获恢复。手动 Wayland 脚本也核对精确用例执行，本地 Sway 1.9 的 wlr 矩阵通过实际剪贴板、CLI MIME、能力负控及合成器断开。完整 ext 合成器矩阵仍沿用独立验收。

### Darwin 首发拓扑

首发按直接分发的 macOS ARM64 `.app` 设计，沿用 Swift package 声明的 macOS 13 编译目标。Swift 启动器从 `Contents/Helpers` 启动同一包内的 Rust Host，继承管道传递短期授权并绑定 helper 生命周期。私有 Unix socket 只传现有帧协议。Host 继续持有 Core、profile 和采集所有权。应用包由内向外签名，启动器核对应用包与内嵌代码后再启动，并在连接上核对实际 helper 的签名身份。暂按用户会话内运行、Hardened Runtime 和 Developer ID 直接分发准备，发行阶段再核对公证和对用户 Keychain 的访问。 [Apple 嵌套代码签名](https://developer.apple.com/library/archive/technotes/tn2206/_index.html#//apple_ref/doc/uid/DTS40007919-CH1-TNTAG201)

`5d5fdd14` 的 macOS 26 ARM64 托管专项实际构建并临时签名测试 `.app`，通过裸启动器拒绝、独立进程持久 profile，以及经签名包发现并启动真实 Host 的 Swift 会话。该会话验证对端身份、授权、历史、快照、事件、系统剪贴板和退出。macOS 13 的运行验证、Developer ID 签名与升级后的 Keychain ACL 仍需取得独立证据。 [签名应用包验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46128925341)

`ef41d8dd` 为 Swift 和 Rust 构建指定 macOS 13.0 部署目标。CI 在签名后读取正式 helper 测试包，确认 `Info.plist` 与两份 ARM64 Mach-O 的最低版本一致。以 `cf92ac95` 首次运行复核时，两份产物均报告 `platform MACOS` 和 `minos 13.0`。运行环境为 macOS 26.7.2。 [签名产物部署检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46169432732/job/141054321335)

### M0 Darwin 启动与空闲资源

托管 macOS 26.7.2 ARM64 使用临时签名的 debug 测试包运行正式 Rust helper，并由真实 Swift 启动器建立会话。首次查询耗时从启动 helper 前计起，包含签名与对端检查、两次会话授权及读回首个空历史页。热身覆盖采集、隐私切换和会话上限。关闭所有会话后，在剪贴板未变化的时段分别采样 launcher 和 helper。使用 `proc_pid_rusage` 的物理占用、驻留内存、累计 CPU 和 page-in，按 Mach 时基换算 CPU 时间，按单核计算占比。 [XNU 资源计数实现](https://github.com/apple-oss-distributions/xnu/blob/main/osfmk/kern/bsd_kern.c#L1187) [XNU Mach CPU 时基](https://github.com/apple-oss-distributions/xnu/blob/main/osfmk/kern/task.c#L6389)

| 进程 | 空闲采样 | CPU | 单核占比 | 最终物理占用 | 最终 RSS | page-in | 中断唤醒 |
|---|---:|---:|---:|---:|---:|---:|---:|
| Rust helper | 8.47 秒 | 8.75 ms | 0.103% | 17.10 MiB | 40.33 MiB | 0 | 117 |
| Swift 启动器 | 8.47 秒 | 0.38 ms | 0.0045% | 4.80 MiB | 16.47 MiB | 0 | 2 |

`08b9add4` 的首轮从启动到授权历史页用时 292.36 ms，helper 排空和正常退出用时 81.72 ms。启动器加载剪贴板后、拉起 helper 前的物理占用为 2.33 MiB，读取首屏时为 4.17 MiB。按 artifact ID `15269804599` 下载并核对 ZIP 摘要、源码提交、run/attempt 与采样前后的进程身份。结果只覆盖托管环境中的 helper 和测试启动器。 [原始采样与托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46162540332)
- **C1 托管 Linux 原生执行**。提交 `c221e826` 的首次源码准入通过，GitHub 记录从启动到完成用时 15 分 01 秒。Linux Core job 从同一轮 Cargo 构建取得测试程序，输出该程序的 SHA-256 和全部 15 项实跑清单，含 Xvfb 服务重启后的 XFixes 恢复。 [源码准入](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46132022480)
- **C3 MyGo 测试安装包复用**。`5d5fdd14` 的托管 Windows x64 专项通过。安装包直接复用已完成桌面验收的 MyGo 构建，安装验收通过。GitHub 保留安装器 artifact `15258555516`，记录实际恢复、升级、锁定、卸载和重装。 [Windows 安装包复验](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46129167214)
- **C5 Linux DEB/RPM 包管理器事务**。下载并验证公开 `v0.2.0-rc5` 和 `v0.2.0` 的 Linux x64 资产，核对 GitHub 内容摘要和 Debian 更新签名。在网络隔离的 Ubuntu 24.04 和 Fedora 44 容器中，以实际 `dpkg`、`rpm` 完成 Tauri、MyGo 共四组安装、升级、重装和卸载，核对三份安装程序、包管理器的登记和文件校验、历史及设置留存。发布验收复用原有 Linux runtime job，并行执行两个包管理器和原 X11 验收。候选封存必须收到四组事务结果，并将安装后程序的哈希与候选解包结果逐一匹配。本地合并报告通过四组事务和六个发布包的真实 GUI/Service 运行，SHA-256 为 `3f3da054ed13dbdb126869c3d498fe7a7fcaf01d632b96528d871052553f9244`。对提交 `d4879a3b` 的只读重放在 Linux x64 和 ARM64 分别通过六个真实发布包的运行和四组包管理器事务，耗时 1 分 37 秒。按 artifact ID `15258830810` 及 `15257933825` 下载两个报告，逐项核对事务完成标记、程序哈希、上一版本和运行身份。 [双架构只读重放](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46133365670)
- **C5 Arch 事务验证**。在 release 的固定 Arch 构建镜像里，以经过签名核对的 v0.2.0-rc5 和 v0.2.0 对应 Debian 资产，用生产 `bundle-archlinux.sh` 各生成两个 x64 包和 AUR recipe。网络隔离的 Arch 容器对两种桌面执行真实 `pacman` 安装、升级、重装和卸载，核对了版本排序、文件和依赖登记、历史可读及卸载后的 profile 保留。历史的 Arch 包由已发布 Debian 字节重建。当前 Linux x64 生产验收接入 pacman 门槛，候选路径直接安装暂存的两份 Arch 文件，并比对候选包和三个安装程序的摘要。升级起点的 Arch 安装文件逐一比对已经 dpkg 实装的历史签名 Debian 包。Windows 和 ARM64 的包矩阵不新增 Arch。WSL 实际通过完整只读重放和独立暂存的 x64 候选路径，两份归档在候选路径均直接安装。提交 `d2291d7b` 的 GitHub 只读重放首次用时 2 分 09 秒，Linux x64 的 6 组事务和 ARM64 的 4 组事务全部通过，双架构各验证 6 份公开发布包在 X11 中运行。按 artifact ID `15259445609` 和 `15259460557` 下载报告，核对 x64 的两组 pacman 结果及当前、历史两个阶段都与相应 dpkg 实装文件一致。真实 tag 封存仍需独立验收。 [托管只读重放](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46134465121)


- **C6 独立复核取消的候选封存**。手动恢复先按原 run、attempt 和 job 时间读取七份固定 artifact ID 对应的成功报告，重建 `dezirclip-candidate.json` 并逐字节核对已上传附件。附件的原时间窗口和全部 40 项产品的原截止时间仍参与校验。单列成功复核任务的 run、attempt、源码、job、artifact ID 和摘要，恢复发布器在写入前再次核对两轮身份。离线模拟通过附件上传后取消、发布后再次同步、缺失或替换的证据、验收未通过、错时间与错复核来源。真实公开的 v0.2.0 已在 GitHub API 只读查询中通过旧 36 项合同的恢复规划分类。新 tag 的 40+1 全链、首次耗时和真实取消后的恢复尚待托管实测。 [v0.2.0 原发布运行](https://github.com/qiyuanhuakai/dezirclip/actions/runs/45952455038)

### R6 桌面设置重置

Tauri 与 MyGo 使用同一个 `desktop.settings.reset`。Core 在事务中恢复应用默认值，保留剪贴板历史、内部配置和已有匿名标识。Host 负责隐私权限、旧快照撤销、粘贴队列和重置事件。Tauri 从同一个启动设置快照重建运行时缓存，并更新快捷键、托盘、置顶和更新检查。旧的整表删除、硬件标识生成及其依赖已移除。

Linux X11 中用实际 Tauri 窗口执行了重置，分别覆盖内嵌 Host 和独立 Service。Service 场景核对了实例未更换并产生重置事件。Linux Tauri 套件 270 项通过、4 项按既有条件忽略。Tauri 重置桥接回归在 Windows 也通过，Core 和 Host 的重置测试覆盖事务回滚、旧权限拒绝、队列清理及已提交后撤销重试。

### R6 剪贴板选中项与粘贴回执

Tauri 内嵌模式和 Service 共用 Host 的选中项授权、正文读取、删除和使用次数更新。Tauri 负责系统剪贴板格式及窗口焦点，在写入剪贴板和发送粘贴按键前核对原 Host 和隐私 epoch。原生输入成功后才消费粘贴回执。内存条目按原 Host 所有权删除，转换所得文本沿用原有的保留源条目行为。内嵌快贴直接按条目 ID 分发，省去一次独立正文读取。

Tauri 的 X11 输入接入 Service 已使用的原生目标校验和按键注入，移除 `xdotool` 调用。无 `xdotool` 的隔离 X11 会话完成三项真实 GTK 粘贴，覆盖持久条目计数、删除内存条目和快贴保留 HTML。Linux Host 89 项、Tauri 265 项通过，分别有 1 项、4 项按条件忽略。Windows Tauri 测试目标编译与 6 项 Host 粘贴专项通过。

### R5b/R6 历史读取边界

Tauri 的内嵌历史查询使用同一个 Host 持有的 `HistoryService` 和 RAM store。Core 负责首页内存条目合并、过滤、排序、分页和正文隐私投影。Tauri 负责参数、WebView 显示裁剪、原宿主 ID 与错误映射。内嵌模式按持久条目偏移，Service 模式继续执行其协议分页。历史删除、置顶、编辑和改标签统一走 Host，移除了返回类型中已无实际路径的本地删除分支。富文本快捷粘贴也直接调用 Host 适配器。

React 主列表、标签页、标签建议和快贴调用类型化历史接口。读取使用调用方捕获的列表权限，并在返回时检查权限是否仍有效。MyGo 兼容桥沿用 `Library.Page`、`Library.TagPage` 和 `Library.TagCounts` 的原序列化格式，Tauri 适配器统一传递 `contentType`。`ServiceStatus` 和相关请求类型由现有协议生成器生成。React 470 项测试、Linux Tauri X11 269 项测试、Linux Host 88 项测试、Windows 和 Linux 的 Core 分页回归以及 Windows Tauri 测试目标类型检查通过。两套 React 生产构建通过。以生产前端资源构建的 Tauri 在隔离 X11 会话中通过可访问性树读到两条写入临时 SQLite 的历史。该环境的 WebDriver 建连超时，键盘搜索未能完成端到端复核。MyGo 在 RC1 已移除打包的 WebView 主窗口，独立 MyGo Web 构建及模拟桥接可用于兼容验证。 [RC1 变更](https://github.com/qiyuanhuakai/dezirclip/commit/89fb2fe91fc03fab910af1dd1a5936d44ac20a0b)

### R5a MyGo 历史应用层

MyGo Native 和兼容桥通过同一个 Go 应用层读取历史页、标签页、正文与摘要。快照描述符和各分块沿用同一条认证连接，并按调用者捕获的 Host 身份和隐私 epoch 校验。两个共享并发槽限制常规快照读取，只有 Host 明确返回 Busy 才重试。OCR 仍使用单次读取和独立预算。手工添加、历史变更和分块提交进入应用层，写入沿用已有的权限校验和确认回执。

Native 控制器继续持有列表选择、页码及界面刷新状态。兼容桥的 53 个导出方法签名保持一致，历史条目继续返回 `host_instance_id`，标签末页继续序列化 `next_offset: null`。Windows 与 Linux Go 套件及 Linux 应用层竞态检查通过。隔离的 Linux Secret Service 实测覆盖 Native 与兼容桥读取同一历史、拒绝过期权限和异宿主、并发缩略图与解保护，以及实际 Tesseract OCR。

X11 原生验收从独立干净检出构建 `1bfd186e`。构建证明记录 `verified_checkout`，实际可执行文件 SHA-256 为 `4443b313bf6d2215ba7b655c41ef8aa6290376501363276017b762cb3177afcd`。实际进程从 Rust Service 读取历史，恢复默认设置后仍显示原记录，默认快捷键可以再次唤起同一窗口。

备份预览、格式检查、导入与导出，以及收藏图片读取、变更与拖入暂存，已从 Go 窗口绑定移入应用层。原绑定转发同一组参数，沿用 Host 实例、隐私 epoch、旧 Host 能力回退和暂存文件清理。Linux 在隔离的 Secret Service 环境接入真实 Rust Service，通过加密与普通备份的导出、格式检查及恢复，验证扩展名与备份内容冲突时以内容为准。受管收藏、重复图片和外部路径回归也通过。Windows 与 Linux Go 套件通过。

隐私状态和规则操作由 MyGo 应用层统一处理。读取和规则变更的回执都核对已认证的 Host 实例及两处隐私 epoch，不一致的回执会被丢弃。状态读取保留有界重试和脱敏诊断，写入仍只发送一次。Windows 与 Linux Go 套件通过。Linux 应用层和运行时的竞态检查通过。在隔离 Secret Service 中接入实际 Rust Service，验证断连重接、隐私保护设置、规则写入与移除和认证快照读取。

### R2a 桌面设置路由

协议生成器从请求 Schema 和已合并的设置目录生成 Go 的四种设置写入路由，以及 Rust Core 的应用、外观和采集键集合。核对迁移前后的 62 个键及各自路由完全一致。模拟新增外观设置时 Rust 和 Go 均随生成更新，重复路由会使生成失败。日常 CI 的协议生成检查覆盖两份输出。Windows 和 Linux Go 测试通过，Linux 的 7 项 Core 设置测试和 13 项协议测试通过。用本次构建的 Rust Service 验证了四类设置的写入、旧值读取、非法值和过期隐私 epoch 的拒绝。

### R5a MyGo 窗口事件连接

`internal/desktop/runtime` 持有每个主窗口的事件连接，串行处理读取、重连和显式关闭。连接断开后只按现有 cursor 重读一次，权限拒绝、协议错误和取消直接返回。粘贴目标仍由桌面前台动作管理，事件连接断开时立即作废，以免在新连接上使用旧目标。运行时包无需导入 MyGo，现有 `History.Changes` 绑定及事件 JSON 沿用。

Windows、Linux Go 套件和 Linux 竞态测试通过。隔离 Service 验收用真实断开的事件 socket 复现重连，检查原 Host、cursor 和粘贴目标的作废，同时在挂起事件连接时验证目标捕获独立完成。Darwin 编译探查确认 Go SDK 仍依赖 Windows/Linux 本地传输，macOS 的生产路径继续使用 Swift SDK 与 Rust helper。

从干净检出的 `af71a8f1` 构建了 MyGo Native x64，实际程序 SHA-256 为 `ec01cccfc1e3e8578b8e52d621819ca2d73f05eb01135156ce1ff34d07bfd3a6`。独立 X11 会话验证恢复默认设置、历史及重新唤起，以及后台顺序粘贴、空队列和最新一条 HTML 粘贴。

`af71a8f1` 的 GitHub 源码准入首次用时 12 分 49 秒。Windows x64 和 Linux x64 通过。下载 artifact ID `15261977336`，复核原始 ZIP 摘要、提交、run/attempt 和双目标，并用同轮 job 记录复算全部 65 项结果。43 项成功，其余按计划跳过。 [源码准入实跑](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46141969232)

### C3 Tauri 原生验收复用

`f84fe2ee` 的首次准入从首个 job 到汇总用时 14 分 58 秒，另有 6 分 38 秒排队。双 x64 目标通过，按 artifact ID `15268606832` 核对 ZIP 摘要、提交、run/attempt，并复算全部 67 项结果。Linux x64 跳过了不消费的 Vite 生产构建，保留 Surface 与 MyGo 的 token 依赖检查。Windows 统一 Cargo feature 后，间隔其它测试再构建实窗程序仍重新编译工作区 crate，耗时 52 秒。后续改为直接保留 Tauri 单测调用生成的普通可执行文件，实窗启动前核对该文件的 SHA-256。 [首次准入与重复构建记录](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46156643039)

`a11af290` 的首次准入从首个 job 到汇总用时 12 分 21 秒，排队 4 秒。Windows 与 Linux x64 通过，复算 66 项结果，其中 44 项成功。源码凭据 artifact `15269342785` 的 ZIP 摘要、提交、attempt 和目标均已核对。Windows 实窗凭据 artifact `15268733768` 的 13 项检查通过，其实际程序摘要与 Tauri 单测产物交接记录一致。移除的构建步骤在上一轮耗时 52 秒，两轮总耗时之差也包含其它步骤和缓存的变化。 [源准入与实窗凭据](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46159389727)

Windows 开发 CI 的 ConPTY 验收直接使用 Cargo 工作区测试产生的普通 `dzc.exe`。验收前核对该次 Cargo 产物记录的 CLI 入口、`native-screen` feature、目标路径和文件摘要。提交 `a81310d6` 首次运行通过全部 11 项 ConPTY 用例，步骤用时 84 秒。改动前一轮同一步骤为 105 秒。Windows 本地也用同一产物解析器从 Cargo `--all-targets --no-run` 记录识别了由 `tauri/custom-protocol` 构建的普通 Tauri 可执行文件。 [ConPTY 托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46175490062/job/141073141543)

### M1 Darwin 主线程剪贴板

`b5b0b8bd` 将文本剪贴板调度移入 Host 库。Darwin 主线程独占系统剪贴板，Host worker 通过有界队列发送写入并等待真实结果。主线程直接调用同步 Host copy 会返回 Unavailable，避免等待自己处理队列。关闭要求保持主线程轮询，直到已接收的 Host 请求排空。

macOS 26 ARM64 第一次托管验收通过。15 项 Swift 测试和 47 项 Host 测试通过，1 项 Host 兼容用例按既有条件忽略。真实临时签名测试包覆盖主线程直接调用的拒绝、独立订阅期间的系统剪贴板写入与读回、持久 profile、隐私 epoch、授权撤销和关闭。Linux Host 套件通过 88 项，1 项按既有条件忽略。macOS 13 的真实运行及 Developer ID 更新后对 Keychain 的访问仍待独立验证。 [Darwin 托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46142341897)

### M2 Swift 签名 Host 启动

`2e7da440` 将签名包内 helper 发现、启动、限长启动回执、对端身份和会话建立收进 `DzcSession`。SDK 在启动前固定嵌入 helper 的代码目录摘要，后续对每条连接用内核 UID、PID 和 audit token 核对实际运行签名。授权留在 SDK 和继承管道内。查询、事件和剪贴板操作各建独立会话。关闭管道后等待 helper 排空，已关闭的启动器拒绝新会话。

macOS 26 ARM64 首次验收用时 3 分 36 秒。临时签名测试包通过 15 项 Swift 与 47 项 Host 测试，并验证了拒绝包外启动、链接目录和其他同用户进程。用同一启动器读取真实 SQLite、订阅事件、操作系统剪贴板并检查撤销、半帧关闭和重复停止。生产 helper 的入口、macOS 13 实跑和 Developer ID 签名后的 Keychain ACL 仍需验收。 [Darwin 托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46143713914)

### M1 Darwin 正式 helper

`dzc-darwin-host` 成为独立 Cargo 目标。helper 检查启动管道、同一应用包的父进程及其运行签名，使用用户默认 Keychain 和独占 profile。Desktop grant 通过继承管道交接，绑定 helper 生命周期，无服务管理或自动粘贴授权。夹具和正式 helper 复用 Rust 监听与排空循环。macOS 对端在凭据读取前断开时，只拒绝该连接，继续监听。

首轮构建通过，原签名夹具通过，正式 helper 拒绝合法父进程。修正签名查询参数后，复验暴露了预检短连接先关闭时 Darwin 返回的 `ENOTCONN`，共享监听器因此退出。修复后增加连续短连接回归，并将正式 helper 独立列为 Darwin CI 必需步骤。Linux Host 88 项和 IPC 6 项通过。提交 `8b43ab91` 的 macOS 26 ARM64 正式 helper 步骤通过，覆盖包外启动拒绝、空库、手工写入、用同一临时默认 Keychain 重启读回、实例更换、系统剪贴板和排空。签名使用 CI 的临时签名，macOS 13 运行和 Developer ID 升级后的 Keychain 访问仍待独立验收。 [正式 helper 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46146266505/job/140982942612)

### M1 Darwin 文本采集

`1d1528c6` 将系统剪贴板变更接入共享 Core 采集管线。主线程只在剪贴板所有权计数变化时读取文本，先核对隐私 epoch 和剪贴板类型。后台提交持有独占采集租约，并复查当前规则。启动或结束隐私会话后跳过剪贴板旧内容。Darwin 无法可靠识别来源应用时，存在来源排除规则会暂停自动采集。

macOS 26 ARM64 的第一次托管验收用时 2 分 59 秒。正式签名 helper 从独立 `pbcopy` 写入读取文本，验证历史和事件、回写防回采、隐藏内容、隐私暂停与恢复及来源排除。Linux Host 套件通过 88 项，1 项按既有条件忽略。 [Darwin 托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46148019746/job/140988292744)

`00866d75` 处理存储任务仍在进行时出现的连续剪贴板变更。当前选择保持待处理，上一条写入结束后的采样重新读取系统剪贴板，只处理当时仍在剪贴板上的最新内容，并重新校验隐私 epoch。回写自身和隐私 epoch 切换继续抑制旧选择。托管 macOS 26.7.2 ARM64 上签名 helper 的真实系统剪贴板验收通过，49 项 Host 测试包含阻塞写入的确定性回归，17 项 Swift 测试通过。复验的 8.35 秒空闲窗口内，helper 物理占用为 16.99 MiB，使用 16.63 ms CPU，占单核约 0.20%，page-in 为 0。按 artifact ID `15270304121` 核对复验的 ZIP 摘要与运行身份。 [连续采集复验与资源凭据](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46162838971/job/141033821961)

Linux Host 本地通过 89 项，1 项按既有条件忽略。本机 Windows 的常驻 Service 报告持有采集租约，使用真实租约的测试因此返回 `WouldBlock`。同一提交在临时托管 Windows 的 Host 套件通过 89 项，包括租约持有和释放用例，1 项按既有条件忽略。该次开发 CI 首轮通过。 [Windows Host 复验](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46163653556/job/141036369833)

### M2 Swift 会话容量与隐私操作

`74a006bb` 为每个签名 helper 启动器保留最多 8 条正在建立或已打开的 SDK 会话。每条连接独立验签及授权。关闭会话回收名额，重复关闭不会多还名额。传输取消时先中断在途读写，待 worker 退出后关闭描述符。隐私读取和写入使用共享 Schema 生成的 DTO。写入需要独立确认隐私授权。回执丢失时返回结果未知，调用方可在新连接查询状态。

macOS 26 ARM64 的托管验收通过 Swift 协议、路径、授权和签名 helper 步骤。正式 helper 以并发连接达到上限，验证超限拒绝和关闭后复用，并通过 SDK 切换隐私会话、核对 epoch 和剪贴板暂停与恢复。共享 Host 夹具拒绝了要求隐私写权限的未授权连接。Swift 测试也覆盖了隐私写回执丢失，以及 `expires_at_ms` 的必填 null。 [Swift 与签名 helper 托管验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46149642199/job/140993308576)

`178fa683` 为 Swift Desktop 握手增加与 Go SDK 一致的 Host 组件版本核对。即使 wire major、签名进程、实例和授权符合预期，组件版本不一致也会关闭连接。诊断应用从统一发布版本写入签名包元数据，版本升级时不需修改探针。macOS 26 ARM64 首轮通过 17 项 Swift 测试，并以实际签名 helper 验证版本不匹配被拒绝。匹配版本继续通过历史、系统剪贴板、Keychain 和关闭排空。 [组件版本验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46157330247/job/141016822000)

Swift 事件订阅从一份 Host 状态取实例 ID 和事件序号。连接回同一实例可沿用保留的游标。签名 helper 重启后，SDK 会拒绝旧游标和旧复制选择，重新读页后可订阅新实例。首轮在关闭后的流上重复设置发送选项，Darwin 返回 `EINVAL`。`cf92ac95` 在接管 socket 时设置该选项一次，关闭后读请求报告断连，已发出且回执丢失的变更仍报告结果未知。 [首轮日志](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46168795316/job/141052310736) [Apple XNU socket 选项实现](https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/uipc_socket.c)

托管复验首次执行通过 18 项 Swift 测试、49 项 Host 测试，1 项 Host 兼容用例按既有条件忽略。真实签名 helper 使用同一临时 Keychain 重启后读回持久历史，旧复制选择被拒绝且系统剪贴板保持，新游标可用。保留一条已授权流等待 helper 正常排空，随后读取报告断连。资源 artifact `15272912234` 的 ZIP 摘要与运行身份相符。该次 8.26 秒空闲样本中，helper 物理占用 16.52 MiB、占单核约 0.18%、page-in 为 0。首次历史页用时 639 ms。 [重启与会话验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46169432732/job/141054321335)

### R5c React 组件导入

React 直接从固定版本的 Deziro UI 导入虚拟列表、附件预览、设置折叠块、提示容器、滚轮区域和搜索历史。产品内的六个转发文件已移除，现有组件测试也改用公开导出。

桌面入口显式组合主题 tokens、DezirClip 窗口重置、共享材质与组件、产品设置样式。备份基础样式先于设置的输入框排版规则加载，截图设置样式随相应组件加载。当前 React 产品没有队列栏节点，构建已去掉其样式。Tauri 和 MyGo Web 的入口 CSS 均由 189,609 字节降至 186,305 字节。

两种生产构建在同一 Chromium 环境与拆分前逐项比较了六种内置主题的明暗状态。窗口、标题栏、设置布局、备份弹窗和输入框、截图状态控件的检查值一致。470 项前端测试、主题 token 和生成检查通过。现有生产 WebView 验收额外实测液态玻璃深色下的备份输入框字体。`7e0961af` 的开发 CI 首次通过，从触发到汇总完成用时 4 分 53 秒。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46172061971)

### R8 维护量中间复算

按规范原基线 `1f1641a0` 与 `d2291d7b` 的 Git blob 统计。使用 `git ls-tree -r -z` 取得两次提交的常规文件，按对象 ID 批量读取，计入末尾没有换行的最后一行。范围沿用原统计的 Rust、Go、Python、JSON、TS、TSX、MJS、JS，加上当前提交中的 Swift。基线复算与规范原表的八种后缀计数一致。

| 分类 | 基线物理行 | 当前物理行 | 变化 |
|---|---:|---:|---:|
| 产品源码文件中剩余的行 | 110,559 | 115,386 | +4,827 |
| 工具文件中剩余的行 | 13,419 | 16,622 | +3,203 |
| 独立测试及 fixture | 35,644 | 39,302 | +3,658 |
| Rust 显式内联测试区域 | 32,046 | 33,298 | +1,252 |
| 生成文件及镜像 | 39,219 | 19,846 | −19,373 |
| 协议作者源、资产及其它配置 | 8,808 | 8,956 | +148 |
| 历史证据文件 | 6,304 | 6,304 | 0 |

先按生成标记和已知镜像、历史证据目录、测试目录与文件名归类，再按工具目录和产品目录归类。对工具和产品中的 Rust 文件，用语法树将匹配 `#[cfg(test)]` 或 `#[test]` 等测试属性的完整 item 行区间取并集，连同其前置属性移入内联测试列。两次解析均未出现错误。测试专用的其它共用 helper 仍按所在文件计算。物理行包含注释和空行。

用 `git diff --name-status -M100%` 在同一范围识别了 8 个原样移动的文件、共 1,780 行。另有 104 个路径被删除，其中 21,073 行来自生成文件。基线中 21,019 行的 `builtin-widget-styles.json` 已由版本固定的 Deziro UI presets 提供。删除的源码路径仍包含搬迁后顺带修改或拆分的条目，不能把这些路径的行数计为移除的职责。原 `legacy-bridge` 及其 Core 导出已退役，CLI 与 Service 迁入自己的可执行包。

### C4 Linux AppImage 升级夹具

AppImage 验收入口、隔离子进程和十项工具测试直接导入同一个版本、三组件身份和场景模块。子进程只读挂载该模块，验收报告记录其哈希。可移植工具套件 353 项通过。

实际回放已发布的 `v0.2.0-alpha.2` 到 `v0.2.0` Linux x64 AppImage。候选核对发布提交 `ba0ad71f7b9d8caddac45d0bc5588254a8273482`，使用公开签名和公钥完成离线验签、拒绝只读安装、拒绝篡改包内容或版本、正式 updater 替换和实际 WebView 历史读回。两个 GUI 场景分别验证可写和只读安装能力。五个场景全部通过，用时约 25 秒。隔离报告 SHA-256 为 `0eac405dc7d7cc42ec7c627de61f07232fbcdbf4035db5713e37245666db0c4a`。 [来源版本](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0-alpha.2) [目标版本](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0)

### C2/C5 Release 候选源码验收

正式 tag 与新增的只读 `verify-source-candidate` 调用相同的 `mode=source-acceptance`。汇总根据调用工作流核对实际 job 名称。`e6e0bf53` 首轮通过，按固定 artifact ID 核对凭据及 44 项必需结果。Windows x64 桌面任务用时 14 分 08 秒，Linux x64 用时 6 分 09 秒，整体 14 分 36 秒。与较早直接触发的源码验收相比，Windows Tauri 测试步骤由 84 秒变为 117 秒，Surface 构建由 37 秒变为 49 秒，Python 环境初始化由 37 秒变为 46 秒。40+1 正式候选、首次总耗时及托管恢复仍待单独验收。 [本轮 Release 源码门禁](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46178076606) [前序源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46159389727)

`4182ba55` 把可移植的侧车和发布路由契约移入 Frontend 的通用工具检查，并保留 Windows NSIS 任务的本机安全拒绝用例。退休操作的反例可插入任意选项列表顺序，避免新增模式碰到逗号位置便提前失败。开发 CI 首次通过，运行日志确认执行了发布路由契约。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46179388833)

### R5a MyGo 外观资源和工具边界

主题导入、导出、移除，背景授权和字体读取，以及文本转换、二维码、OCR 和相关剪贴板回执已迁入 Go 应用层。窗口和兼容桥调用同一套授权快照和操作回执。原生 OCR 的无正文识别沿用单次读取，预览仍限制在 16 KiB。核对被编辑的桥接文件中 45 个公开方法的签名一致。

Windows 与 Linux Go 套件通过，Linux 应用层与运行时竞态检查通过。用私有 Secret Service 接入真实 Rust Service，通过主题导入、重复导入拒绝、导出与移除、选中背景验证、二维码及实际 Tesseract 识别和存储读回。隔离报告 SHA-256 为 `d09bc774efcd30905338f08e2b351066cb9c97dc05aca253725cac763324a161`。

标签查改删、历史打开和分享、置顶顺序、队列和窗口尺寸也由应用层发出 Host 请求。兼容桥继续组装历史序列化字段，窗口控制器继续负责节流。旧的背景选择复核与设置页读取共用同一条设置快照路径。Windows 与 Linux Go 套件通过，重新编译的兼容桥验收在私有 Secret Service 中通过真实 Host、OCR 及关闭进程，报告 SHA-256 为 `bc96a37fa2b8457801f44d4bd8bdba5d028fcd58a95fae0654b2987b936c34b1`。

### C4 Windows 功能与性能夹具

功能验收和 ABBA 比较直接调用同一个进程、日志和连接模块，使用同一个 Python 原生目标。比较明确启用流式日志、时间戳和资源观察，原生目标在初始化前复核托管环境和手动开关。轨迹及源码证据核对实际输入文件的哈希。删除了固定全文件哈希和源码替换派生器。Windows 粘贴安全测试直接运行原生夹具的入口和清理分支。

Windows Node 套件 114 项通过。Linux 可移植 Python 套件 345 项通过。首次提交的两条托管检查在复核发现功能入口遗漏两个导入后取消。已在 `78ea8dec` 恢复导入并核对原功能主体和依赖。 [原性能运行](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46181358422) [原源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46181362664)

`ace1a3bb` 的 Release 源码门禁首轮 13 分 39 秒，通过 Linux 和 Windows x64 及 44 项必需结果。凭据 artifact `15278990337` 的 ZIP SHA-256 为 `94b156108262b884101318ef67691dcc6b0acab49ccf3b7a06989c77a503dcb5`。同提交的 ABBA 前置功能实窗通过，首轮比较在试验开始前记录到 Tauri 的 496×369 外框，旧条件把它当作 480×360 内容区校验。失败报告已核对 artifact `15279015006` 和摘要。比较现用 `GetClientRect` 校验两种渲染器的 480×360 客户区，并继续核对前台窗口、原 HWND、进程和外框记录。 [源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46182307904) [ABBA 证据](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46182304242) [Win32 客户区](https://learn.microsoft.com/windows/win32/api/winuser/nf-winuser-getclientrect)

`6d07d781` 干净检出的 Linux x64 实窗复验通过。CLI、Service 与 MyGo 桌面均报告同一提交及 `verified_checkout`。隔离 X11 测试覆盖恢复默认设置、历史保留、默认快捷键重新唤起、顺序粘贴、空队列和最新 HTML 粘贴。MyGo 可执行文件 SHA-256 为 `cd880d554a86757ead8a507d0ddd1d4936bc5e22856c241ff460aa4afcd7e1d2`。同一干净检出和同一份 CLI、Service 通过真实库桥接、Tesseract 识别及退出验收，隔离报告摘要为 `c2ee5e314d0ac4a1ee380ca0372676e81b915494836a4682f7dc940961ac3a35`。

`6e715620` 的 ABBA 首轮前置通过，第一轮 Tauri 完成 20 次粘贴。第 41 次快捷键发送时，原生输入凭据记录到前一轮 Shift+Insert 仍持有 Shift。Desktop 日志只记录 40 次全局快捷键。比较夹具现在先等待上一轮按键释放并重新确认原编辑框焦点，再发出一次快捷键。等待发生在计时起点之前。失败 artifact `15278794209` 的 ZIP SHA-256 为 `856b6d92b4a984c2802fedf55b3ce27c62d893c0a302010e80815c0bd58de92e`。 [ABBA 原始结果](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46183887076)

同提交的 Release 源码门禁在 Windows MyGo OCR 步骤失败。日志记录了两个已识别图像，夹具选中了屏幕截图的 OCR 按钮。现在先用唯一的已知图像验证 OCR 持久化及重开，再执行截图快捷键。 [来源门禁](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46183933088)

修正后的 `c6caffc1` 只读 Release 源码验收首次用时 14 分 33 秒，Linux 与 Windows x64 的 44 项必需结果通过。Windows OCR 步骤通过。已核对凭据 artifact `15280436818` 的原 ZIP SHA-256 `6dd375702441b23a1470cd9a99a3fcdbae3572a40db19fbcb024c58a20168674`，发布层 12 项任务按只读模式跳过。 [源码验收和凭据](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46187219565)

### C5 发布资产读回

生产上传完成后，以待核对的资产 ID 读取不可变字节。每批最多同时下载四项，流式计算 SHA-256 并核对准确长度。下载进程异常或字节不符会中止当前上传步骤。使用公开 v0.2.0 的四份 Windows 安装包和四份 Debian 包，合计 134,156,243 字节，按串行、并发、并发、串行顺序在同一 Windows 主机读回。串行用时 28.79 秒和 27.64 秒，并发用时 7.78 秒和 7.36 秒。每次均按发布 API 的长度和摘要核对相同资产。该测量覆盖上传后的读回阶段。 [抽样发布资产](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0)


### R5b React 历史行操作

历史列表和标签页的打开、删除、固定、改标签和编辑接入同一个 TypeScript 能力接口。Tauri 适配器保留命令参数、内容和原回执。MyGo 适配器按协议生成类型编码，保留 Host 实例、运行时代次、当前选择和显式持久化确认。已退役泛型桥中的五个同职责入口。确认为 UI 的职责，共享的只读状态只给 MyGo 核对当前代次。

通过两种适配器的请求形状、负数会话条目、原 Host 身份、更新后的条目 ID、过期代次、缺少确认权限和待处理状态用例。473 项前端测试及协议生成核对通过。Tauri 和 MyGo Web 生产构建通过，Tauri WebView 启动冒烟通过。


### M2 Swift 共用协议样例

`258577f3` 在 Swift 测试中直接读取 Rust、Go 使用的协议样例。七种已接入 DTO 核对带额外字段和大小写别名的编码结果、必填 null，以及越界计数和事件正文的拒绝。托管 macOS 26 ARM64 首轮通过 19 项 Swift 测试，日志明确显示共用样例实际执行。49 项 Rust Host 用例通过，1 项按既有条件忽略。正式签名 helper 的启动、Keychain 和退出检查也通过。资源 artifact `15280673009` 的 ZIP 和源码绑定已核对。 [Swift 和签名 helper 验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46188564460)

### C2 开发 CI 并发

旧配置下，同一分支的手动开发检查在 Windows ABBA 采样期间持续处于 pending。更新并发组后，`7664ac09` 的开发 CI 首次触发 17 秒后开始 Frontend，Windows ABBA 当时仍在采样。旧待运行检查取消，新运行的结果单独核对。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46188765559) [同期 Windows ABBA](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46187220303)


`c6caffc1` 首次 ABBA 已完成 Tauri 的第一轮全量采样，包含 5 次预热、30 次正式粘贴和可见及隐藏资源样本。随后 MyGo 完成 15 次粘贴，隐藏 Tauri 主 WebView 的 CDP 请求超时。失败前主窗口日志多次报告接受挂起，前一轮快捷键丢失的问题未复现。比较仍未全部通过。已按 artifact `15281250698` 核对 ZIP SHA-256 `86bf3757f57e645f54c9fa1846bb82e6660a85979ec87cfd23e7b73e34b18174`。保留每次试验的历史核对，并计划让这项观察通过同一 Embedded Host 的本地 IPC 完成，使挂起的主 WebView 不再负责回传历史。 [Windows ABBA 原始报告](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46187220303)

`7664ac09` 的开发 CI 首次运行通过，从触发到结束用时 3 分 53 秒。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46188765559)


### C4 ABBA 历史观察

`8850319a` 在每次试验之间，通过只授予普通历史读取权限的本地 IPC 独立核对十条合成内容和原 ID。观察器根据内核对端 PID、原 Host 实例及隐私代次绑定到同一个 Embedded Host。采样前关闭主 WebView 的 CDP 连接。后置身份核对使用原进程句柄、创建时间和可执行文件摘要，保留 Tauri 快贴 DOM 与 MyGo UIA 的输入检查。

Windows 的两个目标联编检查及 54 项 Node 测试通过。用实际 Linux X11 Tauri Embedded Host 验证三次完整读取、ID 维持，以及错误 PID 和实例时无正文输出。隔离回执 SHA-256 为 `8aa70aea7cee80d1c3a6167c04b010e3032eb8217c91248d36fb1bf1394bbc5d`。Windows ABBA 首次执行已通过功能前置，正式采样继续运行。 [托管对照](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46190137784)

`55d61de2` 的只读 Release 源码门禁首轮 15 分 19 秒。Linux 与 Windows x64 的 44 项必需结果通过。已核对 artifact `15280354719` 原 ZIP 摘要 `cae13d0b489db9a343be038a16855a18406a7cb9227a8f82aa8c3c5157c85954`，发布层的 12 项工作按只读路径跳过。 [源码门禁](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46189039859)

### R5a 快捷粘贴和文件拖放边界

`e44ccc72` 让顺序与富文本快捷粘贴由 Go 应用层发出类型化 Host 请求。按下快捷键时先在同一连接确认目标，接着取状态和执行粘贴，保留旧 Host 的队列状态兼容。文件导入回执和拖放路径授权同样归入应用层，窗体检查、系统拖动和取消仍由 MyGo 控制器负责。

Windows 和 Linux Go 套件通过。干净检出的 CLI、Service 和 MyGo Desktop 报告同一源码和 `verified_checkout`。两项隔离的 X11 验收分别通过顺序队列、空队列和最新 HTML 粘贴，以及多文件、Unicode 路径、图片和取消拖动。桌面程序 SHA-256 为 `de72763544ffe79189c1d14888eb1f694e730747fa4afdb103cae4014304bc2b`，粘贴日志为 `66b958093bcae861b1828e1674677c8c9dd68af5ba8fc7d19ec0c36bc8b6efd2`，拖放日志为 `31e22f816a8ecc6c588ca27c533f4b486c5d0358b56d6cd877aea442cb4d2474`。

### R5b 标签操作

标签的创建、重命名、移除、删除受保护内容以及批量删除，经与历史行相同的类型化接口传到 Tauri 与 MyGo。批量操作为显式 ID 与按查询全选分别保留原参数。标签颜色和新建条目也走对应接口。MyGo 适配器退出对 React 标签功能内部类型的反向依赖。

通过 475 项前端测试和两种生产构建。测试实际覆盖两端的批量请求和删除回执、MyGo 的代次零值、过期编辑和隐私状态不可用。Tauri 生产 WebView 启动冒烟与协议生成检查通过。

### R5a 主窗口的粘贴目标

主窗口的前台目标连接移入 Go 运行时。历史和 Emoji 共用同一个一次性目标，目标捕获与事件轮询使用独立的认证连接。事件连接故障和窗口失焦会推进目标代次，迟到的捕获回执无法恢复旧目标。粘贴发出后释放连接，连接断开时仍由下一次用户操作决定是否继续。

Windows 和 Linux Go 套件通过。Linux 运行时竞态检查覆盖了捕获途中失效、粘贴回执不明后拒绝重复发送，以及保活失败后重新捕获。

干净检出的 `021f0b86` 通过真实 Rust Service 集成，验证事件流断开后重连、独立的前台捕获连接，以及缺少有效目标时的粘贴拒绝。系统未安装 Tesseract，本地 OCR 引擎识别未执行。CLI、Service、MyGo Desktop 三者的嵌入身份均匹配该提交，Desktop 二进制 SHA-256 为 `1e7b4ddc3380b832d28b0846de1c1b4cf496c9644ceabd380ba0bcc56f11b64b`，集成日志 SHA-256 为 `b7e16a73325ab10dcf473ef856065887a024f7e2871477dda9c0c1b805b7f267`。 [该提交的托管源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46192747757)

### C4 Windows ABBA 进程归属

提交 `8850319a` 的首轮采样完成 Tauri 和 MyGo 各 35 次粘贴，含 5 次预热，两组均采集可见和隐藏阶段资源。第三组 MyGo 在试验前中止。父 PID 被复用后，快照把更早启动的系统进程 `csrss.exe` 列为候选。系统拒绝含终止权限的打开请求，诊断回执证明只读查询可取得进程创建时间和镜像路径。下载后的原始 artifact `15282361986` ZIP SHA-256 为 `89d7eca42ba6e682f1f4c4639f2259ca19fbe41564f1f784d7c3539b41370b6c`。本轮缺少两组完整采样。 [Windows ABBA 原始报告](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46190137784)

只有在新候选的完整访问被拒绝时，夹具才以只读权限持有该进程，直到第二份父进程快照确认。创建早于全部已认证根和锚点、镜像可读取且父进程关系一致的候选只关闭查询句柄。较新的候选、查询失败、父进程关系改变，以及被排除的父进程下出现较新的子进程仍会中止。该路径不提供采样或终止权限。83 项原生夹具单元测试通过。

`90720ecf` 的 Release 源码门禁首轮 14 分 43 秒，Windows 和 Linux x64 的 44 项必需结果通过，12 项发布作业跳过。凭据 artifact `15282591539` 的 ZIP SHA-256 为 `b2d513646df059ad87cef48d69b0588d2454e45c0990f94ced2f5950a671f871`。 [源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46191646678)

### M2 查询取消与快照生命周期

Host 现在在连接退出时回收该连接未读完的正文快照。其他连接的快照继续保留，快照原有的总容量、有效期、实例和隐私代次校验继续生效。Linux 真实本地 IPC 回归先占满 4 个快照槽位，再让持有 3 个快照的查询连接退出。新连接在 5 秒有效期前成功读取，另一条连接也完整读回了原快照。

Swift 会话在 I/O worker 停止使用描述符并关闭 socket 后归还名额。新增 Swift socket 测试覆盖主动关闭在途读、过期快照之后重新查询，以及取消正在等待正文的查询时独立连接仍能复制。协议生成检查通过。

`021f0b86` 独立源码门禁首轮 13 分 05 秒，44 项必需结果通过。凭据 artifact `15282218787` 的 ZIP SHA-256 为 `6c012995a247ca6b09ec7f93321981d18a7b918ea1343f9514d050cce06c416b`。 [源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46192747757)

本轮 Linux Native Screen Host 套件通过 90 项，保留 1 项按既有条件忽略。相同源码的 macOS 26 ARM64 托管首轮通过 22 项 Swift 与 50 项 Host 测试，1 项按既有条件忽略。三项新 Swift 用例实际执行。临时签名的共享和正式 helper 均通过真实 Keychain、正文和系统剪贴板验收。已按 artifact ID 15283760620 核对 ZIP SHA-256 9c3543d10b14b505a8a451c4d1a16477bca0032e17532be66f503f77f2d324b0 及内嵌源码身份。 [Darwin 首轮验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46194527360/job/141132662232)

### R5a Windows 系统设置事务

Win+V 托管连接、事务回执、保活和断线回收现在由 Go 应用层持有。窗口负责询问、提权交互、Explorer 重启提示和界面反馈。状态读取、剪贴板历史开关以及管理员查询同样调用应用层。

Windows 和 Linux Go 套件通过。Linux 的竞态检查执行了断线回收以及事务完成和保活退出的并发测试。

### C2 Windows 源码门禁与 Win+V 验收

`7c5b63a7` 的首轮 Release 源码验收在 Windows 实际 Service 字体读取达到 12 秒调用上限后失败。旧入口遍历所有字体字面，再为每个字面重新构建 DirectWrite 集合。Windows 改为从系统集合查询族名、等宽属性与首个本地字体路径，两个桌面端继续走同一个 Host 接口。Linux 与 macOS 字体来源沿用已有实现，Go 调用上限保持 12 秒。 [源码验收失败位置](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46194652095/job/141133043809)

本地 Windows 单次调查由 2.47 秒降到 0.40 秒。另一次同机集合对比涵盖旧路径返回的 238 个字体族，等宽分类全部一致，另外找到 17 个有效本地字体族。Windows 字体套件 5 项通过，验证路径、分类和排序。上述数字来自本机和同一组系统字体。

`5a3916fe` 的首次原生验收已完成快捷键保存、注册、唤醒与移除。Win+V 弹窗确实在 MyGo 主窗口内部出现，诊断树显示 `Cancel` 与 `Confirm`。旧夹具查找独立窗口和 `OK` 按钮，未能继续。夹具现从 MyGo 主窗口的真实模态面板测试取消、确认、物理 Win+V 和恢复。 [原生验收失败位置](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46195207727/job/141134774129)

### R2b 字符预览共享资产

旗帜图集、符号字体、映射和许可文件移到中立资产目录。React 从该目录打包，Go 从独立资源包内嵌由现有同步工具生成的副本。原有旗帜图集和字体继续离线使用。打包指纹及同步检查涵盖两份资源。

原有 12 项预览和许可文件及 emoji 目录逐字节核对一致。隔离目录中的改动字节被校验拒绝，同步后重新通过。Windows、Linux 的 Go 套件、React 类型检查和 475 项前端测试通过。

干净检出的 `5f88ab60` 完成 Tauri、MyGo Web 两种生产构建及 Linux x64 MyGo Desktop 打包。两套 Web 产物分别核对了 5 项图集与字体资源和 6 份许可通知的实际字节。原生程序内嵌源码身份一致，二进制 SHA-256 为 `a6b3aa28eaca6aadb12721630736e4cd6c9380acfdcbf9021e342253e71b686d`。

### C4 Win+V 验收读取当前可访问性树

`7dab7408` 的 Win+V 复验已到达窗口内的确认面板并执行取消。随后断言读取了切换前保留的 `TogglePattern`。MyGo 此 API 的实现从创建 provider 时的节点快照取值。夹具现在从主窗口重新查询控件，等确认面板消失后核对当前开关及其可用状态。取消、确认、物理快捷键唤醒和系统恢复继续使用原有实际入口。 [复验原始日志](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46196610036/job/141139154093)

### C4 Windows ABBA 短生命周期子进程

`284c4546` 的四组均完成 35 次合成粘贴，包含每组 5 次预热，四组流式回执完整。前三组完成可见及隐藏资源采样，第四组在资源采样遇到无法打开的新候选，完整比较未通过。一个新候选在快照后用完整权限及单独只读查询均返回 Win32 错误 87。已核对原始 artifact `15284461113` 的 ZIP SHA-256 `4921b14e3037f687ccc65706f73ee734306fc05a4056363c04ff76725c2cf547`。 [四组实测报告](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46193613786)

夹具现在只在第二份完整快照也确认 PID 已消失、且原句柄与身份均未留存时记录这种短生命周期候选。该候选不参与资源计算，也没有清理权限。第二份快照仍存在的 PID、可读取的身份和仍存活的子进程继续要求原有认证。86 项 Python 和 54 项 Node 测试通过。

### R5b 与 R6 桌面设置接口

React 设置读取、保存和重置统一使用类型化接口。MyGo 的特殊热键、原生面板和 GPU 设置继续走各自的常驻进程操作。自定义背景、来源排除和预览偏好的排队写入携带发起时的授权。即使新会话复用相同的隐私 epoch，旧请求也会在发出前被拒绝。

Tauri 启动和 Host 现在读取同一份 Core 设置快照。快照可见的 80 个键逐项核对一致，来自协议已有的应用、视图、采集和粘贴队列设置，以及由专用命令维护的附加设置。移除了整张设置表读出到 Tauri 的旧路径。Tauri 内部的视图与采集、队列、重置操作构造类型化 Host 请求，并在应用界面副作用前确认 Host 回执。

React 类型检查、480 项前端测试、Windows Tauri 二进制的 6 项设置测试、Linux Core 的设置快照和启动测试均通过。回归覆盖同一 epoch 换代后拒绝排队写入、正常的 Tauri 与 MyGo 参数，以及真实 Host 的偏好保存与重置。

`7dab7408` 的 Release 源码门禁首轮 17 分 28 秒通过 44 项必需结果。凭据 artifact `15283999640` 的 ZIP SHA-256 为 `22f75698d369a21e5f2e26a8d61961c30afb1e7e406a7c65e9e05d5be3926d52`。Windows 和 Linux 共 12 项发布作业按源码验收模式跳过。 [源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46196609750)

`9e7b0c04` 的 Win+V 复验通过。日志确认取消恢复设置，确认后实际注册，物理 Win+V 隐藏和唤醒同一原生窗口，禁用后恢复原系统行为。 [Windows 原生验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46197519554/job/141142024908)

`3d64f72f` 的干净检出完成 Tauri 与 MyGo Web 生产构建。WebView 浏览器验收通过，覆盖打开设置、核对备份对话框样式和搜索打包的字符目录。验收日志的 SHA-256 为 `2b81e748b7ec470fd0e5a819979659510ef6f24175c6158b0f860a2daa34d753`。

Tauri 的静默启动、声音、托盘、贴边、跟随鼠标和两项空闲销毁设置也通过类型化 Host 写入，并等持久化确认后更新运行时状态。Windows Tauri 二进制的 6 项设置测试通过，其中真实 Host 用例逐项核对持久化结果。

`3d64f72f` 的托管源码验收在 Frontend 翻译检查及 Windows/Linux Surface 构建的同一生成器处失败。新增的桌面快照键不携带翻译标签。生成器跳过该明确定义的快照分组，继续检查其余设置的翻译。Windows 和 Linux 的翻译校验、MyGo 内嵌翻译一致性检查通过。 [首次托管结果](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46200172888)

`de93e358` 的托管 Release 源码验收首轮用时 14 分 34 秒，核对双 x64 和 44 项必需结果。按固定 ID `15285764082` 下载的凭据 ZIP SHA-256 为 `b1b8e206259b071d4896c538b73bef8cd0ce336e13878038c59187f59efccaa5`。该模式按计划跳过 12 项发布任务。 [源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46201072666)

### R6 桌面条目详情与缩略图

条目正文、显式揭示和缩略图改由 Host 同时处理 SQLite 与内存历史。嵌入模式直接调用 Host，保留已授权的本地条目结构。服务模式继续使用已授权的帧和快照。两种模式共享读取许可、图片与视频预览的生成逻辑。缩放前释放内存历史锁，读完重新核对隐私许可，Tauri 回复前再次核对 Host 实例。

Windows 和 Linux 分别通过 6 项 Host 桌面测试及实际 Tauri 二进制的嵌入模式回归。Tauri 用例验证从 Host 的内存历史取得真实 PNG 缩略图、正确缩放、拒绝缺失或已更换的实例，并在隐私会话变更后拒绝旧 epoch。

### C4 Windows 快贴四轮对照

`9b561ed7` 的托管 Windows x64 Release 构建按 Tauri、MyGo、MyGo、Tauri 顺序通过原生功能前置和四轮对照。每轮实际触发 35 次粘贴，前 5 次预热。140 次目标文本逐条核对 SHA-256 和单次粘贴回执，四份独立报告与汇总内嵌结果一致。每轮在显示和隐藏态各采样 240 秒，取得 961 至 962 个样本。固定 artifact `15286157093` 的 ZIP SHA-256 为 `c0b0cf46513deec2309fd3dfcd7246fb3372ee621fd9b1bc9291926a4b277b2d`。 [四轮对照及原始报告](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46197816793)

| 暖机后每轮指标 | Tauri 两轮 | MyGo 两轮 |
|---|---:|---:|
| Enter 到目标收到完整粘贴的中位数 | 268.5 / 267.0 ms | 51.3 / 55.7 ms |
| Enter 到目标收到完整粘贴的 p95 | 285.1 / 293.9 ms | 71.5 / 71.7 ms |
| 快贴窗口已显示且取得前台的中位数 | 29.5 / 29.5 ms | 15.0 / 34.8 ms |
| 显示态工作集中位数 | 187.5 / 141.2 MiB | 85.2 / 86.2 MiB |
| 隐藏态工作集中位数 | 83.9 / 84.7 MiB | 79.8 / 80.9 MiB |
| 显示态私有提交量中位数 | 169.8 / 173.9 MiB | 191.4 / 193.3 MiB |
| 隐藏态私有提交量中位数 | 166.3 / 171.0 MiB | 190.5 / 192.6 MiB |

此场景固定保留后台主 WebView，并关闭两轮对应的空闲销毁功能。快贴显示与前台状态使用轮询采样。首次交互帧、搜索就绪耗时、GPU、系统唤醒和低端 X11 拖动没有量测数据。独立性能作业从触发到完成为 56 分 48 秒。

`e3f88899` 的托管源码验收首轮完成于 13 分 14 秒。44 项必需结果与 Linux、Windows x64 均核对通过。凭据 artifact `15286676832` 的 ZIP SHA-256 为 `c5de316b43da8fa6184e8364e877def4496d603acd21757923c23274792789bc`。 [此轮源码验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46202490187)

### R6 捕获摘要与内存历史归属

Tauri 的捕获摘要通过 Host 读取同一个 SQLite 历史和内存会话。Host 的嵌入式装配持有内存历史，从 Tauri 应用托管状态移除了单独的会话入口。嵌入式快贴继续由实际粘贴操作选择格式，服务端快贴沿用已确认实例的摘要判断富文本。嵌入式摘要保留原文本和 HTML 截断、图片摘要及敏感占位。读完核对隐私许可，在返回前核对实际 Host 实例。

Windows 与 Linux 的 Tauri 二进制分别通过 5 项摘要相关回归，覆盖保护内容遮盖、旧实例拒绝、带附件的 SQLite 图像摘要、损坏库错误屏蔽、内存条目以及查询后可继续捕获。

### C5 独立 CLI 四目标候选

`53c906ad` 的 Release 归档专项首轮用时 6 分 26 秒。Windows x64 和两个 Linux 架构执行解包程序及隔离数据场景，Windows ARM64 验证 PE 架构和静态 CRT。Linux 的两组均实际通过 AlmaLinux 8、Ubuntu 22.04 和 Debian 12 运行。其余任务全部跳过，包括标签发布和通道操作。 [归档专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46203552421)

| 目标 | CI artifact ID | 读回的归档 SHA-256 |
|---|---:|---|
| Windows x64 | 15286048305 | `67ebc2e9f7229896e110684465df3104af0b9732d9dd34ea684e2a9652124e07` |
| Windows ARM64 | 15286833461 | `cd2337c76e3c924b21a883d93b657c499b5f80b399b369a118da2c2543123fc9` |
| Linux x64 | 15287026324 | `4241fc22d45df25da3750f9b5d70694140b98a670ebaa9adac95006da7e26ca7` |
| Linux ARM64 | 15286099771 | `b294e7c662fc3b4b506c05b10bb0bd80b3399ae3993faf6131a0e9446b8a1267` |

读回核对四份外层 artifact SHA-256、每份内层归档和校验文件及实际二进制的 PE/ELF 架构。候选与正式 tag 的归档验收现在检查解包程序的 BuildInfo，包括提交、目标、构建状态及组件版本。Windows ARM64 补充静态核对内嵌提交。更新后的检查在刚读回的 Windows 两个架构和 Linux x64 归档上通过，错误内嵌提交的反例也通过。本节证据覆盖独立 CLI 的八项发布资产，桌面最终包、40+1 封存和发布恢复仍有单独门槛。

`e0dcf277` 的四目标归档首轮在 3 分 33 秒通过新版身份检查，并按固定 artifact ID `15286049581`、`15287545353`、`15286783344`、`15286114544` 读回 Windows x64、Windows ARM64、Linux x64、Linux ARM64 归档。逐份核对 Actions ZIP 摘要、独立归档摘要和 PE/ELF 架构。 [归档身份复验](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46204610927)

### C5 桌面包内程序身份

发版上传前、Windows 候选与 Linux 候选验收现在对解包后的 Desktop、CLI 和 Service 逐个计算 SHA-256，同时核对内嵌源码提交。沿用已有的签名、架构、包元数据及安装后身份检查。Windows ARM64 的判断仍为静态检查。Arch 归档和配方继续与签名 Debian 的字节对应。

从固定 release ID `460242002` 下载公开 v0.2.0 的 4 份 NSIS 与 4 份 DEB。核对资产 ID、GitHub 摘要及各自签名后，用本轮实际检查器解包，24 个成员全数匹配 `ba0ad71f`。用错误提交核对同一份未改动的 Windows ARM64 安装包时被拒绝。Python 发布与归档测试通过，Windows 上分别执行 69 项和 16 项，另有 2 项和 1 项按各自条件跳过。161 项发布器测试通过。 [历史签名来源](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.2.0)

`e0dcf277` 的 Release 源码门禁首轮 13 分 20 秒通过。按 ID `15287427704` 下载的准入凭据 ZIP SHA-256 为 `de2980a10ce5cbb702d879ce61b94e81fcde8e50db87faf844934baf3db2eb6a`，核对了双 x64 和 44 项必需结果。 [源码门禁](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46204614379)

`ce09c169` 的托管重放使用已发布的 v0.2.0-rc5 和 v0.2.0。Windows x64 的两种签名 NSIS 在 1 分 57 秒内通过实际升级、启动、重装、卸载和 profile 保留。Linux 双架构在 2 分 17 秒内各通过 6 份真实包运行，并分别通过 x64 的 6 组、ARM64 的 4 组包管理器事务，核对了安装、升级、重装、卸载与 profile 保留记录。按固定 ID `15287570622`、`15286559668`、`15287312724`、`15287267878` 读回四份报告并逐一核对 ZIP 摘要及三组件记录。 [Windows 原生重放](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46205327445) [Linux 原生重放](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46205330506)

### R7b 退役无消费者的历史读取入口

移除未挂载的旧搜索组件和四条对应 Tauri IPC 命令，以及已由分页和授权预览替代的三条内部历史命令。全仓未找到剩余调用者。主搜索框和标签页继续走现行 Host 分页接口，条目预览显式携带隐私 epoch。Core 的搜索能力、现存设置键与翻译资源继续提供向后兼容。

React 类型检查及 472 项测试通过，Tauri 与 MyGo Web 的生产构建通过。扩展后的生产 WebView 冒烟实际输入主搜索框并读回模拟 Host 返回的条目，继续覆盖设置、备份弹窗和字符搜索。Windows 的 Tauri app 套件通过 184 项，有 1 项按既有条件忽略。Linux 通过 5 项摘要回归。

### C5 完整打包预演

Release 增加只读 `verify-release-builds`。指定分支提交进入与正式 tag 共用的四架构双桌面和兼容 CLI 构建。每个桌面 producer 使用独立临时密钥，签名凭据与产物进入预演命名空间。汇总检查读取同一 attempt 的 8 份归档，使用现有版本、文件集合、签名、包内架构和程序摘要规则核对 40 项产物。测试覆盖给预演归档改用正式命名后仍会被正式读取器拒绝。186 项发布及打包契约测试通过，另用真实 Tauri 工具完成临时密钥签名与验签。 [首轮打包预演](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46206967012)

首轮在 15 分 07 秒内完成，8 个 producer 与只读检查均通过。核对 40 项产物、12 份签名和 54 个包内程序，Windows 没有桌面便携 ZIP，全平台没有 Flatpak。两份 ZIP 都是独立 CLI。凭据 artifact ID 为 `15288836183`，ZIP SHA-256 为 `a872a690e99a24f6a808fb4ee03b9418b2c14b3b39ebb34fec22db118495a95f`。 [四目标打包预演](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46206967012)

新增 `verify-rehearsed-runtime` 按固定 artifact ID 使用本轮签名后的最终包，复用 Windows x64 两种安装器及 Linux 双架构的原生验收。Windows 本地已用原包和已公开的 v0.2.0-rc5 签名包验证两种安装器的夹具准备，并确认不匹配的回执被拒绝。

原生验收 `197adb94` 首轮用时 2 分 09 秒。Windows x64 的 Tauri 和 MyGo 完成实际安装、从 v0.2.0-rc5 升级、窗口启动检查、重装、卸载和 profile 保留。Linux x64 的 8 份和 ARM64 的 6 份候选包通过 X11 运行，两种架构分别完成 6 组和 4 组包管理器事务，包括原预演的两份 x64 Arch 包。按固定 ID `15290011577`、`15289827620`、`15289761793`、`15289841536` 读回报告，逐份核对 ZIP SHA-256、原生产 artifact ID、源码和三组件记录。Windows ARM64 仍为静态包验证。 [原生安装和升级预演](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46210707209)

### R6 Tauri 启动和窗口接线

启动入口现在组合数据路径与状态装配、系统服务、贴边、托盘、快捷键及窗口生命周期模块。逐段核对启动调用顺序、贴边状态机和快捷键分发仍与拆分前一致。托盘保有点击与失焦抑制的状态，窗口调用该判断。Windows 和 Linux 分别通过 8 项托盘和窗口回归。

`1ab3184f` 的开发 CI 首轮从触发到完成用时 3 分 34 秒。Frontend 的托管生产 WebView 冒烟通过，覆盖主搜索框、设置、备份弹窗样式及打包后的字符搜索。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46206099742)

拆分后首次源码验收发现防闪烁回归测试仍引用原启动文件。`28d6face` 更新了测试入口，并把贴边、托盘和窗口模块纳入原断言。Windows Tauri 二进制 255 项通过、3 项忽略，Linux X11 263 项通过、4 项忽略。此提交的托管源码验收首轮 11 分 04 秒通过。 [Windows 与 Linux 源码门禁](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46208938106)

读回该源码准入凭据，确认双 x64 与 44 项必需结果。artifact ID `15289226844` 的 ZIP SHA-256 为 `fb4cc78a26306c6e2cfb0e0ecbd4ea6332926ac630a3b3c12d9c4cb887a9269c`。

### R5a MyGo 窗口平台边界

两平台的前台窗口判定及共享的多显示器位置计算移至 `internal/desktop/platform`。X11 在快捷键临时 grab 时查询窗口管理器的活动窗口，Windows 使用原 Win32 窗口焦点入口。主窗口定位、贴边恢复和预览保留既有坐标与 DPI 转换。快捷键、受保护条目和预览使用同一平台入口。Windows 和 Linux 的 Go 模块测试通过。

该提交的托管原生专项首轮 5 分 05 秒通过，核对了 Windows x64 与 Linux x64 的实际拖放和剪贴板传输。Linux 上同时通过 X11 截图的像素验收。 [原生桌面专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46211530816)

### M1 与 M2 最低版本复验产物

`53ce3874` 的 macOS 26.7.2 ARM64 专项首轮用时 5 分 28 秒。将实测的 Swift launcher 和正式 Rust helper 归档，解包后再次验签。按固定 artifact ID `15290505711` 读回外层 ZIP，SHA-256 为 `02108b62a47e7ede335e1ef39156b855dd3f35f45c07ee70b00d35d2e035caec`。逐一核对内部 ZIP、两个可执行文件、Info.plist 和实际运行系统，独立读取 Mach-O 确认两个可执行文件均为 ARM64、最低系统版本 13.0 且带代码签名。该归档可供实机复用。macOS 13 运行和以 Developer ID 签名升级后的 Keychain 访问仍需单独验收。 [Darwin 专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46211820433) [签名探针](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46211820433/artifacts/15290505711)

### R5a MyGo 窗口会话与尺寸存储

`f737dcc5` 将唤醒请求、显式隐藏和空闲关闭定时器收口到 Go 运行时。唤醒请求号和待显示状态从同一份原子快照读取，回到 UI 线程时再核对请求。旧 Host 回执、旧隐藏周期的设置回执和已排队的关闭回调不能作用于新窗口状态。窗口尺寸的合并写入和退出时提交由运行时持有，读取启动偏好和持久化尺寸使用应用层的 Host 连接。快捷键、贴边及原有桥接签名继续调用同一套窗口入口。

Windows、Linux Go 测试与 Linux 运行时竞态检查通过。X11 对原生二进制实际验证中键唤醒、提前重开、超时关闭和同一常驻进程重建，以及数据目录迁移失败回滚和迁移后的恢复。Windows 首轮已通过实际快捷键隐藏和唤醒，随后读到 Win+V 模态框切换时失效的 UI Automation 节点。`d71d9f12` 只在此节点失效时重新轮询。后续托管专项用时 3 分 51 秒，Windows 实际执行取消、确认、物理 Win+V 与系统恢复，Linux 的空闲关闭和 X11 截图门槛也通过。 [Windows 首轮日志](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46214003888/job/141193862717) [双平台复验](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46215092063)

### C0 Checkout 运行时

`39798f45` 把六个工作流中的 34 处 Checkout 改为 v5，使用 Node 24。现有授权、提交选择和凭据设置保留。Windows 原生专项日志核对了实际解析到的 Checkout SHA，Node 20 提示中已无 Checkout。当前 Windows 日志继续提示 `actions/setup-node@v4` 和 `pnpm/action-setup@v4` 的旧运行时。四目标独立 CLI 源码候选验收首轮 4 分 22 秒通过，macOS 26 ARM64 的签名 helper 专项首轮 2 分 46 秒通过。 [Checkout v5](https://github.com/actions/checkout#checkout-v5) [四目标 CLI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46215092013) [Darwin 专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46215092070)

### C0 Node 与 pnpm 安装动作

`f61553e0` 将 Node 安装动作和 pnpm 安装动作切到 Node 24 运行时。实际前端构建使用的 Node 主版本沿用配置，pnpm 版本通过根目录的 `packageManager` 统一指定。18 项 Python CI 策略测试通过。开发 CI 首轮 3 分 59 秒通过，Frontend 日志核对了两项动作的实际提交、pnpm 缓存命中和生产 WebView 冒烟。 [setup-node v6](https://github.com/actions/setup-node#breaking-changes-in-v6) [pnpm action v5](https://github.com/pnpm/action-setup/blob/v5/README.md) [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46216259238)

### R5a MyGo 常驻请求与历史桥接

`5a205372` 将请求编号、串行发送、前后台准入与回执匹配移至运行时。旧请求回执不能完成新请求。管道结束时，在关闭前完整收到的回执仍会交付，等待中的其他调用会结束，超时请求只发送一次。Windows 和 Linux 的 Go 测试、Linux 运行时与相关 resident 路径的竞态检查通过。X11 在实际进程中完成数据目录切换、失败回滚和托盘恢复。该提交的双平台托管原生专项首轮用时 4 分 18 秒。 [原生专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46216868326)

`5ddbcb30` 删除已失去入口的静态历史示例。Tauri 和 MyGo Web 的生产构建通过，Tauri 的生产前端冒烟覆盖历史搜索、设置、备份弹窗样式和字符搜索。

`9267700a` 由 `internal/desktop/webbridge` 负责兼容桥的历史返回格式。原生缩略图、编辑器、受保护条目和标签编辑直接消费类型化应用层结果。实际 Rust Service 回归覆盖 Host 实例、隐私代次、扁平字段 `host_instance_id`、到末尾后的空数组和 `next_offset: null`。

`f77a4126` 将二维码对话框和共享图像解码移至 `internal/desktop/native`。对话框管理预览、内容摘要和取消。主窗口负责前台焦点、受保护条目的授权和操作互斥。Windows 与 Linux 的 Go 套件及 Linux 原生包竞态检查通过。使用隔离 Secret Service 接入真实 Rust Service 后，验证了二维码预览解码、过期代次拒绝和 Tesseract 识别回写。原生控制器用例核对复制请求仍绑定展示内容的摘要，并验证关闭后不会接受迟到的正文。

`f2566118` 统一原生窗口、设置重读、预览透明度及常驻进程的设置快照读取。应用层处理 Host 授权和字符串值解码，WebView 的设置绑定仍返回原 JSON。真实 Service 用例逐项对照同一代次的两种结果，并检查代次不符时拒绝读取原生偏好。

首次托管原生检查在两端因翻译生成失败而提前结束。生成器原来只扫描命令目录。`9001fc65` 将独立的原生包纳入扫描，二维码状态改为引用可以静态检查的翻译键。三语文件内容一致，干净检出的生成检查、两平台 Go 测试和工作区的 i18n 检查均通过。Linux 对原生、应用及运行时包的竞态检查通过，同一检出的 X11 二进制通过原位重置、历史保留、数据目录迁移和失败恢复。修复提交的 Windows/Linux 原生专项首轮 5 分 45 秒通过。 [首次检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46220977232) [修复提交的原生专项](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46221565810)

### C5 四目标打包与同批运行复验

`5a205372` 的只读预演首轮用时 11 分 49 秒。四个桌面目标与四个 CLI producer 全部通过。按 artifact ID `15291984835` 读回报告，ZIP 的 SHA-256 为 `86782597b85b889d37eccfb8e04e7408dd99bfe7d090fafea2fcbbee86a25740`。逐项核对 40 项产物、12 份签名和 54 个包内程序。两份 ZIP 都属于独立 CLI，Windows 无桌面便携 ZIP，全平台无 Flatpak。 [四目标打包预演](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46216867668)

随后按原 run、attempt 与 artifact ID 运行同批安装包，首轮用时 2 分 33 秒。Windows x64 的两种安装器完成安装、从已发布 RC5 升级、重装和卸载。Linux x64 的 8 份及 ARM64 的 6 份包通过实际运行，分别完成 6 组和 4 组包管理器事务。按 ID `15293710051`、`15293336773`、`15293405954` 及 `15292979455` 逐份读回，安装程序、包内三组件摘要与生产报告一致。Windows ARM64 已通过静态包核对。生产 tag 的 40+1 封存、发布恢复及更新通道切换仍需真实链路验证。 [同批安装与升级验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46219432730)

### R5a MyGo 条目编辑和授权写入

`9abf3dd1` 将条目编辑器的草稿、确认控件和取消移入原生包。应用层持有原始 Host、隐私代次、条目身份和原文摘要。另一次编辑成功后，旧草稿会得到冲突回执。失焦时，主窗口关闭受保护的编辑器，控制器清除草稿和确认状态。手动添加保留原有分块写入，并拒绝与打开时 Host 不一致的请求。

Windows 和 Linux 的 Go 测试及 Linux 原生与应用包的竞态检查通过。真实 Rust Service 在隔离配置中核对了错误条目时间戳、并发编辑冲突、旧隐私代次、隐私会话的写入确认和错误 Host。X11 从历史卡片右键菜单打开编辑器，实际保存到原条目，验证取消后的草稿未写入，并成功重新打开保存。 [候选源码准入](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46224571103)

### C0 开发检查覆盖 MyGo 嵌入译文

日常 Frontend 的 `i18n:check` 使用已扫描的 MyGo 翻译键校验签入的嵌入文件。一次隔离的负例只改动了生成文件中的译文，开发检查返回失效，且保留现场文件。重新生成后检查通过。原生构建继续使用同一生成器独立校验。18 项 CI 策略测试通过。


### R5a MyGo 备份对话框

`9dfad7ef` 将备份的格式、密码、预览、取消及覆盖确认移入原生控制器。窗口继续传递焦点、会话及隐私代次，已关闭或失焦的预览会清除，迟到的读取结果无法重新显示内容。

`d405de5a` 修复合并导入覆盖同 ID 本地条目的问题。合并跳过已占用 ID，保留新条目的原始 ID。重复导入会跳过已存在的条目，原有内容、OCR 和全文索引保留。MyGo Native 与两种 WebView 共用 Host 返回的导入及跳过数量。只遇到冲突的合并不会广播历史重置，显式覆盖导入仍按原有事务清理历史。

Rust Core 套件完成通过，Windows 和 Linux 的 Go 套件及 Linux 原生竞态检查通过。生产前端双构建和 Tauri WebView 冒烟通过。真实 Rust Service 验证冲突计数、再次导出保留原文，X11 实测了加密备份的密码确认、按内容识别非标准后缀、失焦清除预览、单次导入一条新记录并跳过一条冲突记录。 此提交的开发 CI 首轮用时 4 分 30 秒，Frontend、MyGo 安装器检查、双平台 Go 和 Rust 开发检查全部通过。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46230861979)

### C5 条目编辑源码凭据

`9abf3dd1` 的源码准入首轮耗时 14 分 21 秒。通过固定 artifact ID `15295762791` 读回，ZIP 的 SHA-256 为 `c3f9b1697f76c2ad7ce7c6a59d36dbe1945d43fd5e38b1cce116f5fd329e794b`。核对了同一源码及 attempt、Windows/Linux x64 和全部 44 项必需结果。两平台的真实 Service 日志均确认了条目冲突、隐私代次和写入确认。 [源码准入](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46224571103)


### v0.3.0-alpha.1 后端与发布验收

表情收藏的文件选择、拖入、预览、列表和移除由共享 Host 校验。自定义背景由同一 Host 实现核对当前选择、路径与隐私代次，Embedded 直接返回选中的图片，Service 保持有界快照。Windows 与 Linux 通过真实图片和过期代次回归。Windows 托管预检识别出短路径和长路径对同一收藏返回不同标识，最终提交统一使用已校验的规范路径。设置目录增加采集文件、历史容量、方向键与字体元数据，保留历史默认值与现有字符串协议。

最终签名包使用源码 `c095a631`。开发 CI 首轮 5 分 28 秒通过。正式 tag 的 44 项源码检查、四目标构建与双平台最终包运行均在原 attempt 通过。Windows 的两个产品验收使用 Unicode profile，MyGo 额外验证锁定 Service 时拒绝覆盖和卸载，并从中断安装的残留恢复。Linux x64 与 ARM64 分别完成 6 组与 4 组包管理器事务。 [开发 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46238026555) [正式 tag 首轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46238023327)

首轮 18 分 30 秒时结束，封存和公开两个任务被跳过，未在 20 分钟内上线。后续 CI 将封存依赖改为显式条件并保留实际源码及产物校验。真实恢复流程用 1 分 47 秒结束，在不重建或替换任何产品资产的情况下封存原草稿并同步 Preview。从原首轮触发到 Preview 读回共 32 分 28 秒。原始 release ID 为 `462147504`，冻结附件 ID `807582743`，SHA-256 为 `5422a51f777af951b365c0ce1456881a0fd88c8d40c1b9439e2aa86fe4df4151`。已核对 40 个下载文件的 ID、大小和摘要及 Preview 的 8 个签名条目。Stable 仍为 v0.2.0。 [发布](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.0-alpha.1) [真实恢复](https://github.com/qiyuanhuakai/dezirclip/actions/runs/46240323073)

### R8 已发布源码复算

用同一分类规则从 Git blob 复算规范基线 `1f1641a0` 与发布源码 `c095a631`，范围为 Rust、Go、Python、Swift、TS/TSX、JS/MJS 与 JSON。目录与生成标记用于区分测试、配置、镜像及历史证据，Rust 测试属性通过语法树提取。这次分类规则应用于两边，历史中间报告的细分类沿用其当时口径。

| 类别 | 基线 | 发布源码 | 差额 |
|---|---:|---:|---:|
| 产品代码 | 109,849 | 117,345 | +7,496 |
| 工具 | 12,858 | 16,441 | +3,583 |
| 独立测试与夹具 | 38,235 | 43,516 | +5,281 |
| Rust 内联测试 | 30,863 | 32,462 | +1,599 |
| 生成内容与镜像 | 40,421 | 22,041 | −18,380 |
| 作者数据与配置 | 7,469 | 7,448 | −21 |
| 历史证据 | 6,304 | 6,304 | 0 |
| 合计 | 245,999 | 245,557 | −442 |

比对原始 blob 识别出 8 个原样移动文件，共 1,780 行。Core legacy bridge 为实际退役。旧 Python 集成仍由 standalone CLI 归档提供，历史 CI workflow 仍有兼容检查消费者。macOS 实机阶段留待 SwiftUI 工作。正常 tag 使用修复后的新封存条件、最终候选冷暖缓存对照及完整性能矩阵仍缺同口径实证。
