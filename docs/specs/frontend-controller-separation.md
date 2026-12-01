# 界面控制器与 UI 工具包分离 Spec

**编号：** DZC-UI-001

**版本：** 1.0

**日期：** 2026-12-01（北京时间）

**状态：** 已完成源码核对与可行性交叉审查的实施补充；控制器迁移和运行验收尚未执行。

**归属：** [DZC-ARCH-001](architecture-simplification.md) 新增 R5d；[剩余任务与顺序](../architecture-remaining-work.md)。

**源码基线：** `7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a`。本文“当前”均指该提交；建议的包、接口与子任务不是已经存在的 API。

## 0. 决策与完成目标

将每个功能的产品交互控制逻辑从 MyGo 对象、React hooks 和组件中提取，使新增自绘视图主要负责显示、输入映射及少量窗口/平台适配。查询、分页、选择规则、请求取消、迟到结果拒绝、事件失效、授权绑定和动作确认由同语言的可复用产品控制器承担。

完整前端仍包括装配、控制器、窗口和平台适配。绘制模块不需要了解 Host 方法、snapshot 分块、事件重连或授权参数。Core/Host 保持最终业务与权限权威；控制器不成为第二后端。

先完成主历史纵向切片，并接回当前 MyGo；再用独立无窗口消费者和一个最小真实自绘消费者证明复用。随后提取 React 对应逻辑，并按功能扩大覆盖。创建了新包或一个空 renderer 不算完成。

### 0.1 与原规范的关系

R5a/R5b 原先主要约束应用能力、typed ports 和依赖方向，允许 Native 控制器、React hooks 拥有窗口产品状态。R5d 增加“产品控制器不依赖 UI 工具包”的要求，对原 §6.3/§6.4 的该部分职责划分进行补充。

R1/R3/R4/R6 和现有发布链的已完成证据保持其原范围；本补充不要求重写 Rust Core、增加一套 Host 或把 Tauri Embedded 路径强制改为 IPC。MyGo WebView 产品已取消，旧兼容路径按真实消费者清理。

### 0.2 三种验收结论必须分开

| 可宣告的结论 | 必需证据 |
|---|---|
| 产品控制器可脱离工具包运行 | 外部 Go 消费者可导入、依赖闭包/构建/行为验证；TS 新纯模块无 React/DOM 运行 |
| 同一控制器已支持另一种自绘视图 | 当前 MyGo 与最小真实自绘消费者都使用生产控制器、真实能力绑定和输入/状态链 |
| 已完成另一 UI 工具包的集成 | 该工具包自己的窗口、事件循环、输入、焦点和受影响平台实测 |

无窗口 driver 不证明绘制；MyGo 低层 canvas 的第二视图可以证明自绘复用，但不独自证明另一工具包已经接入。第一片不要求另做完整桌面产品、安装器或正式发布资产。

## 1. 当前实现与迁移起点

| 当前位置 | 当前职责与已有价值 | 本次迁移判断 |
|---|---|---|
| `native_history.go` | 查询/分页、generation、Host/epoch/revision、选择、reflow 与结果接纳；另有 Library 读取适配 | 先拆纯模型与读取 adapter，再迁出 package main |
| `native_main.go` | session、取消、搜索计时、loadPage/finishHistoryRead/applyEvents，以及 MyGo Window/列表/缓存 | 产品决策迁控制器；控件、窗口、布局和图形资源留 view adapter |
| `native_main_input.go` | 键鼠输入、选择、激活和动作可用性 | 原始输入转语义动作留 view；选择与动作规则迁控制器 |
| `application.LibraryReader` | 认证 snapshot、Host/epoch 校验、历史/标签读取 | 复用；不在 controller 中重新实现传输或校验 |
| `runtime.EventStream / WindowTarget` | 窗口事件连接、重连、原粘贴目标、一次派发和关闭 | 复用；由窗口运行期持有，不能由搜索取消直接关闭 |
| `internal/model` | Quick Paste 的独立 session/display、查询、选择和失效模型 | 借鉴组织方式；保留与主历史不同的权限、分页和数据合同 |
| `useHistoryFetch / historyRequestGate` | React 历史读取竞争、分页与旧刷新拒绝 | 提取普通 TS 控制器，保留当前分页语义 |
| `useClipboardActions` | 授权/确认/复制与平台流程，同时包含 React setter、DOM blur、dialog、虚拟列表操作 | 拆动作控制器与宿主 effects；不把整个 hook 直接称为共享控制器 |

固定源码：[Go 模型][s01]、[Native 主控制器][s02]、[历史应用接口][s03]、[事件运行时][s04]、[Quick Paste 模型][s05]、[React 历史 hook][s06]、[React 动作 hook][s07]。

当前主历史使用 DesktopEntry、40 项分页及 tag/reflow；Quick Paste 使用 EntrySummary/SurfacePage、50 项分页和 1000 项上限。不得为了统一类型改变这些合同。相同的小函数可在验证后共享，不构造一个同时覆盖两者的全局列表模型。

## 2. 状态与能力的归属

