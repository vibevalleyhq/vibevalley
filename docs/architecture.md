# 架构

## 总图

```mermaid
flowchart LR
  CLI["cmd/vibevalley · cmd/vibevalley-mobile (MyGo) · cmd/vibevalley-cli · apps/island"]
  GW["internal/server/gateway (bridge · http · remote)<br/>127.0.0.1 + 受控远程门 · /api/v1 · SSE · /mcp"]
  RT_CORE["internal/server/{app,services,router,projector}.go<br/>组合根 · 穷尽路由 · 6 路投影 · StateFeed"]
  SVC[("internal/store<br/>SQLite WAL")]
  DOM["internal/server/orchestration.go → svc/*（13 个水平隔离单域服务）"]
  EXT[("本机环境 claude/codex/ACP · 内置 Vivian")]

  CLI -->|"InProc / HTTP POST"| GW --> RT_CORE --> DOM -->|"RunTx + Outbox"| SVC
  SVC -->|"SliceMask"| RT_CORE -->|"6 路切片 StateFeed / SSE"| CLI
  DOM -->|"pkg/oar 会话"| EXT -->|"Bearer /mcp"| DOM
```

交互走两条线：

- **命令**：协议定义在 `internal/protocol/endpoints.go`（`EndpointID`）与 `internal/protocol/host/`（桌面宿主操作）。桌面端经进程内桥（`cmd/vibevalley/inproc_adapter.go` → `internal/server/gateway`），移动端（`cmd/vibevalley-mobile`）、CLI 与远程客户端经 `POST /api/v1/<路径>` 进入薄路由 `internal/server/router.go`，按 `CallerContext` 与 `EndpointID` 穷尽分发。内置 Vivian 与外部执行会话统一经渐进两工具网关（`vv_list_tools` + `vv_call_tool`，进程内或带本机 Bearer 令牌的 `/mcp`）调用能力（[插件网关](subsystems/plugin.md)、[频道](subsystems/channel.md)）。
- **状态**：持久化状态以 `internal/store` 为唯一真源。事务写入与 `Outbox` 落盘后唤醒 `StateFeed`（`internal/server/feed/`），结合 `internal/core` 与 `internal/game` 纯投影产出 6 路不可变切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`），经进程内订阅或 `GET /api/v1/slice/{name}` / `GET /api/v1/events`（SSE / JSON）推送。
- **网络边界**：主 HTTP 门只监听 `127.0.0.1` 并校验回环 `Host`；`/mcp` 要求本机 Bearer 令牌且不对外开放。受控远程监听门（`internal/server/gateway/remote.go`）默认关闭，开启后默认端口 `7533`，仅允许回环或 Tailscale（`100.64.0.0/10`，明文 LAN 需显式开 `allowLan` / `VIBEVALLEY_REMOTE_ALLOW_LAN=1`）；远程客户端经一次性配对（`vibevalley://pair`）与持久 Bearer 令牌访问（[安全](../SECURITY.md)、[核心状态](subsystems/core.md)）。

## 分层

