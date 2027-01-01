# Maintenance policy · 维护政策

**0.5 is a transition series.** [0.5.0](docs/releases/v0.5.0.md#dezirclip-050-in-english) is the stable transition release. It keeps the existing Native data format and prepares the project for long-term maintenance. The [compatibility contract](COMPATIBILITY.md) records the formats and interfaces that existing users rely on. The [verification record](docs/verification-v0.5.md) distinguishes candidate tests from published package checks and tests that need specific hardware.

At 1.0, DezirClip freezes features and breaking changes. The 1.0.x line accepts defect and security fixes, data integrity repairs and changes required to keep existing workflows working on supported systems. Reproducible problems with a specific package or desktop session are in scope. Development tools, rendering internals and private desktop RPCs may change while the public contract stays intact. There is no fixed release schedule.

Use [the bug form](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml) for ordinary defects or [private reporting](SECURITY.md) for vulnerabilities. Feature requests remain open during the transition. The feature request form closes when maintenance begins.

## 维护范围

[0.5.0](docs/releases/v0.5.0.md) 是进入维护期前的过渡正式版。日常使用请选择 Stable。[兼容约定](COMPATIBILITY.md)列出历史数据、公开接口与升级边界。[验证记录](docs/verification-v0.5.md)区分当前候选版、正式版和需要特定设备的验收。

从 1.0 起冻结新功能和破坏性变更。1.0.x 接收缺陷修复、安全问题、数据完整性修复，以及为了让原有操作继续可用而必需的系统兼容改动。内部实现和开发工具可继续维护。没有固定的发版周期。

过渡期间仍可提建议，进入维护期时关闭新功能表单。普通故障请使用 [Bug 表单](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml)，涉及安全和隐私的问题请[私下报告](SECURITY.md)。
