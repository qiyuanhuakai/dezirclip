# Reporting a vulnerability · 安全报告

**[Report a vulnerability privately on GitHub](https://github.com/qiyuanhuakai/dezirclip/security/advisories/new)**

Use this form if a problem might expose clipboard contents, bypass a permission check, install an untrusted update, or damage a profile. Keep the report private while maintainers investigate. For ordinary defects, use the [bug form](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml).

1. Identify the release, package, processor, operating system and desktop session. Describe the expected boundary and what happened.
2. Reproduce with invented text or generated images and an empty test profile. Give the minimum steps, prerequisites and impact. Include a suggested fix or regression test if you have one.
3. Keep real history, databases, recovery directories, signing keys, clipboard images, IPC grants, passwords and system keyring material off GitHub, including private reports. Redact home directories, target applications, file paths, window titles and identifiers in logs. A cropped screenshot can still reveal content behind a transparent window.

Check [compatibility](COMPATIBILITY.md) before testing another version. Close all clients before restoring a backup to a separate directory. Keep the original OS key. A release signature does not authorize the app to control other applications or record the screen. See [privacy and permissions](PRIVACY.md).

## 私下提交漏洞

**[打开 GitHub 私密漏洞报告](https://github.com/qiyuanhuakai/dezirclip/security/advisories/new)**。涉及历史泄露、权限越界、安装更新或资料损坏风险时，请先通过该入口联系维护者，暂缓公开复现细节。普通故障可用 [Bug 表单](https://github.com/qiyuanhuakai/dezirclip/issues/new?template=bug_report.yml)。

请提供版本、安装包类型、系统、处理器、桌面会话、出现问题的条件、预期权限和实际影响。尽量用空白测试资料、虚构文本或合成图片复现。

即使在私密报告中，也请勿附上实际历史库、恢复目录、私钥、口令、IPC 授权、钥匙串内容或真实剪贴板图片。请先清除日志和截图中的个人信息、文件路径、应用名、标题和标识符。透明窗口后面的内容也可能被截入图片。恢复前请阅读[数据安全说明](docs/data-safety.md)。