| 层次 | 应拥有 | 不应拥有 |
|---|---|---|
| Rust Core / Host / Platform | 持久化、事务、隐私投影、最终授权、snapshot/事件合同、系统动作权威 | 每个窗口的搜索词、选中行、编辑草稿、控件状态 |
| SDK / application / runtime | 连接、协议验证、认证读取、重连、窗口目标与已存在的操作实现 | layout、React state、MyGo 控件、renderer 特有缓存 |
| 每功能产品控制器 | 查询/筛选、分页、逻辑选择、加载/错误、动作与确认流程、结果接纳、失效规则 | DOM、像素滚动、纹理、MyGo Window、任意字符串 invoke |
| Host 能力绑定 | 将窄 ports 接到现有 application/runtime，管理本窗口借用/自有资源边界 | 新业务校验、第二重连器、全应用 Service 管理 |
| view / renderer adapter | 输入映射、布局、文本、命中测试、像素滚动、hover/动画、控件焦点、绘制资源 | 自行拼 Host 方法、重放事件、重新实现 generation/授权规则 |
| 平台与应用装配 | 窗口/托盘/快捷键、UI 线程、对话框、Service 进程和应用退出 | 为每个控件单独建立后端连接与重试政策 |

例如“选中了哪一条”属于控制器；“让这一条可见需要滚动多少像素”属于视图。控制器可以输出“确保某行可见”的意图，不能要求一种虚拟列表类型或直接计算另一 renderer 的滚动坐标。

下图表示运行协作；端口由消费者定义，箭头不要求控制器导入具体 view：

```mermaid
flowchart TD
    A["应用装配"] --> C["每功能产品控制器"]
    A --> B["Host 能力绑定"]
    A --> V["MyGo 或自绘视图"]
    V -->|"语义动作"| C
    C -->|"只读状态与呈现意图"| V
    C -->|"窄能力端口"| B
    B --> S["现有 SDK、application、runtime"]
    S --> H["Rust Core / Host"]
    V --> P["窗口与绘制后端"]
```

Tauri + React 使用普通 TS 控制器及现有 typed desktop ports；本图的分层不要求它直接调用 Go 或另启 Service。

## 3. Go 包边界与可导入性

### 3.1 首片使用两个公开产品包

保留现有 `frontends/dzc-surface` Go module 和模块路径。以下包随真实消费者创建，不预建空目录：

| 建议位置 | 责任 | 允许依赖 |
|---|---|---|
| `frontends/dzc-surface/desktop/history` | 主历史模型、控制器、公开快照/动作、窄 ports | 标准库、必要的公开协议值类型/纯产品类型；不依赖 historyhost 或具体 runtime |
| `frontends/dzc-surface/desktop/historyhost` | 将上述 ports 绑定现有 application/runtime/SDK；本历史窗口会话的资源协调 | history、clients/go、现有 internal application/runtime；不依赖 MyGo/uikit/具体窗口实现 |
| 原 MyGo view adapter | 将实际输入/窗口能力接到这两个公开包 | MyGo/ui/uikit、上述公开包、必要的内部外观/资源 helper |
| 第二消费者 | 复用公开 controller 和 Host 绑定，只实现自己的显示/输入/平台 adapter | 不导入原 main 或已迁移历史业务的 internal 包 |

公开构造参数、返回值及必需接口不得要求外部消费者命名 `internal` 类型。LibraryReader、EventStream、WindowTarget 可作为 historyhost 内部实现；对外仅暴露实际需要的窄产品接口与公开值类型。

这是产品专用代码，不放进通用 DeziroUI，也不把窗口状态塞进 clients/go 协议 SDK。单独建新 Go module 暂无必要；只有真实独立版本/消费需求出现时再评估。

### 3.2 不以目录位置推断可复用

