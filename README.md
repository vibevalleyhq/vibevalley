<h1 align="center">VibeValley · 码农场物语</h1>

> **写代码，如收菜 · Coding, like harvest time.**
>
> **给本地 AI 编码小队配上共同大脑与 3 分钟可视化收成台 —— 别的工具帮你生成得更快，VibeValley 帮你在 AI 狂飙时不把项目改烂。**
>
> *A shared brain and a 3-minute visual harvest bench for your local AI coding squad — other tools help you generate faster; VibeValley keeps AI from breaking your codebase at full speed.*

用 `Cursor` + `Obsidian` + `Linear`，或是普通的多终端 CLI 并发器时，总会撞上同一道裂缝：要么**没有共享长期大脑**（切换 `Claude Code`、`Codex`、`Antigravity` 就得重新复制背景），要么干完活只甩给你一坨几千行的裸 Diff。**VibeValley** 把**共同大脑**、**3 分钟可视化收成台**与**渐进不改烂的秩序**收进一个纯 Go 1.27 + [MyGo](https://github.com/egoist/mygo)（`CGO_ENABLED=0`）原生桌面工作台，并在纯 Go Pixelcore 像素江南农场与 macOS Swift 刘海灵动岛上以平静的环境感知呈现真实进度（[概念](docs/concepts.md)）。

![纸雕农场：仓库化作江南院落，真实执行进度长成庄稼](docs/images/farm.png)

## 核心卖点 · 三大支柱（3-Minute Wedge）

| 支柱 | 在 VibeValley 里 |
|---|---|
| **1. 共同大脑（Living Context）** | **3+1 规范原语 `Note`**（结构化文档 `doc`、四视图多维表 `base`、原生白板画布 `canvas`、多媒体工程 `media`）按目录持久化，基于 `pkg/crdt` 支持多人多 Agent 实时共编、按 `origin` 审计历史与双向图谱；经本机 **两工具渐进网关 `/mcp`**（`vv_list_tools` + `vv_call_tool`）直接连通已登录的 `Claude Code`、`Codex`、`Antigravity`（`agy` / ACP）与内置 `Vivian` 运行时——**中途无损换环境也不丢上下文**。 |
| **2. 3 分钟可视化收成台（Visual Harvest）** | 每个并发分支完成时不再甩回几千行裸 Diff，而是自动回写图文并茂的**可视化收成单**（`DeliveryReceipt`）：**KPI 指标卡**、**Before/After 对比滑杆**、**SVG 架构/流程图**与**干净提交链**（分支、Diff 与冲突预检）。让你在 **3 分钟内看清改了什么、靠什么证伪**，敢拍板合入 `main` 或提 PR。 |
| **3. 渐进不改烂（Progressive Control）** | **BYO 零抽成 · 分田隔离 · 秩序守门**：纯 Go + MyGo 原生渲染、本机 `127.0.0.1` 数据主权，零云端加价直接驱使你本机已有订阅；每个任务独占分支与 `git worktree`（最多 6 路并发，每仓默认 3 路），配合环境额度与每日预算护栏、窄切片验收标准与随时打回机制，在 AI 狂飙时不把项目改烂。 |

在这三根支柱之外，配套表面保持极简克制：`cmd/vibevalley` 内建基于 `libghostty-vt.dylib` 的原生终端、频道话题、持久记忆与纯 Go `gui/engine` 3D Low-Poly 赛博江南农场，并由 `apps/island` 提供 macOS 刘海灵动岛伴生进程；支持接入微信、飞书、QQ 远程派活；`cmd/vibevalley-server` 与客户端天然解耦，可按需开启受 Bearer 令牌保护的 Tailscale / 局域网远程门，搭配纯 Go HTTP 命令行 `cmd/vibevalley-cli`（[架构总览](docs/architecture.md)）。

> [!WARNING]
> **版本稳定性与风险提示（Use at your own risk）**：
> - **`0.1`–`0.4` 为高频破坏性迭代版本**：接口、数据库表结构与落盘格式都会持续调整，且内部不留兼容垫片；升级前请先备份 `$VIBEVALLEY_HOME`。**`0.5+` 版本起进入稳定期**，不再做频繁破坏性变更。
> - **无沙箱、无逐条权限确认**：编码 Agent 会话在本机直接执行命令与修改文件；请仅挂载信任的代码仓库。本机 HTTP 门仅监听 `127.0.0.1`，切勿直接暴露到公网；如需跨设备访问，请使用内置的受认证远程访问门并配合 Tailscale。

![全局地图：每个仓库一座岛，清晰呈现并发上限与在办任务](docs/images/map.png)

## 架构一眼看懂

```mermaid
flowchart LR
  you(["你"]) --> desktop["原生桌面端 cmd/vibevalley<br/>MyGo GPU UI · gui/engine 3D 农场 · pkg/canvas · apps/island"]
  cli["命令行 cmd/vibevalley-cli<br/>纯 Go HTTP · --json / --dry-run"] -- "127.0.0.1 / 远程门" --> gateway
  desktop -- "进程内桥" --> gateway
  subgraph server["Go 服务端 cmd/vibevalley-server（可内嵌，也可独立部署）"]
    gateway["internal/server/gateway<br/>bridge · http · remote"] --> router["internal/server/router.go<br/>EndpointId 穷尽分发"]
    router --> domains["internal/server/svc/*<br/>issue · note · channel · agent · repo · cron · media · voice"]
    domains -- "事务写入 + Outbox" --> db[("internal/store<br/>SQLite")]
    db -- "SliceMask" --> feed["StateFeed + internal/core<br/>6 路切片：board · sessions · collab · inbox · ops · farm"]
  end
  feed -- "进程内订阅 / SSE" --> desktop & cli
  domains -- "pkg/oar 会话" --> env["本机编码环境<br/>Claude Code · Codex · Antigravity / ACP · 内置 Vivian"]
  env -- "两工具渐进网关 /mcp" --> gateway
  env --> repos[("你的仓库<br/>工作区或任务 worktree")]
```

- **单一 Go 服务端**（`internal/server`）：采用 `gateway/` → `router.go` → `svc/*` → `internal/store`（内置纯 Go SQLite WAL）+ `Outbox` → `StateFeed` 架构；持久化状态以数据库为唯一真源。
- **纯规则与投影内核**（`internal/core`）：统一承担任务状态机、轨迹折叠、定时任务计算，以及 6 路域切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）纯投影。
- **强类型协议单源**（`internal/protocol`）：Go 结构体与端点表统一声明全部 `/api/v1`、SSE、VDP 与宿主契约，进门一次解码。详见 [docs/architecture.md](docs/architecture.md)。
- **原生客户端与 CLI**（`cmd/vibevalley`、`cmd/vibevalley-cli`、`apps/island`）：桌面端、CLI 与独立服务端共用同一套强类型契约与 6 路切片流。

## 快速开始

### 环境要求

- **系统**：macOS（Apple Silicon，macOS 14 或更高版本，含 Swift 6 用于 `apps/island`）；独立服务端与命令行可跨平台编译运行纯 Go 二进制（`CGO_ENABLED=0`）。
- **工具链**：Go `1.27.3`（照 `go.mod`）、GNU `make`（系统自带）、Xcode / Swift 6（构建 macOS 刘海灵动岛）。
- **编码环境与密钥**：至少一个已登录本机环境——[Claude Code](https://docs.anthropic.com/en/docs/claude-code)、[Codex](https://github.com/openai/codex)、Antigravity（`agy`）或其他 ACP 环境（或仅用内置运行时）；另需一把 [DeepSeek](https://platform.deepseek.com/) API 密钥供主助手与内置运行时使用。

### 从源码运行

```bash
git clone https://github.com/vibevalleyhq/vibevalley.git && cd vibevalley
make check                          # lint（go vet + mygo i18n/vet + ward all）+ go test ./...
make build                          # 编译全部纯 Go 二进制（CGO_ENABLED=0）
make dev                            # 启动 MyGo 原生桌面端（内嵌服务端）
```

> [!NOTE]
> 端口与数据目录按发布通道隔离：`dev` 默认 `127.0.0.1:8790` / `~/.vibevalley-dev`，`release` 默认 `127.0.0.1:8787` / `~/.vibevalley`（`alpha 8789`、`beta 8788`，均可用 `VIBEVALLEY_HOME` / `VIBEVALLEY_PORT` / `VIBEVALLEY_CHANNEL` / `VIBEVALLEY_DATABASE_URL` 覆盖，见 [核心状态](docs/subsystems/core.md)）。

独立运行服务端、命令行与 macOS 灵动岛测试：

```bash
make dev-server                                      # 独立服务端（dev 默认 127.0.0.1:8790）
go run ./cmd/vibevalley-cli doctor                   # 检查服务端、切片流、环境与密钥
go run ./cmd/vibevalley-cli --json issue list        # 以原始 JSON 列出工单
make island-test                                     # 运行 macOS Swift 灵动岛单元测试
```

### 首次启动

1. 在「设置」填入 DeepSeek API 密钥（保存于 `$VIBEVALLEY_HOME/settings.json`）。
2. 在「环境」启用本机已安装的编码环境（Claude Code、Codex、Antigravity 等）。
3. 在「工作区」添加、克隆或新建本地仓库。
4. 在「内容」写下第一份需求笔记作为共同大脑，或直接在「频道」向主助手布置工单，验收带对比图与提交链的收成单。

更多日常用法见 [使用指南](docs/guide.md)。

## 如何贡献

VibeValley 采用 **Idea-first** 的开源协作方式：

- **不需要自己写代码 PR，直接提 Idea Issue**：如果你有明确的想法、工作流痛点或产品建议，直接在 GitHub 提交 **Issue** 说明场景与期望行为即可。与 VibeValley 方向一致的点子，会由作者自费消耗 token 亲自实现并合入主线，同时把你的名字与建议记入下方的 **Idea Contributors（点子贡献榜）**。
- **需求不同或跨平台，欢迎直接 Fork**：如果你想要不同方向的功能取舍，或者希望基于跨平台的 Go 服务端（`cmd/vibevalley-server`）与 `internal/protocol` 协议层自行替换客户端，欢迎在 Apache 2.0 许可下直接 Fork 仓库独立演进。

### Idea Contributors（点子贡献榜）

> 欢迎提交你的第一个 Idea Issue，采纳实现后的贡献者名单将持续更新于此。

- 虚位以待 — [提交一个 Idea Issue](https://github.com/vibevalleyhq/vibevalley/issues)

## 目录与文档

```
cmd/               可执行入口：vibevalley（桌面端）、vibevalley-mobile（移动端）、vibevalley-server、vibevalley-cli、ward（治理门禁）
gui/               MyGo 原生前端与 3D 引擎：design、widgets、engine、components、state、host、shell、pages、desktop、mobile
internal/          产品实现：agent、cli、client、core、env、game、media、note、protocol、server、store
pkg/               零业务依赖基础库：agent、audio、browser、cache、canvas、chart、computer、core、crdt、db、genui、gfx、js、markdown、motion、net、oar、pele、pinyin、shiki、telemetry、vfs、voiceio
apps/island/       macOS 刘海灵动岛伴生程序（Swift 6）
assets/ · design/  像素农场与品牌图标、头像、环境标识与设计令牌（design/tokens.json）
locales/           中英文双语词典与 mygo i18n 生成目录（locales/catalog_gen.go）
docs/ · .agents/   文档地图（docs/README.md）、仓库 Skills（.agents/skills/）与集成测试（tests/）
```

- [docs/guide.md](docs/guide.md)（使用指南）· [docs/development.md](docs/development.md)（开发与发版）· [AGENTS.md](AGENTS.md)（规矩与命令）· [docs/README.md](docs/README.md)（文档地图与用语表）· [docs/subsystems/README.md](docs/subsystems/README.md)（子系统架构）

## 致谢

- **核心技术**：[MyGo](https://github.com/egoist/mygo)（纯 Go 原生 GPU UI 框架）· [oar](https://github.com/botiverse/oar)（Apache-2.0，多环境运行时模型）· [pi](https://github.com/earendil-works/pi)（持久执行参考）· [Ghostty](https://ghostty.org/)（`libghostty-vt` 终端仿真）· [modernc.org/sqlite](https://gitlab.com/cznic/sqlite)（零 CGO SQLite）
- **图标与素材**：[reicon](https://reicon.dev/)（MIT）· [LobeHub Icons](https://github.com/lobehub/lobe-icons)（MIT）

## 许可证

[Apache License 2.0](LICENSE)，第三方声明见 [NOTICE](NOTICE)，安全漏洞请见 [SECURITY.md](SECURITY.md)。

Claude、Codex、Antigravity、OpenCode、DeepSeek、微信、飞书、QQ 等名称与标识归各自所有者所有，VibeValley 仅用于说明集成对象，与上述各方无隶属或背书关系。
