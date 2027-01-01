# 0.5 迁移与验收记录

[原始过渡版规格](specs/spec-v0.5.md)按立项时的内容存档。已执行的检查、实际交付范围及未验证项以各次候选和正式发行记录为准。

按实施时间保留开发机、托管运行器与公开包的不同证据。基线表中的路径对应 [0.4.4 源码树](https://github.com/qiyuanhuakai/dezirclip/tree/v0.4.4)。复跑现行检查请用 [Go 工具和平台环境说明](ci.md)，交互与内存数据见[合成样本](evidence/v0.5/README.md)。

## M0 基线

[v0.4.4 源码](https://github.com/qiyuanhuakai/dezirclip/tree/8f73703a6de21cdb4dae2457a0b2f0e796660eac) · [发行运行 52519931503，第一轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52519931503) · [历史平台记录](verification-v0.4.md)

按 Git 跟踪文件统计，基线有 106 个 Python 文件、48 个 Node 模块和 3 个语言源。下表按能力合并验收条件，文件表保留静态引用线索。测试自动发现、动态拼接路径和手工入口由分组用例、运行时检查与历史复核补充。

- 合成输入固定使用该标签的 `protocol/fixtures/messages.json`、`scripts/tests/fixtures/`、`crates/dzc-service/tests/fixtures/manual-ocr.json` 与 `scripts/sqlite_history_fixture.py`。数据恢复和升级只使用隔离资料。
- 原更新公钥见 `packaging/desktop.json`。签名步骤引用 `TAURI_SIGNING_PRIVATE_KEY` 与 `TAURI_SIGNING_PRIVATE_KEY_PASSWORD`，Apple 身份另见 `macos-mygo.yml`。这里只记录标识，演练使用一次性密钥。
- GNOME 扩展由 GJS 运行并保留。`190b01f8` 退役旧更新夹具、开发入口、`package.json`、pnpm 锁和工作区文件。过往客户端的读回和拒绝用例见下文。没有在新客户端重新发行旧桌面。

## 工作分组

| 项目 | 目标入口 | 输入、输出及验收 |
| --- | --- | --- |
| 证据 | 0.4.4 标签只读复核 | 两套旧 Linux 计数与进程证据已冻结，不再代表 Native 安装验收。原始样本与篡改对照在原标签保留。 |
| 语言 | generate i18n | 三语字典、Go 引用、动态键和设置、主题标签 → 嵌入消息。逐字比对，拒绝缺键、重复、空译文与占位符错配。 |
| 主题 | generate themes | 主题目录和锁定模块 → Rust、Go、V3 与 Iris。比对八套包，拒绝许可、ID、材质或清单漂移。 |
| 字符 | generate emoji | 字符目录及预览源 → 嵌入文件。逐字节核对，拒绝缺图、额外文件和损坏资源。重新绘制字形需另验字体。 |
| 协议 | generate protocol | Schema、设置、共享样本 → Rust、Go 和 Swift。比较空值、边界、错误码与超限帧。 |
| 版本 | version check / set | 根清单 → 本地成员、桌面配置及包版本。检查预发布升级和回滚，拒绝降级与同优先级。 |
| 集成 | dzc pick / tui / mcp 与 test integration | 隔离 Service、PTY 及 Shell → 命令输出、退出码和剪贴板。保留 Rofi 回调与 dmenu，拒绝错误 ID、取消和控制字符注入。 |
| 桌面构建 | build / theme preview | 固定工具链、源码及补丁 → 桌面、图标、预览或身份。测试离线构建，拒绝异源补丁与身份错配。 |
| 独立包 | package / verify package | 独立 CLI、平台运行库与集成 → 归档和摘要。实测离线运行，拒绝错架构、越界路径和旧 Python 入口。 |
| 自动化 | test unit / test desktop | 路径、平台与作业状态 → 选测计划及执行证据。修改路径应触发对应检查，缺步骤与伪成功应失败。 |
| 旧桌面 | test desktop / verify package | 原生客户端接替仍有效的安装、权限与异常退出用例。冻结旧 WebView 专属用例，保留历史复核。 |
| 安装 | package / verify package | 原生程序和资源 → NSIS、RPM、DEB、AppImage 或 DMG。安装、启动、更新及卸载保留资料，拒绝损坏和错平台。 |
| 发布 | release verify / rehearse | 候选、签名、轮次及读回证据 → 封存与更新清单。验签与断点恢复，拒绝串包、错签、旧轮次覆盖新失败。 |
| Linux | test desktop | X11、Wayland、GNOME 独立会话 → 窗口、焦点、输入与剪贴板断言。模拟权限拒绝、所有权丢失与超时清理。 |
| Windows | test desktop | 隔离测试窗和安装实例 → 交互、拖动、粘贴与崩溃记录。验收焦点切换，拒绝重复操作与残留进程。 |
| 跨进程 | test integration | 合成资料及隔离服务 → 请求响应、会话、取消与资源释放。拒绝过期代次、错误所有权和截断输入。 |

## 基线文件与引用线索

| 文件 | 项目 | 消费者或复核入口 |
| --- | --- | --- |
| `design/locales/en.ts` | 语言 | `generate-mygo-main-messages.mjs` |
| `design/locales/tw.ts` | 语言 | `generate-mygo-main-messages.mjs` |
| `design/locales/zh.ts` | 语言 | `generate-mygo-main-messages.mjs` |
| `docs/evidence/phase6-linux-count-v1/verify-linux-count-v1.py` | 证据 | 历史证据 |
| `docs/evidence/phase6-linux-process-only-v2/verify-linux-process-only-v2.py` | 证据 | 历史证据 |
| `integrations/dzc-integrations.py` | 集成 | `integrations/tests/test_cli_e2e.py`、`integrations/tests/test_rofi_callback.py`、`package-dzc.py`、`test_dzc_package.py`、`verify-dzc-package.py` |
| `integrations/dzc_integrations/__init__.py` | 集成 | 集成模块入口 |
| `integrations/dzc_integrations/__main__.py` | 集成 | `package-dzc.py`、`test_dzc_package.py` |
| `integrations/dzc_integrations/client.py` | 集成 | `test_dzc_package.py` |
| `integrations/dzc_integrations/mcp.py` | 集成 | 集成模块入口 |
| `integrations/dzc_integrations/picker.py` | 集成 | 集成模块入口 |
| `integrations/dzc_integrations/tui.py` | 集成 | 集成模块入口 |
| `integrations/tests/test_adapters.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_cli_e2e.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_native_bash_pty.py` | 集成 | `verify-dzc-linux-runtime.py` |
| `integrations/tests/test_native_mcp.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_native_pick_shell.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_native_tui.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_nushell.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_osc52_adapter.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_rofi_callback.py` | 集成 | unittest 发现或 CI 分组 |
| `integrations/tests/test_search_kind.py` | 集成 | unittest 发现或 CI 分组 |
| `packaging/nsis/build-artwork.py` | 桌面构建 | 待核对间接或手工入口 |
| `scripts/appimage-update.mjs` | 安装 | `bundle-mygo.py`、`appimage-update.node.mjs`、`updater-release.node.mjs`、`updater-release.mjs` |
| `scripts/build-mygo-installer.py` | 安装 | `ci.yml`、`bundle-mygo.py`、`ci_policy.py` |
| `scripts/build-native.mjs` | 桌面构建 | `release.yml`、`package.json`、`compat/build-appimage.sh` |
| `scripts/build-standalone-dzc.py` | 独立包 | `standalone-cli.yml` |
| `scripts/build-surface.mjs` | 桌面构建 | `ci.yml`、`macos-mygo.yml`、`release.yml`、`package.json`、`build-native.mjs`、`bundle-macos.sh`、`native-windows-surface-common.mjs`、`surface-build.node.mjs`、`windows-crash-sequence.py` |
| `scripts/build-wayland-protocol-fixture.py` | Linux | `ci.yml` |
| `scripts/build-windows-icon.py` | 桌面构建 | `build-surface.mjs` |
| `scripts/bundle-mygo.py` | 安装 | `release.yml` |
| `scripts/bundle-rpm.mjs` | 安装 | `updater-release.mjs` |
| `scripts/check-ci-executions.py` | 自动化 | `ci.yml`、`standalone-cli.yml`、`test_ci_policy.py` |
| `scripts/check-desktop-companions.mjs` | 桌面构建 | `ci.yml`、`release.yml` |
| `scripts/ci_contracts.py` | 自动化 | `test_ci_contracts.py` |
| `scripts/ci_desktop_binaries.py` | 自动化 | `ci.yml`、`test_ci_desktop_binaries.py` |
| `scripts/ci_linux_userns.py` | 自动化 | `ci.yml`、`test_release_identities.py` |
| `scripts/ci_policy.py` | 自动化 | `ci.yml`、`ci_contracts.py`、`test_ci_policy.py` |
| `scripts/dzc_compat.py` | 独立包 | 待核对间接或手工入口 |
| `scripts/emoji-catalog/build-previews.py` | 字符 | 待核对间接或手工入口 |
| `scripts/emoji-catalog/sync-embed.mjs` | 字符 | `ci.yml`、`build-surface.mjs` |
| `scripts/generate-mygo-main-messages.mjs` | 语言 | `ci.yml`、`package.json`、`build-surface.mjs` |
| `scripts/generate-protocol.py` | 协议 | `ci.yml` |
| `scripts/generate-surface-tokens.mjs` | 主题 | `frontends/dzc-surface/cmd/dzc-desktop/native_skin_test.go`、`package.json`、`build-surface.mjs`、`native-windows-surface-common.mjs`、`windows-crash-sequence.py` |
| `scripts/mygo-surface-patch.mjs` | 桌面构建 | `build-surface.mjs`、`fixtures/history-consumer/build-canvas.mjs`、`mygo-surface-patch.node.mjs`、`native-windows-surface-common.mjs`、`native-windows-surface.node.mjs`、`surface-build.node.mjs`、`test-mygo-linux-patch.mjs`、`windows-crash-sequence.py` |
| `scripts/native-wayland-fixture/desktop-startup.py` | Linux | `test-native-wayland.py`、`test_native_wayland_guards.py` |
| `scripts/native_appimage_contract.py` | 安装 | `test-native-appimage.py` |
| `scripts/package-dzc.py` | 独立包 | `standalone-cli.yml`、`bundle-mygo.py`、`stage-mygo-windows.py`、`mygo-desktop-x11.py`、`test_dzc_package.py` |
| `scripts/package-published-mygo.py` | 安装 | `ci.yml`、`ci_policy.py` |
| `scripts/preview-native-theme.mjs` | 桌面构建 | `package.json` |
| `scripts/release-asset-readback.mjs` | 发布 | `rehearse-release-recovery.mjs`、`updater-release.node.mjs`、`updater-release.mjs` |
| `scripts/release-attempts.mjs` | 发布 | `macos-mygo.yml`、`updater-release.mjs` |
| `scripts/release-candidate.mjs` | 发布 | `rehearse-release-recovery.mjs`、`updater-release.node.mjs`、`updater-release.mjs` |
| `scripts/release-channel.mjs` | 发布 | `rehearse-release-recovery.mjs`、`updater-release.mjs` |
| `scripts/release-identity-desktop.mjs` | 发布 | `release_recovery.py`、`release_windows_candidate.py` |
| `scripts/release-semver.mjs` | 版本 | `appimage-update.mjs`、`build-surface.mjs`、`release-channel.mjs`、`release-windows-desktop.mjs`、`set-release-version.mjs`、`native-windows-surface-common.mjs`、`test_workspace_distribution.py`、`windows-crash-sequence.py`、`updater-release.mjs` |
| `scripts/release-upgrade-artifact.mjs` | 发布 | `release.yml`、`release-upgrade-artifact.node.mjs` |
| `scripts/release-windows-desktop.mjs` | 发布 | `release-identity-desktop.mjs`、`native-windows-ownership.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface-common.mjs`、`native-windows-surface.mjs`、`release-windows-desktop.node.mjs`、`windows-crash-sequence.py` |
| `scripts/release_identities.py` | 发布 | `ci_linux_userns.py`、`release_recovery.py`、`test_release_recovery.py`、`test_release_identities.py` |
| `scripts/release_identity_guard.py` | 发布 | `test_release_identities.py` |
| `scripts/release_identity_packages.py` | 发布 | `macos-mygo.yml`、`release_recovery.py`、`test_release_identity_windows_env.py`、`updater-release.mjs` |
| `scripts/release_identity_secret_service.py` | 发布 | `ci_policy.py` |
| `scripts/release_identity_windows_paths.py` | 发布 | `release_recovery.py`、`test_release_identity_windows_env.py` |
| `scripts/release_linux_package_manager.py` | 安装 | 待核对间接或手工入口 |
| `scripts/release_linux_runtime.py` | 安装 | `release.yml` |
| `scripts/release_recovery.py` | 发布 | `ci.yml`、`test_release_recovery.py`、`test_release_windows_webview.py` |
| `scripts/release_version.py` | 版本 | `release_recovery.py`、`test-native-appimage.py`、`test_release_recovery.py`、`test_native_appimage_fixture.py`、`test_release_identities.py` |
| `scripts/release_windows_candidate.py` | 安装 | `release.yml` |
| `scripts/release_windows_webview.py` | 旧桌面 | `release-identity-desktop.mjs`、`release_recovery.py`、`native-windows-surface-target.py`、`native_windows_nsis_webview.py`、`test_release_windows_webview.py` |
| `scripts/set-release-version.mjs` | 版本 | `release.yml`、`standalone-cli.yml`、`package.json`、`build-native-windows-fixture.ps1`、`build-native.mjs`、`build-surface.mjs`、`native-windows-surface-common.mjs`、`set-release-version.node.mjs`、`test_workspace_distribution.py` |
| `scripts/sqlite_history_fixture.py` | 跨进程 | `ci_contracts.py` |
| `scripts/stage-mygo-windows.py` | 安装 | `ci.yml`、`test_dzc_package.py` |
| `scripts/test-capture-lease.py` | 跨进程 | `ci.yml` |
| `scripts/test-linux-platform.py` | Linux | `ci.yml` |
| `scripts/test-local-clients.py` | 跨进程 | `ci.yml` |
| `scripts/test-local-host.py` | 跨进程 | `ci.yml` |
| `scripts/test-local-ipc.py` | 跨进程 | `ci.yml` |
| `scripts/test-native-appimage.py` | 安装 | 待核对间接或手工入口 |
| `scripts/test-native-wayland.py` | Linux | `ci.yml`、`native-wayland-fixture/desktop-startup.py`、`test_native_wayland_guards.py` |
| `scripts/test_release_recovery.py` | 发布 | `ci.yml`、`release_recovery.py` |
| `scripts/tests/appimage-update.node.mjs` | 安装 | `ci.yml`、`release.yml` |
| `scripts/tests/fixtures/history-consumer/build-canvas.mjs` | 跨进程 | `history-consumer.py` |
| `scripts/tests/fixtures/history-consumer/x11.py` | Linux | `ci.yml`、`crates/dzc-service/src/lib.rs`、`history-consumer.py`、`mygo-desktop-x11.py`、`test_mygo_audio_fixture.py`、`test_mygo_exit_cleanup.py`、`test_mygo_private_portal.py` |
| `scripts/tests/gnome-clipboard.mjs` | Linux | `gnome-clipboard.sh` |
| `scripts/tests/history-consumer.py` | 跨进程 | `ci.yml` |
| `scripts/tests/media-preview.py` | 跨进程 | `ci.yml` |
| `scripts/tests/mygo-desktop-x11.py` | Linux | `ci.yml`、`test_mygo_audio_fixture.py`、`test_mygo_exit_cleanup.py`、`test_mygo_private_portal.py` |
| `scripts/tests/mygo-file-drag-x11.py` | Linux | `mygo-desktop-x11.py` |
| `scripts/tests/mygo-installer-windows.py` | 安装 | `ci.yml`、`bundle-mygo.py` |
| `scripts/tests/mygo-screenshot-x11.py` | Linux | `mygo-desktop-x11.py` |
| `scripts/tests/mygo-settings-wheel.mjs` | Windows | `ci.yml` |
| `scripts/tests/mygo-surface-patch.node.mjs` | 桌面构建 | `ci.yml` |
| `scripts/tests/mygo_x11_input.py` | Linux | 待核对间接或手工入口 |
| `scripts/tests/native-ownership-discovery.mjs` | 跨进程 | `native-ownership-discovery.node.mjs`、`native-windows-ownership.mjs` |
| `scripts/tests/native-ownership-discovery.node.mjs` | 跨进程 | `ci.yml` |
| `scripts/tests/native-process-deadline.mjs` | 跨进程 | `native-windows-ownership.mjs` |
| `scripts/tests/native-quick-focus-x11.py` | Linux | `ci.yml`、`crates/dzc-service/src/lib.rs` |
| `scripts/tests/native-screen-linux.py` | Linux | `ci.yml` |
| `scripts/tests/native-stream.mjs` | 跨进程 | `native-stream.node.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface-common.mjs`、`windows-crash-sequence.py` |
| `scripts/tests/native-stream.node.mjs` | 跨进程 | `ci.yml` |
| `scripts/tests/native-windows-channel-fixture.mjs` | Windows | `native-stream.node.mjs`、`native-windows-surface.node.mjs` |
| `scripts/tests/native-windows-clipboard.py` | Windows | `native-windows-ownership.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface.mjs`、`test_native_windows_clipboard.py`、`windows-crash-sequence.py` |
| `scripts/tests/native-windows-crash-events.mjs` | Windows | `native-windows-crash-events.node.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface.mjs`、`windows-crash-sequence.py` |
| `scripts/tests/native-windows-crash-events.node.mjs` | Windows | `ci.yml` |
| `scripts/tests/native-windows-lifecycle.mjs` | Windows | `native-windows-lifecycle.node.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface-common.mjs`、`native-windows-surface.mjs`、`windows-crash-sequence.py` |
| `scripts/tests/native-windows-lifecycle.node.mjs` | Windows | `ci.yml` |
| `scripts/tests/native-windows-ownership.mjs` | Windows | `test-native-windows-upgrade.ps1` |
| `scripts/tests/native-windows-service-paste-target.py` | Windows | `native-windows-service-paste.mjs`、`test_native_windows_service_paste.py` |
| `scripts/tests/native-windows-service-paste.mjs` | Windows | `native-windows-service-paste.node.mjs` |
| `scripts/tests/native-windows-service-paste.node.mjs` | Windows | `ci.yml` |
| `scripts/tests/native-windows-surface-common.mjs` | Windows | `native-windows-channel-fixture.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface.mjs`、`native-windows-surface.node.mjs`、`windows-crash-sequence.py` |
| `scripts/tests/native-windows-surface-target.py` | Windows | `native-windows-service-paste-target.py`、`native-windows-service-paste.mjs`、`native-windows-surface-common.mjs`、`test_native_windows_click_plan.py`、`test_native_windows_surface_target.py`、`windows-crash-sequence.py` |
| `scripts/tests/native-windows-surface.mjs` | Windows | `native-windows-lifecycle.node.mjs`、`native-windows-service-paste.mjs`、`native-windows-surface.node.mjs`、`windows-crash-diagnostics.py`、`windows-crash-sequence.py` |
| `scripts/tests/native-windows-surface.node.mjs` | Windows | `ci.yml` |
| `scripts/tests/native_windows_nsis_webview.py` | 旧桌面 | `test-native-windows-upgrade.ps1`、`test_native_windows_nsis_webview.py` |
| `scripts/tests/native_windows_supervisor.py` | Windows | `windows-crash-sequence.py` |
| `scripts/tests/rehearse-release-recovery.mjs` | 发布 | `release.yml` |
| `scripts/tests/release-upgrade-artifact.node.mjs` | 发布 | `ci.yml` |
| `scripts/tests/release-windows-desktop.node.mjs` | 发布 | `ci.yml`、`release.yml` |
| `scripts/tests/set-release-version.node.mjs` | 版本 | `ci.yml`、`release.yml` |
| `scripts/tests/surface-build.node.mjs` | 桌面构建 | `ci.yml` |
| `scripts/tests/test-mygo-linux-patch.mjs` | Linux | 待核对间接或手工入口 |
| `scripts/tests/test_build_info.py` | 桌面构建 | `ci_contracts.py` |
| `scripts/tests/test_ci_contracts.py` | 自动化 | unittest 发现或 CI 分组 |
| `scripts/tests/test_ci_desktop_binaries.py` | 自动化 | unittest 发现或 CI 分组 |
| `scripts/tests/test_ci_policy.py` | 自动化 | `ci.yml`、`ci_contracts.py` |
| `scripts/tests/test_dzc_compat.py` | 独立包 | unittest 发现或 CI 分组 |
| `scripts/tests/test_dzc_package.py` | 独立包 | unittest 发现或 CI 分组 |
| `scripts/tests/test_installer_hook.py` | 安装 | `ci.yml`、`ci_contracts.py` |
| `scripts/tests/test_mygo_audio_fixture.py` | 跨进程 | unittest 发现或 CI 分组 |
| `scripts/tests/test_mygo_exit_cleanup.py` | 跨进程 | unittest 发现或 CI 分组 |
| `scripts/tests/test_mygo_private_portal.py` | Linux | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_appimage_fixture.py` | 旧桌面 | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_wayland_guards.py` | Linux | `ci.yml` |
| `scripts/tests/test_native_windows_click_plan.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_windows_clipboard.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_windows_nsis_webview.py` | 旧桌面 | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_windows_service_paste.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_windows_supervisor.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_windows_surface_target.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_native_windows_webview_fixture.py` | 旧桌面 | unittest 发现或 CI 分组 |
| `scripts/tests/test_release_identities.py` | 发布 | `ci_linux_userns.py`、`release_recovery.py` |
| `scripts/tests/test_release_identity_windows_env.py` | 发布 | `release_recovery.py` |
| `scripts/tests/test_release_version.py` | 版本 | `test_release_recovery.py` |
| `scripts/tests/test_release_windows_webview.py` | 旧桌面 | `release_recovery.py` |
| `scripts/tests/test_sqlite_history_fixture.py` | 跨进程 | `ci_contracts.py` |
| `scripts/tests/test_windows_crash_diagnostics.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_windows_crash_sequence.py` | Windows | unittest 发现或 CI 分组 |
| `scripts/tests/test_workspace_distribution.py` | 版本 | unittest 发现或 CI 分组 |
| `scripts/tests/updater-release.node.mjs` | 发布 | `ci.yml`、`release.yml` |
| `scripts/tests/windows-crash-diagnostics.py` | Windows | `test_native_windows_supervisor.py`、`test_windows_crash_diagnostics.py`、`test_windows_crash_sequence.py`、`windows-crash-diagnostics.ps1`、`windows-crash-sequence.py` |
| `scripts/tests/windows-crash-sequence.py` | Windows | `test_windows_crash_sequence.py`、`windows-crash-diagnostics.ps1` |
| `scripts/tests/windows-executable-icons.py` | 桌面构建 | `ci.yml` |
| `scripts/tests/x11_input.py` | Linux | 待核对间接或手工入口 |
| `scripts/updater-release.mjs` | 发布 | `macos-mygo.yml`、`release.yml`、`ci_policy.py`、`release-upgrade-artifact.mjs`、`appimage-update.node.mjs`、`rehearse-release-recovery.mjs`、`updater-release.node.mjs` |
| `scripts/verify-dzc-linux-runtime.py` | 独立包 | `standalone-cli.yml` |
| `scripts/verify-dzc-package.py` | 独立包 | `standalone-cli.yml`、`test_dzc_package.py`、`verify-dzc-linux-runtime.py` |

## 运行时引用和内嵌段落

以下为 v0.4.4 的行号，包含安装步骤和守卫。按固定标签查看，避免后续行号漂移。Rust 中的同名语法节点不计。

| 文件 | 基线行号 |
| --- | --- |
| [.github/workflows/ci.yml](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/.github/workflows/ci.yml#L135) | 135, 220, 277, 279, 282, 284, 285, 288, 290, 294, 295, 299, 303, 307, 311, 315, 319, 324, 329, 330, 336, 361, 362, 364, 365, 367, 376, 380, 381, 384, 404, 405, 406, 412, 428, 435, 466, 468, 477, 479, 485, 489, 502, 533, 543, 590, 591, 594, 596, 597, 628, 632, 635, 647, 651, 658, 659, 663, 668, 676, 678, 682, 686, 713, 717, 727, 731, 750, 751, 752, 754, 755, 756, 757, 758, 759, 760, 761, 768, 769, 786, 912, 924, 934, 938, 940, 954, 958, 998, 1000, 1006, 1031, 1033, 1037, 1061, 1063, 1067, 1069, 1136, 1145, 1173, 1175, 1199, 1207, 1278, 1319 |
| [.github/workflows/macos-mygo.yml](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/.github/workflows/macos-mygo.yml#L63) | 63, 64, 66, 67, 82, 103, 107, 115, 117, 124, 126, 150, 161 |
| [.github/workflows/release.yml](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/.github/workflows/release.yml#L60) | 60, 62, 70, 79, 82, 85, 100, 162, 164, 171, 188, 248, 249, 252, 254, 255, 263, 312, 320, 322, 335, 338, 350, 371, 401, 465, 467, 474, 475, 476, 496, 539, 541, 554, 573, 602, 635, 637, 638, 640, 650, 684, 688, 693, 695, 701, 738, 740, 749, 763, 792, 796, 800, 808, 838, 840, 849, 877, 879, 894, 922, 949, 951, 961, 975, 976, 1004, 1006, 1013, 1038, 1053, 1079, 1081, 1092, 1125, 1148, 1150, 1186, 1213, 1215, 1224, 1244 |
| [.github/workflows/standalone-cli.yml](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/.github/workflows/standalone-cli.yml#L60) | 60, 62, 71, 73, 78, 82, 84, 91, 119, 141, 147, 152, 156, 160, 166 |
| [crates/dzc-cli/Cargo.toml](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/crates/dzc-cli/Cargo.toml#L25) | 25 |
| [crates/dzc-platform/src/runtime/x11.rs](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/crates/dzc-platform/src/runtime/x11.rs#L949) | 949 |
| [crates/dzc-service/Cargo.toml](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/crates/dzc-service/Cargo.toml#L14) | 14 |
| [crates/dzc-service/src/lib.rs](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/crates/dzc-service/src/lib.rs#L254) | 254, 312 |
| [package.json](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/package.json#L6) | 6, 8, 9, 10, 11, 12, 13, 14, 17 |
| [scripts/build-native-windows-fixture.ps1](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/build-native-windows-fixture.ps1#L26) | 26, 37, 41 |
| [scripts/bundle-macos.sh](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/bundle-macos.sh#L3) | 3, 18, 24 |
| [scripts/compat/appimage-jammy.Dockerfile](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/compat/appimage-jammy.Dockerfile#L31) | 31 |
| [scripts/compat/build-appimage.sh](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/compat/build-appimage.sh#L15) | 15, 25 |
| [scripts/test-native-windows-upgrade.ps1](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/test-native-windows-upgrade.ps1#L340) | 340, 343, 365, 370, 412, 418 |
| [scripts/tests/mygo-desktop-windows.ps1](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/tests/mygo-desktop-windows.ps1#L480) | 480, 563, 849, 877, 959, 1093, 1096, 1105, 1114, 1122, 1131, 1135, 1153, 1168, 1199, 1207, 1576, 1587, 1599, 1967 |
| [scripts/tests/windows-crash-diagnostics.ps1](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/tests/windows-crash-diagnostics.ps1#L25) | 25 |

## 进度与证据

### M1 第一批 · 本地结果

基线盘点在 `912cde67`。以下提交只更新仓库工具及其调用方。版本号仍为 0.4.4，没有写入发行标签或通道。脚本清单保留迁移前的路径和消费者。当前 Git 跟踪 104 个 Python 文件、44 个 Node 模块，三份 TS 字典均已替换。

| 能力 | 接替及退役提交 | 已执行的对照与反例 |
| --- | --- | --- |
| 版本 | `c403b26d`、`3b37ff07` · `version check / set` | Windows 隔离副本使用真实清单执行 0.4.4 → 0.5.0-rc.1 → 0.5.0 → 1.0.0，每次重新核对。测试同版、降级、仅改元数据、缺本地成员、同名登记包、写入中断回滚和预发布排序。旧发行调用仍待迁移。 |
| 三语消息、表情嵌入 | `81fdec98` · 删除三份 TS、`generate-mygo-main-messages.mjs` 和 `emoji-catalog/sync-embed.mjs` | 每语种 957 个词条，嵌入 751 个。消息、表情目录和 16 份预览与基线一致。测试缺键、占位符错配、输出缺失、过期和多余预览。字形重绘脚本未迁移。 |
| 内置主题 | `2f8d5b36` · 删除 `generate-surface-tokens.mjs` | 离线读锁定的 Deziro UI 0.10.5，八套 V3、Iris 与契约共 16 个输出，只有 Go 与 Rust 的生成器署名变化。测试重复 ID、非法路径、未知默认值、许可错误、上游漂移。 |
| 协议 | `f18378d4` · 删除 `generate-protocol.py` | 两份离线 schema 一致，五份源文件仅更新生成器署名。测试重复键、非本地引用、带符号和无符号整数边界、Swift 可空和可选字段、设置冲突、帧限制漂移。未在 macOS 执行 Swift 编译。 |
| MyGo、图标 | `9acb33b1` · 删除 `build-windows-icon.py`，原 Node 补丁入口委托 Go | 48 处唯一替换、一个新增文件，隔离副本 4,831 个文件与旧实现相同。旧格式树摘要 `bf5ace41bf7f1a3fd6e4d99261a059aaf48ff7193648fbb796918eb57bcdaf16`。故意更改输入、命中数、输出或复用目标目录均拒绝。AMD64 和 ARM64 COFF 资源与旧版逐字节相同。 |
| 桌面与配套程序 | `afd092bc`、`2d6f4b40`、`3b37ff07` · `build` | Windows x64 本机编译和身份读回通过，见下。验证六种目标参数、生产构建标签、工具包与协议身份错配。已更换本地和 Windows Service 诊断的构建入口，未运行远端工作流。 |
| 预览 | `2d6f4b40` · 删除 `preview-native-theme.mjs` | Windows x64 上从 Rust 校验、编译到 MyGo 离屏渲染，澄湾 10 张、折页 8 张，明暗两种模式下所有 PNG 文件名和 SHA-256 与旧脚本一致。 |

#### 怎样复核

在干净检出中按[构建说明](ci.md)构建工具。Windows x64 使用 Go 1.27.3、已缓存的 Go 和 Cargo 依赖，设置 `GOWORK=off`、`GOPROXY=off`、`CARGO_NET_OFFLINE=true`，从 PATH 移除 Python、Node 和 pnpm 并确认命令不可用。在带空格及中文的目录执行以下命令。

```text
dzc-dev version check v0.4.4
dzc-dev generate --check
dzc-dev generate themes --refresh --check
dzc-dev build --debug --target x86_64-pc-windows-msvc
git status --porcelain
```

在 `3b37ff07` 复测，常规检查 35 个输出，主题刷新检查 16 个输出，两个集合有交集。桌面凭据中的 SHA-256 与实际程序一致，`dzc build-info --json`、`dzc-service --build-info`、`dzc-desktop --build-info` 三者均为 `verified_checkout` 和 `0.4.4@3b37ff07e8cc930e57bcd8c13a43f32db3ed7b65`，工作树干净。Rust 使用 debug profile，MyGo 关闭运行库下载及检查器。此次未测试正式签名、安装或升级。

Windows 通过 `go -C tools test -mod=readonly ./...`、`go -C tools vet ./...`、`go -C clients/go test -mod=readonly ./...` 和 `cargo test --locked --offline -p dzc-protocol --features wire`（13 项）。Ubuntu WSL x64 执行由 Windows 交叉编译的七组工具测试、版本与生成检查，包含 POSIX 可执行位验收。未在 Linux 实际装配或启动桌面。另用 Python 3.13 运行旧 portable 合同 329 项、Node 运行构建、版本、补丁和 Windows Surface 合同 32 项，均通过。

### 本阶段边界

上述检查针对新生成器切换时的中间提交。此时仅开发工具使用 MoeGo JSON。平台打包、签名、运行时代码和跨版本测试的证据分别记录在后续各节。

## 0.5 开发检出的首轮跨平台验证

本节记录在版本切换前运行的测试，程序自报 0.4.4。正式候选的运行、签名、安装与重启分别验收。

| 变更 | 环境与结果 |
| --- | --- |
| `85f2ed0f` 的 `dzc rofi` | Windows x64 与 WSL Ubuntu 的 Rust 回调测试通过。独立 Xvfb、D-Bus 会话使用隐藏 ID 选中条目，伪造显示文字无法改变复制目标。失效 ID 被拒绝且原剪贴板未改。 |
| `08f39e66` 的设置退役 | Windows x64 的 Core 529 项、Protocol 13 项、Go 客户端、桌面与设置测试通过。保留旧数据，只移除无效读取、默认写入和界面选项。 |
| `51f40df4` 的 Windows 资源 | 在 Windows x64 对 `dzc.exe`、`dzc-service.exe` 使用 `ExtractIconExW` 提取大小图标，核对文件标识、产品名与版本。 |
| `a1091f21` 的字形映射 | 从六份改名后的字体子集重新读取 cmap。7,577 个符号和旗帜顺序与旧清单逐项相等。错误顺序、无字形、坏字体、坏图集和缺少授权文件均拒绝。 |
| `977ae0bb` 的独立包 | 在中文及空格路径用 Windows x64 的静态 CRT 产物验证构建信息和归档。WSL 中的 Linux x64 发布构建使用 AlmaLinux 8，再在 AlmaLinux 8、Ubuntu 22.04、Debian 12 逐包执行 `verify package`。覆盖空 PATH、5 个 Shell 入口、MCP 只读清单与调用、Rofi、编辑和备份往返、超前数据库逐字节保护。未来库夹具由 `cargo run --locked -p dzc-core --example history_fixture -- future NEW_FILE` 创建。 |

### 更新签名互通

`9a2dcdc8` 在替换旧签名工具前用锁定的 2.12.3 CLI 创建带密码的一次性密钥。使用该工具及新工具分别签同一个 0.5.0-rc.1 合成文件。新工具能读取两份签名和旧加密密钥。`release verify-clients` 按完整提交取出历史客户端和公钥配置，以 `go test -overlay` 增加入口，直接在原桌面包内调用当时的 `verifyMyGoUpdate`。0.3.3 (`522da9db`) 与 0.4.4 (`8f73703a`) 均接受上述两份测试签名，也都验证了以下两份公开的 x64 Windows 产物。错误文件名、版本、缺签和截断均拒绝。新工具另外拒绝错误公钥、被改动的可信注释及合法签名中重复的绑定字段。

| 历史安装包 | SHA-256 |
| --- | --- |
| [v0.3.3](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.3.3/DezirClip-v0.3.3-windows-x64-MyGo-setup.exe) | `d05542d401ce26cc8ae3f597c4479d44e1e0b957fcd8c9b221773c121a3d2407` |
| [v0.4.4](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.4.4/DezirClip-v0.4.4-windows-x64-MyGo-setup.exe) | `55a83faee2ae49b42185d6e60226002caa3d651aacb4a31e201d52992878725c` |

### M2　真实桌面与独立消费者

在 `fc9ac719` 和 `2e72553f` 上用 `dzc-dev test <组> --scenario <名称> --desktop-dir <同一构建目录>` 驱动 `059152af` 的桌面构建。`--report FILE` 保存逐项状态，未选项和缺环境分开，缺环境、没有实际执行或断言失败均返回非零。使用合成资料。

| 组与场景 | 本轮 x64 本地结果 |
| --- | --- |
| integration / headless | 在仓库以外的独立模块关闭 cgo，实际连接隔离 Service。Windows 179 个依赖、Linux 168 个，允许 MoeGo 而拒绝 GUI 框架。43 行分页、授权、事件、编辑、二维码和快贴通过。Windows.Media.Ocr 识别与延迟读取成功，Linux 无 Tesseract 时明确拒绝。 |
| desktop / windows-viewer | 通过独立 Win32 桌面创建真实离线预览。按 PID、标题和 HWND 确认同一个窗口调整大小并正常退出。未切换用户桌面，未打开资料库。 |
| desktop / x11-canvas | WSL Ubuntu 24.04，独立 Xvfb、Openbox 与会话总线。用 AT-SPI 定位，XTEST 点击和键入，读取选中像素和真实系统剪贴板。40 → 43 行、置顶、空搜索和重新筛选均通过。关窗前保留的响应无法应用到新窗口。 |
| desktop / x11-platform、x11-service | 15 项平台用例含 XFixes 断开和同号服务器重启。监听启停两种 Service 均验证了前台变更、活动窗口暂空、外来会话、目标原文和一次性票据。`03f7fb59` 将匿名选择所有者、屏幕像素和焦点确认迁入 Rust 测试。 |
| desktop / wayland-platform、wayland-history | WSL 独立命名空间，Sway 1.9、wlr、pixman。四种 MIME 在写入方退出后仍逐字节可读。无协议、无 seat、拒绝授权、seat 不存在、主动禁用、断连、无效继承文件描述符和合成器退出通过。真实窗口冷启、两次再次启动及外部复制后的可见历史通过。第一次检查错误地要求 RAM 条目已落盘，修正为同时验证系统原文和同一渲染进程的历史。没有据此推断 GNOME 或 KWin。 |

**场景编排选择**　三类系统都已用 Go 进程管理、上下文和条件等待完成真实操作。自绘用例的操作表可直接标注失败步骤。Sway 断开、X11 私有授权和 Windows 作业对象涉及各自的资源生命周期，引入 MoeLua 仍需保留这些 Go 适配器和取消逻辑。本轮继续用 Go，用户程序和开发工具都不新增脚本运行时。

### M4　实现对照

| 改动 | 决策与证据 |
| --- | --- |
| `3caad442`、`0ca9c4b2`、`721b6875` | 先锁定 MoeGo alpha.6，再切换 JSON。超过 1 KiB 的完整响应使用 ojson 借用视图检查字段。大小写别名、未知和重复字段保留严格处理，Schema 与原 Unicode 检查继续执行，DTO 持有独立数据。Windows x64、Go 1.27.3、GOMAXPROCS=6，`BenchmarkScreenFrame` 的 192 KiB 组每轮 500 ms，三轮仅换 JSON 为 2384296、2384636、2384572 B/op，92 次分配。增加字段检查快路径后为 1840926、1840724、1840663 B/op，72 次分配。只据此判断局部分配变化。 |
| `064e1370`、`b8a9370a` | 生产代码统一使用 MoeGo Base64、PNG、regexp。测试以标准库为互通参照。保留图像解码注册，预览保持色型。验证坏填充、逐像素透明通道和中文正则。原图和剪贴板格式不变。 |
| `8ae7e1a2` | 在 v1 请求中可选声明 PNG 大小，仅服务端原样确认才去掉内层数据 URL。外层仍是 192 KiB 分块。5 MiB 样本写入由 36 次降到 27 次。两条连接并发，原文、取消、截断和会话隔离通过。三轮完成后强制 GC 的 Go 活堆 13482176、13392328、13595728 字节，仅作诊断。断开时最后一个阻塞工作退出后即回收上传。 |
| `059152af` | `--theme-preview` 保持独立隔离进程，直接通过 MyGo FFI 调用同一 Rust 主题编译器，省去启动 CLI 和通过管道传输主题。缺模块或版本、ABI 不匹配时保留随包命令。解析错误不会重试。同步调用期间借用输入，Rust 返回的字节由同一模块释放，取消丢弃结果。release 使用 unwind 支持 panic 边界。Windows x64 的真实 DLL 四路并发、360 次成功与 360 次拒绝通过。Windows 和 Linux 原生构建均实际加载模块，`desktop / offline-preview` 在两端分别比对两条路径的 20 张 PNG，逐字节相同。历史条目的转换、二维码仍需 Host 授权读取和最终写入，未在渲染端增加正文副本。 |

### M2 终端和数据验收

- `4781dc69`。仅供测试的 `cargo build --locked -p dzc-core --features fixture --example profile_fixture` 在全新资料路径保留标记，再用 Core 注册的可见性函数执行固定的查询和事务。已有文件、无标记资料和无效设置事务均有拒绝测试。Windows STA 只在临时托管桌面执行，使用同一夹具。另用 `test unit --scenario delayed-wheel` 隔离调整 MyGo 虚拟时钟，Windows x64 已通过。
- `dzc-dev test integration --scenario cli-history,cli-backup,cli-capabilities,cli-mcp,cli-picker,cli-shell` 在 Windows 和 Linux 运行。测试四种搜索的分页、稀疏 ID 和长 HTML 恢复、未来格式回滚、无会话能力探测、只读 MCP、敏感标签与旧密文、伪造选择行和拒绝不安全的外部参数。旧 Python 入口本身的参数解析测试随入口退役。脚本模式改测 Rust Rofi 回调，外部菜单按 fzf、dmenu 和 Rofi 三种协议逐字节检查。
- Windows x64 还执行 `cli-tui,cli-nu`。系统 ConPTY 驱动 19 个独立终端场景，检查 VT 输入、模式恢复、重定向、确认删除前的粘贴边界、超长和截断输入。PowerShell 与 Nushell 0.116.0 另有 13 组交互，覆盖 Ctrl-G、取消、内置 TUI、Vi 模式和缺失程序。八组 Windows CLI 验收在同一次运行中通过。
- Linux x64 的 Bash 真 PTY 进行中英文输入、光标、CRLF、取消和 C locale 复核。Bash 4.4 按已公布的 Bash 5 最低版本要求，验证明确拒绝且不改变输入。Zsh、Fish 测试自动加载配置与下发的脚本。以上是开发机的合成资料记录，候选制品的运行另计。

## M3 发行切换与历史复核

- `0cee4a79`、`0c2c2532` 将平台归档、封存、独立复核和恢复交给 Go 工具。离线 `release rehearse` 使用临时密钥。分别检查缺少平台、上传中断、封存中断、已公开而通道未同步、替换索引后响应丢失与重复执行。缺件不能封存。其余情形重读已有内容，拒绝同名异内容的附件。
- [v0.3.3 只读复核](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52667308786) 绑定 [51934303561](https://github.com/qiyuanhuakai/dezirclip/actions/runs/51934303561/attempts/1)，比对 52 个附件和 18 份签名。[v0.4.4 恢复演练](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52667307382) 绑定 [52519931503](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52519931503/attempts/1)，比对 32 个附件和 10 份签名。两次均在 `1f1e3706` 读回，未修改已有发行或通道。
- `adfb5b34` 将禁止调用已退役工具的检查扩展到容器子进程。Windows 和 Linux 上测试外层命令忽略子进程非零退出码，仍能检出调用。隔离构建及安装容器内也分别触发过拒绝样例。此检查覆盖项目自己的命令链，仍需审阅外部工具本身的依赖。
- [Windows x64 旧包复演](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52669460866) 使用已发行的 0.3.3 与 0.4.4，验证安装、资料保留、注册、拖动、粘贴、重启和快贴。该记录仅覆盖旧包，RC.1 的证据见 M5。

## M4 兼容与实现取舍

### 编解码和调用边界

- `clients/go`、`frontends/dzc-surface`、`tools` 均在各自模块锁定 MoeGo `v0.1.0-alpha.6`。JSON、Base64 用于生产请求、快照、资源和开发数据。标准库在互通测试里作参照，`codec_compat_test.go` 包括 10,024 个同级字段、大小写和重复字段、Unicode 与数字边界、Base64 截断及部分结果。仅在帧生命周期内使用 ojson 借用视图，不让 DTO 持有可擦除缓冲区。保留预览附件的标准 PNG 解码注册，测试使用独立解码器核对像素。没有转换已有原图、系统剪贴板、主题包或备份格式。
- [交互、内存与并发样本](evidence/v0.5/README.md)按同一设备、操作顺序及编译负载分别给出对照。`7acde3b6` 让基础历史请求免做无关的平台能力探测，保留连接认证。暂停编译时首页建连及握手 P50 为 0.445 ms。没有增加全局连接池，取消搜索、长轮询、快照及粘贴继续彼此隔离，不重放结果不明的操作。
- `desktop.screen.read` 已有有界分块，`desktop.snapshot.read` 的小首页已有内联返回，保持现有客户端可读。`desktop.capture.write` 协商后省掉 PNG 内层编码，不新增二进制帧或第二套协议。未协商时走原 JSON，单次快照仍绑定连接和授权。FFI 仅覆盖离线主题预览。历史正文、编辑、粘贴、备份、更新和权限仍由原 Host 负责。

### 升级与故障恢复

所有修改均在临时资料目录完成。`5a466af8` 的升级夹具用对应历史版本写入资料，再核对五条混合记录、置顶、标签、HTML、OCR、PNG、文件引用和设置。Windows、Linux、macOS 的包型、可用系统密钥和旧版本覆盖分别记录，不跨平台外推。

| 条件 | 结果与范围 |
| --- | --- |
| Linux x64 旧版本直升 | 用已核验的 0.3.3、0.4.4 DEB 命令行程序分别直升 `7acde3b6`，另测空库及 0.3.3 → 0.4.4。格式 24 先保存快照，25 不重复迁移。旧程序拒绝直接打开升级后的库，能读回单独恢复的旧库。 |
| 升级故障 | 在隔离命名空间仅留 4 MiB 可用空间、拒绝读取附件目录、发现暂存数据库后强制终止正在复制附件的测试进程。每次均由 0.3.3 重新打开原库并核对完整性。再次升级后只有一份完整的格式 24 快照。恢复到新目录后旧程序可读，24 MiB 的附件逐字节一致。 |
| 加密恢复 | Linux 私有 D-Bus 与临时密钥环内执行 `cli-encrypted-restore`，受保护资料加密备份恢复后再导出比对。错误口令、截断文件均被拒绝。另在 WSL 跑过 `profile_upgrade::tests` 两项和 `backup::tests` 15 项。未用真实用户密钥或私人记录。 |
| 主题 | 在同一 Linux 隔离环境由 0.3.3 导出其 CLI 支持的科幻、澄湾、折页三个模板，另由 0.4.4 导出全部八个模板，分别交给 0.5 校验。再由 0.4.4 启动禁用捕获的独立服务，导入 V1 森林主题及从 Iris 工程打包的 `.dzctheme`。停止旧服务后用 0.5 打开同一资料，导出两份原件并逐字节比较通过。 |

### 桌面环境

- X11 在独立会话实测窗口唤醒、主界面与快贴焦点、快捷键、设置、文件拖动、鼠标中键、保护、预览、空闲回收和独立画布。Sway 在 `e5e4c464` 调整设置滚动等待后通过全部 15 项，覆盖无权限降级、剪贴板所有权、连续唤醒、隐私、条目、搜索、编辑、贴边与环形面板、拖放、截图、二维码和 OCR。
- GNOME Shell 在 Debian 13 的 48.7 和 Fedora 44 的 50.0 隔离会话验证扩展及剪贴板，KWin 6.3.6 在单独会话验证数据控制协议和多种 MIME。无权自动记录时仍提供手动入口。这里没有把一次合成器测试当作其他桌面的授权结果。
- 托管及虚拟会话无法代表物理多屏热拔插、休眠和真实授权弹窗。Windows 中文输入法完整组合与 Narrator 播报、不同显卡的桌面材质、GNOME 与 KDE 实机门户、Intel 与 Apple Silicon 更新后的辅助功能及录屏授权、macOS 13 真机验证仍需独立记录。临时签名不提供 Apple 公证。0.5 RC → 0.5 正式版、跳版升级至 1.0 需要对应未来发布包。

## M5 · v0.5.0-rc.1 发行验收

### 发行前演练

- [分支演练 #52681685122，第 2 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52681685122/attempts/2) 使用临时签名测试 32 项产品文件和两个历史客户端。首轮 Windows x64 视频首帧解码失败，前一稳定版和本轮的解码实现、视频样本一致。保留原 3 秒上限与断言，在本机用相同 IPC 特性连续和并发各 18 次未复现。补跑用时 647 ms，无法单凭这次结果确定首轮失败的原因。
- GitHub 保留 24 项已通过作业。独立读取第 2 轮报告，对照各轮作业和归档 ID、SHA-256 以及产生时间。10 份打包归档和 4 份安装验收报告均来自首轮，源码准入来自第 2 轮。Windows x64 通过 15 项集成及 25 项桌面测试，包含 Win+V 取消、接管、实际按键唤醒及还原。Intel Mac 实测搜索、粘贴回到 AppKit 编辑器、单环和双环唤出及关闭，已用票据再次提交被拒绝。
- 另行下载演练用的 Linux x64 DEB 和两个系统的 CLI 压缩包。DEB 解包后使用隔离资料做旧版直升及旧主题往返，Windows x64 CLI 通过 6 项集成，Linux x64 CLI 通过 5 项集成及 glibc 2.28、2.35、2.36 检查。此处的 Windows ARM64 独立 CLI 为静态核查，桌面安装器另有原生运行证据。

[独立复测 #52686697415，第 1 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52686697415) 指定同一提交、原演练号和第 2 轮，在 Windows、Linux 的 x64 和 ARM64 上重新执行安装与升级验收。四项全部通过。

### 标签与草稿恢复

[RC.1](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.0-rc.1) 对应提交 [`3e8eece7e9a9bd6191e6c6911a5bfb7d05f6d6ac`](https://github.com/qiyuanhuakai/dezirclip/commit/3e8eece7e9a9bd6191e6c6911a5bfb7d05f6d6ac)。该提交的 [master CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52687537647) 与 [macOS 双架构检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52687537674) 均独立通过。

| 检查点 | 结果 |
| --- | --- |
| [标签运行 #52687575775，第 1 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52687575775/attempts/1) | 源码、10 个打包任务和 4 个安装任务通过。两个旧客户端都接受本次 10 份正式更新签名。创建草稿后随即查询列表未读到草稿，上传作业停止。随后独立读到空草稿 `503500254`，未公开。 |
| [同一运行第 2 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52687575775/attempts/2) | 仅补跑上传及读回，使用首轮全部 15 份输入，保留同一标签与草稿。32 份产品附件共 305,612,059 字节。按标签注记 `review-before-seal` 停在上传完成处。 |
| [独立复核和恢复发布 #52692401379，第 1 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52692401379) | `resume-dual-draft` 以标签运行第 2 轮为原始凭据，先由独立作业只读重建和复核，另一个作业验证回执后封存、公开并同步。GitHub 记录的发布时间为 2026-12-30 06:11:57 UTC。 |
| [公开复核 #52692743343](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52692743343) 与 [恢复复演 #52692742601](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52692742601) | 均在第 1 轮通过，指定标签运行第 2 轮。后者对真实公开制品只读复核，写入中断、切换及恢复通过隔离存储重演。没有人为中断在线通道。 |

发布后在 [`b0c592d5`](https://github.com/qiyuanhuakai/dezirclip/commit/b0c592d5ffb90418d80afa7e45d08cb4e1860904) 为上述列表延迟增加有界重查。模拟延迟可见和创建响应丢失的回归测试在原实现上失败，修复后通过，始终只提交一次创建请求。该修改只影响后续发布工具，未改动 RC.1 的标签和程序。

### 公开下载与版本选择

- 独立下载 33 项附件，对照公开元数据、上传回执和[封存清单](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.5.0-rc.1/dezirclip-candidate.json)。32 个产品文件的 ID、长度、摘要与原草稿一致，六个桌面构建均绑定该提交和对应架构。清单 SHA-256 为 `d1cd26e48709a1826ffd8960f5252ef2e5f5868e9a6cb1bda94c6b22c5bfdb08`。
- Windows 4 件、Linux 14 件、Arch 2 件、macOS 4 件、独立 CLI 8 件。Windows 桌面仅提供 NSIS，两个 Windows ZIP 为 CLI。未发布 Flatpak。用 0.3.3 和 0.4.4 源码分别编译原生更新验证器，各自验证公开的 10 份签名。此项验证签名和绑定，安装与重启由平台任务另测。
- 从无需登录的下载地址读回 4 个索引、2 个 AppImage 预览别名和清单。[Native Preview](https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/native-preview.json) 的 SHA-256 为 `c87b2d1c3dd83e686adb68c6680228bca48900e8760fa7a65fcff5429305cbcf`，六个平台的链接和签名逐项匹配。两份旧索引和 Native Stable 的 ID 及摘要均未变。GitHub Latest 和 Native Stable 仍为 0.4.4。
- 用已发布 Linux x64 客户端读取上述索引。0.3.3、0.4.4 Native 的 Preview 选择 RC.1，RC.1 认为自身已是最新，切回 Stable 不降级。0.3.3 使用旧桌面索引时不会跨端换装。错架构样本被拒绝。
- 两份预览别名与该预览版附件中的对应 `.zsync` 逐字节一致。用 0.4.4 AppImage 作种子，校验公开地址后在临时副本只改下载地址，使用本机 Range 服务和 zsync 重建。amd64 复用 11,423,744 字节，aarch64 复用 11,071,488 字节。两个重建结果都与公开文件逐字节一致。本项不覆盖各网络环境的 GitHub CDN 分段传输。

### 公开安装包复测

- 从公开附件重新解包独立 CLI。Windows x64 通过 6 项集成，Windows ARM64 做静态检查。Linux x64 通过 5 项集成及 glibc 2.28、2.35、2.36 检查。
- 解包公开的 Linux x64 DEB，核对 `dzc build-info` 中的源提交。在隔离资料上分别从已发行的 0.3.3 Native 和 0.4.4 Native 直升，复查加密备份还原、旧版主题校验、V1 与带资源主题包的字节往返。
- 同一份 DEB 通过 2 项集成、离线预览、Sway 的 15 项及 X11 的 13 项桌面场景。按各自指定的场景清单统计，均无失败、无缺项。这里使用的是解包目录，系统安装和升级另见前述平台作业。

### 0.3.3 Tauri 的手动迁移

在 Ubuntu 24.04 的隔离 X11 会话中，按 0.3.3 封存清单核对 Tauri x64 DEB 与签名文件。使用随包 CLI 加入 1 条合成数据，另由旧图形应用自动捕获 2 条输入。测试资料启用持久化并关闭旧自启动。退出旧客户端后，确认没有启用的旧自启文件，导出加密备份，单独启动 Native。没有让两个桌面同时占用同一资料目录。

- 直接启动时 3 条记录保留，校验格式 24 快照和格式 25 活动库，Native 捕获新内容后共 4 条。
- 分别用两份副本制造 3 条与 1 条记录的目录冲突。桌面启动端点列出两个候选，拒绝列表外路径。分别选择各自目录，未选库的 SHA-256 保持不变。备份可导入独立新库，旧程序可以打开在其他目录恢复的格式 24 数据。
- 空白资料另测默认行为。未启用持久化时，能在桌面看到本次复制的内容，退出后数据库的记录数仍为 0。单查落盘条数不能判断监听是否生效。

### 范围

本次仅发布预览版。macOS 使用临时签名，未获 Apple 公证。这里的 DMG 安装、替换与回滚发生在托管环境，不能证明用户设备更新后的辅助功能或录屏授权仍有效。M4 列出的物理设备、系统授权与未来版本升级仍需单独验收。

## M5 · v0.5.0-rc.2 发行验收

- [提交 7399ef35](https://github.com/qiyuanhuakai/dezirclip/commit/7399ef35911d8a42bf90979613f51db637113ad0) 经[发布第 2 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52710470601/attempts/2)上线。[独立封存复核](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52715386125)成功。
- [首轮 Windows ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52710470601/job/163136623348) 记录了从 0.4.4 升级后查找合成条目超时。失败时的 UIA 树中有 3 个同名节点。列表项、分组和文本的边界均为 `0,0,0,0`，均报告未离屏。按位置查找也未命中可用目标。当轮未保留对应数据库查询和窗口像素，无法据此断定画面缺项或记录丢失。
- [第二轮补跑](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52710470601/job/163142472939)与[独立 ARM64 重放](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52741368135/job/163235692519)均通过。重放使用 `replay-windows-arm64`，标签 `v0.5.0-rc.2`，来源为运行 `52710470601` 第 2 轮。已覆盖 0.3.3 和 0.4.4 Native 升级、历史和设置、覆盖替换及重启。未复现首轮定位异常。
- [公开附件](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.0-rc.2)共 32 个产品文件，其中 10 份为桌面更新签名，另有 1 份 [封存清单](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.5.0-rc.2/dezirclip-candidate.json)。清单 SHA-256 为 `6b8a34cb276de31645c3364817d046d899cd17a795e72bcbe39aac66a1644c64`。发布时 Native Preview 指向 0.5.0-rc.2，索引 SHA-256 为 `186a4a86c385159f4cc4954bbb671154b1c14c33cd082fb62bd1e5e34b1585a8`。Preview 随后由更新的候选版接替。

## M5 · v0.5.0-rc.3 发行验收

- [提交 82722892](https://github.com/qiyuanhuakai/dezirclip/commit/8272289282d1343e10b999d170a3780f1a3a403f) 的[开发检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52730620475)和 [macOS 检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52730620410)通过。首轮发布中 Linux ARM64 的 0.3.3 AppImage 验收超时，Apple Silicon 构建排队后取消。[发布第 2 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52731010570/attempts/2)补齐两项，两个 macOS 架构均有发布。
- [公开版本](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.0-rc.3)的 32 个产品文件共 305,399,536 字节。逐件下载并核对发行摘要、10 份桌面更新签名、4 份 CLI 校验文件和[封存清单](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.5.0-rc.3/dezirclip-candidate.json)，清单 SHA-256 为 `a3375aef687d41ee63a9a80932b9b887614bb488f725a7d97a320cfbc8ca95e4`。
- 当时的 Native Preview 索引 SHA-256 为 `599643c7d24cc71ccdcf2ef6d931a6ec87271de8578177cd3f0f8408d4315e93`。六个平台的更新链接和签名、两种架构的 AppImage 预览别名均已读回。Native Stable 与 GitHub Latest 保持 0.4.4，两个旧桌面索引保持原样。

## M5 · v0.5.0-rc.4 发行验收

- [提交 075cbdf4](https://github.com/qiyuanhuakai/dezirclip/commit/075cbdf4ca9cc5deda2bea0f0babb4feb66e5805)通过 [master CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52798169321) 和 [macOS 双架构检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52798169261)。[标签运行 #52806861408](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52806861408/attempts/1) 第 1 轮发布，2026-12-30 18:15:51 UTC 公开。[独立封存复核 #53082707328](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53082707328) 第 1 轮按该运行和轮次复核通过。
- [Windows x64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52806861408/job/163464413295) 和 [ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52806861408/job/163464413293) 检查真实安装器的覆盖升级、卸载恢复失败及重试。另在发布前的隔离 [x64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52791406228/job/163419721131) 和 [ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52791406228/job/163405549397) 会话中，主窗口隐藏 67 秒并清理服务工作集后，两组主窗口快捷键均首次唤出，外部编辑器保留焦点。该结果没有确定工作集回收是唯一触发条件。
- [公开下载](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.0-rc.4)包含 32 个产品文件，共 305,549,415 字节。逐项下载核对长度、摘要、10 份桌面签名、4 份 CLI 校验文件和 16 项原始输入。[封存清单](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.5.0-rc.4/dezirclip-candidate.json) SHA-256 为 `2a4f07e142a06574074209e8f0d4d75c42672fee27206e2145faad2f88493ff6`。
- 当时 Native Preview 的 SHA-256 为 `60555eb8ed3cb68879dedacfb1aaf16847f44fb3b0eff851e264bedeccabe3a7`，六个更新目标、签名和两份预览 AppImage 增量别名均已读回。两份旧索引未变，Native Stable 与 GitHub Latest 仍为 0.4.4。
- 正式版发布前，从已核对的 RC.4 Windows x64 NSIS 和 Linux x64 DEB 中取出 `dzc`，在 Windows 与 WSL Ubuntu 的独立临时资料目录中复跑 `cli-history`、`cli-backup`、`cli-capabilities`、`cli-mcp` 和 `cli-picker`。两端各 5 项通过。使用合成数据，选择器使用测试替身。

## M5 · v0.5.0 正式发行验收

[正式版与中英文说明](https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.5.0)于 2027-01-01 04:29:14 UTC 公开。GitHub Latest 和 Native Stable 均从 0.4.4 升至 0.5.0。标签指向[提交 9f0905a8](https://github.com/qiyuanhuakai/dezirclip/commit/9f0905a830d22bcfb91503eaedc53cca1560b8df)。

| 检查 | 证据与结果 |
| --- | --- |
| 发布前 | [不写入通道的全量预演](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53083538279/attempts/1)第 1 轮通过。三版历史客户端各验证 10 份临时签名，覆盖上传、封存、发布、索引暂存、备份和激活中断的隔离恢复。 |
| 正式发布 | [Release #53086078462](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/attempts/1) 第 1 轮成功，用时 24 分 11 秒。[常规 CI](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086077501)、[Windows](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164386881539) 及 [X11 和 Wayland](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164386881502) 会话通过。[正式签名验收](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164393406092)用 0.3.3、0.4.4、0.5.0-rc.4 各自的原生更新器复核了全部 10 个签名包。 |
| Windows | [Windows x64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164389904419) 与 [ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164389904370) 分别验证 NSIS 清洁安装、覆盖、修复、卸载与重装。ARM64 构建记录的 `executed=false` 表示交叉构建时未执行，安装验收另在 ARM64 上运行。 |
| Linux | [Linux x64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164389904386) 与 [ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164389904411) 分别验证 AppImage、DEB、RPM，x64 另验 Arch。系统包在断网环境替换。 |
| macOS | [Intel](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164386758546) 和 [Apple Silicon](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086078462/job/164386758576) 分别从对应 DMG 启动，通过固定预览切换语言、更新安装、窗口就绪、回滚及篡改拒绝。两个架构均为临时签名，未经 Apple 公证。 |

Windows 和 Linux 两个平台合计 9 种架构与安装格式组合，每种均从 0.3.3 Native、0.4.4、0.5.0-rc.4 单独验证，共 27 条升级路径。格式 24 只生成一份恢复快照，验证后恢复到新路径，并用旧程序打开恢复副本。格式 25 不重复迁移。macOS 验收使用单独的 DMG 更新用例，未计入这 27 条。

独立的 [master macOS 检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086077446)中，Intel 第 1 轮在[等待固定预览切换语言](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086077446/job/164386635483)时超时。只补跑失败作业，同一提交的 [Intel 第 2 轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086077446/job/164392795939)通过该项，随后[双架构归档检查](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53086077446/job/164402867500)通过。上表标签发布的两种 DMG 首轮均已验证这一行为。未查明独立作业首次超时的原因，未调整超时或跳过断言。

### 公开读回与通道

- [独立复核 #53088653738](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53088653738/attempts/1)第 1 轮按发布运行 53086078462 的第 1 轮重建并比对。核对 16 个原始输入和 6 套桌面及原生模块身份。[封存清单](https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.5.0/dezirclip-candidate.json)为格式 2，SHA-256 为 `e974c217d6d5d48254139da144030d4babdb08eda12655da9bdf8f1f5ac8ec9f`。
- 复核作业导出的 `verified-published-seal.json` 与公开清单字段一致。按归档摘要另取四份安装回执，逐份比对 `binding`、`parent`、`checks` 和 `files`。全部列出上述三个起点，20 项 Windows 和 Linux 桌面附件的长度与摘要匹配。
- 从公开地址逐项下载 32 个产品文件，共 305,551,087 字节，另有 1 份封存清单。复核附件 ID、时间、长度、摘要、版本、架构、10 份桌面签名、4 份独立 CLI 校验文件和两份 AppImage 增量控制文件。旧客户端源码再次验签通过。ZIP 仅用于 Windows 独立 CLI。
- [Native Stable](https://github.com/qiyuanhuakai/dezirclip/releases/download/updater-channels/native-stable.json) 发布时的 SHA-256 为 `a91b3ab9584af717046084a65a45bf835043d6b33d634e2c1c3b2bf0b2af41c9`。六个目标的 URL 和签名与发布附件一致。Native Preview 保留 RC.4，两个预览增量别名与两个旧更新索引的 ID 和摘要均未变。
- Windows x64 与 WSL Ubuntu x64 使用 NSIS、DEB 中的 `dzc desktop-tools evaluate-update` 读入公开索引。0.3.3 Native、0.4.4、RC.4 选择 Stable 或 Preview 均得到 0.5.0，0.5.0 自身均返回已是最新。另用 Linux 0.3.3 的旧桌面选择逻辑验证两个通道都保留 0.3.3。此项检验选版，实际安装见上表。
- 在上述两个环境对随包和独立 `dzc` 各跑 RC.4 段所列 5 项集成检查，共 20 项通过。x64 AppImage 的 `--appimage-updateinfo` 指向 GitHub 最新正式版的同架构增量文件，解包运行 `--dzc theme --help` 通过。
- Linux x64 以 0.3.3、0.4.4、RC.4 和 0.5.0 各自导出的明文 V2、加密备份测试 0.5.0 替换导入，文本、置顶和标签保持。错误口令被拒，目标中的两条记录仍在。将非空 V2 样本的版本标识分别改成 `tiez-export-v1` 和 `dezirclip-export-v1` 后也能导入。后两项是合成兼容样本。
- 另用 Windows 0.3.3 x64 导出带标签的置顶测试文本，Linux 0.5.0 x64 导入后添加第二条，从 Linux 再导出并在 Windows 0.5.0 x64 导入。两个方向均使用加密备份，中文和特殊字符、置顶与标签一致。全程使用隔离资料。
- Linux x64 公开包另验退出码。正常命令为 0，读取缺失 ID 为 1，非法负偏移为 2，`watch --json` 收到 SIGINT 为 130。

## 1.0 升级起点预演

以[已固定 0.5.0 封存摘要的提交](https://github.com/qiyuanhuakai/dezirclip/commit/aeb94eda7826dfb2b22819ed3eff8afc5eefed91)为基础，在独立工作区将版本暂设为 `1.0.0-rc.1`，仅改变三份版本文件。[全量预演 #53089044921](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/attempts/1) 第 1 轮通过。受检提交为 `93fb369db8877d66c5dcde066e5a40d94de905bc`，使用一次性密钥。未创建 1.0 标签、发行草稿或更新索引。

- [Windows x64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164399266023) 与 [ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164399265999)、[Linux x64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164399266031) 与 [ARM64](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164399266112) 的 4 份回执按顺序列出 0.3.3、0.4.4 和 0.5.0 三个正式版本。核对生成安装包的作业、归档摘要、回执与实际安装日志，9 种组合共 27 条路径均通过。0.4.4 直接升级，0.5.0 通过新封存格式绑定桌面与随包原生模块，两个起点都未重复迁移数据库。
- [Intel](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164396189677) 和 [Apple Silicon](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164396189680) 分别通过 DMG 启动、安装、窗口就绪与回滚测试。[归档复核](https://github.com/qiyuanhuakai/dezirclip/actions/runs/53089044921/job/164404933349)用上述 3 个正式版的原更新客户端分别验证 10 个签名载荷，并通过隔离中断恢复。
- 在独立清单副本中验证 `version check`。保留功能建议表单时 1.0.0-rc.1 可通过，1.0.0 正式版被拒，移除入口后通过。修改 MyGo 版本的对照样本被拒。实际仓库在候选期保留表单。
- 正式候选仍需用其确切提交和发布签名重新验收，并记录重启、睡眠唤醒、后台运行和升级的日常观察。macOS 13 实机、真实用户权限及各种 Wayland 桌面组合不在上述托管运行器结果内。见[维护清单](../MAINTENANCE.md)。
