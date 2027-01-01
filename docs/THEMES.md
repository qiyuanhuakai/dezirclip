# DezirClip 0.4 主题指南

[English quick start](#english) · [八套内置主题](../design/themes.json) · [Iris 工程](../design/iris) · [Deziro UI 0.10 包格式](https://github.com/qiyuanhuakai/deziro-ui/blob/v0.10.5/docs/native-packages.md) · [交给 Agent 制作](../skills/dezirclip-theme/SKILL.md)

## 液态玻璃

界面底板调到 0% 时，关闭底板着色、模糊和折射，保留内容与交互提示。自定义背景图片本身的不透明度单独控制。底板高于 0% 且背景图片完全不透明时，MyGo Glass 可以在窗口内折射图片。

Windows 11 选择液态玻璃后，可在「设置 → 界面设置」开启「桌面边缘折射（实验性）」。默认关闭。它只作用于没有自定义背景图片的主窗口。Windows 桌面窗口管理器把后方可见窗口和桌面壁纸的局部实时缩略图映射到边缘，不向应用返回桌面像素，也不需要屏幕录制权限。

观察效果时，可把底板调到 20% 左右，让背景中清晰的线条穿过窗口边界，停稳后切换开关。折射只覆盖靠近边缘的约 28 个逻辑像素，中心保持原样。移动和调整大小时暂停，停稳后重新对齐。纯色背景不易看出差异。分层透明窗口、不提供缩略图的内容和复杂叠放区域可能只显示普通系统背景。斜线经过边缘时可能看到分段。

高光随窗口内的指针位置变化。启用减少动态效果会固定高光并暂停桌面折射，高对比度和减少透明度会改用实色。macOS 26 在系统支持时使用 AppKit 玻璃，Linux 保留透明底色和应用内玻璃。

## 选择、导入和撤销

在**设置 → 界面设置**里点当前主题名，展开后输入名称即可筛选。内置与导入的主题共用一个列表。同名的导入主题会附上 ID。「导入主题」可从本地添加文件。「管理主题」里有容量、材质和布局说明，选中导入主题后还可以导出或删除它。

颜色和布局可以分开使用。选中带布局的主题后，点「应用此布局」才会改变排列。点「恢复标准布局」可以保留配色与控件样式。切换布局不会修改历史、隐私规则或粘贴方案。首次尝试时，建议先预览窄窗和宽窗。

| 文件 | 适合的内容 | 示例 |
| --- | --- | --- |
| `.theme.json`，V3 | 无外部资源的配色、组件、原生绘制，可选布局 | [最小主题](../design/minimal.theme.json)、[澄湾](../design/themes/cove.theme.json)、[折页](../design/themes/folio.theme.json) |
| `.dezirotheme` | 可跨应用分享的 V3 控件及本地资源。在 DezirClip 中沿用标准布局 | 下面的 `iris.dezirotheme` |
| `.dzctheme` | 控件、本地资源、DezirClip 的布局和快贴外形 | 下面的 `iris.dzctheme` |
| `.theme.json`，V2 或 V1 | 兼容已发布的可移植配方或旧 CSS 主题 | [V1 森林](../skills/dezirclip-theme/assets/forest.theme.json) |

最多保存 32 个导入主题。导入遇到已有 ID 时会拒绝覆盖。试做新版本请分配新 ID，确认效果后再处理旧版本。保留原始工程与授权说明，删除前先导出。V1 的 CSS 会走受限的兼容转换，浏览器专用选择器和特效可能没有等价画法。

## 用随包工具开始

整个示例可以离线操作。请在可写的空目录中执行，所有输出均使用新文件或新目录。独立 CLI 能创建、校验和打包，**预览需要同一次构建的桌面程序和随包 CLI**。
- Windows 默认工具为 `%LOCALAPPDATA%\Programs\DezirClip-MyGo\dzc.exe`。可在「设置 → 工具」配置命令行。
- Linux 系统包的工具为 `/usr/lib/DezirClip-MyGo/dzc`。AppImage 可用 `./your.AppImage --dzc`，见[安装指南](./LINUX_INSTALL.md)。
- macOS 请把 `dzc` 换成 `"/Applications/DezirClip.app/Contents/Helpers/dzc"`。该工具只提供离线创作和数据恢复。用桌面设置导入、导出和切换布局。

```sh
dzc theme init --template minimal -o lake.theme.json
dzc theme validate lake.theme.json --json
dzc theme preview lake.theme.json --language zh --watch
```

预览使用合成的历史、账户、图片和背景。保存修改后，预览会重新读取文件。若文件损坏，保留上次成功的画面并显示错误。关闭预览后再继续。`--watch` 监视的是输出文件，编辑工程目录后需要重新打包。预览不会导入、开启捕获或读取真实记录。

## 从同一工程生成两类包

```sh
dzc theme init --template iris --directory -o studio
dzc theme pack studio -o iris.dzctheme
dzc theme pack studio -o iris.dezirotheme --strip-layout
dzc theme validate iris.dzctheme --json
dzc theme validate iris.dezirotheme --json
dzc theme preview iris.dzctheme --width 1050 --time-ms 2400 --language zh -o wide
dzc theme preview iris.dzctheme --width 392 --height 560 --scale 1.5 --compact --no-blur --reduce-motion --dock top --time-ms 0 -o narrow
```

Iris 没有继承内置主题。修改 [theme.json](../design/iris/theme.json) 控制画法，修改 [layout.json](../design/iris/layout.json) 控制重排，`assets/` 中包含离线图标与纹理。`--strip-layout` 明确同意移除应用专用布局，通用包可交给独立的 Deziro UI 消费者。两个示例共用 `iris` ID，同时安装请先修改其中一个工程的外层 `id` 并重新打包。请勿改动上游署名来规避 ID 冲突。

不指定场景和模式的 PNG 导出会生成两种模式下的十个场景。可以再用 `--scene` 单独检查 `history`、`search`、`tags`、`settings`、`menu`、`dialog`、`quick`、`ring`、`single-ring` 或 `preview`。交互窗口每次显示一个场景和一种模式，默认英文浅色历史。`--language` 支持 `en`、`zh`、`tw`。尺寸用 DIP，宽 320–1600、高 320–1200，缩放 0.75–2，时间 0–60000 毫秒。`--dock left|right|top` 模拟朝向。截图便于比较控件、布局和动画帧。系统合成、桌面权限、真实背景模糊和 GPU 表现需要在目标桌面另行观察。

Windows 和 Linux 可在运行匹配版本的桌面后执行以下命令。命令行导入只入库，在界面中选择后才生效。导出 ID 使用裸 ID，默认保留完整原件。收到连接中断的提示时先看已安装列表和输出路径，避免二次提交。

```sh
dzc theme import iris.dzctheme
dzc theme export iris -o iris-copy.dzctheme
dzc theme reset-layout
```

## 自定义控件和材质

1. 轻量文件使用 `format: "dezirclip-theme"`、`version: 3`。`id` 为 1–48 个小写英文字母和数字，可用单个连字符分段。`recipe.modes` 里同时保留明暗配方。改动 `recipe` 时保留名称、作者、许可与来源。模板名还可使用 `retro`、`mica`、`acrylic`、`liquid-glass`、`macos`（平白）、`scifi`、`cove`、`folio`。内置与导入的 V3 主题共享编译和控件绘制入口。
2. `native.material` 可选 `opaque`、`blur`、`mica`、`acrylic` 或 `liquid-glass`。`native.extends` 是可选的外观继承，与窗口材质分开。请提供可读的实色回退。澄湾的 `blur` 使用可用的窗后合成或应用内图片处理。减少透明度或无法提供背景时使用实色。调整底色不透明度应保持文字和按钮清晰。
3. `native.controls` 控制开关、工具栏、搜索、选项卡和卡片的形态。`native.typography` 描述文字角色。`native.layers` 中每层指定 `target`、`state` 和 `paint`。卡片和设置分区可用轮廓、渐变、阴影、纹理、网格与图标。搜索、选项卡、工具栏仅支持各自列出的状态及角、线和阴影。完整枚举、参数及必需能力见[绘制合同](../design/contract/native.json)。`native.requires` 中声明的未知能力会阻止加载。
4. 一项设计最多 32 层。单条路径最多 256 条指令，单个渐变最多 16 个色标，关键帧最多 32 个，表达式最多 64 个节点。只可读取尺寸、时间和控件状态。隐藏时停止采样，减少动态效果时检查静态帧。不能通过主题发起网络请求、运行脚本或修改剪贴板。

## 布局可以改到哪里

`layout.breakpoint` 为 520–1600 DIP。`narrow` 使用纵列，`wide` 可使用横排并分配 84–256 DIP 的侧栏。`navigation` 和 `history` 各出现一次。宽布局可用 `grid`，最大列数 2–6、最小列宽 220–560、列间距 0–32 DIP。从 0.5.1 起，多列历史使用瀑布流。按记录顺序将下一张卡片排在当前最短的一列，列高相同时从左到右。卡片按实际内容高度排列，保留主题间距，展开 OCR 或加载缩略图后重新排布。空间不足时实际列数减少。窄布局可用 `list` 或 `compact`。

- 卡片槽位为 `leading`、`heading`、`body`、`detail`、`badges`、`actions`。若指定顺序，必须各出现一次。
- 工具栏可分组、排序及直接显示 1–5 个操作。置顶、清空、标签、表情和设置都要保留。折叠只影响入口位置，确认、隐私保护和授权由应用处理。
- 设置页支持 `single`，宽布局可选 `columns` 或 `rail`。`quickPaste.mode` 可选 `list`、`ring` 或 `single-ring`，全环允许 3–12 扇，半环允许 3–8 扇。环形使用扇区轮廓。自定义快贴窗口轮廓只适用于列表。
- [布局校验代码](../crates/dzc-core/src/domain/theme_layout.rs)列出槽位、尺寸、形状和嵌套限制。更改后检查窄宽切换、键盘顺序、滚动和未保存文本。

### 航邮 · 特快

[下载航邮 · 特快](https://raw.githubusercontent.com/qiyuanhuakai/dezirclip/v0.5.1/design/Airpost-Express.dzctheme)，打开「设置 → 界面设置 → 导入主题」，选中主题后点击「应用此布局」。原有航邮主题也会自动获得多列排版修复。

[航邮工程](../design/airpost-express)使用 V3 的 `native.controls.cards = "ruled"` 和独立布局。它是可导入的示例，不占内置主题名额。打包后可与初版 `airpost` 同时保留。

```sh
dzc theme pack design/airpost-express -o Airpost-Express.dzctheme
dzc theme validate Airpost-Express.dzctheme
dzc theme preview Airpost-Express.dzctheme --scene history --compact --width 410 --height 720 --language zh
```

这些排布由客户端解释，第三方主题可以复用。旧版客户端仍可读取 V3 配色、画法和原有布局字段，紧凑卡片和设置目录按该版本的能力显示。

- 明确指定 `card` 槽位顺序后，紧凑模式把正文与来源、时间分行。把 `leading` 放在首位可以显示当前列表的行号，置顶拖动手柄优先。悬浮或键盘操作时，命令占用标签位置，正文保持原位。
- 为 `single` 或 `columns` 显式指定 `settings.order`，设置页就会按顺序生成编号目录。航邮在 720 DIP 以下使用单栏，达到 720 DIP 后左右两栏可以独立打开和滚动。点分类栏开头的列表图标回到目录。
- 仅需圆角时，使用窗口配方的半径即可。自由轮廓 `path` 会影响鼠标可点击区域。保留角落和边缘空间，检查八个方向的缩放。

## 包内资源和错误定位

用 `pack` 生成清单和 SHA-256 摘要。每包包含 `theme.json`，可单列 `components.json` 中的 `controls`、`typography`、`layers`，同一字段只能定义一次。应用包可有 `layout.json`。`assets/` 下使用小写英文、数字、下划线和连字符命名，支持 PNG、WebP 和受限 SVG。封面可用 `preview.webp`。请参照 [iris.svg](../design/iris/assets/iris.svg) 的闭合路径。禁止脚本、外部引用、链接文件、设备文件、路径穿越、重名或未声明的资源。

| 项目 | 限制 |
| --- | --- |
| 单 JSON 或一包内全部 JSON 合计 | 256 KiB |
| 压缩包、展开后总量、条目数 | 8 MiB、32 MiB、128 项 |
| 位图 | 单边最多 4096 像素，全包最多 16,777,216 像素 |
| SVG | 64 KiB，最多 256 条路径指令，限定 `M L Q C Z` |

用 `validate --json` 查看 `minimumClient`、`capabilities`、`fallbacks` 或出错字段。先修复报告的文件、资源或布局字段再重试。校验时不会向系统申请背景权限，实际材质取决于平台和用户偏好。

## 保留旧主题并迁移

先从旧版本导出原件。`migrate` 不带输出时只报告转换范围。CSS 的任意选择器和浏览器特效可能丢失。保留源文件，逐项核对报告和浅深色截图后再安装新副本。

```sh
dzc theme migrate forest.theme.json --json
dzc theme migrate forest.theme.json --material mica --id forest-native -o forest-native.theme.json
dzc theme compile lake.theme.json --target v2 --id lake-v2 -o lake-v2.theme.json
```

V2 副本保留可移植配方，省略原生材质、变体、布局和动效。含资源的主题需要先把引用替换为不依赖资源的画法。不能将包直接改名为 JSON。遇到署名放不下的错误时请先整理说明并保留所有许可信息。

<a id="english"></a>

## English quick start

Open the current theme name and type to filter built-in and imported designs. **Manage** shows capacity and details, plus export and removal actions for the selected import. Select **Use this layout** to apply a design’s arrangement. From 0.5.1 on, multi-column history places each entry in the shortest column, breaking ties from left to right. Cards keep their natural height and the configured gap. A thumbnail or expanded OCR text can change the height after display.

[Download Airpost Express](https://raw.githubusercontent.com/qiyuanhuakai/dezirclip/v0.5.1/design/Airpost-Express.dzctheme) and import it under **Settings → Appearance → Import theme**. The [Airpost Express example](../design/airpost-express) pairs ruled cards with explicit card slots and an ordered settings directory. It supports compact history and two independently scrollable settings columns at widths of 720 DIP and above.

In **Settings → Appearance**, pick a built-in theme or import a file. Keep the source and export a copy before removing a design. Restore the standard layout independently of its colors. Legacy CSS is imported on a best-effort basis. Run `dzc theme migrate FILE --json` to review losses before writing a separate V3 copy.

Use the desktop bundle’s `dzc` for preview. On macOS run `"/Applications/DezirClip.app/Contents/Helpers/dzc"` and manage installed themes through Settings. The [Iris commands above](#从同一工程生成两类包) work offline. Choose `--language en` for English samples. `.dzctheme` includes app layout, while `.dezirotheme` works with other Native consumers. Use distinct IDs for side-by-side installs. A preview only uses synthetic history. Keep every output separate from the input directory. See the [authoring guide](../skills/dezirclip-theme/SKILL.md) for format, fallback and packaging details.
