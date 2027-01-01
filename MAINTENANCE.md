# Maintenance policy · 维护政策

[中文](#维护范围) · [Compatibility contract](COMPATIBILITY.md) · [Platform support](README.md#compatibility)

[0.5.0](docs/releases/v0.5.0.md#dezirclip-050-in-english) established the 1.0 compatibility baseline. [0.5.1](docs/releases/v0.5.1.md#dezirclip-051-in-english) is the current stable release. The public interface and dependency baseline for 1.0 is frozen. The maintenance period starts with **1.0.0 final**. A 1.0 release candidate remains a Preview build.

## What gets fixed

1.0.x accepts reproducible defects, security fixes, data integrity and recovery repairs, and operating system or packaging changes required to keep existing workflows working. Loss of data, privacy violations, unintended paste, an incorrect signature or upgrade, and a missing required package block release. Report a regression with the last working version, package type, processor, OS and desktop session.

New features and breaking changes stop at 1.0.0. Internal RPC, FFI, rendering, development tools and packaging may change to fix a supported workflow. Preserve the [public contract](COMPATIBILITY.md), qualify the affected upgrade paths and publish any changed limits or recovery steps. There is no fixed release schedule.

Use the [bug report form](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml) with synthetic examples. Report vulnerabilities [privately](SECURITY.md). Feature requests remain open through the release candidates. Retiring the form leaves earlier reports intact.

## 维护范围

[0.5.0](docs/releases/v0.5.0.md) 是过渡正式版，当前 Stable 为 [0.5.1](docs/releases/v0.5.1.md)。1.0 的[公开兼容约定](COMPATIBILITY.md#中文速查)和依赖组合已冻结。**从 1.0.0 正式版开始**进入维护期。1.0 候选版仍属 Preview。

- 1.0.x 接收缺陷、安全、数据完整性与恢复修复，处理维持原有工作流所必需的操作系统和打包兼容问题。数据损坏、隐私越界、误粘贴、错误签名或升级、必发平台缺包均会阻止发布。
- 不再增加功能或进行破坏性变更。可以维护内部 RPC、FFI、渲染、构建与打包实现。需要调整冻结依赖时，一并复核版本、模块摘要、MyGo 补丁和原有消费者，重验相关升级路径并在发布说明中写明影响。没有固定发版周期。
- 普通故障请使用 [Bug 表单](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml)，注明最后可用版本、系统、处理器架构、安装包和桌面会话。请用合成数据复现，安全或隐私漏洞请[私下报告](SECURITY.md#私下提交漏洞)。候选期继续接收建议，关闭入口不影响已有反馈。

## 1.0 发布检查 · Release checklist

1. **RC** — Keep the feature form. Run the complete matrix against the exact candidate. Observe restart, resume, background operation and upgrades for 3–7 days, recording hardware gaps separately. / 候选期保留功能表单。用候选提交执行完整验收，建议日常观察 3–7 天，记录重启、睡眠唤醒、后台运行、升级和未覆盖设备。
2. **Final** — On the 1.0.0 final preparation commit, run `git rm -- .github/ISSUE_TEMPLATE/feature_request.yml` and retain `bug_report.yml`, private reporting and the installation link. Check the default branch’s issue chooser. / 只在 1.0.0 正式版准备提交移除功能请求表单。保留缺陷、私下报告与安装帮助入口，在默认分支确认反馈页面。
3. **Gate** — `dzc-dev version check v1.0.0` checks the reviewed dependency set and fails if the form remains. The command is read-only. Repeat source, install, signature, seal and channel verification with the final binaries. / 版本检查只读核对依赖和表单状态。正式包独立执行源码、安装、签名、封存和通道验收。详见[发布步骤](docs/ci.md)与[分版记录](docs/verification-v0.5.md)。
