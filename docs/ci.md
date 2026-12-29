# 构建、验收与发布

0.4 使用 Rust 工作区、Go 客户端和 MyGo Native。开发、发布与用户安装的依赖不同。安装与系统要求见 [README](../README.zh-CN.md)，历史双桌面验证记录见 [v0.3.3 存档](https://github.com/qiyuanhuakai/dezirclip/blob/v0.3.3/docs/ci.md)。

## 开发与依赖

本地构建需要 Git、稳定版 Rust、Go 1.27.3 和平台编译工具。Linux 本地桌面需要 GTK 4.14 或更高版本，旧系统优先使用 AppImage。部分仓库验收和发行流程仍需 Node.js 22、`package.json` 指定的 pnpm 和 Python 3.13。用户运行桌面、创作主题和执行独立 CLI 都不需要安装这些开发工具。

```sh
(cd tools && go test -mod=readonly ./... && go run -mod=readonly ./cmd/dzc-dev version check)
go -C tools run -mod=readonly ./cmd/dzc-dev generate --check
cargo test --locked -p dzc-core -p dzc-protocol
(cd clients/go && go test ./...)
(cd frontends/dzc-surface && go test ./...)
go -C tools run -mod=readonly ./cmd/dzc-dev build
```

`dzc-dev build [--target <triple>] [--debug]` 一次调用 Cargo 构建配套程序，再用隔离的 MyGo 模块编译桌面。省略目标时使用 Rust 主机三元组。Windows 和 Linux 输出至 `artifacts/dzc-desktop/<target>`。同架构构建读回程序身份，交叉构建标记为未执行。macOS 的 Rust helper 和离线工具保留在 Cargo 目标目录，签名与 DMG 仍由发行流程处理。`--helpers-only` 仅构建 Rust 程序。

从仓库根目录运行 `go -C tools build -mod=readonly -o ../dist/dzc-dev ./cmd/dzc-dev`，Windows 请把输出名改为 `dzc-dev.exe`。加入 PATH 后可从子目录调用，或在子命令前指定 `--root DIR`。相对输入路径基于工具进程的当前目录。

- `dzc-dev generate --check` 只读核对协议、三语消息、内置主题及表情资源嵌入。单独更新使用 `dzc-dev generate protocol`、`i18n`、`themes` 或 `emoji`。表情命令只同步已有目录与预览素材。
- `dzc-dev generate themes --refresh --check` 同时核对已缓存的公开模块、Iris 与契约。两份本地模块需显式指定 `--native-source` 和 `--presets-source`，与 `--refresh` 互斥。
- `dzc-dev theme preview design/themes/cove.theme.json dist/cove-preview` 使用 Rust 校验器和 MyGo 合成数据渲染，目标目录必须尚不存在。安装版仍用 `dzc theme preview`。

`@tauri-apps/cli` 只在发行脚本中承担现有更新签名格式的生成与测试。替换它前必须用已发布的 Native 客户端、公钥和错签反例验证互通。常规构建不编译 Tauri 桌面，不构建 React 资源，也不打包 WebView2、GTK 3 或 WebKitGTK。

### 更新 Deziro UI

`frontends/dzc-surface/go.mod` 锁定同版 `ui-native` 与 `ui-presets`，0.4.4 使用公开的 [v0.10.5](https://github.com/qiyuanhuakai/deziro-ui/releases/tag/v0.10.5)。使用 Go 子模块标签更新，不要在发行模块中保留指向本机工作区的替换。

```sh
cd frontends/dzc-surface
GOWORK=off go get github.com/qiyuanhuakai/deziro-ui/packages/ui-native@v0.10.5 github.com/qiyuanhuakai/deziro-ui/packages/ui-presets@v0.10.5 github.com/egoist/mygo@v1.0.0-beta.17
GOWORK=off go mod tidy
GOWORK=off go mod verify
go -C ../../tools run -mod=readonly ./cmd/dzc-dev generate themes --refresh
go -C ../../tools run -mod=readonly ./cmd/dzc-dev generate --check
GOWORK=off go test ./...
```

检查 `go.sum`、MyGo 版本与[运行库补丁清单及复核记录](mygo-patches.md)。若升级 MyGo，先对照上游和产品调用点逐项决定去留，再同步清单、模块摘要与构建脚本。重新验证八套主题的 16 组结果、独立主题、资源包和实际控件。对不同的输出查图，保留原主题和降级原因。见[主题作者指南](THEMES.md)。

## CI 与发行演练

[CI](../.github/workflows/ci.yml) 在 PR、master 推送和手动触发时按变更范围选择检查。发布按指定提交独立执行 `source-acceptance`。查看汇总时区分成功、未选中、运行器不可用与实际测试失败。macOS 的打包与系统交互在[单独的工作流](../.github/workflows/macos-mygo.yml)中完成。

在待测分支设置 `REF` 后运行下列命令。演练不会公开发布或改写更新通道。

```sh
gh workflow run ci.yml --ref "$REF" -f mode=source-acceptance
gh workflow run macos-mygo.yml --ref "$REF"
gh workflow run release.yml --ref "$REF" -f mode=verify-release-builds
```

最后一个命令在 Windows 与 Linux 两种架构上构建桌面和独立 CLI，检查归档身份。成功后指定原构建的运行编号和轮次，复核对应提交生成的安装包。此步骤额外包括 Windows ARM64 运行验收。

```sh
gh workflow run release.yml --ref "$REF" -f mode=verify-rehearsed-runtime \
  -f release-run-id="$RUN_ID" -f release-run-attempt="$ATTEMPT"
```

- Windows 检查安装、版本和组件身份、升级、文件受限、卸载和数据保留。ARM64 的实际运行记录单独归档。
- Linux 在两种架构验证最终程序与包管理器事务。`scripts/compat/test-appimages.sh` 在隔离的旧系统基线上离线启动，检查 GTK、GLib、主窗口、后台进程和随包主题入口。系统包依赖见 [Linux 安装](LINUX_INSTALL.md)。
- macOS 分架构挂载并启动 DMG，检查 helper、窗口和系统行为，验证已签名更新、窗口就绪、回退和篡改拒绝。分支演练使用一次性更新凭据，标签发布使用发行密钥。
- 独立桌面抽查见 [0.4 验证记录](verification-v0.4.md)。历史性能测试工具可从 [RC.4 快照](https://github.com/qiyuanhuakai/dezirclip/tree/v0.4.0-rc.4/scripts/performance) 查阅。

## 发布标签

1. 在 `tools/` 运行 `go build -mod=readonly -o ../dist/dzc-dev ./cmd/dzc-dev`，将输出目录加入 PATH。以根 `Cargo.toml` 的工作区版本为准，用 `dzc-dev version set vX.Y.Z` 一次更新工作区、本地成员锁、桌面配置和过渡期的 `package.json`。只接受比当前版本更高的发行号。增加 `docs/releases/<tag>.md` 后运行 `dzc-dev version check vX.Y.Z`，提交并核对源码身份。省略版本的检查不要求发布说明。工具不会打标签或推送。
2. 指向目标提交的 `v*` 标签会触发 [Release](../.github/workflows/release.yml)。工作流核对签名配置和版本，创建草稿，执行源码准入、平台构建、安装验收和上传读回。普通标签在通过封存后自动发布，带预发布标记的标签只推进 Native Preview。
3. 在常规完整发布中核对以下 32 个产品附件，另有 `dezirclip-candidate.json`。源码托管页面自动生成的源码链接不计入总数。

| 范围 | 产品附件 | 数量 |
| --- | --- | ---: |
| Windows x64、ARM64 | NSIS 安装程序及各自的 `.sig` | 4 |
| Linux x64、ARM64 | AppImage、DEB、RPM 和对应签名，每个 AppImage 另有 `.zsync` | 14 |
| Arch x86_64 | `dezirclip-mygo-bin` 包与源包 | 2 |
| macOS Intel、Apple Silicon | 各一份 DMG 和对应签名 | 4 |
| 独立 CLI | Windows 与 Linux 两种架构的归档和 `.sha256` | 8 |

没有 Windows 便携桌面 ZIP、Flatpak、Tauri 桌面包或通用 macOS ZIP。独立 `dzc` 的 Windows ZIP 不含桌面程序。安装和签名验证后再次核对[独立更新索引](updater.md)以及 AppImage 内嵌源、控制文件和下载地址。

## 只补跑失败的平台

未封存时在原 Release 上执行下面的一个重跑命令。遇到 Apple Silicon 排队后取消时，可按 `DMG (darwin-aarch64)` 的任务 ID 补跑。

```sh
gh run view "$RUN_ID" --json jobs --jq '.jobs[] | {name, databaseId}'
gh run rerun --job "$JOB_ID"
# 多个失败任务一起补跑
gh run rerun "$RUN_ID" --failed
```

下游读回和封存会随依赖重跑。同一 run、提交和任务名只承认截至指定轮次最近一次实际执行的结果。新失败不会被旧成功覆盖。归档以 artifact ID、任务、时间和摘要绑定。过期或丢失的归档需要重新生成，不能拿其他提交的成功记录代替。

正式版必须有完整矩阵。预览版只有在维护者另行选择、原运行已经结束且仅 macOS 阻塞时，才可从原预览标签使用 `publish-preview-without-macos`，指定原 `release-run-id` 和最后的 `release-run-attempt`。它会公开缺少两份 DMG 的预览版，保留缺失声明和原始记录。常规发布不会自动执行此操作。

## 独立复核与恢复

预览标签附注首行恰为 `review-before-seal` 时，保留通过前置验收的草稿，等待独立复核。恢复使用原始标签、发布 run 和 attempt。下列入口保留既有命名以兼容已归档的运行。历史标签按对应版本的资产与签名规则只读复核。

| 情况 | `release.yml` 的 `mode` | 是否写入 |
| --- | --- | --- |
| 复核已公开的候选封存 | `verify-published-seal` | 仅读取发行附件并保存验收报告 |
| 验证已公开的 Windows ARM64 安装包 | `replay-windows-arm64` | 只读复核封存，另存升级和安装报告 |
| 模拟中断与重建 | `replay-release-recovery` | 仅演练 |
| 原验收齐全，草稿停在复核或封存阶段 | `resume-dual-draft` | 复核通过后发布并同步 |
| 已公开，通道同步中断 | `sync-dual-channel` | 核对后同步对应通道 |

```sh
gh workflow run release.yml --ref master -f mode=verify-published-seal \
  -f tag="$TAG" -f release-run-id="$RUN_ID" -f release-run-attempt="$ATTEMPT"
```

验证指定版本的 Windows ARM64 升级时，将上例的 `mode` 改为 `replay-windows-arm64`，保留原标签、运行编号和轮次。0.4 起从签名的 0.3.3 Native 兼容版升级。历史双桌面版本沿用 0.2.0 起点。不带这三个参数时只运行原有的历史样例，不能作为新版本的升级证明。

恢复时限由所需 GitHub Actions 归档中最早的 `expires_at` 决定。缺失原始证明、已有同名异内容附件、签名错误或来源不匹配都会阻止恢复。已封存版本始终使用封存所绑定的任务与附件。跨轮次证据规则见 [release-attempts](../scripts/release-attempts.mjs)，版本与候选核对见 [updater-release](../scripts/updater-release.mjs)。