当前 `package main` 不能被正常当作库导入；仅移入原 module 的 internal，也不能让任意 sibling module 或外部仓库直接使用。go.work/replace 不会取消 internal 的访问规则。[Go internal 规则](https://pkg.go.dev/cmd/go#hdr-Internal_packages)

historyhost 位于原 module 父路径之内，可以合法复用其 internal；外部消费者导入公开 history/historyhost。验收用一个独立最小 module 验证完整 API，而不是只在同 package 的测试中访问私有字段。

当前 dzc-surface 用本模块的相对 replace 解析 clients/go v0.0.0；下游主 module 不继承这个 replace。U4a 的独立 fixture 必须显式将 dzc-surface 与 clients/go 两个模块都指向同一固定 checkout，或声明包含两者的受控 workspace，记录具体源码版本。它证明公开 API 可消费，不等于无本地替换的公开 go get 分发已经可用；后者需要真实版本化消费时另行固定依赖版本。[Go replace 规则](https://go.dev/ref/mod#go-mod-file-replace)

现有 go.mod 含 MyGo require 不等于目标包必须编译 GUI。必须检查实际 `go list -deps` 和独立构建：history 不依赖具体 runtime，history 与 historyhost 的生产依赖闭包均不含 MyGo/ui/uikit。这里是未来验收条件，不是本次静态审查已经证明构建成功。

### 3.3 historyhost 不是新的全应用总管

它只协调本历史窗口已有的能力与资源：

- 对自己创建的 EventStream/WindowTarget 具有唯一最终关闭权。
- 对外部共享注入的基础 client/session 明确为借用，不顺手关闭。
- 真实窗口、其他窗口、Service 进程、全局设置和应用退出仍由原装配层拥有。
- 新增绑定通过迁移现有协调代码实现；原 newHistory/动作路径中的同义实现随后退出。
- 不为每个 renderer 复制重连、snapshot 分块、并发额度或粘贴执行。

`application/snapshot_reads.go` 当前采用独立认证读取及共享并发额度；保持既有额度，不因两个视图创建两套不受约束的读取池。事件连接也不承担正文/图像传输。[Snapshot 读取][s08]

## 4. 视图面对的合同

下面是职责接口示意，名称可按现有 Go/TS 风格调整；实现不得扩成全应用接口大全。

| 接口面 | 示例 | 约束 |
|---|---|---|
| 只读快照 | rows、selection、loading、hasMore、empty/error、pending action、动作可用性提示 | UI 不可修改 backing slice/map；可用性提示不代表最终授权 |
| 语义动作 | SetQuery(text, composing)、SetFilter、LoadMore、Select(EntryRef)、MoveSelection、Copy、Delete | 不暴露任意方法名/任意 JSON payload；不要求 view 构造授权 |
| 页面生命周期 | Activate、SetCovered、Suspend(reason)、Close | 生命周期原因明确，不把失焦、隐藏、查询变化和窗口销毁混成一个 reset |
| 订阅与呈现意图 | 状态变更、EnsureVisible(ref)、FocusSearch、Notice(code) | 意图是有界、一次消费的请求，不是塞入快照反复重放的命令 |
| 宿主能力 | 串行投递、确认、隐藏/焦点、受支持前台操作 | 不含 MyGo/React/DOM 类型；明确调用线程、完成/拒绝语义 |
| 资源能力 | 按授权上下文取得有限内容或资源句柄 | 复用已有 snapshot/读取限制；绘制纹理和 cache 仍归 renderer |

### 4.1 展示快照与输入引用

普通行值可以复用公开 protocol 的合适值类型，不为改名复制一整套 DTO；需要 renderer 无关的投影时只生成实际显示字段。避免每次 hover、滚动或键盘事件深拷贝整个历史列表，使用只读值、结构共享或明确的版本边界，不能共享可变底层数组。

动作使用控制器签发的不透明 EntryRef，内部绑定原 entry ID、Host instance、privacy epoch、view instance 和 presentation/request generation；需要编辑或批量一致性时还绑定 revision/内容身份。不得让旧帧、旧菜单或迟到确认在执行时用“当前 Host/当前 epoch”补齐。

EntryRef 只防止客户端误用，不是 Host grant，不替代最终权限检查，也不写入持久化设置或常规日志。快照不携带认证秘密。显示的条目 key 与执行操作的授权引用可以不同，不能通过一个裸数字 ID 恢复旧授权。

### 4.2 动作和宿主 effects

控制器决定动作的产品流程，宿主执行实际窗口/系统操作：

1. 捕获原引用和动作意图，判断当前能力提示及操作互斥。
2. 如需确认，发出绑定原意图的一次性 confirmation ticket。
3. 宿主显示现有对话框并返回 ticket + 答案；不直接发送业务 mutation。
4. 宿主按该动作既有合同完成真实窗口可见/焦点检查和新鲜授权读取；控制器用其结果重新核对存活、原 Host/epoch、原目标与请求代次，随后调用既有应用能力。仅比较 controller 缓存的身份不足以替代对话框后的复验。
5. 按明确结果更新状态，发出通知、隐藏或滚动等必要意图。

确认失败、窗口关闭、代次变化或旧 ticket 不得把 `confirmed=true` 转用到另一次操作。宿主迟到回复也不能修改已经退休的窗口。

错误输出采用现有错误类别/语义状态。翻译和文本呈现优先留 view，沿用现有三语作者源；不建立控制器专用词典，不把未净化的远端错误或敏感正文加入状态日志。

## 5. 线程、事件与生命周期

### 5.1 保留单一串行状态所有者

当前 nativeMain 的可变状态属于主事件线程。首片保留这个顺序模型：controller 的动作、状态推进和完成接纳由一个串行 executor 执行；后台只做现有有界 I/O，携带原 ticket 投递完成结果。

UI adapter 提供正确线程上的串行投递和重绘；无窗口 driver 提供确定性 executor/时钟。不为每一层新增 goroutine、轮询器、全局锁或事件总线。结果投递前后均检查存活/原 ticket，已关闭 controller 不重新激活。

订阅通知采用有界、可退订的机制；普通重绘可合并，撤销/Host 换代不能被合并吞掉。一次性宿主 effect 不在每次 snapshot/render 中重新执行。回调不得在修改 controller 的中间阶段重入同一状态机。

### 5.2 presentation 与窗口运行期分别拥有资源

| 寿命 | 资源 | 退休/关闭条件 |
|---|---|---|
| 一次查询 | debounce、页读取、query ticket | 查询/过滤变化，或所属 presentation 退休 |
| 一次 presentation | 当前授权展示、行引用、临时选择、reveal、动作确认 | 按显隐/授权合同退休；迟到结果失效 |
| 历史窗口运行期 | EventStream、WindowTarget、稳定窗口身份及最终 close | 真实窗口/会话最终结束；不因普通搜索取消而关闭 |
| 应用运行期 | Service 进程、共享 client、tray/global hotkey | 现有装配层的应用退出与模式切换 |

当前 watch 在 presentation 取消后允许一次有界订阅读取完成：它使用 WithoutCancel 加 5 秒 timeout，因为中断连接/重连会同时作废原粘贴目标。迁移必须保持这一合同或提供等价证据，不能把页面取消直接传到窗口事件连接。[watch][s02]

当前 EventStream 在 mutex 内执行读取及回调。向 controller/UI 的通知必须非阻塞投递，不得重入 Read/Close，也不得同步等待 UI；现有受 deadline 约束的 WindowTarget.KeepAlive 和目标失效维护仍随窗口运行期保留，不删除或无意改成另一种异步顺序。控制器 Close 先使自身失效；连接 drain/close 由唯一窗口 owner 完成，不能阻塞 UI 线程等待正在进行的订阅。[事件运行时][s04] [WindowTarget][s13]

### 5.3 事件处理不回到 renderer

已有 runtime 保证传输及读序，controller 决定事件对当前功能的影响：精确更新、已加载范围重读、延迟刷新或整页失效。renderer 不判断 history revision 是否连续，不消费原始事件流重建列表。

保留当前 historyRefreshEntries、删除/pin 特殊处理和同 revision 区间替换。事件缺口/resync/Host 或 privacy 变化时退出旧范围；不要把所有事件简化为重载第一页，也不能把连续多个 revision 的分页混在一起。

设置/弹窗覆盖历史时，记录失效和待加载状态；恢复可见后再读取。窗口级事件连接仍按现有目标保活合同工作。

## 6. 必须保持的授权、失效和动作语义

### 6.1 失效矩阵

| 变化 | 必须退休的内容 | 可以保留的内容 |
|---|---|---|
| 查询/过滤变化，包括 A→B→A | 旧查询 ticket、过期分页及对已退出展示的动作引用 | 受控查询输入和与查询无关的窗口状态 |
| Host instance 变化，即使 epoch 数字相同 | 原授权、snapshot/行引用、待确认及未完成动作绑定 | 不含旧权限/正文的明确产品偏好 |
| privacy epoch / 权限变化 | 原授权展示和 reveal、旧动作/确认、相关异步读取 | 仅按既有隐私合同允许的非敏感本地状态 |
| 离开既有允许的焦点所有权组，或无法确认焦点所有权 | 按该端既有合同撤销受保护 reveal、临时敏感正文/编辑/派生资源 | 现有规则允许的遮蔽列表与有界 resume 缓存；受认可窗口之间的合法焦点转移不一刀切撤销 |
| 隐藏 / presentation 退休 | 本 presentation 的读取、计时、引用、待确认；避免晚结果重新显示 | 现有显式允许的遮蔽首屏缓存/本地草稿，不能保存可复用授权 |
| 设置/overlay 覆盖 | 暂停不必要列表读取并记录失效 | 仍有效的设置草稿、窗口运行期连接 |
| 真实窗口关闭 | controller 订阅、票据、敏感内容及自有资源 | 仅外层明确借用的共享对象，不由此窗口关闭 |

不能为了统一 reset 破坏已有遮蔽缓存和焦点所有权规则。React 当前认可 main、compact-preview、quick-paste 与特定 pinned preview 的焦点关系；本次保留其允许组及失败时撤销语义，其他端也按自己的已有合同处理。各窗口仍独立持有 reveal 状态。controller 撤销逻辑内容，view adapter 同步撤销相关纹理/预览/编辑缓冲，并在下一次画面提交前拒绝旧授权状态。不能声称在 Go/JS 管理堆中彻底擦除了所有历史副本；应避免无必要复制和长期引用。[焦点生命周期][s20] [确认后的焦点/授权复验][s12]

每个窗口/功能有独立可变 controller；两个窗口的查询、选择、草稿和 reveal 不共享一个全局单例。Host 业务数据和受控能力可共享，实例间事件投递必须仍有各自 ticket。

### 6.2 每个结果同时检查身份与请求

Host/epoch 检查不能替代 query generation，generation 也不能替代授权。接纳结果至少保留原来的：

- 视图实例/存活状态与 presentation generation。
- 查询/过滤、请求序号与期望 offset。
- 原 Host instance 和 privacy epoch。
- 本操作所需的 history revision、事件序号及条目/内容身份。

分页不得将不同 revision 拼成一个列表。选择按稳定业务身份保留，不因同一数组下标被复用而改变操作对象。负 ID/RAM 条目不能在重连后被自动绑定到新 Host。[Go 条目引用][s09] [History mutation][s10]

React 当前 history port 的部分身份约束由外部 fence/mainPageStamp 提供。新 TS controller 必须显式保留这段责任，不能以执行时读取全局最新隐私状态来修补旧请求。[TS history port][s11] [privacy session][s12]

### 6.3 写入与复制/粘贴结果必须可判别

区分确定成功、确定未执行与执行结果未知。派发后的 timeout、断线、取消或回执丢失不能被当作“未执行”；复制、粘贴和其他有副作用的写入均不得由 controller 自动重试，也不得重新消费同一 target ticket 或执行 delete-after-use。

保留现有 WindowTarget 的派发前消费、未知结果关闭连接及目标失效政策。新的 view 不直接接触/重新创建目标票据。[WindowTarget][s13]

现有 Host 明确保证未派发时的 target_required → copy-only，以及明确 UnsupportedCapability 时的特定平台降级可以保留；不得扩大为“任何失败都再试另一条复制/粘贴路径”。只读 snapshot Busy 的既有有界重试继续留在应用能力层，不被此次拆分误删。[现有动作][s14] [Snapshot 读取][s08]

## 7. 分阶段实施与旧消费者退出

### 7.1 U0–U4：主历史完整切片

| 阶段 | 实施内容 | 必须同时退出/保留的边界 |
|---|---|---|
| U0 盘点 | 列出 state、owner、当前入口、语义差异、受影响测试/locale/proof；记录当前行为及相关性能基线 | 本文完成静态盘点；动态基线在代码迁移前取得 |
| U1 纯历史模型 | 迁 nativeHistory/request/accepts/apply、revision/reflow、选择及区间重读规则到 history | Library 读取实现分开；原 main 模型不继续作为第二权威 |
| U2 controller + historyhost | 迁 loadPage、finishHistoryRead、applyEvents、editQuery、covered/activate 等编排，接现有 MyGo | 保留原线程顺序；historyhost 复用原应用/事件/目标能力并替换旧绑定 |
| U3 动作流程 | 迁 copy/paste/delete/pin 及确认/通知/焦点意图，保留每窗口操作互斥 | 不增加 renderer 的授权拼装；原同义 handler 只剩输入/平台适配 |
| U4a 外部无窗口消费 | 独立 module 导入生产 history/historyhost，使用受控 executor 及真实 Service | 不导内部状态、不复制 reducer、不把假事件当真实 IPC 证据 |
| U4b 自绘消费 | 使用同一生产包与绑定完成最小列表、输入、分页、选择、状态、已有动作和窗口生命周期 | 原 MyGo 和自绘视图使用同一规则；测试消费者不加入正式发行资产 |

U1/U2 不以全部 R5a、R5b、R5c 完成为前置；只修复实际触及的应用依赖方向。每片先接回当前 MyGo 并验证，再删旧逻辑，不能在整个计划结束前长期维护两套模型。

主历史公开 API 验收必须采用外部 package/module 调用。为了做 test fixture 暂时公开全部内部字段、注入原 nativeMain 或返回 Library/History receiver 不满足要求。

U4b 只做证明所需的小型自绘列表。它需要实际绘制与输入/生命周期证据；截图导出、另一种 mock renderer 或另写一份状态机不能代替。底层绘图工具选型在该阶段明确，一次接一个，不先建覆盖所有 renderer 的通用框架。

### 7.2 U5：React 同语言控制器

将历史请求/选择/动作推进提取到普通 TS 模块，建议放 `src/features/clipboard/controller/`；纯接口与业务状态不依赖 React、DOM、Tauri API、virtual list 或全局可变隐私状态。

原 hooks 负责订阅/清理、将状态交给 React、将宿主 effect 交给 DOM/Tauri。保留现有 hooks/props 与 typed desktop ports，不新增 Redux/Zustand，不将 Go controller 变成一个新的跨进程 JSON API。

保留 React 自己的分页语义，包括只对持久条目计算某些 offset、隐私会话投影与已存在的查询 gate。Go/TS 可以共享小型、语言中立的输入/预期场景，但不为统一代码把合法端差异改掉。

原 hook 中已经迁移的产品规则必须退出，不能新 controller 只包装 hook，或 hook 仍另外维护同一套 loading/selection/pending action。新纯模块可以使用现有 Vitest 入口；本计划不扩大对既有 React UI/components/hooks 新增测试的豁免。

### 7.3 U6：把其余功能纳入完整拆分

主历史是第一片，不是全产品范围。按实际功能逐片迁移，暂不预建所有目录：

| 功能组 | 产品 controller 拥有 | renderer / 平台仍拥有 |
|---|---|---|
| 设置、profile、更新 | 草稿/保存状态、校验呈现、确认与取消、进度、Host/profile 切换后的失效 | 原生选择器、窗口重建、授权的启动/更新系统操作 |
| 预览、条目编辑、OCR/QR | 请求代次、正文身份、编辑冲突、reveal/确认与结果状态 | 图片解码呈现、纹理/缩放、文本编辑控件、焦点/尺寸 |
| 截图与区域选择 | 捕获会话、呈现/确认/取消、请求代次、能力/结果与多窗口协调 | 选区几何、屏幕坐标、实际捕获、权限请求、窗口与绘制 |
| 隐私会话与规则交互 | 启停/确认/草稿/保存、反馈状态、原授权与焦点所有权的失效流程 | 实际焦点/可见性查询、对话框、规则编辑控件和系统能力；最终隐私规则仍在 Core/Host |
| 标签、队列、批量动作、备份 | 选择集合、批量意图、revision、导入/覆盖确认、进度和取消 | 菜单/弹窗、文件选择、实际窗口与资源展示 |
| emoji/收藏、文件导入/中转等现有功能 | 选择/导入流程、请求身份、错误/完成状态 | 拖放原生手势、文件选择器、网格布局与图像资源 |
| Quick Paste / Surface | 保留其独立模型、target 和短会话合同，整理已耦合的动作/生命周期 | 环形/列表几何、命中测试、动画、窗口定位、键盘/指针映射 |

每项都记录“已迁”“有明确 UI/OS 原因保留在 adapter”或“未迁”。产品编排不能笼统以 UI-specific 豁免。DeziroUI 继续承载呈现组件和 tokens，不引入 Host/session/业务控制器。

截图、隐私等 U6 功能不是 U1–U4 的前置，但仍属全产品关单范围；不能以“其他功能”等笼统词遗漏后宣布全部完成。[区域选择入口][s21] [隐私规则入口][s22]

### 7.4 U7：按新范围汇合 R8

完成任务表、实际依赖、测试归属、第二消费者、旧路径退出与相关性能报告。首片可单独标记“主历史控制器可复用”，完整 R5d 关闭还要求 U5/U6 的支持功能完成或经明确范围决定移出，不可自动把未迁功能删出清单。

本计划不新增可见功能、后端权限、协议版本、数据库 schema、设置键语义或正式平台支持。若迁移发现确需有意改变行为，单列设计与验收。

## 8. 验收矩阵与 CI 挂接

### 8.1 需要覆盖的行为

| 编号 | 场景 | 必需判定 | 最小证据位置 |
|---|---|---|---|
| H01 | 首屏、空态、失败、重试、连续分页 | 状态可展示，offset/hasMore 合法，无重复/漏项 | 新生产 controller + 受控端口 |
| H02 | 查询 A→B→A，乱序完成、IME 与 debounce | 只接纳当前请求；输入法组合期间按既有规则请求 | 纯场景；实际 UI 补输入/焦点 |
| H03 | 读取期间 history revision 变化 | 不拼接不同 revision；按合同重新读取完整范围 | controller + application fixture |
| H04 | 连续事件、缺口、resync、delete/pin | 正确局部更新或失效，选择按 ID 保持；无无限刷新 | 纯事件序列 + 一条真实订阅链 |
| H05 | Host 重启但 epoch 恰好相同 | 原结果/引用拒绝，重新授权后才恢复 | 纯场景 + 真实 Service 重启 |
| H06 | privacy/权限变化、焦点所有权变化、reveal 撤销 | 旧正文/确认/动作失效；合法组内焦点转移保持；确认后复验真实焦点与授权 | 纯场景 + 原生窗口 |
| H07 | 关闭重开、失焦、隐藏、覆盖与迟到 callback | 按 §6 矩阵退休；合法遮蔽缓存/草稿行为保持 | controller + 原 MyGo |
| H08 | 同时两个窗口，独立查询/reveal | 状态、取消和 ticket 互不覆盖 | 两个生产 controller 实例 |
| H09 | 菜单/确认打开后目标或授权变化 | 回复只针对原意图，旧回复不作用于新条目 | 动作 controller |
| H10 | 派发前拒绝与 copy/paste 派发后回执丢失 | 明确区分未执行/未知；无自动重复复制/粘贴或 delete-after-use | 受控结果 + 现有真实动作验收 |
| H11 | 事件读取期间 presentation 退休/窗口最终关闭 | 连接寿命正确，无 UI 等待/重入死锁，旧 target 不被误用 | historyhost + runtime |
| H12 | 重复挂载/关闭/取消与共享 client | 订阅与自有资源恰好释放，借用对象可继续使用 | 生产绑定 + 有界资源计数 |
| H13 | 外部 module 导入与独立构建 | 无 internal 类型泄漏；controller/绑定无 GUI 传递依赖 | 独立最小 Go 消费者 |
| H14 | 第二真实自绘视图 | 同一生产 controller/绑定支持真实列表、输入、分页、选择、动作与关闭重开 | 自绘 adapter + 真实 Service/窗口 |
| H15 | 现有 MyGo/Tauri 用户流程 | 视觉、键鼠、焦点、平台能力及敏感内容行为保持 | 既有 Windows/Linux 原生与 WebView 验收 |
| H16 | locale/proof 与资产 | 新逻辑进入 source fingerprint，三语及资源 hash 可核对 | 既有生成/构建检查 |

受控端口只提供输入、错误、响应与确定时序；预期断言来自业务合同，不另写一套“正确 controller”与生产实现比较。迁移既有主历史测试时直接调用新生产模块，只退出本片已实际替换的主历史模型及只锁定旧实现的检查。Quick Paste 的 internal/model 与行为测试保留，直至其对应 U6 切片完成自身验收。

不把所有时序排列重复搬到昂贵 GUI 测试。纯场景负责排列与拒绝规则；真实 Service/窗口负责连接、事件来源、目标寿命及实际界面副作用。

### 8.2 第二消费者的实际要求

U4a 使用独立最小 Go module，通过公开 history/historyhost 入口建立消费者，可用临时 module 或受控 fixture，不要求新增永久发布 module。它不得导入 `cmd/dzc-desktop`、以 reflection 访问 controller 私有字段，或重新实现分页/事件/授权逻辑。

真实 Service 消费使用现有合法启动/授权路径和隔离 profile，明确 Desktop/Surface 的角色和能力差异；不能为让验收运行而扩大 grant、绕过客户端身份检查或默默回退直接读库。应用装配负责 bootstrap，绘制代码仍不接触凭据。缺必要能力时报告明确失败/不适用，不伪装为成功。

U4b 至少提供：

- 可见的历史行、loading/empty/error 状态与选择。
- 搜索输入、组合输入处理、翻页和选择动作。
- 已迁移的复制/删除或其他首片动作，及必要确认/状态反馈。
- 关闭重开与旧 callback 无效的实际运行证据。
- 与原 MyGo 相同的生产包版本、同一 Host 绑定实现以及真实 Service 读取/事件刷新。

可以使用已有工具包的低层绘制 API 完成第一个自绘 adapter；证明范围按 §0.2 记录。若采用另一个工具包，不允许其 adapter 再维护 Host 重连、generation、snapshot revision、授权拼装或 mutation 重试。

### 8.3 使用已有 CI，不再铺一套工作流

当前 `scripts/ci_policy.py` 的 DEVELOPMENT_MODES 包含 development、full、source-acceptance；Go development 中的 `go test ./...` 因而已被源码准入使用。新包留在现有 module 内时复用该发现入口，不能误以为 source 没有执行而在另一矩阵重复添加整套纯测试。[CI 政策][s15] [CI workflow][s16]

实施时：

1. 让现有 Go/Vitest 入口发现新模块；迁走的测试不双轨执行。
2. 对选中的关键场景核对实际 pass 集合，零匹配、缺项和必需 skip 必须失败；保留正常平台不适用状态。
3. U4a 独立/临时 module 不会因主 module 的 go test ./... 自动执行。必须由已有 suite 的 driver 实际运行独立导入、依赖闭包、构建与场景，或在同一现有 job 增加窄步骤并纳入 required-step/report；任选一种，不重复整套 Go 测试，也不新建通用 CI workflow。解析两个本地模块按 §3.2 明确配置。
4. 需要本轮图像或原生报告时避免复用缓存结果冒充新附件；核对文件集合、源码/二进制 hash 和场景身份。
5. 首片接回 MyGo 后立即跑真实 Service；第二消费者在关单前也必须至少贯通一次真实历史读取、订阅失效与重新授权。
6. 原生动作沿用现有隔离测试环境、临时 profile 和明确平台能力；headless/fake 回执不能算作 Windows/Wayland 实测。

TS 新纯 controller 使用现有 Vitest，验证无 React/DOM 环境运行；当前默认 jsdom 配置本身不能证明这一点，需要对新纯模块限定运行环境或增加无 DOM 的独立消费检查。原组件/hook 的接线通过类型/生产构建和既有 UI 验收验证，不扩大 AGENTS 的既有 UI 测试豁免。[Vitest 配置][s17]

现有 Windows/Linux 场景的支持矩阵保持。X11 成功不代表 Wayland 或 Darwin；没有能力的平台明确记录不适用/未验证。

## 9. 生成、资源与构建身份

### 9.1 locale 不能因移动静默漏扫

当前 `generate-mygo-main-messages.mjs` 只扫描 cmd 下 native_main*.go 与 internal/desktop/native 的一层 Go 文件，并识别 text("key")；直接移动到新包可能从提取结果中消失。[Locale 生成器][s18]

优先让 controller 输出语义状态、由 renderer 翻译。若确需移动翻译 key，同一提交更新扫描入口或显式 key 作者源，核对 en/zh/tw 及生成镜像。单纯 `--check` 通过不证明扫描完整，不能新增一份 controller 词典作为补救。

### 9.2 现有输入证明继续覆盖新包

当前 build-surface fingerprint 递归覆盖 frontends/dzc-surface 与 clients/go，新公开包在现 module 内可沿用该范围。若后续移到新根目录，源码输入、依赖、proof 和所有 producer/consumer 必须同步改。[构建输入][s19]

保持 existing embed、链接参数、CLI/Service sidecar 唯一登记。测试消费者的输出单列为验收材料，不伪装成已出货组件，也不因此修改正式 Release 资产集合或 updater。

UI 移动引起的图片、locale、主题等作者源仍按 R2b/R5c 管理，不能复制到每个 renderer 的私有目录来掩盖依赖。

## 10. 性能、维护量与回退

### 10.1 只比较实际相关的成本

记录迁移前后的同口径主历史场景：首次可交互、搜索/翻页 p50/p95、事件刷新、copy/paste 操作延迟、隐藏/重开后的内存与资源，以及 controller snapshot 的分配/复制规模。沿用主 spec 的 p95 回归上限；新数字只能由实际测量得出。

避免以不可变快照为名每帧深拷贝全列表、每个功能各开一个轮询线程，或每个 view 自建无界正文 cache。通知与状态投影应按变化工作，既有有界 snapshot/可见缓存策略保持。

headless 成绩只说明控制逻辑成本；实际 UI 输入、绘制、字体/纹理、GPU 和空闲资源必须在对应 renderer 测量。R5d 不宣称自动降低 WebView/GPU 内存，也不把 NPU 绘制实现纳入前置。

维护量继续分别统计实际规则删除、仅移动、公开接口与必要 adapter、测试和生成内容。允许少量窄 adapter 增加，必须换来旧业务规则退出；不能以增加包数量作为优化成果。

### 10.2 渐进切换与回退

每个功能保持一次主实现切换：新模块有真实消费者和验证后，删除旧模型/编排。原 wrapper 仅保留输入/宿主适配，不作为另一状态机。

迁移不改变数据库、grant 格式或持久设置，按功能提交可回退到旧视图实现。若需要临时开关，限定迁移窗口、owner 和删除阶段；不永久保留两套控制逻辑供不同 renderer 各用一套。

不在同一 PR 混合大范围性能算法替换、协议/数据库变更和 UI 外观重新设计。原生范围变化按实际平台独立验收。

## 11. Swift / Rust 前端与后续绘制方案

本次 Go controller 能被 Go 自绘前端直接复用；React 使用普通 TS controller。Swift 或 Rust 前端不会自动执行这两种语言的实现。

未来 Swift 在 M2/M3 复用既有协议、Swift SDK、语义动作合同和语言中立场景，以自己的串行 owner 实现客户端控制器。Core/Host 继续共享业务；窗口搜索、选择、确认、草稿和显示状态不为跨语言复用而迁入 Rust 后端。

若后来确实需要多个语言共享同一段复杂交互逻辑，再单列一次是否提取共享 Rust presentation library/绑定的评估，核对收益、构建、线程、资源寿命和平台成本。本 spec 不预建 FFI/XPC/Go-C bridge 或新的跨进程 UI 协议。

只替换卡片/背景的绘制可沿用现有视图逐步试验；整套工具包替换需要 §0.2 的更强验证。布局、文本、输入法、命中测试、键盘导航与无障碍仍由具体 UI/平台适配承担，本次分层不能替代这些能力。

## 12. 完成清单与审查范围

- [ ] 主历史纯模型和交互编排进入真实被消费的公开包，旧 main 算法退出。
- [ ] history 与 historyhost 依赖闭包、公开 API 和外部 module 构建通过。
- [ ] 当前 MyGo 与独立无窗口消费者共用生产 controller 和 Host 绑定。
- [ ] 最小真实自绘消费者完成指定输入/状态/动作/生命周期；准确标注是否验证另一工具包。
- [ ] 查询、presentation、窗口与应用资源的所有者唯一且取消边界正确。
- [ ] 旧引用、乱序结果、确认期间授权变化与不确定派发均有负例。
- [ ] 原生/真实 Service 证据与纯/headless 证据分开，关键场景无零执行假通过。
- [ ] React 同语言纯 controller 落地，hooks/DOM/Tauri 成为适配；旧同义规则退出。
- [ ] U6 支持功能逐项完成，未迁项仍明确保留在任务表。
- [ ] locale、资源和 build proof 输入覆盖新路径；测试消费者未混入正式资产。
- [ ] 受影响平台/性能/维护量有实际记录，R8 按新增范围汇合。

本次实际完成：固定源码核对、Go/React 迁移边界审查、两层生命周期与授权审查、Go internal/module 可导入性设计、CI/生成入口核对，以及文档交叉复核。未执行 controller 实现、原生/Service/Swift 运行、新依赖安装或性能测试。上述清单保持待实施状态。

## 13. 固定源码证据

- [主历史模型][s01]、[Native 主控制器][s02]、[历史读取能力][s03]。
- [事件运行时][s04]、[Quick Paste 模型][s05]、[snapshot 读取][s08]。
- [React 历史读取][s06]、[React 动作][s07]、[TS 历史 port][s11]、[隐私 session][s12]。
- [条目引用][s09]、[mutation 校验][s10]、[WindowTarget][s13]、[Native 动作][s14]。
- [CI 政策][s15]、[CI workflow][s16]、[Vitest][s17]、[locale 生成][s18]、[build proof 输入][s19]。

[s01]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/cmd/dzc-desktop/native_history.go
[s02]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/cmd/dzc-desktop/native_main.go
[s03]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/internal/desktop/application/history.go
[s04]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/internal/desktop/runtime/events.go
[s05]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/internal/model/model.go
[s06]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/shared/hooks/useHistoryFetch.ts
[s07]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/shared/hooks/useClipboardActions.ts
[s08]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/internal/desktop/application/snapshot_reads.go
[s09]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/clients/go/client/state.go
[s10]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/internal/desktop/application/history_mutations.go
[s11]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/shared/desktop/history.ts
[s12]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/shared/lib/privacySession.ts
[s13]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/internal/desktop/runtime/window_target.go
[s14]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/frontends/dzc-surface/cmd/dzc-desktop/native_main_actions.go
[s15]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/scripts/ci_policy.py
[s16]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/.github/workflows/ci.yml
[s17]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/vitest.config.ts
[s18]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/scripts/generate-mygo-main-messages.mjs
[s19]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/scripts/build-surface.mjs
[s20]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/shared/lib/privacyViewLifecycle.ts
[s21]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/features/clipboard/components/RegionSelectWindow.tsx
[s22]: https://github.com/qiyuanhuakai/dezirclip/blob/7cd1d8fcac516b62fea3e9b07fe2c5c10fb0ac0a/src/features/settings/components/groups/PrivacyRulesManager.tsx



