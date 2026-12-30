# MyGo 补丁复核 · Native

基线为 [RC 1 的脚本](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.0-rc.1/scripts/mygo-surface-patch.mjs) 与 [MyGo beta.2](https://github.com/egoist/mygo/tree/5a4a5d184b8baa1fe4917e4c28d6000d839cf873)。本次使用 [MyGo beta.17](https://github.com/egoist/mygo/tree/a50dce03bec3565d10d4550e736e162928b959e5) 和 [Deziro UI 0.10.5](https://github.com/qiyuanhuakai/deziro-ui/releases/tag/v0.10.5)。旧编号按旧脚本执行 `replacePatch` 的顺序排列，包含导入项和字段声明。一个行为可涉及多处替换。

当前使用 [v15 清单](../frontends/dzc-surface/internal/buildinfo/mygo-toolkit.json)。[Go 构建器](../tools/internal/mygo/prepare.go) 根据[有序替换表](../tools/internal/mygo/edits.json)对 16 份源码做 48 处替换，再加入[Wayland 相对指针文件](../frontends/dzc-surface/internal/buildinfo/patches/wayland-relative-pointer.go.in)。每个替换点必须恰好命中一次，文件原文与结果都校验 SHA-256。常规模块保留公开版本，构建只在独立副本中修改代码。下方的 49 处及旧编号用于追溯 v14 评审。

运行 `dzc-dev mygo prepare DIR` 可在已有目录中单独生成临时模块和 `surface.mod`。Go 构建凭据的 `sorted-path-map-v1` 使用按路径排序的 JSON 对象计算目录摘要。[0.4.4 的旧入口](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/scripts/mygo-surface-patch.mjs)使用历史排序和数组格式。跨格式复核应比较逐文件摘要。

### v14 的 Linux 变更

- 撤回 RC.2 清单 v13 中第 34 处替换（下表沿用 RC.1 编号，对应旧 41）。同一回调内快速跨屏折返时，GDK 可能仍报告起始屏。保留上游 `placeLayer` 每次指定目标输出的行为。回归应检查合成器实际选中的输出和边距，单看应用缓存的位置会漏报。
- 增加一处 GTK 焦点清理。在弹出层隐藏之后、解除父子关系之前，仅清除仍属于该弹出层的控件焦点。父窗口或其他弹出层已取得的焦点保持不变。旧 GTK 在此路径可能[重复持有焦点引用](https://github.com/GNOME/gtk/commit/a6e1c8a57e523fcf734d5b81a5e1d49c70457f4b)，[工具提示定时器也可能查询已经销毁的表面](https://github.com/GNOME/gtk/commit/82ec78bf9c1669c58e7f3e5452cbef3d88eec337)。两项修复可分别被发行版回移，按焦点实际归属判断，无需检测发行版版本。

在 Linux 仓库根目录执行 `dzc-dev test unit --scenario gtk-patch`，对隔离生成的 MyGo 副本运行双屏折返与弹出层焦点测试。测试替换 GTK 函数，无需图形会话。桌面复核时，分别对可聚焦浮窗和被动预览测试外点、主动关闭和重复打开。用 GObject 弱引用核对释放，同时检查父窗重新输入、嵌套浮窗和拒绝关闭。

## 已删除的适配

| 旧编号 | 删除内容 | 原因与复核方法 |
| --- | --- | --- |
| 10 | Windows 双环把手的 `SWP_NOSENDCHANGING` | 无边框面板已有显式最小尺寸。原版运行库在独立 Windows 桌面上测试隐藏与非激活显示、初始阴影开关、440×440 与 76×24、24×76 往返，读回尺寸与请求一致。保留产品的最小尺寸设置。 |
| 21 | 延迟帧的滚轮时间修正 | 上游 `ui/wheel.go` 已处理早于本次输入的帧。以延迟 6 ms 的滚轮夹具在「关于」页两端反向滚动。 |
| 24 | GTK 首帧尺寸请求切片保护 | 上游 `internal/linux/window.go` 已有 `len(w.asked) > 1`。复核空请求、小屏首帧和重复显示。 |
| 30 | GTK WebView 的松键监听 | 0.4 的 MyGo 桌面不创建这一 WebView。保留 Native surface 的按键释放入口，验证拖动结束与贴边回收。 |
| 41 | 通过 GDK 当前显示器跳过输出设置 | 跨屏折返时显示器通知可能滞后。v14 恢复上游行为，保留相对指针处理。 |
| 48 | 展开项标签转发例外 | Deziro UI 的展开项直接设置可访问名称，不再依赖由 `LabelledBy` 转发点击。对八套主题的明暗外观逐一从折叠状态开合隐私设置，每种执行四次点击。 |

## 保留或缩小的适配

| 旧编号 | 作用与保留条件 | 下次移除前的验收 |
| --- | --- | --- |
| 1 | `window.go` 向应用暴露贴边拖动完成、被动面板和被动指针接口。永久禁用焦点不支持稍后进入编辑。 | 主窗口与快贴可以浏览、贴边，点击输入框后可编辑。 |
| 2–3、8–9 | Windows 在系统移动循环中保留移动指针，传入真实屏幕坐标并在结束后恢复。 | 拖动、跨越子控件、松开和取消，均不残留移动指针。 |
| 4–7 | Windows 未激活时拦截鼠标激活和隐式键盘焦点。第 5 处同时存放拖动状态。 | 先唤出窗口再选外部输入目标，点击条目不抢焦点，显式编辑能激活。 |
| 11–13 | Windows UI Automation 的页签组选择与滑块绝对设值。上游滑块仅按目标方向走一步。 | 页签组报告选中项，设置非相邻数值后读回正确值。 |
| 14–18 | 把可访问性数值动作接到滑块的步进与变更回调。按 beta.17 的 `x.acc` 读取实时范围、只读及禁用状态。 | 超界、只读及禁用时值不变，合法值按步长吸附。 |
| 19–20 | 仅在可编辑控件上按主键时请求编辑焦点，跳过无目标事件。 | 编程聚焦、只读草稿及次键不抢焦点。应用使用文本编辑器自身的只读接口锁定正在保存的草稿。 |
| 22、23、25 | GTK 原生松键回调、X11 不可最大化窗口的直接移动及双击限制。 | 主窗口首次移动跟手，松键停止，双击不会误最大化。 |
| 26–29 | 隐藏、关闭、再次按下时释放相对指针监听并维护移动结束回调。 | 拖动过程中隐藏或关闭后可再唤出，不残留上次位移。 |
| 31–33、42–44 | **缩小范围**。删除旧版拖动分派、重复的起始尺寸逻辑及对上游数学计算的替换。保留 beta.17 的 `startLayerMove`、显示器工作区和 `layerResize`，仅在 Native 层接入相对位移和松键提交。 | 验证 Sway 实时拖动、顶部与两侧吸附、半环收起和重新展开。还要检查无相对指针协议时的松键路径。 |
| 34–38 | X11 按编辑状态同步输入提示与 `WM_TAKE_FOCUS`。 | 被动面板不获取目标焦点，搜索与编辑能获取焦点。 |
| 39–40 | Wayland 安装相对指针支持，区分被动与编辑状态。 | 快贴收起后归还焦点，移动无重映射跳动。 |
| 45 | GTK 弹出层从关闭回调退出后再释放，避免在信号栈内销毁。另见 v14 的焦点清理。 | 连续打开及关闭弹出层无失效对象或崩溃。 |
| 46–47 | 快捷键解析与 XKB 名称映射仍缺 Pause、ContextMenu、IntlBackslash、NumpadEnter、NumpadEqual、NumpadSeparator。 | X11 与 Portal 两条路径的按键标识均能解析和往返。 |
| 49–51 | GTK 文件对话框仅在 layer-shell 父窗口缺少可导出的 `xdg_toplevel` 时省略父窗口。 | 从贴边窗口打开、保存与取消，普通顶层窗口保留父子关系。 |
| 52–55 | AppKit 通过面板状态和显式申请控制能否成为键盘窗口。 | 浏览与粘贴时保留外部编辑焦点，点击搜索或编辑后可以输入。 |

## 应用内的 Windows 文件拖出

另移除应用侧手写的 OLE 拖出实现。这部分没有改写 MyGo 源码，未计入上表。Windows、Linux 和 macOS 均使用 `Window.StartDataDrag`，原有的授权、代次、重复拖放拦截和只复制约束保持不变。Windows 仍检查主键是否按下，仅提供文件列表，交由 MyGo 生成 `CF_HDROP`。取消和结束由同一个拖动会话处理。核对多文件、非 ASCII 路径、图片附件、取消及剪贴板保持不变。

## 桌面发行构建

打包脚本直接调用 Go，采用 [MyGo 的生产构建参数](https://github.com/egoist/mygo/blob/a50dce03bec3565d10d4550e736e162928b959e5/cmd/mygo/build.go)。桌面程序设置 `github.com/egoist/mygo.production=1`，通过 `mygo_noinspector` 和 `mygo_nodownload` 排除开发检查器和开发用的本地库下载逻辑。应用自身的签名更新保持独立。普通 `go test`、`go run` 和独立实验助手保留开发行为。这些是上游提供的构建选项，不增加运行库补丁。

## 复核步骤

1. 对照 Go 模块标签、提交、`go.sum` 与清单。检查上游原文、应用调用点及替代路径。逐文件核对原始摘要和每个替换点的唯一性。
2. 在仓库根目录运行 `go -C tools test -mod=readonly ./internal/mygo ./internal/build`，再运行 `dzc-dev build`。查看生成的 `*.proof.json`，核对实际变更清单和目录摘要。
3. 运行 `dzc-dev test unit --scenario go-desktop` 验证公开模块，再用当前构建工具生成独立副本复核需要补丁的行为。Windows 运行 `dzc-dev test unit --scenario delayed-wheel`。常规模块测试不覆盖发行副本的系统交互。
4. 按[发行验收说明](ci.md)核对 Windows 桌面、Linux X11 / Wayland 和两种 macOS 架构。表中的移除条件是下次升级时的检查清单。具体平台的实测范围以对应提交的运行记录为准。
