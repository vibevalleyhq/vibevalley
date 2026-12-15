# VibeValley · 码农场物语

> **写代码，如收菜 · Coding, like harvest time.**

VibeValley 是一款本地 AI 编码工作台。你可以先在看板上记下需求，再把工单交给 Claude Code、Codex 或内置助手 Vivian。执行记录、代码差异和验收结果都能从同一张工单查看。

[从源码运行](#从源码运行) · [首次启动](#首次启动) · [使用指南](docs/guide.md) · [架构总览](docs/architecture.md)

![纸雕农场：仓库化作江南院落，真实执行进度长成庄稼](docs/images/farm.png)

## 首次启动

在左侧选「工单」，切到「看板」。还没有工单时，中央有两个入口。**记录需求只需要一个标题，无需先关联仓库或配置 API 密钥。**

| 你想做什么 | 从看板开始 |
|---|---|
| 打开已有代码 | 点「打开项目」，在系统窗口选择本地 Git 仓库。核对「项目」页预填的路径，点「挂载」确认。取消选择会留在看板。 |
| 先记一条需求 | 点「先写工单」，输入标题，点「创建工单」。第一张卡片出现在「待办」列，之后可用右上角的「新工单」继续添加。 |

![空看板中央的「打开项目」和「先写工单」两个入口](docs/images/board-start.png)

想先整理资料，可以在「项目」页选「新建空白项目」。准备让 AI 开工时，在「环境」里启用已登录的本机编码工具，或在「设置」里为内置助手配置模型供应商和密钥。详见[工单全流程](docs/guide.md#工单全流程)。

## 从需求到验收

| 阶段 | 工作台里的操作 |
|---|---|
| 整理上下文 | 在「笔记」里用文档、多维表格、白板或多媒体工程整理资料。编码环境通过本机 [MCP 网关](docs/architecture.md) 读取项目上下文。 |
| 并行开发 | 在「频道」说明目标和验收标准。并行任务可以使用独立的 Git worktree 和分支。通过工单、江南农场或 macOS 灵动岛跟进执行进度。 |
| 验收改动 | 打开工单核对提交、代码差异和验证结果。需要返工时在工单话题里补充要求，通过后合入主分支或提交 PR。 |

> [!WARNING]
> **版本稳定性与风险提示（Use at your own risk）**：
> - **`0.1`–`0.4` 为高频破坏性迭代版本**：接口、数据库表结构与落盘格式都会持续调整，且内部不留兼容垫片；升级前请先备份 `$VIBEVALLEY_HOME`。**`0.5+` 版本起进入稳定期**，不再做频繁破坏性变更。
> - **无沙箱、无逐条权限确认**：编码 Agent 会话在本机直接执行命令与修改文件；请仅挂载信任的代码仓库。本机 HTTP 门仅监听 `127.0.0.1`，切勿直接暴露到公网；如需跨设备访问，请使用内置的受认证远程访问门并配合 Tailscale。

![全局地图：每个仓库一座岛，清晰呈现并发上限与在办任务](docs/images/map.png)

## 快速开始

### 环境要求

- 桌面端使用 Apple Silicon Mac，运行 macOS 14 或更高版本。独立服务端和命令行支持跨平台编译。
- 从源码构建需要 Go `1.27.3`（见 [go.mod](go.mod)）、GNU Make 和 Git。构建 macOS 灵动岛还需要 Xcode 和 Swift 6。
- 可选的本机编码环境包括 [Claude Code](https://docs.anthropic.com/en/docs/claude-code)、[Codex](https://github.com/openai/codex)、Antigravity（`agy`）和其他 ACP 环境。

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

## 如何贡献

VibeValley 采用 **Idea-first** 的开源协作方式：

- **不写代码 PR，直接提 Idea Issue**：有工作流痛点或产品想法时，直接在 GitHub 提 **Issue** 说明场景与期望行为。契合方向的提案由作者实现合入主线，并将你的名字与点子记入下方 **Idea Contributors（点子贡献榜）**。
- **方向不同或跨平台，欢迎直接 Fork**：需要不同取舍，或想基于 `cmd/vibevalley-server` 与 `internal/protocol` 自建客户端时，可在 Apache 2.0 下直接 Fork 演进。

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
