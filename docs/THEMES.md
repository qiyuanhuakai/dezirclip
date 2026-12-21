# 主题选择与导入

在「设置 → 界面设置」选择八套内置主题之一，或导入自己的主题。科幻在 MyGo Native 和 Tauri 上都有网格顶栏、切角卡片和 0/1 开关。澄湾和折页使用 MyGo Native 专属控件，Tauri 可以显示它们的配色和兼容窗口材质。

「导入主题」读取本地 `.theme.json`，成功后选中该主题。「导出主题」生成可分享的同格式文件。「删除主题」删除导入文件的本地副本；正在使用时切回云母。内置主题不会被导入文件覆盖。

可以先导入[森林示例](../skills/dezirclip-theme/assets/forest.theme.json)。它包含亮暗模式、渐变标题栏、非对称卡片形状、阴影、表单和选中/悬停/焦点状态。相同 ID 的导入会报错，不静默覆盖；更新时使用新 ID，或先导出备份并删除旧的导入主题。

![主题选择与导入](./images/theme-import.png)

## 选择版本

每个主题都是一个离线 UTF-8 JSON 文件，最大 256 KiB。三个版本合计最多保存 32 个导入主题。

| 格式 | 适用场景 | 示例 |
| --- | --- | --- |
| V3 | MyGo Native 原生控件、窗口材质与交互绘制层 | [澄湾](../design/themes/cove.theme.json)采用磨砂背景、圆形工具键、胶囊搜索和双位开关。[折页](../design/themes/folio.theme.json)采用不透明纸面、无底工具键、下划线搜索和方形勾选框。 |
| V2 | 两端使用可移植配方，适合 beta.17 | 用下方命令导出兼容副本，保留原 V3 文件。 |
| V1 | 保留已有 CSS 主题 | [森林](../skills/dezirclip-theme/assets/forest.theme.json) |

## 制作 MyGo Native 主题

使用支持 V3 的新版 `dzc`。以下命令只访问指定文件，输出路径须尚不存在。修改副本后再次校验即可。

```sh
dzc theme init --template cove --output my.theme.json
dzc theme validate my.theme.json --json
dzc theme compile my.theme.json --id my-cove --output my-cove.theme.json
dzc theme compile my.theme.json --target v2 --id my-cove-v2 --output my-cove-v2.theme.json
```

也可用 `--template folio` 或 `--template scifi` 起步。[科幻模板](../design/themes/scifi.theme.json)演示了不透明窗口、切角和独立的选中刻度。自定义主题的 `name` 是显示名称，`id` 与已导入主题不能重复。编辑时保留来源说明，确认配方所用的颜色角色在明暗模式里都存在。V2 兼容副本会省略 V3 专属的控件形状、绘制层、密度和动效时长。原始 CSS 不会自动转成原生控件。

V3 顶层包含 `format`、`version`、`id`、`name`、可选的作者和说明、`recipe` 与 `native`。`recipe` 使用 Deziro UI 编译后的明暗配方。窗口和交互由 `native` 决定，不需要指定顶层 `base`。

| `native` 字段 | 可选值与效果 |
| --- | --- |
| `material` | 必填，可选 `opaque`、`blur`、`mica`、`liquid-glass`。缺少系统效果时可回退到实色，应用内背景图可使用本地模糊。 |
| `extends` | 可省略。可从 `retro`、`mica`、`acrylic`、`macos`、`liquid-glass`、`scifi` 继承控件尺寸，不决定材质。 |
| `controls` | `toggle` 支持 switch、split、check、binary（0/1 开关）。`toolbar` 支持 button、circle、bare、console（网格顶栏）。`search` 支持 field、capsule、underline。`tabs` 支持 segment、pill、line。`cards` 支持 card、floating、ruled。 |
| `density` 与 `transitionMs` | 密度可选 compact、regular、relaxed。动效时长为 0 至 500 毫秒。 |
| `layers` | 最多 32 层。可使用 stroke 分边描线、corners 独立圆角、shadow 阴影。卡片和设置分组还支持 chamfer 切角，`size` 为 1 至 16，`color` 指定刻度颜色角色。卡片和工具键支持默认、悬浮、按下、选中，标签和设置分组支持默认与选中，搜索框支持默认。 |

### 澄湾和 `blur` 材质

[澄湾](../design/themes/cove.theme.json)的窗口、悬停预览、固定预览和卡片共用 16 DIP 圆角。卡片省略 `corners` 图层时，四角跟随卡片配方。调整窗口圆角时，预览和列表式快贴的底色、边框及窗后模糊会沿同一轮廓裁切。环形快贴只绘制扇区。

