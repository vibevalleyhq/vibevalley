# 开发

本机运行、检查、改契约与发版指南。命令总表见 [AGENTS.md](../AGENTS.md)，分层见 [architecture.md](architecture.md)。

## 跑起来

前置：Go `1.27.3`（照 `go.mod`）、GNU `make`（系统自带）；在 macOS 上构建灵动岛需 Xcode / Swift 6。执行会话使用本机已登录的环境（Claude Code、Codex、ACP），内置环境与主助手只需 DeepSeek 密钥。

```bash
go mod download                             # 预拉取 Go 依赖（新 worktree 可直接跑 .vibevalley/setup）
make dev                                    # 启动 MyGo 原生桌面端（内嵌服务端，dev 默认 127.0.0.1:8790）
make dev-server                             # 独立服务端（dev 8790 / release 8787）
go run ./cmd/vibevalley-cli doctor          # 命令行检查服务端、切片流与环境
make island-test                            # 运行 macOS Swift 灵动岛单元测试
```

- **通道与目录**：端口与数据目录按发布通道隔离：`release`（`8787` / `~/.vibevalley`）、`beta`（`8788` / `~/.vibevalley-beta`）、`alpha`（`8789` / `~/.vibevalley-alpha`）、`dev`（`8790` / `~/.vibevalley-dev`），可用 `VIBEVALLEY_CHANNEL`/`VIBEVALLEY_PORT`/`VIBEVALLEY_HOME` 覆盖。空间默认 `~/vibevalley-dev`（`VIBEVALLEY_WORK_ROOT`，含 `repos/` 与 `worktrees/`）（[客户端](subsystems/app.md)、[核心状态](subsystems/core.md)）。
- **实机自动化与领域调试（`mygo/plugins/automation` + VDP）**：原生 UI 树、输入、菜单、等待稳定与截图统一走 MyGo 官方 `github.com/egoist/mygo/plugins/automation`（设 `MYGO_AUTOMATION=/tmp/vv.sock`，用 `mygo-automation` 驱动，正式发版经 `-tags mygo_noinspector` 剥离）；领域状态/指标/PTY/切片检查传 `VIBEVALLEY_DEBUG_PORT=0` 启动回环 HTTP 调试门（写入 `0600` `$VIBEVALLEY_HOME/debug.json`），用 `vibevalley-cli debug`（`discover`/`version`/`state`/`call`/`server-slice`/`server-rpc`）校验（[应用验收](../.agents/skills/vv-acceptance/references/app.md)）。

## 检查和测试

日常开发优先跑受影响包的窄测试，提交前运行全套门禁：

```bash
go test ./internal/<pkg>/...                # 单跑受影响 Go 包测试
make check                                  # lint（go vet + mygo i18n/vet + cse all --strict）+ go test ./...
make lint                                   # 仅跑静态检查（不跑单测）
go run ./cmd/cse metrics                    # 查看七维反熵增健康度大盘（圈复杂度、扇出、爆炸半径、假接口等）
go run ./cmd/cse docs                       # 校验文档链接、锚点、AGENTS.md 目录、上下文预算与包归属
make race                                   # CGO_ENABLED=1 go test -race ./...
make build                                  # CGO_ENABLED=0 编译全部 Go 二进制
make island-build && make island-test       # 构建与测试 macOS Swift 灵动岛
```

| 门禁 | 检查内容 |
|---|---|
| `go vet ./...` & `mygo vet .` | Go 静态分析与 MyGo UI 信号/视图规则检查 |
| `mygo i18n check -generated .` | 校验 `locales/{en,zh-Hans}.json` 与 `locales/catalog_gen.go` 同步（修改词典后跑 `make i18n-gen`） |
| `go run ./cmd/cse guard` | 分层无环 DAG、`CGO_ENABLED=0`、术语围栏、边界强类型与 MyGo 单轨护栏 |
| `go run ./cmd/cse modernize` | Go 1.27 现代化语法、跨平台构建标签与跨包 `Deprecated:` 检查 |
| `go run ./cmd/cse doctor --strict` | 函数圈复杂度/嵌套、包扇出、高波及导出面、假接口与文档字节的 `cse.lock` 单向棘轮 |
| `go run ./cmd/cse docs` | 本地 Markdown 断链与 `#anchor`、`AGENTS.md` 目录、四级预算、孤儿文档与包归属检查 |
| `make race` & CI 矩阵 | `CGO_ENABLED=1 go test -race ./...`、`GOOS=linux go build ./...`、`govulncheck`（见 [ci.yml](../.github/workflows/ci.yml)） |