目录总览见 [AGENTS.md](../AGENTS.md#目录)，核心 7 词词汇表见 [命名规范](style/naming.md#架构词汇表一词一义)。仓库采用纯 Go 1.27 + MyGo（零 `import "C"`，`CGO_ENABLED=0`，系统调用走 `purego`）与 macOS Swift 灵动岛（`apps/island`）。各包遵循由 `cmd/ward` 静态校验的无环分层 DAG：`pkg/*` ← `internal/protocol` ← `internal/game` ← `internal/core` ← 无头叶包（`internal/note`、`internal/agent/pool`、`internal/media/storage`）← `internal/store` ← 5 个深域引擎（`internal/agent`、`internal/note/engine`、`internal/media`、`internal/connector`、`internal/setting`，同层零互导、零导入 `internal/server`）← `internal/server`；`internal/*` 零 `mygo`/零 `gui/*` 依赖，客户端包不直连 `internal/store`。

| 层 / 包 | 职责与边界 |
|---|---|
| `pkg/*`（零业务基础库） | 100% 零 `internal/` 依赖：`core`（`TaskGroup`、`Secret`、`RootedPath`、`PrefixedID` 与工具）、`sessionmodel`（跨层共享零 IO 会话值对象契约）、`nativeabi`（零崩溃 `purego` 系统动态库符号探测与降级隔离舱）、`db`（`modernc.org/sqlite` 零 CGO 底座）、`net`（HTTP、SSE、WS、SSRF 安全客户端与 S3）、`cache`、`vfs`、`crdt`、`oar`（外部 Agent 驱动 + 单一 `RuntimeDescriptor` 表 + MCP 协议栈）、`agent`（Vivian 自研 Durable Agent 与 `vivianplugin` 渐进插件网关，[Vivian](subsystems/vivian.md)、[插件](subsystems/plugin.md)）、`browser`（纯 Go CDP 浏览器操控，[浏览器操控](subsystems/browser.md)）、`computer`（纯 Go `purego` 桌面操控，[桌面操控](subsystems/computer.md)）、`motion`（纯 Go TSX 动效与视频导出）、`chart`、`canvas`（统一无限白板与 JSON Canvas 无头引擎，GPU 渲染在 `canvas/paint`）、`genui`、`markdown`、`pele`（Mermaid 渲染）、`pinyin`（拼音检索）、`shiki`（高亮）、`audio`、`gfx`、`js`、`telemetry`、`voiceio`。 |
| `internal/protocol` & `internal/env` | 强类型协议与契约单源（零 IO）：6 路切片、存储契约 `store_records.go`、端点注册表 `endpoints.go`、`vdp/`（调试协议）、`host/`（仅桌面宿主操作）、`machine/`（运行机线协议）与错误码；`internal/env` 负责家目录、发布通道、`server.json` 与 `debug.json` 发现。 |
| `internal/game` & `internal/core` | 纯同步确定性规则（零文件/网络 IO）：`internal/game` 承载账本折叠、小摊、每日任务与 `FarmFrame` 派生；`internal/core`（含 `trajectory/`）承载状态折叠、工单状态机、轨迹折叠、定时规则与 6 路切片投影。 |
| `internal/agent` · `note` · `media` · `connector` · `setting` | 5 个横向隔离的深域引擎（同层零互导，仅共享纯叶包 `internal/media/storage`）：`agent`（档案/记忆/运行机/OAR 桥接/会话引擎，叶包 `agent/pool` 供无头 CLI 复用）；`note`（纯无头 3+1 原语与 HTML 导出）+ `note/engine`（服务端协作落盘引擎）；`media`（媒体任务/MOSS Live/语音状态机与服务，叶包 `media/storage` 纯 CAS）；`connector`（微信 iLink/飞书/QQ 桥）；`setting`（`settings.json` 与供应商配置锁）。 |
| `internal/store` | 唯一持久化层：SQLite（含 `sqlite/` 与客户端 `sqlite/client/` sqlc 生成代码）表结构、迁移与事务仓库；全部客户端包禁止直接导入。 |
| `internal/server` | 唯一扇入组合根（`app.go`、`services.go`、`actor.go`、`projector.go`、`orchestration.go`、`router*.go`、`mcp*.go`、`debug.go`、`media_port.go`、`remote_store.go`）+ 扁平 CRUD 领域处理器（`domain_{cron,project,game,repo,user,issue,channel}*.go`）+ 底座 `feed/`、`gateway/`、`servertest/`。 |
| `internal/client` | 无头跨端共享客户端传输与调试内核（零 `mygo`、零桌面 PTY/SQLite/自更新依赖）：`bridge/`（进程内/远程切片桥、乐观意图与 `vibevalley://pair` 配对）、`vdp/`（11 条领域/PTY/指标 HTTP 调试门；原生 UI 自动化由 `mygo/plugins/automation` 承担）。 |
| `gui/*`（全部 MyGo 前端、宿主收口与 3D 引擎分层） | `gui/design`（设计系统：Tokens/Palette/Typography/Icons/LayerStack，零 `internal/`）· `gui/engine`（纯 Go 3D Low-Poly 引擎：`math3d`/`mesh`/`render`/`input`，零 `internal/`）← `gui/widgets`（通用富控件与布局骨架）← `gui/components/*`（`chat`、`workspace`、`git`、`board`、`blockeditor`、`charts`、`genui`、`widget`、`rich`、`sharecard`、`trajectory`、`blocks` 纯 Props+Callbacks 业务组件，禁止依赖 `shell`/`state`/`host`/`bridge`/`store`）← `gui/state`（跨端 6 路切片 MyGo Signal 仓）← `gui/host/*`（唯一原生宿主收口：`platform`、`island`、`updater`、`workspace`、`device`）← `gui/shell/{desktop,mobile}`（双端外壳）与 `gui/pages/*`（按页隔离的 13 个桌面页 `projects`/`board`/`channels`/`notes`/`sessions`/`inbox`/`dashboard`/`agents`/`runtimes`/`settings`/`farm`/`media`/`devtools` 与 `pages/mobile/*`，禁止跨页互导）、`gui/desktop`（极薄 `Workbench` 静态路由装配壳与全局图片灯箱/分享卡浮层）、`gui/mobile`（移动端静态装配）。 |
| `cmd/vibevalley` & `cmd/vibevalley-mobile` | MyGo 原生桌面端与移动端（iOS / iPadOS / Android）二进制入口：桌面端装配 `gui/shell/desktop`、`gui/desktop`、`gui/host/{platform,island,updater}` 与内嵌服务端；移动端装配 `gui/mobile`、`gui/shell/mobile`、`gui/host/device`（由 `cmd/ward` 静态强拦零桌面/服务端/PTY/DB/自更新依赖）。 |
| `internal/cli` & `cmd/vibevalley-cli` | 基于 `kong` 的纯 Go HTTP/SSE/VDP 命令行工具（`--json`、`--dry-run`、`doctor`、`debug` 等 21 个命令域）。 |
| `apps/island` | macOS Swift 6 刘海灵动岛伴生进程（`IslandCore` 可测逻辑 + `VibeValleyIsland` SwiftUI 渲染），由桌面端经 stdin/stdout JSON 协议驱动。 |
| `cmd/ward` & `locales/` | `cmd/ward` 负责架构门禁（`guard`）、对外 `/api/v1` 线协议兼容快照门禁（`wire` + `internal/protocol/v1_wire.lock`）、现代化检查（`modernize`）、热点体检（`doctor`）与文档/Skill 门禁（`docs`）；`locales/` 存放中英文词典及 `mygo i18n` 生成的 `catalog_gen.go`。 |

## 核心状态

持久化以 `internal/store` 为唯一真源，不建内存影子库（[核心状态](subsystems/core.md)）：

- **事务 + Outbox + 脏掩码**：业务域经 `internal/store` 同事务提交变更与 `Outbox` 条目，按受影响切片唤醒 `StateFeed`。
- **不可变切片广播**：`StateFeed` 维护 6 路切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`），发布前对可变容器做深拷贝；HTTP `GET /api/v1/slice/{name}` 提供 SSE（支持 `Last-Event-ID`）与单次快照（`?once=1`）。
- **细粒度桌面订阅**：桌面外壳与视图按各自依赖的切片信号订阅更新，避免单切片变更引发全树重建。

## 事件流和接口

HTTP 命令走 `POST /api/v1/<路径>`，状态与订阅走 SSE；完整路由、权限 `can`、远程访问与错误信封见 [核心状态](subsystems/core.md)，接口权限见 [能力表](reference/capabilities.md)。

## 存了什么

数据分 Host（`$VIBEVALLEY_HOME`，默认 `~/.vibevalley`）与 Space（`$VIBEVALLEY_WORK_ROOT`，默认 `~/vibevalley-dev`），职责见 [概念](concepts.md)。

| 位置 | 路径 | 内容 |
|---|---|---|
| Host | `server.json` / `auth.json` / `debug.json` | 本机服务端地址与 pid（`internal/env/home.go`）；CLI 远程凭据（`0600`）；VDP 回环发现描述符（`0600`，仅调试开启） |
| Host | `settings.json` / `config.json` | 密钥、AI 服务与远程配置（`0600`）；角色、技能与环境配置 |
| Host | `server.db` | SQLite（可通过 `VIBEVALLEY_DATABASE_URL` 覆盖路径）：工单、会话、定时、PR、频道、附件、记忆、媒体、笔记、远程设备与持久执行表 |
| Host | `attachments/` · `logs/` · `crash/` | 内容寻址附件、媒体输入与笔记资产目录；运行日志与崩溃报告 |
| Space | `repos/` · `worktrees/` | Git 仓库；工单分支的隔离 `git worktree` |

## 配置

配置来源、优先级与校验见 [核心状态](subsystems/core.md)，启动流程见 [客户端](subsystems/app.md)，笔记目录化存储与协同见 [Note](subsystems/note.md)。