在支持窗后合成的 Windows 11 上，`blur` 使用合成器提供的柔化背景，由主题绘制高光和色调。即使兼容调色板为 `acrylic`，也不会启用系统亚克力。应用无法从合成层读取桌面像素。配方中的模糊半径作用于应用内的自定义背景图。MyGo 在图像上执行高斯预滤波和五点扩散，Tauri 使用窗口内的模糊和饱和度滤镜。改变底色不透明度不会使文字和按钮变淡。

没有可用的窗后合成且未设背景图时，窗口使用 `opaqueFill` 实色。系统要求减少透明度时也会切换到实色。

在源码目录中运行 `pnpm run theme:preview -- my-cove.theme.json preview-cove` 可用模拟数据渲染 MyGo 的亮暗模式截图。需要 Rust、Go 和项目依赖，输出目录须尚不存在。离屏预览用于检查控件和排版，窗后模糊效果以实际桌面为准。

## V1 文件格式

CSS 随包保存，无需解压图片或安装字体。

| 字段 | 约定 |
| --- | --- |
| `format` / `version` | `"dezirclip-theme"` / `1` |
| `id` | 1–48 个小写字母、数字或连字符；连字符不能开头、结尾或连续出现 |
| `name` | 1–80 个可打印 Unicode 字符 |
| `author` / `description` | 可选，分别最多 80 / 240 字符 |
| `base` | `mica`、`acrylic`、`liquid-glass`、`retro`、`macos`、`scifi`，选择原生窗口材质 |
| `css` | 完整的非空 CSS 样式表字符串 |

在 Tauri 版中，`base` 选择原生窗口材质，导入 CSS 提供主题的视觉规则。MyGo Native 从 `base` 取得默认预设，再读取它支持的 CSS 变量和控件样式。`macos` 是平白（FlatWhite）的主题文件 ID。

用 JSON 序列化程序生成文件，避免 CSS 的引号和换行造成错误。例如：

```json
{
  "format": "dezirclip-theme",
  "version": 1,
  "id": "my-theme",
  "name": "My theme",
  "base": "mica",
  "css": ":root.theme-custom { --dc-radius: 12px; }\n.theme-custom .history-item { border-radius: 4px 12px; }"
}
```

以上仅演示文件结构；完整主题应同时检查亮暗模式、材质和所有控件状态。

## CSS 契约

运行时给 `html`、`body` 添加 `.theme-custom`，并保留 `.light-mode` 或 `.dark-mode`。使用 `:root.theme-custom` 定义变量，`.theme-custom.dark-mode` 提供暗色值；组件规则以 `.theme-custom` 为作用域。切回内置主题时移除导入样式表。

公共 token 是共享控件的语义接口，不限制主题只能修改颜色：

| 用途 | token |
| --- | --- |
| 表面 | `--dc-surface-window`、`--dc-surface-panel`、`--dc-surface-raised`、`--dc-surface-input`、`--dc-surface-hover`、`--dc-surface-active` |
| 文字 | `--dc-text-primary`、`--dc-text-secondary`、`--dc-text-muted`、`--dc-text-on-accent` |
| 边框 | `--dc-border`、`--dc-border-strong` |
| 强调 | `--dc-accent`、`--dc-accent-hover`、`--dc-accent-soft` |
| 状态 | `--dc-success`、`--dc-warning`、`--dc-danger`、`--dc-info` |
| 圆角 | `--dc-radius`，CSS 长度 |

旧控件继续使用 `--bg-window`、`--text-primary`、`--border-dark`、`--accent-color`、`--icon-btn-*` 等变量。示例给出映射；主题可继续定义材质、渐变、阴影、边框、排版、布局与状态。透明度使用现有的 `--surface-opacity`；标签独立颜色属于数据，应保留 `data-tag` 元素的用户配色。

禁止外部资源。解析器拒绝 `@import`、`@font-face`、`@namespace`、`@document`，以及 `url()`、`src()`、`image-set()` 和对应前缀形式；转义与注释不能绕过。远程、本地和 data URL 均不接受。渐变、CSS 图形、阴影、变量、`calc()`、媒体/容器规则和状态选择器可正常使用。

导入主题只改变界面，不改变内置主题文件、剪贴板内容和数据库结构。CSS 会在前后端分别解析验证；未知元数据、超限或资源引用会被拒绝。

## 将旧主题用于可移植配方