- **Worktree 自举脚本**：新开隔离 worktree 运行 [`.vibevalley/setup`](../.vibevalley/setup)（`go mod download`），交付前运行 [`.vibevalley/check`](../.vibevalley/check)（清理宿主机环境变量后执行 `make check && make island-test`）。

## 发版与 macOS 打包

`Makefile` 与 `scripts/package-mac.sh` 提供统一的纯 Go + Swift `.app` 打包脚本（Go 与 Swift 并行编译，自动捆绑 `libghostty-vt.dylib`、生成 `AppIcon.icns` 与 `Info.plist`）：

```bash
make package-mac CHANNEL=release VERSION=0.9.0  # 打包 dist/VibeValley.app
make install-mac CHANNEL=alpha                  # 打包并安装 /Applications/VibeValley-Alpha.app
make alpha                                      # 生成本地 alpha 包与 ~/.vibevalley-alpha/updates/release.json
```

推送 `v*` 标签触发 [release.yml](../.github/workflows/release.yml)：先跑 Go + Swift 测试，再打包 `.app`（含 `libghostty-vt.dylib`）；配置 Developer ID 密钥后自动签名、`notarytool` 公证并 `stapler` 装订，生成 `SHA512SUMS.txt` 与 `release.json` 发布 GitHub Release。

## 分支、提交和 PR

`main` 仅经 PR squash 合并，需全部 CI job 通过。完整流程见 [vv-pr](../.agents/skills/vv-pr/SKILL.md)。

- **分支与提交**：分支名 `<feat|fix|docs|chore|refactor|test>/<kebab-case>`。提交标题为英文单句陈述改后行为（≤100 字符、无句号，中文界面词用「」）。
- **PR 正文**：按 [PR 模板](../.github/pull_request_template.md) 与 [writing.md](style/writing.md) 写 `## What changed`、`## Changelog`、`## Checks`（附 [vv-acceptance](../.agents/skills/vv-acceptance/SKILL.md) 证据）与 `## Not verified`。

## 改契约、规则和表

- **协议契约**：修改 `internal/protocol/` 下的结构体与 `endpoints.go`，服务端 `internal/server/router.go` 保持穷尽分发，并同步 `tests/compat/` 契约测试。
- **纯规则**：放 `internal/core/` 或所属领域包，在同包 `*_test.go` 覆盖边界与并发场景。
- **数据库表与迁移**：统一修改 `internal/store/migrations.go` 与对应服务文件，禁止在业务域维护内存影子库或侧车 JSON。
- **双语词典**：修改 `locales/en.json` 与 `locales/zh-Hans.json` 后执行 `make i18n-gen && make i18n-check`。

## 命令行快速用法

`cmd/vibevalley-cli` 按 `--server`/`VIBEVALLEY_SERVER` > `auth.json`（`0600`）> `server.json` > 通道默认端口解析地址，支持 `--json` 与 `--dry-run`：

```bash
go run ./cmd/vibevalley-cli doctor --metrics --json
go run ./cmd/vibevalley-cli issue list --json
go run ./cmd/vibevalley-cli issue create "Fix bug" --repo my-repo
go run ./cmd/vibevalley-cli issue status 1 todo
go run ./cmd/vibevalley-cli debug discover --json
go run ./cmd/vibevalley-cli debug call Shell.getState '{}' --json
```

服务端验收步骤见 [server.md](../.agents/skills/vv-acceptance/references/server.md)。

## 素材与图标

原始品牌与图标素材在独立仓库 `vibevalley-assets`（同级目录或 `VIBEVALLEY_ASSETS_REPO`），用 `design/sync-assets.sh`（`--all` / `--with-avatars`）同步轻量成品到 `assets/`；3D Low-Poly 农场由纯 Go `gui/engine` 实时渲染，`AppIcon.icns` 在 `make package-mac` 时从 `assets/brand/appicon-<channel>.png` 生成。
