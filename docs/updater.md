# 签名更新与发布通道

## 统一版本管理

发布前在仓库根目录运行 `pnpm run release:set-version v0.2.0-alpha.6`（替换为本次版本）。继续使用既有脚本统一更新 `package.json`、Tauri 配置、Cargo workspace 版本及 `Cargo.lock` 中全部本地成员；不逐个编辑版本，也不重写第三方依赖的锁定版本。脚本先读取全部目标并校验所需版本字段及成员清单，再写入改动；JSON 损坏、版本字段不完整或缺少成员时，在写入前失败。同一版本重复执行不会改动原文件格式。它检查版本管理所需的 TOML 结构，完整 Cargo 配置仍由 Cargo 检查。

`pnpm run release:set-version --check` 只读核对所有目标是否与 `package.json` 一致；`pnpm run release:set-version --check v0.2.0-alpha.6` 进一步核对指定版本或标签。普通 CI 执行前者，正式发布创建草稿前执行后者，版本漏改或 tag 不匹配时直接失败。独立 CLI 等只有 Node 的构建环境直接调用同一个 `scripts/set-release-version.mjs`。

身份采集、Windows 升级、AppImage 候选和 helper 均从同一份受版本控制的 `package.json` 获取候选版本。旧版升级基线的包哈希、源码和 schema 是独立的历史身份约束，不随版本脚本重写；增加新基线仍须绑定真实已发布制品。

MyGo macOS 在设置中自动检查或手动检查更新，用户确认后安装。Stable 和 Preview 复用 Windows / Linux 的 GitHub 索引与更新公钥。若索引没有 Darwin 条目，视为这个版本未提供 macOS 更新，缺一个架构则拒绝。遇到仅发布 Windows 与 Linux 的预览版，Mac 用户可以继续使用已装版本，等下一个提供双 DMG 的版本。下载目标限当前架构的 `DezirClip-MyGo_<version>_<arch>.dmg`，校验签名、受信任版本和文件名后才只读挂载。安装前会核对应用标识、版本、代码签名和主程序与 helper 的架构。

应用从有写入权限的 `/Applications` 或 `~/Applications` 运行时可以更新。旧 Host 释放配置锁后，在同一文件系统原子交换应用目录。新窗口确认显示后清理旧版，启动提前失败则恢复原版。启动超时仍保留旧包，避免与可能已运行的新进程争用历史库。临时签名的 helper 变更时，钥匙串可能要求用户重新授权。未授权时保留原历史库，后台读取继续禁止弹出钥匙串界面。

