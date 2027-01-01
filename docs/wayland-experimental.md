# 原生 Wayland 兼容性

Wayland 剪贴板后端与窗口 Surface 是独立能力。后端使用原生 Unix socket 和官方生成的 Wayland 协议绑定；不启动 `wl-copy`、`wl-paste`、`xclip`、`xsel` 或 `xdotool`，不以 XWayland 连接代替原生 Wayland 能力。

## 功能可用范围

先查阅 [Wayland 上需要另装什么](../README.zh-CN.md#wayland-上需要另装什么)，按桌面和所需功能选择扩展、门户后端及可选工具。

从 v0.3.0-beta.15 起，启用应用排除列表时，Wayland 上的自动记录会暂停。Data Control 和 GNOME 扩展都不能可靠提供来源应用。历史窗口和隐私设置会说明暂停原因。若要保留排除列表，请勿为了启用监听而删除它。暂时跳过的内容不会补录。

保存快捷键时，桌面可能只批准一部分按键或分配其他组合。应用会在设置页标出尚未确认的按键和桌面改派的组合，用户保存的首选按键仍会保留。

| 功能 | 限制来源 | DezirClip 当前行为 |
| --- | --- | --- |
| 后台记录与读写剪贴板 | [核心 Wayland 协议](https://wayland.freedesktop.org/docs/html/apa.html#protocol-spec-wl_data_device) 按键盘焦点交付剪贴板。 | 应用优先使用 ext 或 wlr Data Control。GNOME 用户可[启用扩展](#gnome-扩展)自动记录新复制的内容。缺少后台写入时，仍可在前台窗口复制。 |
| 自动识别剪贴板来源及应用图标 | 当前使用的 Data Control 协议提供 MIME 及内容，未公开所有者的应用身份。前台窗口身份也不能代表剪贴板所有者。 | 应用对原生 Wayland 捕获不猜测来源。无法据此自动补应用图标或执行按来源应用匹配的规则。 [ext Data Control](https://gitlab.freedesktop.org/wayland/wayland-protocols/-/blob/main/staging/ext-data-control/ext-data-control-v1.xml) |
| 快捷键在其他应用前台时生效 | 取决于桌面的 GlobalShortcuts 门户及实际批准的键盘绑定。 | 应用已接入该门户。桌面没有开放或授权绑定时，可以用对应的启动命令绑定系统快捷键。 [GlobalShortcuts 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html) |
| 隐私会话快捷键 | Wayland 下需要桌面提供 GlobalShortcuts 门户，并授权相应的键盘绑定。 | 应用可在隐私设置中录入首选组合键，启动后台后恢复已保存的绑定。门户不可用或未授权时，仍可在系统快捷键里绑定 `--toggle-privacy`。Windows 和 X11 继续由 Host 注册。 [GlobalShortcuts 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html) |
| 点击历史后自动粘贴及顺序粘贴 | 普通 Wayland 客户端无法直接向其他窗口注入按键或强制恢复焦点。RemoteDesktop 门户能按授权向桌面会话发送按键，目标窗口和控件仍须由应用单独确认。DezirClip 尚未接入该输入适配器。 | 应用已接入 AT-SPI。匹配到重新获得焦点的可编辑控件时可请求粘贴，顺序模式可插入纯文本。目标不支持时保留手动粘贴。 [RemoteDesktop 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.RemoteDesktop.html) |
| 贴边收起和浮层置顶 | 普通 xdg-shell 顶层窗口由合成器布局。浮层需要 Layer Shell 扩展及可用的 GTK 接入。 | 应用已接入 Layer Shell。缺少它时，普通窗口仍可打开，主窗口和双环的贴边收起不可用。窗口「固定」仍可控制应用是否在失焦后隐藏。 [xdg-shell](https://gitlab.freedesktop.org/wayland/wayland-protocols/-/blob/main/stable/xdg-shell/xdg-shell.xml) |
| 历史主窗口跟随鼠标位置呼出 | 普通窗口拿不到窗口外的全局指针坐标。有 Layer Shell 时，可以让合成器选择输出，并读取临时浮层内的指针坐标。 | 历史主窗口已接入这条路径。缺少 Layer Shell 时隐藏开关。 [核心指针协议](https://wayland.freedesktop.org/docs/html/apa.html#protocol-spec-wl_pointer) |
| 全屏和区域截图 | 取决于系统 Screenshot 门户及用户授权。Wayland 另有图像捕获扩展，DezirClip 当前未直接接入这些扩展。 | 应用已接入系统截图门户。缺少后台剪贴板写入时，可以按历史保留设置保存已授权的截图。 [Screenshot 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.Screenshot.html) |
| 静默启动与管理员重启 | 属于应用启动策略及操作系统集成。 | 应用在 Wayland 主动启动时显示主窗口。登录自启动或显式后台启动仍可用。「以管理员身份重启」是 Windows 操作。 |

「关于 → 构建详情」展示当前会话的剪贴板访问方式。缺少 Data Control、桌面拒绝访问和应用配置禁用会分别提示。来源身份的协议限制与未接入 RemoteDesktop 输入的说明各自显示。命令 `dzc capabilities --json` 对这两项分别返回 `protocol_limit` 和 `adapter_unavailable`。

## GNOME 扩展

Fedora Workstation 等使用 GNOME Wayland 的桌面通常不提供 Data Control。随包提供可选的 GNOME Shell 扩展。扩展有权读取剪贴板，默认不安装、不启用。请先安装带有此功能的 DezirClip。单独安装扩展无法为旧版应用增加接收功能。

1. 点击主窗口「保存当前剪贴板」旁的「自动记录」，或打开「设置 → 剪贴板设置 → GNOME 后台记录」。阅读权限说明后选择「安装并启用」。取消确认不会写入扩展。扩展只为本机当前账户安装，无需终端、Python、联网或管理员权限。
2. 如果显示「待重新登录」，保存工作，注销并重新登录 GNOME，再打开 DezirClip。应用不会替你注销。等待期间可以手动保存，也可以在设置中「取消启用」。如果 GNOME 全局停用了用户扩展，请先在系统的「扩展」应用中检查总开关。DezirClip 不会替你修改总开关。
3. 在其他应用中新复制一段文字。连接成功后，「保存当前剪贴板」自动隐藏，历史中会出现新记录。启用前已经复制的内容不会补录。
4. 在同一设置项中点「停用扩展」可恢复手动模式。对于 GNOME 已识别的版本，重新点「启用扩展」即可生效。也可在系统的「扩展」应用中移除。遇到内容不同的同名扩展时，应用会提醒检查并保留原件。

**AppImage** 使用相同入口，无需解包。首次授权时，应用会登记当前版本的可执行文件摘要。更换软件版本后，如果提示更新授权，请确认新版本可信，再从设置中选择「更新扩展」并按提示重新登录。

扩展只监听 CLIPBOARD，忽略 PRIMARY、带密码提示的格式及 Mutter 在来源退出后重新提供的副本。扩展不保存历史。它只向当前会话已核验的 DezirClip 后端发送类型和变化序号，正文按需通过匿名文件描述符传递。系统锁屏、扩展停用或后端退出时断开监听。DezirClip 的隐私会话、内容过滤、文件及富文本开关仍生效。扩展不提供后台写入、来源应用识别、全局热键或自动输入权限。

已配置环境变量 `DEZIRCLIP_WAYLAND_SEAT`、合成器拒绝访问，或显式禁用监听时，程序不会改走 GNOME 扩展。若需保留扩展并单独禁用该适配器，可在启动后端前把 `gnome_clipboard` 加入 `DEZIRCLIP_DISABLE_LINUX_SERVICES`。`dzc service status --json` 中的 `capture_owner` 反映后端实际监听状态，`dzc capabilities --json` 描述命令自身探测到的桌面能力。

## GNOME 托盘和退出

GNOME Shell 默认不显示第三方托盘图标。需要图标时，在「软件」中安装 [Extension Manager](https://flathub.org/apps/com.mattjakeman.ExtensionManager)，在其「浏览」页搜索 [AppIndicator and KStatusNotifierItem Support](https://extensions.gnome.org/extension/615/appindicator-support/)。确认「已安装」中的总开关和这个扩展已开启，并在 DezirClip 的常规设置里关闭「隐藏托盘图标」。托盘扩展与读取剪贴板的扩展相互独立。

没有托盘时，可从应用列表再次打开隐藏的窗口。在原生 Wayland 上，可以用「设置 → 常规设置 → 退出 DezirClip」结束应用。

## 透明度

主窗口背景与预览透明度分别保存。升级时若从未单独保存过预览值，沿用升级前实际显示的值作为初始值。原生 Wayland 使用云母或亚克力且没有系统背板时，默认 65% 对应的底色不透明度分别约为 94% 和 87%，两个滑块仍可独立调至 0% 或 100%。自定义背景保留原来的透明度规则。

## 后端与所有权

`dzc_platform::wayland::WaylandClipboardBackend` 首先连接实际会话、枚举 registry，再优先绑定 `ext_data_control_manager_v1` v1；只有缺少该接口时才绑定 `zwlr_data_control_manager_v1`（最高 v2，CLIPBOARD 也支持 v1）。不使用需要 Surface 焦点的 `wl_data_device` 作为后台降级。

报告包含实际 advertised/bound 协议版本、seat global/name/version 和 data device 完成往返协商的状态。默认选择 global ID 最小的 seat；多 seat 用户可通过 `DEZIRCLIP_WAYLAND_SEAT` 指定实际名字。协议没有提供来源应用身份，因此不将当前 X11 活动窗口当作 Wayland selection owner。

`permission=data_device_negotiated` 表示本次创建 data device 和往返已经成功，不保证权限永久有效。设备 `finished`、选中 seat/manager 被移除、断线或协议错误会结束监听。连接失败、缺协议、无 seat 和权限撤销分别返回稳定错误，不回退到 XWayland，也不包含正文或环境变量原文。

后端只处理 CLIPBOARD。每次 selection 保留其原生 offer 和 MIME 清单，读请求始终使用同一个 offer，不在不同 owner 之间拼接正文。Data Control 监听向适配层传递递增序号；需要的正文由捕获读取器按需获取。KDE `x-kde-passwordManagerHint` 可以先独立读取，最多64字节；没有该 MIME 与读取失败是不同状态。

传输使用有界 pipe、非阻塞 I/O 和三秒上限；单次读取/写入总预算64MiB，最多128个 MIME，每个 MIME 名最多256字节。来源未应答、超时、超限和不支持的 MIME 均明确拒绝。写入就绪回调在合成器处理 `set_selection` 的往返之后执行；供数循环持续到所有权被替换、显式取消或连接断开，调用返回不代表可以立即销毁 selection owner。

已研究 [wl-clipboard-rs0.9.4](https://docs.rs/wl-clipboard-rs/0.9.4/wl_clipboard_rs/)。其 watch offer 借用整个 watcher，copy 的 prepared owner 无取消句柄，不能直接满足共享捕获 Host 的有界停止/确认就绪契约。本后端复用同系列 `wayland-client` 和官方生成的 [ext-data-control XML](https://gitlab.freedesktop.org/wayland/wayland-protocols/-/blob/main/staging/ext-data-control/ext-data-control-v1.xml) / [wlr-data-control XML](https://gitlab.freedesktop.org/wlroots/wlr-protocols/-/blob/master/unstable/wlr-data-control-unstable-v1.xml)，不复制协议 wire 编解码器。

## 可取消捕获订阅

`capture::subscribe_clipboard(callback)` 返回拥有 worker 的 `ClipboardSubscription`；调用 `wait_ready(timeout)` 后才能认为监听已经激活。启动失败/超时仍保留 handle。

`stop()` 通知原生循环并等待清理、join，最多等待五秒。没有确认退出会返回 `ClipboardStopNotConfirmed`，保留 handle 供再次停止；捕获 Host 在此期间必须继续持有捕获所有权锁。`is_stopped()` 只在实际 join 后为真。Drop 尝试停止，不能替代 Host 的显式确认和持锁顺序。

- Windows：仅给本订阅拥有的 message-only window 发停止消息，清理 listener 后销毁窗口。
- X11：XFixes 连接 fd 与私有取消 socket 一起阻塞等待。原有100ms轮询降级仍可被立即唤醒停止。
- Wayland：同样用私有取消 socket 唤醒协议事件循环。

`DEZIRCLIP_DISABLE_LINUX_SERVICES`（兼容 `TIEZ_DISABLE_LINUX_SERVICES`）的 `clipboard_listener` 或 `all` 可关闭监听；Wayland 后端另支持 `wayland_clipboard`。未启用捕获时不增加常驻 worker。

## 客户端与桌面降级

CLI、直接链接的 Core 客户端和 GUI 根据运行时会话选择同一原生后端。`capabilities --json` 与 GUI `get_platform_capabilities` 查询实际 registry/seat/data device；即使存在 DISPLAY，Wayland 会话也不会改用 X11 的剪贴板、来源身份或按键注入。只有一次性继承的 WAYLAND_SOCKET 且没有可重连 WAYLAND_DISPLAY 时，返回 `WaylandInheritedSocketUnavailable`，不会在探测时消耗该 fd 后宣称可用。

能力报告中的 `experimental` 兼容字段为 `false`。剪贴板读写、后台监听、全局快捷键和截图的实际可用性分别由各项能力报告。设置页区分通过 Data Control 读写剪贴板和在前台窗口复制、保存，并在探测到截图门户时显示截图说明。

`runtime::EmbeddedClipboardWriter` 持有进程内 selection owner，供已有 Host/Service 注入 Core ClipboardService；`stop()` 成功确认其 owner 退出，后续 write 被拒绝。它不运行 current_exe 的隐藏子命令。独立 dzc 命令仍通过其明确的 clipboard-owner 子进程保留 selection；正文只经 stdin 传输，不进入 argv。默认 `write()` 保留监听入库；已有历史记录的复制显式使用 `write_suppressing_recapture()`，GUI 则传播既有 `mark_as_self_copy` 意图。只有该意图才加私有进程 MIME，避免普通历史复制重复；生成文本/OCR 不会被无条件过滤，仍经过 Core 隐私 ticket 和 epoch 检查。标记不能当隐私许可。新 owner 协商失败保留原 owner；显式停止不以 Drop 代替确认。

受保护的文本、HTML、图像与文件复制保留 Core 原始许可，在同一个 Wayland offer 中附带 KDE secret。许可不会编码为 MIME 正文；每次发送及每段 pipe 写入前重新检查数据库身份与隐私 epoch。隐私撤销同步停止并 join 本进程持有的私有 owner，未确认退出必须报错并保留 handle；不按名称寻找或终止其他进程。GUI 的受保护复制使用长期保留的进程内 writer，不把图形程序当作 dzc 子命令启动。服务显式持有自己的 writer，独立 CLI 继续使用其专用子进程。

受保护文件只导出 kernel-owned 文件句柄，owner 保留句柄至撤销、替换或停止。Wayland 私有 owner 与 X11 文件 owner 在每次供数前检查许可，另以100ms边界检查撤销/最多五分钟存活期；普通监听和普通 owner 不因此增加轮询。X11 文件使用受限的 URI/KDE secret/TARGETS owner，避免通用库 canonicalize memfd URI。X11 的文本、HTML 与图像仍使用原生库提供同 offer secret，由 Host 同步撤销其进程内 owner。已获得文件句柄的外部读取者可以完成现有读取，撤销阻止新的打开；不能宣称撤回其他应用已读取的字节。

GUI 普通与受保护 Wayland 复制使用同一个长期 owner；Windows/X11 既有多格式写入在替换前只关闭本 GUI 之前的私有 selection。Linux 文件导出直接归实际 Wayland/X11 selection worker 所有，外部原生客户端替换、自然取消或断线退出时，先关闭该 scoped export 再通知 worker 完成，不需要后续显式 stop、epoch 变化或等待五分钟期限。关闭失败仍保留原 owner/export 及 ACTIVE 跟踪，显式停止可重试；不关闭其他 writer 或外部编辑器的导出。隔离 wlr、ext 和 Xvfb 回归均覆盖私有文件 A 被普通内容替换后旧 URI 无法新打开，及独立原生客户端替换后相同边界；既有 reader 已持有的句柄不在撤回承诺内。

捕获读取器在正文前读取同一 offer 的 KDE hint，交给 Core 隐私预检；明确 secret 直接跳过。Windows/X11 使用各自受限预检，X11 缺少足够 selection 跟踪证据时不会把空结果当作完整检查。Wayland 上点击历史卡片仍保留当前搜索和记录。能确认原输入控件时，窗口交还焦点后尝试粘贴，其他情况下可使用系统剪贴板。

发现 AT-SPI 的活动窗口后，DezirClip 检查其中的可编辑控件。探测失败仍可打开历史或快速粘贴，复制后手动粘贴。无法确认之前的操作结果时请先查看目标输入框，避免重复插入。

## 原生桌面入口

系统包在应用菜单中提供 DezirClip，也可以运行 `dezirclip-mygo`。没有 GlobalShortcuts 门户或未授权时，在系统设置中绑定下列命令。使用 AppImage 时，将程序名换成有执行权限的完整文件路径。

| 命令 | 作用 |
| --- | --- |
| `dezirclip-mygo --show` | 唤出历史主窗口 |
| `dezirclip-mygo --quick-paste` | 打开或关闭快速粘贴 |
| `dezirclip-mygo --paste-next` | 请求顺序粘贴的下一项 |
| `dezirclip-mygo --toggle-privacy` | 切换隐私会话 |

列表、单环和双环都可从应用内打开。左右或顶部贴靠后收展需要 Layer Shell。主窗口的固定按钮允许窗口失焦后保持可见，系统置顶由合成器决定。确认选区截图、快捷键及其他门户请求时请核对申请者。快捷键是否生效以桌面实际分配为准。

## 主流桌面后台记录验证

[0.5 发行验收](verification-v0.5.md)记录了隔离会话下的测试范围。[0.4 的实测记录](verification-v0.4.md)保留了当时的设备和系统版本。不同桌面的扩展和门户列表见[安装说明](../README.zh-CN.md#wayland-上需要另装什么)。旧版 GNOME、KWin、Sway 和 Tauri 的实测记录保存在 [0.3.3 文档](https://github.com/qiyuanhuakai/dezirclip/blob/v0.3.3/docs/wayland-experimental.md#原生桌面入口)。

## 原生协议验收

[隔离测试环境](../scripts/native-wayland-fixture/README.md)覆盖独立的剪贴板发送与接收、协议可用性和错误回退。测试不会替用户开放门户权限。请用自己的桌面确认实际批准的快捷键、自动记录和目标输入框。
