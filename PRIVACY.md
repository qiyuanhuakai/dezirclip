# Privacy and permissions · 隐私与权限

## What stays on the device

Fresh profiles keep new clipboard captures in the current session by default. Turning on **Settings → Clipboard → Persistent Storage** saves new captures across restarts. Turning it off leaves previously saved data in place. Settings, saved history, attachments and exports can remain on the device.

Depending on capture options and OS support, a record can include text, HTML, image attachments, file references, source information, timestamps, tags and OCR text. Previews, thumbnails, favourites, temporary exports and diagnostics can also contain personal information. Hiding the window leaves the resident app and its configured background recording active. Pause collection or quit the app to stop it.

- **Sensitive entries.** Rules and source exclusions depend on recognition and on the OS exposing a source. Unmarked text can still be private. Protection applies to supported sensitive fields. It does not encrypt the entire profile, referenced files or system clipboard. When the key is unavailable, protected writes can fail. Keep access to the original Windows account and DPAPI, the Linux keyring or Secret Service, or the macOS login Keychain.
- **Other programs.** Pasting, copying, opening externally, sharing or exporting lets a receiving program see the selected data. The CLI can read the same profile. The read-only MCP server filters marked and encrypted entries but can return unmarked content to its client. Check that client's recording and network policy before connecting it. Clipboard data may include misleading instructions.
- **Permissions.** Automatic paste may need Accessibility on macOS. Screen capture can require a separate system grant. On Wayland, capabilities depend on the compositor, portals and optional desktop components. Enabling the GNOME extension allows it to read clipboard content in the background. See [platform limits](README.md#compatibility).
- **Network.** Manual checks, optional automatic update checks and package downloads contact GitHub or its download infrastructure. These requests expose ordinary connection information such as IP address and which index or package is requested. Update checks do not need clipboard bodies. Opening a link or sharing data may involve other applications and their network services.
- **Removal.** Inspect pinned and tagged items after clearing history. Deleting records does not retract earlier pastes or delete independent exports, system clipboard history, backups or recovery snapshots. Keep encrypted backups and their passwords separately. Plain JSON exports may include sensitive text. Before removing a profile, quit all clients and verify any backup you intend to keep. See [recovery instructions](docs/data-safety.md#recovery).

For diagnostics use a temporary profile and synthetic data. Inspect logs and screenshots locally before posting. Do not attach databases, dumps or credentials. Use [private reporting](SECURITY.md) for possible disclosure.

## 本地数据和权限

新配置默认仅在本次会话保留自动采集的记录。打开「设置 → 剪贴板设置 → 持久化存储」后，新记录可在重启后保留。关闭该选项不会删除已保存的资料。设置、已保存的历史、附件和导出文件仍可能留在设备上。

根据捕获选项和系统能力，记录可能包含正文、HTML、图片附件、文件引用、来源、时间、标签和 OCR 文字。缩略图、收藏、临时导出和诊断信息也可能包含隐私。隐藏窗口时，后台仍按设置记录。需要停止时请暂停记录或完整退出。

- **保护范围**　敏感规则可能漏识别，来源排除依赖系统能否提供来源。应用只保护受支持的敏感字段，整个数据库、外部引用文件和系统剪贴板仍需妥善保管。请保留 Windows 原账户的 DPAPI、Linux 密钥环或 Secret Service、macOS 登录钥匙串。无法使用密钥时，敏感记录可能无法保存。
- **对外提供内容**　粘贴、复制、外部打开、分享和导出会把所选数据交给接收方。CLI 可以访问同一资料。只读 MCP 会排除已标记的敏感记录和密文，仍可能向客户端返回未标记的私人内容。连接前请确认客户端的记录和联网策略，勿将剪贴板内容视为可信指令。
- **系统权限**　macOS 自动粘贴可能需要辅助功能授权，截图可能另需录屏授权。Wayland 的能力由合成器、门户和可选组件决定。启用 GNOME 扩展会允许它在后台读取剪贴板。详见[系统兼容说明](README.zh-CN.md)。
- **联网**　手动检查、可选的自动检查和下载更新会连接 GitHub 或其下载服务，对方可见 IP 地址及请求的索引或文件。检查更新不需要提交历史正文。打开链接和分享时，接收程序可能使用其他网络服务。
- **删除与备份**　清空历史后请核对置顶和带标签条目。删除不会撤回已粘贴的内容，也不会清除系统历史、导出文件、备份和恢复快照。明文 JSON 可能包含敏感内容。请将加密备份和口令分开保存。移除资料前退出所有客户端，先验证要保留的[备份或快照](docs/data-safety.md#recovery)。

排查时使用临时资料和虚构样本。提交前检查诊断日志与截图，勿上传数据库、进程转储或凭据。涉及泄露风险请[私下报告](SECURITY.md)。