先在设置中导出原始 `.theme.json`。用与应用所用 Deziro UI 版本匹配的审查工具生成单独的报告。报告会列出可转换的配色和尺寸，以及需要保留或手工迁移的布局、选择器和值。将报告里的 `recipe` 对象另存为作者描述，再用 `node scripts/compile-theme.mjs AUTHOR.json OUTPUT.json` 编译。 [转换说明](https://github.com/qiyuanhuakai/deziro-ui/blob/v0.6.2/docs/legacy-theme-migration.md)

应用内的可移植主题包使用 `format: "dezirclip-theme"` 与 `version: 2`，保留第一版包的 `id`、`name`、`base` 等元数据。在 `recipe` 中放入完整的 `deziro-compiled-theme` 编译结果，`css` 留空或省略。包 ID 使用与已有主题不同的值，便于在同一个目录里保留原始 CSS 主题和转换副本。编译结果中的作者、许可和配方 ID 随包保留。

两版的「导入主题」都会先展示配方的浅色和深色效果。确认后才写入并选中，取消会保留当前主题。配方验证失败或预览后原文件改变时会拒绝导入。原始 CSS 文件和现有导入主题都保留。可移植配方单独保存，因此切回较早版本后仍能读取原有 CSS 主题。

## 给 Agent 编写主题

仓库提供 [dezirclip-theme Skill](../skills/dezirclip-theme/SKILL.md) 和完整示例。安装包和独立 CLI 压缩包均包含 `skills/dezirclip-theme/`；应用内可从「设置 → 工具 → Agent Skill → 主题构建」打开该目录。将整个目录复制到 Codex 的 `~/.codex/skills/dezirclip-theme/`，或让 Agent 直接阅读其中的 `SKILL.md`。安装后可用 `$dezirclip-theme` 指定材质、布局和风格，生成完整主题包，再从「设置 → 界面设置 → 导入主题」导入。

用相同的原生解析器校验文件，无需导入或打开历史数据库：

```text
dzc theme validate /absolute/path/to/my.theme.json --json
```

此命令在本次改造后的版本提供。旧 CLI 请使用匹配的新发布包或源码构建。校验通过不等于视觉质量合格，仍需检查历史、标签、设置、菜单、确认框、Quick Paste、窄窗口以及亮暗模式。

公共变量及派生材质位于 [DezirClip 的语义变量](../src/styles/tokens/semantic.css)。内置主题保持各自的材质/装饰，新的控件消费共享契约。优先完善共享控件变量，不继续为每个新控件复制六套覆盖规则。性能和 `!important` 审计范围见[验证记录](./tag-theme-performance.md)。

## 桌面样式的归属和验证

[主题目录](../design/themes.json) 包含六套共用主题和两套 Native 主题。六套共用主题从 Deziro UI v0.8.1 读取，网页端通过同一份
`preset-semantic.css` 选择配色，窗口背景和透明度由宿主控制。更新设计数据后，
运行 `pnpm run surface:tokens` 生成产品的 CSS 变量及 Rust、Go、TypeScript 主题目录。

澄湾和折页使用 [Deziro UI v0.8.1 的 Native 配方](https://github.com/qiyuanhuakai/deziro-ui/tree/v0.8.1/packages/ui-native/themes)。DezirClip 对原生模块和原创主题选择 [GPLv3 授权](https://github.com/qiyuanhuakai/deziro-ui/blob/v0.8.1/LICENSE.md)。Rust 和 Tauri 可以直接使用仓库内快照。MyGo Native 的 `TestNativeThemeSnapshotsMatchPresets` 会核对快照与锁定版本的配方和控件定义。

在仓库根目录执行下列命令可以只读核对快照。更新时去掉 `--check`，检查生成的文件后再提交。

```sh
node scripts/generate-surface-tokens.mjs --native-source "$(go -C frontends/dzc-surface list -m -f '{{.Dir}}' github.com/qiyuanhuakai/deziro-ui/packages/ui-native)/themes" --check
```

`node scripts/audit-theme-css.mjs --check` 检查产品源码的公共入口、六个主题两种模式的
语义变量、未定义的颜色和选择器。组件库内的作者源与编译输出由组件库的
`compile-builtin-themes.mjs --check` 核对。

- [窗口外壳](../src/styles/shell) 和 [桌面变量](../src/styles/tokens) 随 DezirClip 分发。
  剪贴板、设置和字符面板的页面布局分别在对应的 `src/features/*/styles` 中。
- [旧主题样式](../src/styles/legacy) 供导入 CSS 的兼容页面使用。保留原文件、类名及用户样式的优先级。
  旧页面的全局样式不具备局部主题隔离保证。
- 公共组件与配方继续使用 Deziro UI。桌面按需使用独立的按钮、选择框、顶栏、预览工具栏和快捷键样式。
  主题审核覆盖产品消费的样式，不再统计依赖包内未使用的旧主题和演示页面。跨范围的历史总数不可直接比较。

上述页面、窗口和兼容样式来自
[Deziro UI React v0.6.5](https://github.com/qiyuanhuakai/deziro-ui/tree/v0.6.5/packages/ui-react/src/styles)，
最初从 DezirClip 提取，沿用 GPL-3.0-only 和
[上游署名](https://github.com/qiyuanhuakai/deziro-ui/blob/v0.6.5/packages/ui-react/NOTICE)。
平白、液态玻璃、科幻由 qiyuanhuakai 原创，复古、Mica、Acrylic 包含
[tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard) 的派生样式。
