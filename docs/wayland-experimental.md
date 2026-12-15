# 原生 Wayland 兼容性

Wayland 剪贴板后端与窗口 Surface 是独立能力。后端使用原生 Unix socket 和官方生成的 Wayland 协议绑定；不启动 `wl-copy`、`wl-paste`、`xclip`、`xsel` 或 `xdotool`，不以 XWayland 连接代替原生 Wayland 能力。

## 功能可用范围

先查阅 [Wayland 上需要另装什么](../README.zh-CN.md#wayland-上需要另装什么)，按桌面和所需功能选择扩展、门户后端及可选工具。

从 v0.3.0-beta.15 起，启用应用排除列表时，Wayland 上的自动记录会暂停。Data Control 和 GNOME 扩展都不能可靠提供来源应用。历史窗口和隐私设置会说明暂停原因。若要保留排除列表，请勿为了启用监听而删除它。暂时跳过的内容不会补录。

保存快捷键时，桌面可能只批准一部分按键或分配其他组合。两个前端都会在设置页标出尚未确认的按键和桌面改派的组合，用户保存的首选按键仍会保留。

| 功能 | 限制来源 | DezirClip 当前行为 |
| --- | --- | --- |
| 后台记录与读写剪贴板 | [核心 Wayland 协议](https://wayland.freedesktop.org/docs/html/apa.html#protocol-spec-wl_data_device) 按键盘焦点交付剪贴板。 | 两端优先使用 ext 或 wlr Data Control。GNOME 用户可[启用扩展](#gnome-扩展)自动记录新复制的内容。缺少后台写入时，仍可在前台窗口复制。 |
| 自动识别剪贴板来源及应用图标 | 当前使用的 Data Control 协议提供 MIME 及内容，未公开所有者的应用身份。前台窗口身份也不能代表剪贴板所有者。 | 两端对原生 Wayland 捕获不猜测来源。无法据此自动补应用图标或执行按来源应用匹配的规则。 [ext Data Control](https://gitlab.freedesktop.org/wayland/wayland-protocols/-/blob/main/staging/ext-data-control/ext-data-control-v1.xml) |
| 快捷键在其他应用前台时生效 | 取决于桌面的 GlobalShortcuts 门户及实际批准的键盘绑定。 | 两端已接入该门户。桌面没有开放或授权绑定时，可以用对应的启动命令绑定系统快捷键。 [GlobalShortcuts 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html) |
| 隐私会话快捷键 | Wayland 下需要桌面提供 GlobalShortcuts 门户，并授权相应的键盘绑定。 | 两端可在隐私设置中录入首选组合键，启动后台后恢复已保存的绑定。门户不可用或未授权时，仍可在系统快捷键里绑定 `--toggle-privacy`。Windows 和 X11 继续由 Host 注册。 [GlobalShortcuts 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html) |
| 点击历史后自动粘贴及顺序粘贴 | 普通 Wayland 客户端无法直接向其他窗口注入按键或强制恢复焦点。RemoteDesktop 门户能按授权向桌面会话发送按键，目标窗口和控件仍须由应用单独确认。DezirClip 尚未接入该输入适配器。 | 两端已接入 AT-SPI。匹配到重新获得焦点的可编辑控件时可请求粘贴，顺序模式可插入纯文本。目标不支持时保留手动粘贴。 [RemoteDesktop 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.RemoteDesktop.html) |
| 贴边收起和浮层置顶 | 普通 xdg-shell 顶层窗口由合成器布局。浮层需要 Layer Shell 扩展及可用的 GTK 接入。 | 两端已接入 Layer Shell。缺少它时，普通窗口仍可打开，主窗口和双环的贴边收起不可用。窗口「固定」仍可控制应用是否在失焦后隐藏。 [xdg-shell](https://gitlab.freedesktop.org/wayland/wayland-protocols/-/blob/main/stable/xdg-shell/xdg-shell.xml) |
| 历史主窗口跟随鼠标位置呼出 | 普通窗口拿不到窗口外的全局指针坐标。有 Layer Shell 时，可以让合成器选择输出，并读取临时浮层内的指针坐标。 | Tauri 和 MyGo 的历史主窗口已接入这条路径。缺少 Layer Shell 时隐藏开关。 [核心指针协议](https://wayland.freedesktop.org/docs/html/apa.html#protocol-spec-wl_pointer) |
| 全屏和区域截图 | 取决于系统 Screenshot 门户及用户授权。Wayland 另有图像捕获扩展，DezirClip 当前未直接接入这些扩展。 | 两端已接入系统截图门户。缺少后台剪贴板写入时，可以按历史保留设置保存已授权的截图。 [Screenshot 门户](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.Screenshot.html) |
| 静默启动与管理员重启 | 属于应用启动策略及操作系统集成。 | 两端在 Wayland 主动启动时显示主窗口。登录自启动或显式后台启动仍可用。「以管理员身份重启」是 Windows 操作。 |

两端的「关于 → 构建详情」展示当前会话的剪贴板访问方式。缺少 Data Control、桌面拒绝访问和应用配置禁用会分别提示。来源身份的协议限制与未接入 RemoteDesktop 输入的说明各自显示。命令 `dzc capabilities --json` 对这两项分别返回 `protocol_limit` 和 `adapter_unavailable`。

## GNOME 扩展

Fedora Workstation 等使用 GNOME Wayland 的桌面通常不提供 Data Control。MyGo Native 和 Tauri 共用同一个可选扩展。扩展有权读取剪贴板，默认不安装、不启用。请先安装带有此功能的 DezirClip。单独安装扩展无法为旧版应用增加接收功能。

1. 点击主窗口「保存当前剪贴板」旁的「自动记录」，或打开「设置 → 剪贴板设置 → GNOME 后台记录」。阅读权限说明后选择「安装并启用」。取消确认不会写入扩展。两个版本都自带扩展，只为本机当前账户安装，无需终端、Python、联网或管理员权限。
2. 如果显示「待重新登录」，保存工作，注销并重新登录 GNOME，再打开 DezirClip。应用不会替你注销。等待期间可以手动保存，也可以在设置中「取消启用」。如果 GNOME 全局停用了用户扩展，请先在系统的「扩展」应用中检查总开关。DezirClip 不会替你修改总开关。
3. 在其他应用中新复制一段文字。连接成功后，「保存当前剪贴板」自动隐藏，历史中会出现新记录。启用前已经复制的内容不会补录。
4. 在同一设置项中点「停用扩展」可恢复手动模式。对于 GNOME 已识别的版本，重新点「启用扩展」即可生效。也可在系统的「扩展」应用中移除。遇到内容不同的同名扩展时，应用会提醒检查并保留原件。

**AppImage** 使用相同入口，无需解包。首次授权时，应用会登记当前版本的可执行文件摘要。更换软件版本后，如果提示更新授权，请确认新版本可信，再从设置中选择「更新扩展」并按提示重新登录。

扩展只监听 CLIPBOARD，忽略 PRIMARY、带密码提示的格式及 Mutter 在来源退出后重新提供的副本。扩展不保存历史。它只向当前会话已核验的 DezirClip 后端发送类型和变化序号，正文按需通过匿名文件描述符传递。系统锁屏、扩展停用或后端退出时断开监听。DezirClip 的隐私会话、内容过滤、文件及富文本开关仍生效。扩展不提供后台写入、来源应用识别、全局热键或自动输入权限。

已配置环境变量 `DEZIRCLIP_WAYLAND_SEAT`、合成器拒绝访问，或显式禁用监听时，程序不会改走 GNOME 扩展。若需保留扩展并单独禁用该适配器，可在启动后端前把 `gnome_clipboard` 加入 `DEZIRCLIP_DISABLE_LINUX_SERVICES`。`dzc service status --json` 中的 `capture_owner` 反映后端实际监听状态，`dzc capabilities --json` 描述命令自身探测到的桌面能力。

## GNOME 托盘和退出

GNOME Shell 默认不显示第三方托盘图标。需要图标时，在「软件」中安装 [Extension Manager](https://flathub.org/apps/com.mattjakeman.ExtensionManager)，在其「浏览」页搜索 [AppIndicator and KStatusNotifierItem Support](https://extensions.gnome.org/extension/615/appindicator-support/)。确认「已安装」中的总开关和这个扩展已开启，并在 DezirClip 的常规设置里关闭「隐藏托盘图标」。托盘扩展与读取剪贴板的扩展相互独立。

没有托盘时，可从应用列表再次打开隐藏的窗口。在原生 Wayland 上，两端都可以用「设置 → 常规设置 → 退出 DezirClip」结束应用。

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

两端发现 AT-SPI 的活动窗口后立即检查其中的可编辑控件。查询阶段共用 160 毫秒预算，D-Bus 调用使用剩余时限。Tauri 唤起主窗口时在后台探测目标，同时准备历史列表和指针定位。探测超时仍会显示窗口，之后可以手动粘贴。取消唤起或提交了更新的请求时，旧探测结果会丢弃。

## 原生桌面入口

在 Wayland 桌面主动启动 Tauri 会显示主窗口。已有后台实例时，再次启动会唤起该实例。使用 `--autostart` 或 `--minimized` 仍可进入后台。隔离 Sway 中禁用 XWayland 后，发布版 `v0.3.0-alpha.1` 的 Arch 包复现了普通启动不显示窗口，修正后的构建通过了普通启动和二次唤起。原生 KWin 5.27 虚拟桌面也验证了 Tauri 主界面渲染和打开设置。

两端在 Wayland 的常规设置中显示「开机自启动」，隐藏仅在 Windows 与 X11 普通启动时适用的「静默启动」。

在支持 Layer Shell 的 Wayland 桌面，两端的主窗口以无原生标题栏的浮层打开，从任务切换列表隐藏，并由合成器置于普通窗口之上。启用贴边隐藏后，可将主窗口拖到顶部、左侧或右侧，移开鼠标收为把手，悬浮把手即可唤回。缺少 Layer Shell 时使用无边框的普通 Wayland 窗口，窗口层级和任务栏入口遵循合成器行为。支持贴边收纳时，两端在「常规设置」中显示该开关。

支持 Layer Shell 指针定位时，常规设置中的「跟随鼠标位置呼出」沿用原有偏好。打开隐藏的历史窗口时，窗口会出现在指针下方，屏幕下方空间不足时出现在指针上方。探针未读到指针时保留原位置。唤回贴边窗口或聚焦已显示的窗口时保留窗口位置。

MyGo 在 Wayland 会话中按配置和显示连接复用同一驻留进程。再次从桌面入口启动可唤回主窗口，`--show`、`--settings` 和 `--search` 交给已运行的实例处理，重复传入 `--minimized` 保持现有窗口状态。在 CachyOS 的 KWin 6.8.3 虚拟桌面中验证了这些入口，并确认唤回前后驻留和渲染进程的 PID 一致。原实例退出后可以正常启动新实例。

MyGo 在原生 Wayland 中的普通冷启动也会打开主窗口，即使配置中启用了静默启动，且系统已注册可用的全局快捷键。

在缺少 Data Control 的 GNOME 46 原生 Wayland 会话中，Tauri 和 MyGo 都可正常启动、查看已有记录、打开设置和切换隐私模式。未启用 GNOME 扩展时，Host 等待扩展连接并继续提供历史和设置，状态报告 `native_listener_unavailable`。Sway 的原生监听仍能把独立客户端复制的内容写入历史。显式 `--no-capture` 仍报告 `disabled_by_request`，更新或迁移时会保留这个设置。

没有可用后台监听且未显式禁用记录时，用户可以在获得焦点的主窗口点击「保存当前剪贴板」。两端沿用历史捕获和隐私设置，支持文本、HTML、图像和本地文件。检测到剪贴板所有者变化或主窗口失去焦点时，会放弃本次结果。带 KDE 保护格式的内容在请求正文前跳过，隐私会话不提供此入口。保存不会改写系统剪贴板。历史来源显示为 Wayland，此入口无法识别实际的来源应用，按应用匹配的隐私规则无法据此识别来源。

同一 GNOME 环境中，使用 Linux 安装包内的应用菜单入口验证了首次启动、主窗口隐藏后唤回、空闲回收后重新打开，键盘焦点都进入主窗口。MyGo 让 GTK 使用安装包的 `StartupWMClass`，GNOME 将从命令行打开及唤回的窗口都归入 `DezirClip-MyGo.desktop`。

同一 GNOME 环境中，两端可从具有键盘焦点的窗口复制普通历史记录。Host 按当前实例与隐私 epoch 校验选中项，并沿用原生 MIME 格式转换。独立接收端验证了纯文本、HTML、PNG 和文件 URI。受保护条目仍走可撤销的原生剪贴板路径。前台复制的能力独立于后台监听和自动粘贴。

同一环境中，两端表情面板均可通过前台剪贴板交付表情、符号和收藏图片。独立接收端实测收到原始 UTF-8 字符和 PNG。两端还通过历史右键菜单实际复制了大写转换结果、二维码 SVG 和已有 OCR 文本。前台交付按原条目和隐私 epoch 重新授权。

在 GNOME 46 原生 Wayland 下，两端可将历史中的文件和图片拖到独立 GTK 应用。Tauri 在原生拖放期间保留发起窗口，合成器短暂移走键盘焦点时仍能完成传输。接收端实测读取了带空格和中文的文件路径，以及图片卡片导出的 PNG。按 Esc 取消时接收端未收到文件，源窗口保持可见，原有剪贴板内容保持不变。

Wayland 的主窗口固定按钮可以让窗口在失焦后保持可见，便于从其他应用拖入文件。系统置顶由合成器决定。缺少 Data Control 时，两端将用户拖入的本地文件按「捕获文件」和历史保留配置保存成一条记录，并显示保存提示。相同文件组重复拖入时复用历史记录，隐私会话拒绝保存。

使用独立 GTK 应用，在原生 CachyOS KWin 6.8.3 和 GNOME 46 中验证两端拖入带中文和空格的文件与 PNG。两端均保存为一组，重复拖入复用条目，按 Esc 取消时保留原有历史和剪贴板，隐私模式下不会新增历史。KWin 上还将包含两个文件路径的 URI 列表写入系统剪贴板。GNOME 将内容保存到历史并显示结果。

历史预览使用相对卡片定位的 Wayland 弹出层。在 GNOME 46 和 CachyOS 的 KWin 6.8.3 上，两端均通过悬浮显示、移入预览时保留主窗口键盘焦点、离开后关闭的检查。GNOME 还验证了再次悬浮、切换应用后关闭，以及主窗口靠近右边缘时预览翻到左侧。

如果桌面没有提供全局快捷键门户，两端均可从「设置 → 工具」打开快贴。在 GNOME 46 的原生 Wayland 会话中，两端都通过列表和双环将所选条目复制到剪贴板，收起面板后使用 Ctrl+V 将完整文本粘贴到独立的 GTK 编辑器。双环贴边、收起成把手与再次展开需要桌面提供 Layer Shell。

也可以在系统的自定义快捷键中绑定 `dezirclip --quick-paste`（Tauri）或 `dezirclip-mygo --quick-paste`（MyGo）。首次执行会直接打开快贴，已有后台实例时会由该实例打开或关闭快贴。GNOME 46 实测覆盖两端的列表和双环、关闭快速粘贴时忽略请求，以及面板关闭后在独立 GTK 编辑器中粘贴。

Wayland 桌面提供 GlobalShortcuts 门户时，两端的「隐私」设置可以录入、更换和清除快捷键。原有配置也会提交给门户。桌面负责授权及分配实际按键，Host 负责执行隐私会话切换。缺少门户时，设置会提示系统命令并保留现有配置。

也可将 `dezirclip --toggle-privacy` 或 `dezirclip-mygo --toggle-privacy` 绑定到系统自定义快捷键。冷启动会启动后台并切换隐私会话。已有实例时由同一 Host 完成切换，主窗口保持原有可见状态。

两端也支持把 `--show`、`--search` 和 `--settings` 加到各自的启动命令中。`--show` 打开历史，`--search` 聚焦历史搜索框，即使已关闭默认显示搜索框的设置。`--settings` 直接打开设置，包括已有实例处于后台时。没有全局快捷键门户时，「剪贴板」和「工具」给出对应的系统自定义快捷键命令。

全屏和区域截图从设置发起时调用 [Screenshot Portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.Screenshot.html)，全屏截图直接复制系统批准的图像。支持 Layer Shell 时，全屏截图会在合成器选定的输出上显示缩略图，从中央缩向右下角后消失。浮层不接受鼠标或键盘输入。缺少 Layer Shell 或隐私会话正在运行时，使用不带图像的桌面通知。区域截图将批准的画面按原比例放进选择器，拖选后只复制选区，取消保留剪贴板原值。在禁用 XWayland 的 Sway 1.9、PipeWire 和 xdg-desktop-portal-wlr 0.7.1 中，两端通过了 1280×720 全屏截图、缩略图反馈、输入焦点保留和通知回退，以及 360×190 区域重复截图和取消测试。

截图门户可用时，也可以在系统自定义快捷键中绑定 `dezirclip --screenshot` 或 `dezirclip-mygo --screenshot` 进行全屏截图，将参数换为 `--screenshot-region` 可打开区域选择器。没有 GlobalShortcuts 门户时，「设置 → 工具」显示这两条命令。命令会等剪贴板 Host 就绪，唤起截图时保持历史窗口原有的可见状态。关闭截图设置后，Host 会在请求门户授权前拒绝捕获。

在缺少后台剪贴板写入的 GNOME 46 中，通过门户授权的截图按配置保存到会话历史或磁盘历史，完成后显示「截图已保存到历史」通知。两端实测保存了 1280×800 全屏图像与 300×190 选区，剪贴板没有收到截图。开启隐私会话时，这条仅保存路径会在请求门户授权前停止。

在 CachyOS 的 KWin 6.8.3 虚拟桌面中接入渲染设备并禁用 XWayland。两端通过 KDE 门户完成授权，将 1280×800 全屏截图写入剪贴板。原生协议记录确认浮层持续绘制、使用空鼠标输入区域、没有获取键盘焦点，并在动画结束后销毁。KDE 门户还会在系统图片目录生成截图文件。隐私会话只控制 DezirClip 的历史记录与反馈展示。 [KDE 截图门户实现](https://github.com/KDE/xdg-desktop-portal-kde/blob/master/src/screenshot.cpp)

Wayland 快速粘贴可直接插入文字，也可通过原生剪贴板交付。MyGo 可从托盘唤起列表或双环，也可在工具设置里打开。靠近顶部、左侧或右侧唤出双环时，会直接展开为半环。拖动中央抓手也可在全环和半环之间切换，贴边位置取决于松手时的位置。鼠标离开半环后会收成贴边把手，用箭头也可主动收起。鼠标悬浮或点击把手可在原处展开。桌面未提供 Layer Shell 时由合成器放置窗口，保留手动复制入口。

两端只有在快贴面板支持贴边时才显示「半环外圈扇区数」。缺少 Layer Shell 的 Wayland 桌面仍可设置全环扇区数，已保存的半环偏好会保留。

主窗口与快贴通过 AT-SPI 记住原应用获得焦点的文本控件，等到同一窗口和控件恢复焦点后再送入内容。自动方案优先使用合成器开放的 Virtual Keyboard 快捷键。没有该通道或终端快捷键被快贴占用时，自动方案可直接插入纯文本。图片、文件和保留格式的富文本留在剪贴板中供手动粘贴。显式选择特殊逻辑粘贴时，目标文本控件可通过 PasteText 粘贴文字。无法确定目标时只复制，结果不确定时不重发。此路径不接管 PRIMARY。 [AT-SPI EditableText 接口](https://github.com/GNOME/at-spi2-core/blob/main/xml/EditableText.xml)

「顺序粘贴模式」按方案处理下一条。直接插入纯文本时保留系统剪贴板原内容。需要写入剪贴板的方案依赖后台写入能力。有剪贴板监听时按复制顺序入队，没有监听时可通过主窗口的剪贴板导入按钮追加。富文本条目使用纯文本部分。

提供 GlobalShortcuts 门户时，可在 DezirClip 的剪贴板设置中配置顺序粘贴快捷键。没有快捷键门户或未授予绑定时，可在系统自定义快捷键中绑定 `dezirclip --paste-next`（Tauri）或 `dezirclip-mygo --paste-next`（MyGo）。命令沿用当前顺序队列，并保留目标输入框的焦点。在无 Data Control 的原生 GNOME 46 中，两端已通过前台导入、命令触发和再触发不重复粘贴的实测。

同一 KWin 环境使用系统授权的测试指针实测两端双环。顶部、左侧、右侧均可从全环拖为半环、收成把手、悬浮展开、再拖回全环。将指针移过内环的代码扇区会切换外环内容，无需点击。Enter 复制代码条目并将焦点交回原窗口。MyGo 的 GTK 原生绘制区域也处理了指针直接进入、停住时的悬浮状态。

在 KWin 6.8.3 和 Sway 1.9 中，两端双环收成把手时会交还键盘焦点。三条边分别用独立 GTK 输入框验证了收起后可以继续输入，悬浮展开后可以恢复快贴键盘操作。KWin 下还验证了收起时使用快捷键关闭面板，再次唤出后可正常用 Enter 复制。

在 KWin 双输出和 Sway 主屏 100%、副屏 125% 的配置下，两端从副屏唤出的双环可以在副屏的顶部、左侧和右侧贴靠、收起、重新展开和拖回。MyGo 在唤出时让合成器选择当前输出，在同一输出内拖动时保留已有的 Layer Shell 曲面，收成把手时才在原输出上重挂载并交还键盘焦点。

独立 Qt 6.12.1 `QLineEdit` 也能通过 `EditableText.PasteText` 插入 Unicode 纯文本。输入框已有选区时，Qt 会将文本插入到光标处并保留原选区内容。

能力探测读取已运行门户的接口版本，并通过会话总线区分截图门户缺失和可按需启动。探测不启动门户。截图授权由系统在发起截图时处理。两种桌面通过 [GlobalShortcuts Portal](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.GlobalShortcuts.html) 申请快捷键。实际绑定和使用的按键由桌面授权决定。新版门户要求先用已安装的桌面入口标识注册。直接运行和自动启动使用各自安装包的标识 `DezirClip`、`DezirClip-MyGo`。集成到桌面的 AppImage 可以使用集成后的标识。

两端可以向门户申请数字键盘 Enter、等号、分隔键、菜单键、Pause 和国际反斜线。门户的按键名称按 XKB 发送。两端的设置在 Wayland 会话中保留已有的鼠标中键绑定，并说明键盘快捷键可用。MyGo 在注册其他快捷键时会跳过这条旧鼠标绑定，回到 X11 后可继续使用中键。 [XDG 快捷键规范](https://xdg.pages.freedesktop.org/xdg-specs/shortcuts/latest/)

在 CachyOS 的 KWin 6.8.3 虚拟桌面中禁用 XWayland，使用 xdg-desktop-portal 1.22.1 和 KDE 后端实际批准两端的绑定。通过 KDE 的快捷键服务触发已绑定的操作，两端均能从后台打开、隐藏、再次打开主界面，并以原生 Wayland 浮层显示快贴面板。自动粘贴和跨应用焦点恢复仍有合成器限制。

能力查询不读取正文；GUI 每个 WebView 只发起一次查询，探测失败时交互保持禁用并提示重新打开窗口。`is_finished()` 只表示监听 worker 已结束；释放捕获所有权仍必须等 `stop()` join 确认。

## 主流桌面后台记录验证

以下为隔离会话的实测范围。其他桌面能力仍取决于实际协议及系统授权。

| 桌面 / 合成器 | 后台记录路径 | 验证内容 |
| --- | --- | --- |
| GNOME Shell 46、47、48、49、50、51 | 主动启用扩展 | 本地安装、取消下次登录启用、重新登录、启用、停用、服务重启、隐私会话、显式关闭、文本、HTML、本地文件、PNG、保护格式和 PRIMARY |
| Fedora 44、45 的 GNOME | MyGo Native 主窗口 | 外部应用复制后自动入库，停用后用鼠标点手动保存，只入库一次 |
| Fedora 45 的 GNOME | Tauri 主窗口 | 同样的自动记录与手动保存流程 |
| KWin、Hyprland、niri、labwc、COSMIC | ext-data-control v1 | 自动记录、隐私会话、忽略 PRIMARY、恢复记录 |
| Sway | wlr-data-control v2 | 同上，另验两端窗口和快捷操作 |

扩展测试方法见 [GNOME 集成说明](../integrations/gnome-shell/README.md)。GNOME 47 和 49 分别在 Fedora 41（Shell 47.10）和 Fedora 43（Shell 49.1）的独立会话验证。Fedora 45 的独立 GNOME 会话还覆盖两端的中英文授权弹窗、取消、重新登录后自动入库、手动保存和再次启用。未提供托盘时，验证隐藏后的复制、应用列表再次唤出和主动退出。Ubuntu 的 GNOME 46 在运行期间启用 AppIndicator 后，两个前端均向托盘服务完成注册。以上使用测试账户和合成数据。

## 原生协议验收

P5-C 在 Ubuntu24.04.4 WSL 中分别使用 Sway1.9 / wlroots0.17.1（实际 wlr v2）和私有 Sway1.11 / wlroots0.19.0（实际 ext v1）的 headless pixman 合成器验收。两者均在清空环境的 bubblewrap 私有 user/PID/network/IPC/UTS namespace、HOME、runtime 和 display 中运行，禁用 XWayland，不接触宿主剪贴板或数据库。探测声明的版本必须与实际协商版本相符。

两套矩阵均通过以下检查：

- 独立 CLI 写入文本、HTML、PNG、文件 URI，写进程退出后由其明确的 owner 子进程继续提供完全相同的 MIME 字节。
- 同 offer 的富文本、KDE secret 预检、owner 替换、selection 清空，以及监听和 owner 的显式取消、join。
- 生成文本与 OCR 经真实 Core/SQLite 捕获各一条；已有历史项复制不重复；隐私会话或 epoch 改变不读取/保存被拒绝的正文。
- HTTPS URI 加纯文本在文件功能开/关时均回退同 offer 文本；只有实际本地 file URI 才受文件开关约束。
- 缺连接、指定 seat 不存在、服务关闭、只有继承 fd 时明确拒绝；即使给出无效 DISPLAY 也不尝试 X11 回退。终止私有合成器后，监听 worker 结束并由 stop 确认 join，能力不再报告 active。

缺 data-control、缺 seat 和设备立即 finished 的负控由官方 XML 生成的独立协议服务验证，证明客户端错误分类和清理路径；它们不是合成器权限对话框或桌面授权策略的实测。协议服务不拥有剪贴板、不提供正文。可复现命令见 [原生协议测试工具](../scripts/native-wayland-fixture/README.md)。测试默认只准备，明确 --execute 才创建新的临时隔离环境；每次保留命令、原始日志、合成载荷、实际能力和输入前后 SHA256，失败也保留。

Windows 平台测试31通过、1个既有忽略；Linux 平台69通过，两端 workspace all-targets locked check 通过。私有 Xvfb 另验证 XFixes 与原轮询降级的订阅停止。前端生产构建和三语言键检查通过，真实 React 加受控 Tauri bridge 的四场景检查覆盖 Wayland 禁用理由、普通历史/隐私控制仍可用、手动复制不删除/移位/清搜索、X11 原行为和探测失败时拒绝交互；这不代替原生 GUI 桌面验收。

本节记录剪贴板协议的验收范围。桌面入口和截图的验证范围见上文。其他桌面环境及物理 ARM 的端到端桌面验证仍待补充。