macOS 根据[代码签名身份](https://developer.apple.com/documentation/technotes/tn3127-inside-code-signing-requirements)判断两个版本能否沿用权限。临时签名与单次构建绑定。已安装版本使用稳定签名后，候选应用与 helper 还须分别满足各自旧版的指定要求，才能交换目录。首次从临时签名切换到 Developer ID 时仍可能需要重新授权。

更新后首次显示主窗口时，MyGo 从实际执行粘贴的 Host 查询发送按键与辅助功能两项能力。任一检查缺失时，历史页提供「检查权限」入口。检查通过也无法保证目标应用会接受按键，发送结果不确定时不会自动重试。若系统仍勾选旧版，在「剪贴板设置」中选择「重新授权…」。仅在用户确认后，应用才会用 [tccutil](https://developer.apple.com/documentation/xcode/resetting-access-to-protected-resources-in-macos) 按应用标识重置 `PostEvent` 和 `Accessibility`，随后由用户在系统设置中授权并重新启动。若重置未完成，移除辅助功能列表中的旧条目，重新添加安装在「应用程序」中的副本。此操作不重置其他应用、屏幕录制或钥匙串权限。

Tauri 桌面更新使用官方 Tauri 2 Updater。v0.2 的首批原位更新制品仅包含 Windows NSIS 和 Linux AppImage，支持 x86_64 与 aarch64。`dzc-core`、独立 CLI、MCP 和捕获服务不因此联网，也不增加后台进程。P1-A 提供后端与发布门槛，P1-C 在“设置 → 关于 → 软件更新”接入自动检查偏好、通道、手动检查及确认安装界面。

四个平台同时提供 Tauri 与 MyGo Native。两个桌面共用 Stable 和 Preview 索引以及签名公钥，并使用各自的制品映射。Tauri 使用 `platforms`，MyGo Native 使用 `mygo_platforms`。MyGo 在本机用 Rust CLI 比较版本和筛选架构，安装前由 Go 核对完整制品、版本和文件名的签名。只有用户确认后才安装并重启。已经安装的旧版 MyGo 可先从发布页手动覆盖安装一次。

## 组件构建身份与 Host 生命周期

`dzc build-info --json` 与桌面 `get_build_info` 返回版本化的构建元数据：当前组件角色、组件版本、`build_id`、源码修订、来源状态、目标架构、协议版本和权威数据库 schema 版本。`dzc --version` 仍保持原来的 `dzc <version>` 输出；原有 JSON 命令不增加字段。构建信息命令不打开历史数据库或启动监听器。`linked_components` 只描述实际链接的 Core/Platform/Protocol Rust 组件，不宣称独立 CLI 归档安装了 Desktop、service 或 Surface。

已知源码的 ID 为 `<version>@<40位revision>`，因此同一 Git 修订生成的 alpha.0 与 alpha.1 调试安装 fixture 也有不同 ID。各架构属于同一发布构建集，但架构本身仍单独报告。`source_state=verified_checkout` 表示已确认修订且已跟踪源码干净；修改中的源码为 `modified_checkout`，ID 仅用于辨认，不能据此确认兼容。无法确认 Git 来源的本地归档为 `unknown`，修订和 ID 均为 null。`same_verified_build_set` 只确认双方已验证的相同版本/修订、协议与 schema；它不是未来 IPC 所需的身份认证、角色和能力握手。

生产 Actions 对 两种 Desktop、sidecar 和独立 CLI 使用同一个显式 `DZC_BUILD_REVISION=github.sha`；构建脚本验证完整格式、实际 checkout HEAD 与 Actions SHA 一致。脚本观察当前 HEAD、index、packed refs、当前分支引用与已跟踪输入变化，不扫描 `.harness` 或签名目录。AlmaLinux CLI 容器保留只读 `/source` 原 checkout，并逐个核对复制后的实际 Rust/Cargo 构建输入和编译嵌入资源；无关 QA 脚本无需进入容器。来源不符会阻止构建。

原生可执行 sidecar 的准备 proof 记录真实 `build-info` 查询结果；交叉编译 ARM64 只记录声明的构建集和 `cross_target_not_executed`，不声称运行验证。Windows 原生安装验收继续要求 GUI/CLI 完整哈希和 NSIS 单标记证明，并额外通过实际 GUI 查询及安装后 CLI 查询确认同版本、同 build_id、同协议和 schema。尚未运行的新包须等待隔离 CI 验收，不能把这些接口的编译结果当作安装通过。

安装流程在官方下载验签成功、再次确认安装支持之后，通过 Desktop 的 `UpdateHost` 正常通知并确认由 Host 拥有的辅助客户端退出，然后才进入官方安装器。`prepare_install` 失败返回 `update_participants_not_ready`，不运行安装器；准备失败或安装失败均通知幂等的 `install_aborted`，供 Host 恢复其期望运行的客户端。成功安装由更新后的主程序按需要恢复，当前没有新增服务、持久重启队列或外部 CLI 强停逻辑。没有辅助参与者时使用低成本默认 Host。

本阶段只有实际接线的 Host 边界与顺序/拒绝测试，没有 Surface 二进制或 IPC。未来 Host 必须实现有界正常退出确认、持有句柄检查和按需重启；不得按进程名搜索或强制 kill。正常错误路径会通知恢复，Host/安装器 panic 或进程直接退出不保证回调运行；Host 实现应避免 panic，后续真实辅助进程验收仍是独立门槛。

## 设置界面与自动检查

新增 `app.update_auto_check`（字符串布尔值，默认 `"false"`）和 `app.update_channel`（`"stable"` / `"preview"`），保留全部既有设置键。未设置通道时根据实际安装版本选择：预发布使用 Preview，正式版或版本未知使用 Stable。用户明确保存的通道优先，不因升级覆盖。偏好经后端确认保存后才更新控件；保存失败显示本地化错误并保持原值。

自动检查须由用户主动启用。Tauri 主进程和 MyGo Native 托盘进程在启动或更改更新设置后等待 15 秒，之后每小时判断一次是否到期。主窗口隐藏或重建时仍可检查。每个通道每 24 小时最多自动尝试一次。Tauri 将尝试时间保存在设置数据库，MyGo 将时间记录在当前数据库目录的通道标记文件。失败请求也计入间隔，重启应用后仍沿用。无法保存尝试时间时跳过自动联网，用户仍可手动检查。

手动检查忽略自动间隔，并使本通道的下一次自动检查顺延 24 小时。Tauri 在主进程内串行检查和安装，WebView 重建后读取最近一次同通道结果。MyGo 原生主窗口重建时从托盘进程恢复同通道正在进行的检查，以及本版本在 24 小时内的检查结果或失败原因。MyGo 的手动检查可接续同通道正在进行的检查。检查结果和候选制品信息只保留在进程内存中，应用在安装前下载制品并验签。

设置页显示当前/可用版本、检查状态、未发布索引、纯文本版本说明、下载进度和已验签状态。版本说明不执行 HTML 或 Markdown。点击“安装更新…”先显示版本和退出/重启确认，只有再点“下载、安装并重启”才调用安装命令；取消、查看说明或启用自动检查均不下载制品、不安装。失败信息使用本地化的有限错误类别，不向界面直接回显服务器响应。

MyGo 的托盘常驻进程负责已确认的下载、验签与安装交接。关闭设置、主窗口或置顶预览后，常驻进程继续检查或下载。重新打开主窗口会恢复进度或显示失败原因。完全退出应用会取消仍在进行的下载。

Linux AppImage 下载验签后先运行候选包的构建信息命令，确认当前环境能执行正确版本的 MyGo 桌面程序，再关闭旧进程。支持窗口确认的候选包会在新版主窗口显示后清理旧包备份。新版在窗口显示前退出时恢复旧包。进程仍未确认时保留新包和旧包备份，备份路径会写入安装错误日志。较早的候选包继续沿用启动时的检查。

不支持原位更新时隐藏安装按钮并说明只读 AppImage、包管理、便携版或未打包形式的处理方式。“打开此版本发布页”定位已发现版本，由用户按原安装方式选择对应包；不会向 deb/rpm/Flatpak 用户下载并覆盖 AppImage。安装失败后丢弃旧 ID，需重新检查。进度只通知设置模块订阅者，不推动整个 App 随每个下载分块重绘；普通下载进度通知限为约每 100ms 一次，状态变化即时通知。更新客户端单独分块，启动初始化无需加载全部设置 UI。

## 安装支持范围

| 运行形式 | 应用内行为 |
| --- | --- |
| Windows NSIS | 官方 Updater 下载、验签后运行 passive 安装器；程序退出，安装器允许重启 |
| 可写 AppImage | 确认包文件及同目录可写后替换，并重启 |
| 只读 AppImage | 只检查版本，提示移到可写位置或打开发布页下载 |
| deb / rpm / Arch Linux pacman / Flatpak | 只检查版本，使用相应包管理方式或下载匹配软件包 |
| Portable / 未打包程序 | 只检查版本，提示手动替换或安装受支持的包 |

不使用 AppImage 覆盖 deb/rpm/Flatpak，不修改独立 CLI 的 PATH。GUI 与随包 `dzc` 由同一次版本构建和安装共同替换。旧版没有 Updater，需要先手动覆盖安装一次；升级安全还依赖 P1-B 的 NSIS 修正。旧卸载器的历史行为及迁移限制见该 PR 的安装文档。

可写检查只是安装前检查，文件权限、空间或挂载状态仍可能在下载后改变；安装失败会返回明确错误。实际 Windows 安装、AppImage 替换、数据保留和错误签名安装拒绝仍需要打包后的端到端验收，编译通过不能代替这些验收。

Windows NSIS 禁止跳过无法写入的包文件。静默安装遇到写入失败时必须中止并返回非零状态，不能保留旧 GUI、继续替换其他组件后报告成功。这不是安装回滚：中止前已经替换的文件可能保留新版本，修复权限或占用问题后仍需完成安装；发行验收继续核对 GUI、CLI 和 Service 的完整文件身份。

现有 Windows 原生门禁增加受限写入场景：先验证安装文件，再只对一次性环境中自有 GUI 文件拒绝当前用户的数据写入，要求静默更新以 NSIS 普通中止码 1 或 2 失败、四个程序文件及受管设置不变，并在所有退出路径恢复原文件 ACL。崩溃、未知状态和超时不能作为预期失败通过。该场景与正常升级分别运行，不通过重试覆盖失败记录。

ACL 恢复验收保留原始 SDDL，要求 DACL 二进制（含 ACE 顺序和权限）、owner 和 group SID 完全相同。Windows 可能在写回时补充 AutoInherited 标记，因此只允许该位从 0 变为 1；移除该位或改变任何其他控制位均失败。

## 两个固定索引

- Stable：`https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/stable.json`
- Preview：`https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/preview.json`

Stable 只读取 stable.json，排除全部预发布。Preview 分别读取两个索引，选取 SemVer precedence 较新的版本，因此也可以收到比预览版新的正式版。相同版本、仅 build metadata 不同及较旧版本均不安装。由 Preview 改为 Stable 不会降级。

每次正式发布只推进 stable.json；每次预发布只推进 preview.json。首次发布时，另一索引可以尚未存在：HTTP 404 作为 `unpublishedChannels` 返回；两者均不存在时返回 `update_channel_not_published`。离线、非 404 HTTP 错误、无效 JSON、错误平台/签名元数据会返回失败，不显示成“已经是最新版本”。

前端无法指定 endpoint、公钥或制品 URL。索引下载有 15 秒超时和 256 KiB 上限，制品下载有 10 分钟超时。制品原始 URL 必须指向本仓库 `releases/download/v<version>/` 下与当前 OS/架构精确匹配的文件，且使用 HTTPS。GitHub 资产重定向仅允许 HTTPS 的 github.com、release-assets.githubusercontent.com、objects.githubusercontent.com 和 github-releases.githubusercontent.com。GitHub 更改资产域名后须更新并审查此名单。

## 后端接口

以下 Tauri 命令通过 Rust 封装官方插件，不开放插件的通用前端检查/下载权限。

| 命令 | 参数 | 返回/行为 |
| --- | --- | --- |
| `get_update_support` | 无 | `installation`, `canInstall`, `reason`, `releasesUrl` |
| `get_completed_update_check` | `channel` | 最近一次同通道检查的结果和时间，供 WebView 重建时恢复 |
| `check_for_update` | `channel: "stable" / "preview"` | `currentVersion`, `channel`, `support`, `available`, `unpublishedChannels` |
| `install_update` | `updateId`, `onProgress: Channel` | 下载、官方验签、安装、重启；必须显式调用 |

`available` 为 `null` 或 `{ id, version, notes, releaseUrl }`。安装只接受最近一次成功检查产生的 opaque ID；重新检查立即使旧 ID 失效。检查或安装期间的并发请求返回 `update_busy`。更新描述是外部文本，UI 按纯文本渲染。

进度事件依次为 `{ event: "downloading", downloaded, total }`、`{ event: "verified" }`、`{ event: "installing" }`。下载完成不等于验签通过；只有官方 `download` 验签成功后发出 verified，官方 `install` 再次验证包。Windows 安装成功启动后官方插件直接退出当前进程，命令通常不会再向前端返回。Linux 安装成功后主动重启应用。

`reason` 支持 `nsis_in_place`、`appimage_in_place`、`appimage_not_writable`、`use_package_manager`、`replace_portable_manually`、`install_supported_bundle`。错误代码包括 `update_signing_not_configured`、`update_channel_not_published`、`update_check_failed`、`update_server_failed`、`update_invalid_manifest`、`update_invalid_stable_manifest`、`update_untrusted_download`、`update_invalid_signature`、`update_signature_version_mismatch`、`update_download_or_signature_failed`、`update_install_failed`、`update_installation_unsupported`、`update_check_required`、`update_busy`。不会返回剪贴板内容或签名私钥。

## 签名与发布门槛

公钥内置 `src-tauri/tauri.conf.json`。私钥及其口令仅通过受保护的 `TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD` Actions Secrets 供打包任务使用，不写入仓库或更新索引。缺少私钥、公钥无效或签名配置不完整时发布预检失败。丢失签名密钥后不能向现有安装推送新签名更新，须由维护者独立备份密钥。

使用 CLI 2.12.3 生成带 authenticated `version:` trusted comment 的官方签名，Updater 2.14 设置 `requireSignedVersion: true`。签名覆盖制品及版本；普通 SHA-256 文件只能用于传输校验，不能替代签名。没有版本的旧签名、元数据伪造版本配旧包、制品正文或签名被篡改时均拒绝安装。

常规发布由 tag 触发，按以下步骤运行。

1. 核对同步版本及签名配置，创建 GitHub 草稿。
2. 四个平台与草稿准备同时启动。每个平台单独编译 Tauri 主程序，再在打包时生成同一组 Rust 辅助程序供 Tauri 和 MyGo 使用。上传前核对草稿及 tag 源码。桌面发布使用 ThinLTO，Windows NSIS 使用 zlib，Linux 并行打包 Tauri RPM 与 MyGo。独立 CLI 并行执行四个平台的兼容构建和实际制品验证。
3. 同一平台任务直接检查制品架构、构建身份和 MyGo 安装包。Linux 启动提取后的 deb 与 AppImage 检查入口。Linux x86_64 复用两种 deb 的程序与资源，用 Arch Linux 的 `makepkg` 生成 pacman 安装包和包含 `PKGBUILD`、`.SRCINFO` 的 AUR 配方归档。Windows x64 在验收会话安装 MyGo，启动静默更新，验证安装器等待旧进程退出后替换文件、重新打开原来的历史，再卸载。普通 CI 在安装脚本或验收输入变动时测试历史 MyGo 安装包。也可以手动运行 CI 的全量验收。
4. 封存候选时记录 48 项产品资产的摘要（含两份 MyGo macOS DMG 及签名）、原始构建与验收凭据、release ID 和通道索引摘要。发布器核对封存任务、附件和原 tag 的 run/attempt，重新下载更新包与配套签名，校验 SHA-256、签名、版本和文件名。通过后公开草稿，并写入包含两种桌面的单份通道索引。
5. 预发布推进 `preview.json`，正式版推进 `stable.json`。先上传版本索引并回读，再激活。等版本必须内容一致，较新通道继续生效。deb 和 rpm 通过原安装方式更新。

首次成功的 tag 发布会在 Actions 摘要记录从工作流开始到通道发布的时长。目标为 15–20 分钟，重跑的耗时不纳入这项指标。

封存前可在原 Release 运行中选择 `Re-run failed jobs`，沿用其他平台已验证的文件。若仅 macOS 失败，预览版可手动改为发布 44 项 Windows、Linux 和 CLI 资产，更新索引同时省略两种 Mac 架构。正式版始终要求双 DMG。详见[部分重跑及预览版处理](ci.md#只补跑失败的平台)。

双桌面版若在封存或公开阶段中断，从 `master` 手动运行 Release。草稿选择 `resume-dual-draft`，已公开版选择 `sync-dual-channel`。填写原版 tag、run ID 和 attempt。原封存任务已成功时，按原 artifact ID 读取封存凭据。如果原封存任务在上传附件后被取消或失败，独立任务用原验收报告复核附件的 ID、摘要、字节及上传时间。复核任务成功且发布器再次确认凭据后，才允许公开或同步通道。缺失附件、超出原封存时段、产品变动或原验收失败均会停止恢复。旧版可沿用 `resume-verified-draft` 和 `sync-published-channel`，这两个入口仍依赖其原始 Windows 升级汇总。

旧 `node scripts/updater-release.mjs promote v<version> ACCEPTANCE.json` 仍要求四份真实 `public_assets`、`appimage_updates`、`windows_upgrade`、`performance` 报告及验收清单。其版本、来源提交、release ID 和八项签名资产必须匹配。每个 `gates` 仍使用 `{ "file": "报告名.json", "sha256": "报告原始字节的64位小写哈希" }`，不接受只有哈希字符串的声明；此兼容入口不自动生成验收结论。

验收清单及每份报告必须是非空、最多 8 MiB 的普通 JSON 文件，禁止符号链接。报告只允许使用与清单同目录的 ASCII 文件名（字母或数字开头，其余为字母、数字、点、下划线或连字符，以 `.json` 结尾）；不接受目录、绝对路径、盘符、反斜线或文件流名称。哈希和 JSON 校验读取同一份有界字节，缺文件、篡改、失败、未完成或身份不匹配时均不写通道。

报告由可信维护者依据实际验收输出整理，脚本校验文件及发布身份的一致性，不代替原生测试或证明报告制作过程。维护者须保留原始子报告与哈希，将已运行的具体检查列入 `checks`，不得把计划、旧源码的功能检查或未采样的性能检查填写为通过。现有原生报告的 `result` 等字段需按实际结果汇总为此发布格式，不能仅添加一个成功标记。完整格式和四项门槛见 [alpha.2 发布验收](specs/v0.2-alpha2-release.md)。

整个 release 工作流共用串行锁，配置 `queue: max` 保留排队任务且禁止取消正在运行的发布，避免补同步挤掉排队发行，或 Stable/Preview 互相覆盖。版本比较仍拒绝旧版本回退。签名缺失、缺包、验签失败及构建失败均保持 draft，不推进通道。已公开且有完整已验签制品的旧版本允许保留发布，但不覆盖较新通道。队列配置遵循 [GitHub Actions 并发规则](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency)。

旧 Flatpak 留在对应历史发布页。常规发布提供两种桌面的 NSIS、AppImage、deb 和 rpm。

GitHub Release 资产重命名不提供事务：替换活动索引时可能短暂出现 404。脚本先保留旧资产，重命名失败会检查操作是否其实成功，并尝试恢复旧名称；断网或 GitHub 故障可能需要维护者恢复活动资产名。这影响索引可用性，不绕过客户端签名/版本检查。首次通道 release 也先建 draft，索引上传核验后才公开。遗留 draft channel release 会中止自动操作，维护者应检查后恢复，不自动猜测未完成状态。

固定 alpha.2 仍使用 `publish-only` 和原始发布身份，历史恢复保留其验收规则。

## 验证命令与边界

```powershell
node --test scripts/tests/updater-release.node.mjs
cargo test --locked -p dzc-host --lib update::
cargo test --locked -p dezirclip --no-default-features --lib domain::update_host
cargo check --manifest-path src-tauri/Cargo.toml --bin dezirclip --locked
```

签名回归使用 Tauri 官方公开测试向量，覆盖正文篡改、trusted comment 篡改、版本重放及缺版本。纯逻辑回归覆盖 SemVer 数字预发布序号、正式版提升、build metadata、禁止回退、缺制品及文件名绑定。没有新增前端测试框架或 Cargo dev-dependencies。

依赖升级使 Tauri 使用 Windows 0.62 / WebView2 0.39，直接依赖同步对齐；前端 `@tauri-apps/api` 同步到 2.12，与 Rust 的同一 major/minor 匹配。Windows OCR 的阻塞等待改用 windows-future 0.3 的 `join()`。既有 Win32、内存管理和 OCR 行为仍需要正式包回归。

参考：[Tauri Updater](https://v2.tauri.app/plugin/updater/)、[Updater 2.14 API](https://docs.rs/tauri-plugin-updater/2.14.0/tauri_plugin_updater/)、[Tauri CLI 2.12.3](https://github.com/tauri-apps/tauri/releases/tag/tauri-cli-v2.12.3)、[Minisign 格式](https://jedisct1.github.io/minisign/)、[windows-future 0.3.2](https://docs.rs/windows-future/0.3.2/windows_future/struct.IAsyncOperation.html)。

发布流程部分重试时，GitHub 会保留已成功的升级汇总任务，但其产物名称仍使用最初轮次。发布及恢复入口根据指定运行最新轮次中的成功汇总任务，选择该任务执行时间内生成的唯一产物 ID，并核对原运行、提交和标签；不按当前轮次猜测文件名。缺失、过期、重复或新汇总任务未生成产物时拒绝回退。原升级报告的版本、安装包身份、摘要和签名仍由发布命令重新核验，产物选择记录与通道回执共同留存。
