# 0.5 迁移与验收记录

## M0 基线

[v0.4.4 源码](https://github.com/qiyuanhuakai/dezirclip/tree/8f73703a6de21cdb4dae2457a0b2f0e796660eac) · [发行运行 52519931503，第一轮](https://github.com/qiyuanhuakai/dezirclip/actions/runs/52519931503) · [历史平台记录](verification-v0.4.md)

盘点以标签的 Git 跟踪文件为准，包含 106 个 Python、48 个 Node 模块和 3 个语言源。历史平台结果只作参照。下表按能力共用验收条件，文件表列出静态引用线索。测试发现、脚本拼接、间接导入和手工工具仍需运行时核实，未找到字面引用不能作为删除依据。

- 合成输入固定使用该标签的 `protocol/fixtures/messages.json`、`scripts/tests/fixtures/`、`crates/dzc-service/tests/fixtures/manual-ocr.json` 与 `scripts/sqlite_history_fixture.py`。数据恢复和升级只使用隔离资料。
- 原更新公钥见 `packaging/desktop.json`。签名步骤引用 `TAURI_SIGNING_PRIVATE_KEY` 与 `TAURI_SIGNING_PRIVATE_KEY_PASSWORD`，Apple 身份另见 `macos-mygo.yml`。这里只记录标识，演练使用一次性密钥。
- `integrations/gnome-shell/dezirclip@qiyuanhuakai.github.io/extension.js` 由 GJS 运行，保留。`scripts/native-updater-fixture/`、WebView2 策略及旧升级脚本待 Native 等价验收后退役。`package.json`、pnpm 锁和工作区配置待最后一处版本及签名消费者切换后一起退出。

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

基线建立时所有迁移均待验。实施后按分组追加实际系统、正反例结果及替代或移除提交。未列出的平台和实际子进程检查均未验收。
