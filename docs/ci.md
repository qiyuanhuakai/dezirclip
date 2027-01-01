# 构建、验收与发布

0.5 的开发入口是 `dzc-dev`。终端用户使用随包的 `dzc`，无需安装开发工具。见[用户指南](../README.zh-CN.md)、[兼容约定](../COMPATIBILITY.md)和[0.4.4 构建流程存档](https://github.com/qiyuanhuakai/dezirclip/blob/v0.4.4/docs/ci.md)。

## 从干净检出开始

准备 Git、稳定版 Rust、Go 1.27.3 和目标平台编译工具。Linux 桌面需要 GTK 4.14 或更高版本，旧系统可用 AppImage。CI 的系统依赖见 [Linux 准备脚本](../scripts/ci/linux-dependencies.sh)。在仓库根目录构建工具，Windows 把输出文件名改为 `dzc-dev.exe`。在 Windows PowerShell 中用 `$env:CGO_ENABLED = '0'` 等设置环境变量。

```sh
export CGO_ENABLED=0 GOWORK=off
go -C tools build -mod=readonly -o ../dist/dzc-dev ./cmd/dzc-dev
export PATH="$PWD/dist:$PATH"
dzc-dev version check
dzc-dev generate --check
dzc-dev guard audit
dzc-dev test unit --list
dzc-dev test unit
dzc-dev build
```

可从子目录调用，或在命令前指定 `dzc-dev --root DIR`。相对输入路径基于工具进程的当前目录。无参数显示帮助，错误返回非零。CI 如需解析输出，将标准输出和标准错误分开。

`dzc-dev build [--target <triple>] [--debug]` 一次调用 Cargo 构建配套程序，再用隔离的 MyGo 模块编译桌面。省略目标时使用 Rust 主机三元组。Windows 和 Linux 输出至 `artifacts/dzc-desktop/<target>`。同架构构建读回程序身份，交叉构建标记为未执行。macOS 的 Rust helper 和离线工具保留在 Cargo 目标目录，签名与 DMG 仍由发行流程处理。`--helpers-only` 仅构建 Rust 程序。

- `dzc-dev generate --check` 只读核对协议、三语消息、内置主题及表情资源嵌入。单独更新使用 `dzc-dev generate protocol`、`i18n`、`themes` 或 `emoji`。默认同步已提交的表情资源，重建图集时显式传入 `--artwork DIR` 指向 Twemoji 的 `assets/72x72`。
- `dzc-dev generate themes --refresh --check` 同时核对已缓存的公开模块、Iris 与契约。两份本地模块需显式指定 `--native-source` 和 `--presets-source`，与 `--refresh` 互斥。
- `dzc-dev theme preview design/themes/cove.theme.json dist/cove-preview` 使用 Rust 校验器和 MyGo 合成数据渲染，目标目录必须尚不存在。安装版仍用 `dzc theme preview`。
- `dzc-dev test desktop --list` 和 `dzc-dev test integration --list` 列出真实会话和集成场景。使用 `--scenario 名称,名称` 筛选，`--desktop-dir DIR` 指定完整构建，`--report FILE` 保存报告。平台筛选可加 `--platform linux`。未选中或缺少环境的用例不能算作通过。会改动安装、系统剪贴板或前台焦点的 Windows 验收仅在一次性托管环境运行。
- `dzc-dev package --target TRIPLE --revision SHA` 生成独立 CLI，`dzc-dev verify package FILE --revision SHA` 验证归档。`--static-only` 只做静态核对。桌面打包使用 `dzc-dev package desktop --target PLATFORM --revision SHA --out DIR`，平台名例如 `linux-x86_64`。装配 SDK、附加文件及平台参数见[桌面打包脚本](../scripts/ci/desktop-release.sh)和[发行工作流](../.github/workflows/release.yml)。构建和打包不需要发布密钥。
- `dzc-dev guard run COMMAND ...` 在受控路径拦截 18 个退役命令，子进程忽略失败也会导致检查失败。多步骤工作流使用 `guard install DIR`、将该目录放入后续 PATH 首位、最后执行 `guard check DIR`。容器和沙箱内部另装哨兵。`guard audit` 检查受版本控制的源文件、绝对调用、依赖声明与嵌入命令。它不拦截操作系统任意进程。托管 Actions 本身、系统包管理器的内部实现和 GNOME Shell 的 GJS 扩展各自独立。项目命令不要求安装 Node.js 或 Python。

### 更新 Deziro UI

`frontends/dzc-surface/go.mod` 锁定同版 `ui-native` 与 `ui-presets`，0.5.0 使用公开的 [v0.10.5](https://github.com/qiyuanhuakai/deziro-ui/releases/tag/v0.10.5)。使用 Go 子模块标签更新，不要在发行模块中保留指向本机工作区的替换。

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

## 1.0 维护门槛

`dzc-dev version check` 同时检查[依赖组合](../tools/internal/version/maintenance.go)。它对照桌面、共享 Go 客户端和开发工具的直接依赖与 `go.sum`，拒绝未复核的版本、替换或摘要变动。三个模块在 `GOWORK=off` 下分别运行 `go list -mod=readonly -m all` 和 `go mod verify` 复查实际选用的模块。1.0.x 如需修复安全或兼容问题，应同时评估原生补丁、主题和 CLI 消费者。

1.0 候选期保留功能建议表单。仅在准备 1.0.0 正式提交时按[维护清单](../MAINTENANCE.md)移除该文件，`version check` 会在正式版及之后拦截未移除的入口，`version set` 不会代为删除。用真实候选和正式包分别复验，不复用 0.5.0 的发布凭据。

## CI 与非公开演练

[CI](../.github/workflows/ci.yml) 在 PR、master 推送和手动触发时按变更范围选择检查。发布按指定提交独立执行 `source-acceptance`。查看汇总时区分成功、未选中、运行器不可用与实际测试失败。macOS 的打包与系统交互在[单独的工作流](../.github/workflows/macos-mygo.yml)中完成。

在待测分支设置 `REF` 后运行下列命令。演练不会公开发布或改写更新通道。

```sh
gh workflow run ci.yml --ref "$REF" -f mode=source-acceptance
gh workflow run macos-mygo.yml --ref "$REF"
gh workflow run release.yml --ref "$REF" -f mode=verify-release-builds
```

`verify-release-builds` 同时运行源码准入、四组 Windows/Linux 桌面与独立 CLI、Intel 和 Apple Silicon 的 DMG、安装升级以及全部归档的独立重建。临时签名凭据只用于演练。汇总任务读回原件，检查旧客户端互通及发布中断恢复。若只需重验已成功的演练，使用相同提交和完整构建的运行号、轮次。

```sh
gh workflow run release.yml --ref "$REF" -f mode=verify-rehearsed-runtime \
  -f release-run-id="$RUN_ID" -f release-run-attempt="$ATTEMPT"
```

- Windows 检查安装、版本和组件身份、升级、文件受限、卸载和数据保留。ARM64 的实际运行记录单独归档。
- Linux 在两种架构验证最终程序与包管理器事务。`scripts/compat/test-appimages.sh` 在隔离的旧系统基线上离线启动，检查 GTK、GLib、主窗口、后台进程和随包主题入口。系统包依赖见 [Linux 安装](LINUX_INSTALL.md)。
- macOS 分架构挂载并启动 DMG，检查 helper、窗口和系统行为，验证已签名更新、窗口就绪、回退和篡改拒绝。分支演练使用一次性更新凭据，标签发布使用发行密钥。

在本地执行 `dzc-dev release plan` 查看矩阵，`dzc-dev release rehearse` 演练故障。`dzc-dev release verify --dir DIR --revision SHA` 复核完整产品目录，封存清单单独保存。完整托管复核还会检查 GitHub 任务和归档来源。详见[验证记录](verification-v0.5.md)、[签名与更新](updater.md)。

## 发布标签

从 RC.4 起，`release.yml` 把仓库中原有的 `TAURI_SIGNING_PRIVATE_KEY` 与 `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` 分别映射到 `DZC_SIGNING_PRIVATE_KEY` 和 `DZC_SIGNING_PRIVATE_KEY_PASSWORD`。macOS 可复用工作流也接收这两个新名称。仅标签发布的签名步骤取得这些值。演练使用一次性密钥。历史客户端验证会拒绝携带凭据的环境，并从子进程剔除新旧变量。更新公钥和旧签名样例保持不变。

1. 在 `tools/` 运行 `go build -mod=readonly -o ../dist/dzc-dev ./cmd/dzc-dev`，将输出目录加入 PATH。以根 `Cargo.toml` 的工作区版本为准，用 `dzc-dev version set vX.Y.Z` 一次更新工作区、本地成员锁和 `packaging/desktop.json`。只接受比当前版本更高的发行号。增加 `docs/releases/<tag>.md` 后运行 `dzc-dev version check vX.Y.Z`，提交并核对源码身份。省略版本的检查不要求发布说明。工具不会打标签或推送。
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

如果创建草稿后暂时查不到该标签，请先核对 GitHub 上的草稿、标签和目标提交。RC.1 发布后的工具增加了只读重查。完整列表暂未返回新草稿时，工具最多额外查询 5 次，累计等待 7.75 秒，只发送一次创建请求。遇到同名冲突会立即停止。若仍未读到草稿，确认没有冲突后在原运行中补跑上传作业，保留已验证的构建与附件。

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
| 复验已公开的 Windows ARM64 或 x64 安装程序 | `replay-windows-arm64` 或 `replay-windows-candidate` | 仅读取发行，另存安装报告 |
| 复验 Linux 安装和升级 | `replay-linux-runtime` | 仅读取发行，另存安装报告 |
| 模拟中断与重建 | `replay-release-recovery` | 仅演练 |
| 原验收齐全，草稿停在复核或封存阶段 | `resume-dual-draft` | 复核通过后发布并同步 |
| 已公开，通道同步中断 | `sync-dual-channel` | 核对后同步对应通道 |

```sh
gh workflow run release.yml --ref "$TAG" -f mode=verify-published-seal \
  -f tag="$TAG" -f release-run-id="$RUN_ID" -f release-run-attempt="$ATTEMPT"
```

对 0.5 发行物使用原始标签作为工作流引用。检查 0.3.3 或 0.4.4 等旧封存时，从提供新工具的分支启动，只读核对并传入原标签和原始凭据引用。Windows 复验不带三个参数时只测试已封存的 0.3.3 Native 升至 0.4.4，不能代表新版本验收。

## 升级验收起点

[升级清单](../tools/internal/upgrade/checkpoints.go)固定版本号、提交、公开封存清单的 SHA-256、封存格式和数据库格式。运行 `dzc-dev release baselines` 查看当前候选所需版本，完整克隆中用 `dzc-dev release check-clients` 核对本地标签。实际下载由 `dzc-dev release baselines --target windows-x86_64 --dir PARENT` 等命令完成。目标父目录须存在，版本子目录须未创建。

- 0.5.0 的 Windows 和 Linux 安装验收包含 0.3.3、0.4.4、0.5.0-rc.4 三个独立起点。验证器使用相同版本的原客户端源码，校验本次全部更新签名。安装、客户端验签和已发布制品复核分别记录。
- 在修改工程版本前，可用 `dzc-dev release baselines --tag v1.0.0-rc.1` 预览 1.0 的验收起点。当前为 0.3.3、0.4.4 和 0.5.0 三个正式版，0.4.4 可跳过 0.5.0 直升。此查询不下载文件，不创建标签。下载和出具验收记录仍须使用与候选版本匹配的源码，单独的历史 Windows 复验沿用原有版本对。
- 每次正式版公开后，先独立下载验证，再将该版提交和封存摘要追加到清单。后续版本自动纳入比自身更早的正式版。登记的候选版只参与对应正式版的验收。同一版本不会下载自身，复核旧凭据时使用原标签。
- 旧格式从桌面和 CLI 分别上传的截止时间核查文件。新格式还会验证六个平台构建、原生模块摘要、来源作业与单次上传截止时间。安装前会在无发布凭据的环境中重新核对输入。数据库格式 24 应生成一份可验证的恢复快照，格式 25 不应重复迁移。

只读复核和恢复写入分开。读取私有草稿需 GitHub 提供草稿可见权限，复核程序拒绝写请求。恢复时限由所需 GitHub Actions 归档中最早的 `expires_at` 决定。缺失原始证明、已有同名异内容附件、签名错误或来源不匹配都会阻止恢复。封存后沿用绑定的来源。实现见[轮次选择](../tools/internal/release/attempts.go)、[候选封存](../tools/internal/release/seal.go)和[通道发布](../tools/internal/release/channel.go)。
