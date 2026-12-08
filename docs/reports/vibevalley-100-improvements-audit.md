# VibeValley 全景深度调研与 100 项系统性改进报告

> **定位**：面向**人类项目负责人**与**具备完整工程能力的 AI Agent** 的双读者架构诊断与执行蓝图。所有 100 项结论均基于源码、静态分析与实测基线直接取证，**零代码改动、零臆测**。

---

## 0. 审计基线与阅读协议

### 0.1 审计快照（Audit Metadata）

| 字段 | 实测值 |
|---|---|
| **审计时间** | `2026-12-08` |
| **当前分支与基线** | `chore/upgrade-rust-and-js-deps`（`HEAD 7402425e2`，领先 `origin/main` 31 commits；工作区含 22 个已修改文件 + 7 个未跟踪文件，净 diff `+6,556 / -1,287`） |
| **真实技术栈** | 纯 Go `1.27.3` + `github.com/egoist/mygo v1.0.0-beta.6`（`CGO_ENABLED=0`）+ macOS Swift 灵动岛 `apps/island` + `libghostty-vt.dylib` |
| **代码规模** | 86 个 Go 包（含 `kit/` 下 49 包），791 个非测试 Go 文件，**459,029** 行生产 Go 代码 + **66,067** 行测试代码（`cmd/internal/kit/assets/tests` 合计 505,815 LOC）；`apps/island` 2,119 行 Swift（另含 224 MB `.build` 缓存） |
| **当前门禁状态** | `go vet ./...` & `mygo vet .`：**FAIL**（`internal/desktop/views/board.go:1192` 编译失败）；`ward modernize`：**FAIL**（5 处发现）；`ward guard`：0 违规（存在 6 大盲区）；`ward doctor`：**146 个 >800 行热点文件**（最大 `notes.go` 7,244 行） |
| **包体与目录卫生** | `dist/VibeValley-Alpha.app` **114 MB**（`vibevalley` 65 MB + 重复 `vibevalley-server` 36 MB + 重复 `vibevalley-cli` 8.2 MB + `VibeValleyIsland` 1.2 MB）；`dist/` 226 MB；`assets/` 14 MB；5 处 `.DS_Store` |
| **测试与文档基线** | **0** 个 Benchmark、**0** 个 Fuzz、1,042 个测试 **0** 处 `t.Parallel()`、**36** 处 `time.Sleep`；**94.0%** `docs/`（47/50）停留在已删除的 Rust/GPUI/TSX 时代；**26.3%** 本地断链（115 缺失文件 + 3 失效锚点）；**10** 个不可达 Go 包（24,799 生产 LOC） |

### 0.2 双读者使用协议（Human Owner × AI Agent）

- **如果你是人类负责人**：
  1. 先读 **0.3 六大核心病灶** 与 **0.4 系统拓扑红灯图**，3 分钟建立「为什么现在既慢又不够好看、交互也显得脆」的全局直觉。
  2. 扫一眼 **0.5 100 项总索引表** 中的 `P0` 行，再跳到 **第八章 5-Wave 路线图与 KPI 目标表** 决定排期与取舍。
  3. 任何想立即委派给 Agent 的条目，直接报编号（如 *"按报告执行 Wave 0 中的 `VV-001`、`VV-002`、`VV-040`"*）。
- **如果你是接手执行的 AI Agent**：
  1. 每条改进均具备稳定唯一 ID（`VV-001`–`VV-100`）、结构化元数据（`优先级`、`受益方`、`工作量`、`影响面`）、精确到 `path:line` 与符号名的源码证据、以及可机检的**验收判据**。
  2. **严格按 Wave 依赖顺序推进**：先清 Wave 0（修编译红灯、补安全洞、止数据损坏与自举脚本），再做 Wave 1（性能核心与文档/Skills 纠偏），避免在红灯与过期文档上叠加返工。
  3. 修改任何 >2,000 行巨型文件前先读 `VV-099`，并在提交前对照 `VV-002`/`VV-088`/`VV-098` 检查门禁一致性。

### 0.3 执行诊断：六大核心病灶（为什么「性能」与「界面」都不令人满意）

1. **构建与正确性底盘在漏水（`VV-001`–`VV-009`）**：工作区当前甚至无法通过 `go vet`（`board.go:1192`）；`ward modernize` 红灯；`NoteService` 清理 SQL 引用不存在的 `"id"` 列；`SendTurn` 并发覆盖挂死 goroutine；`GameService` 把共享可变 map 直接塞进无锁 `StateFeed` 埋下并发崩溃雷。
2. **响应式雪崩 + CPU 软光栅 + SQLite 写风暴（`VV-010`–`VV-039`）**：桌面端几乎所有交互都回退到单一全局 `Shell.Rev` 重建全树；0 个生产列表启用虚拟化；流式 Markdown 放着 `StreamDocEngine` 不用导致 $O(M \times T)$ 全量重解析；`git show`/导出/30 处 `OnClick` RPC 直接卡死 UI 主线程；Pixelcore 在 UI 线程每秒跑 2,330 万次 `math.Pow`；后端流式输出逐 token 做 $O(N^2)$ SQLite 写入且 `ChannelService` 存在 202 次 SQL/发布的 N+1 风暴。
3. **设计系统「纸面存在、代码绕行」与暗黑模式塌陷（`VV-045`–`VV-063`）**：`design/tokens.json` 与 Go `tokens.go` 双源分裂；字号 95.9% 硬编码（377+ 半像素野字号）、字重 98.9% 硬编码、行高 96.8% 缺失、等宽数字 0 使用、动效 Token 0 调用；`nfPalette` 缺少 `Elevated` 导致暗黑模式卡片塌进背景；多处 WCAG 对比度跌至 2.03:1–2.98:1；22 个文件散落 601 处硬编码中文，且 live UI 暴露已删 Rust 文件名 `island.rs` 与个人路径 `/Users/lucasay/.bun/bin/claude`。
4. **交互反馈失真与键盘/弹层/CLI 契约断层（`VV-064`–`VV-081`）**：`LayerStack` 0 视图接入导致 `Esc` 与点击外部关闭失效；`⌘J` 与 `?` 入口是死的；`ToastStack` 没信号、点关闭不重绘；多处危险删除无二次确认且 RPC 失败后仍伪造绿色成功提示；CLI `debug *` 全部静默返回 `debug.snapshot`、`doctor` 把 `"unavailable"` 误判为可用、`--dry-run` 照常上传文件；VDP 存在未知 slice 静默回退等 4 类 Agent 陷阱。
5. **高危本地与远程安全边界缺口（`VV-040`–`VV-043`）**：`POST /mcp` 完全忽略 `bearerToken`（零认证读写全部笔记/工单/频道）；`note.embed.unfurl` 未用已有 SSRF 客户端可被 DNS Rebinding 穿透；`RepoService` 允许远程路径穿越与任意目录 `git init`；回环接口缺 `Host` 校验，`machine/ws` 查询串泄密长期 Token 且 `InsecureSkipVerify: true`。
6. **Rust→Go 迁移后的巨额历史债与 94% 文档腐烂（`VV-082`–`VV-100`）**：10 个 Go 包（24,799 LOC）与 5 个重型编解码/WASM 依赖完全不可达；`kit/pele` 67.7K LOC 仅服务 1 处调用；`.app` 重复打包 44.2 MB 二进制；正式二进制链接了 `"testing"` 包；94% `docs/`、4/5 Skills、`.vibevalley/{setup,check}` 与 `README.md` 仍写已删的 Rust/TS 工具链，直接击穿 VibeValley 的自举与 Agent 协同能力。

### 0.4 真实架构拓扑与红灯热点图

```mermaid
flowchart LR
  subgraph Client["桌面与伴生端 (MyGo + Swift)"]
    Shell["Shell.Rev 全局雪崩\nVV-010/011 · 0虚拟化 VV-015"]
    Views["巨型视图 notes 7.2k / projects 5.5k\n同步Git/RPC/导出 VV-019~024\nToken绕行96% VV-046~056"]
    Raster["Pixelcore 23.3M pow/s VV-027\nDolly 99.5MB Bloom / 白板5.2万Bezier VV-028"]
    Island["Swift Island\n无崩溃重连/隐藏态轮询鼠标 VV-076~078"]
  end

  subgraph Edge["边界入口 (CLI / VDP / HTTP / MCP)"]
    CLI["CLI debug假成功 / doctor误判\nVV-079~080"]
    VDP["VDP 静默回退 / 信封不对称\nVV-081"]
    GW["HTTP/MCP/WS 网关\n/mcp零认证 VV-040 · SSRF VV-041\nHost/WS/路径穿越 VV-042~043"]
  end

  subgraph Core["服务端与持久化 (internal/server + storesql)"]
    Feed["StateFeed / Router\n乱序覆写 VV-007 · 可变Map竞态 VV-008\nsubCan泄漏 VV-037"]
    Dom["Domains + RuntimeBridge\nSendTurn挂死 VV-006 · N+1 202次SQL VV-032\n侧车JSON分叉 VV-044"]
    DB["SQLite / PG (storesql)\n逐Token O(N²)写风暴 VV-035\n7套清理器未调度 VV-030 · 缺索引 VV-031"]
  end

  subgraph Infra["Kit / CI / 治理与文档"]
    Kit["kit/* 臃肿\n10死包24.8k LOC VV-082\npele 67.7k LOC VV-083 · testing进包 VV-086"]
    CI["CI/Release 漏检与半成品\n44.2MB重复二进制 VV-087~090"]
    Gov["94%文档腐烂 VV-091~096\nward盲区/146热点 VV-098~100"]
  end

  Shell --> Views --> Raster
  Shell <--> Island
  Views -->|同步冷启动 VV-025| GW
  CLI --> GW
  VDP --> Shell
  GW --> Feed --> Dom --> DB
  Kit -.拖累编译与包体.-> Client
  CI -.放行缺陷.-> Core
  Gov -.误导人机协同.-> Client
```

---

## 0.5 100 项改进总索引表（`VV-001` – `VV-100`）

| ID | 分类 | 优先级 | 受益方 | 工作量 | 核心问题摘要 | 关键锚点 |
|---|---|---|---|---|---|---|
| `VV-001` | 构建与正确性 | P0 | Both | S | 工作区编译失败：`renderIssueDetailModal` 参数个数不匹配 | `internal/desktop/views/board.go:1192` |
| `VV-002` | 构建与正确性 | P0 | Both | S | `ward modernize` 门禁红灯（5 处发现阻塞 `just check` 与 CI） | `notes.go:4451`, `domains/issue.go:771` |
| `VV-003` | 构建与正确性 | P0 | Both | S | `PruneExcessNoteChangesBatch` SQL 引用不存在的 `"id"` 列 | `internal/storesql/note.go:829-831` |
| `VV-004` | 构建与正确性 | P1 | Both | M | 4 处跨层契约断路（复数封面 URL、媒体路径、Vivian Key、远程机列表） | `note/storage.go:285`, `router.go:166`, `app.go:208` |
| `VV-005` | 构建与正确性 | P2 | Human | S | `decodeWebPDimensions` `+` 与 `\|` 优先级 Bug 致 VP8X 尺寸错算 | `internal/note/storage.go:230-231` |
| `VV-006` | 构建与正确性 | P0 | Both | M | `Bridge.SendTurn` 并发覆盖 `ms.active` 且未清理致 goroutine 永久悬挂 | `internal/server/runtimebridge/live_sessions.go:464-523` |
| `VV-007` | 构建与正确性 | P1 | Both | S | `WatchTopic.Publish` 锁外序列化后无条件覆写致旧 `Seq` 覆盖新 `Seq` | `internal/server/feed/feed.go:46-67` |
| `VV-008` | 构建与正确性 | P0 | Both | S | `GameService` 向无锁 `StateFeed` 发布未深拷贝可变 Map/Slice（Panic 风险） | `internal/server/domains/game.go:113-148,218-263` |
| `VV-009` | 构建与正确性 | P1 | Both | S | `kit/agent/durable` `invokeHandlerSafe` 静默吞掉 Panic 值与堆栈 | `kit/agent/durable/scheduler.go:1027-1035` |
| `VV-010` | 桌面性能 | P0 | Human | L | 单一全局 `Shell.Rev` 过度失效，局部 `bump*()` 反调 `s.Bump()` 摧毁响应性 | `internal/desktop/shell/shell.go:317-324,617-760` |
| `VV-011` | 桌面性能 | P1 | Human | M | 单切片更新触发全量 6 切片快照、双重 `WakeFromBackground` 与冗余 Island 序列化 | `cmd/vibevalley/inproc_adapter.go:92`, `main.go:332-337` |
| `VV-012` | 桌面性能 | P1 | Human | M | 200ms 活跃会话 RPC 轮询离页不停，5Hz 持续驱动全局重建 | `internal/desktop/views/projects.go:1451-1535` |
| `VV-013` | 桌面性能 | P1 | Human | S | Channels 时间线单次 `s.Rev` 4 次调用 `snapshotChannelTimeline` 重复排序 | `internal/desktop/views/channels.go:1338,1617,1730,1838` |
| `VV-014` | 桌面性能 | P1 | Human | M | 白板指针移动 60–120Hz 触发全局 `s.Bump()` 且交互态未开 `FastShadows` | `internal/desktop/views/notes_whiteboard.go:520-564` |
| `VV-015` | 桌面性能 | P0 | Human | L | 全量核心列表/看板/笔记块/表格 0 虚拟化，已有 `VirtualList`/`DataTable` 闲置 | `kit/ui/widgets/list.go:22,63`, `chat_feed.go:151` |
| `VV-016` | 桌面性能 | P0 | Human | M | `StreamDocEngine` 0 调用方，流式 Markdown 退化为 $O(M \times T)$ 全量重解析 | `internal/rich/stream_doc.go:158-401`, `chat_feed.go:68-78` |
| `VV-017` | 桌面性能 | P1 | Human | M | `CodeBlock`/`DiffView` 无虚拟化、每帧字节拷贝哈希、`RenderSplitPane` 重算 Diff | `kit/ui/widgets/code.go:24-46,596-685`, `registry.go:444` |
| `VV-018` | 桌面性能 | P2 | Both | S | 16 MB `Env.LayoutCache` 与 `Env.Arena` 为死代码，`BeginFrame()` 不按帧执行 | `kit/ui/ui.go:18-34`, `shell.go:629` |
| `VV-019` | 桌面性能 | P0 | Human | S | 持锁 `projectsViewState.mu` 执行 `git show` 子进程，最高卡死 UI 6 秒 | `projects.go:748-815`, `projects_git.go:45-63` |
| `VV-020` | 桌面性能 | P1 | Human | M | `projects_git.go` 10+ 串行 `git`、未跟踪大文件无上限 `os.ReadFile` 及主线程同步 Stage | `projects_git.go:66-112,280-286`, `projects.go:4875-4920` |
| `VV-021` | 桌面性能 | P1 | Human | S | Dashboard 渲染路径逢任意 `Bridge.Epoch()` 变动同步发起无超时 RPC | `internal/desktop/views/dashboard.go:231,747-779,1239-1271` |
| `VV-022` | 桌面性能 | P0 | Human | M | Video 导出 MP4/PNG/SVG 阻塞主循环且 `exportPosterFrame` 重复启动 Goja VM | `internal/desktop/views/video.go:874-892,2296-2405` |
| `VV-023` | 桌面性能 | P1 | Human | M | Channels/Board/Settings ~30 处 `OnClick` 同步执行无超时网络/DB RPC | `channels.go:198-566`, `board.go:307-438`, `settings.go:144-170` |
| `VV-024` | 桌面性能 | P1 | Human | M | Markdown 本地图片渲染期同步 Syscall 双读，双存 `raw`+像素且满 65 条整表清 | `internal/rich/markdown.go:34-71,305-357` |
| `VV-025` | 桌面性能 | P0 | Human | L | 内嵌服务端同步冷启动阻塞 `mygo.App.Run()`（`OpeningView` 失效）+ 预编译无用着色器 | `cmd/vibevalley/main.go:142-226`, `registry.go:211,223` |
| `VV-026` | 桌面性能 | P1 | Human | S | 远程模式 `RemoteTransport.HydrateAll` 串行 6 切片（6×RTT）且 `http.Client` 无超时 | `internal/desktop/bridge/remote.go:42,89-102` |
| `VV-027` | 桌面性能 | P0 | Human | M | Pixelcore UI 线程 23.3M `math.Pow/s` + 840 万次同步 Oklab 建表冻结 | `kit/pixel/light.go:38-285`, `kit/pixel/palette.go:43-215` |
| `VV-028` | 桌面性能 | P1 | Human | L | Dolly 60fps 每帧重解析 + 99.5MB/帧 Bloom；白板每帧 5.2 万贝塞尔 `GridDots` + 7×N 扫描 | `kit/dolly/render.go:450-735`, `kit/whiteboard/painter.go:109-125` |
| `VV-029` | 桌面性能 | P1 | Both | M | 资源泄漏集群：`Workbench.Close` 未调、`ReleaseTransientTargets` 空实现、无界 Avatar/GSE 尖刺 | `main.go:78-111`, `projects_pty.go:416`, `kit/pixel/renderer.go:85` |
| `VV-030` | 后端与安全 | P0 | Both | M | 7 套 DB/磁盘清理器从未接入 `Orchestration`，表与媒体配额无限膨胀 | `internal/server/orchestration.go:88-113`, `storesql/session.go:1551` |
| `VV-031` | 后端与安全 | P1 | Both | S | `connector_*`/`media_input*`/`issue`/`session_inbox` 缺索引，20s 清理全表扫争写锁 | `internal/storesql/migrations.go:189-521` |
| `VV-032` | 后端与安全 | P0 | Both | M | `ChannelService.List`/`PublishCollab` N+1 与双倍全表扫描（100 频道 ~202 次 SQL） | `internal/server/domains/channel.go:60-83,145-182,759-785` |
| `VV-033` | 后端与安全 | P1 | Both | S | `placeIssueInLane` 看板排序全表拉取且在事务外 N+1 逐条 `Put` | `internal/server/domains/issue.go:384-467` |
| `VV-034` | 后端与安全 | P1 | Both | M | PostgreSQL `READ COMMITTED` 下 `MAX()+1` 唯一键竞态与 `RunTxRetry` 无退避自旋 | `kit/agent/durable/sql.go:1187`, `kit/db/tx.go:304-340` |
| `VV-035` | 后端与安全 | P0 | Both | M | LLM 流式逐 Token 写全量缓冲致 $O(N^2)$ SQLite 风暴，`StateFeed.MarkDirty` 闲置 | `internal/server/domains/live_runtime.go:160-212`, `feed.go:157` |
| `VV-036` | 后端与安全 | P1 | Both | M | `PublishBoard` 在 RPC 同步路径跑 3 路全表扫描 + 磁盘 Git 遍历 + WAL 写入 | `internal/server/domains/issue.go:884-903`, `repo.go:103-127` |
| `VV-037` | 后端与安全 | P1 | Both | M | `Router.subCan` 内存泄漏，7 路订阅无视过滤载荷且 `note.*` 错接 `Collab` 切片 | `internal/server/router.go:40-44,72-138`, `domains/note.go:1412` |
| `VV-038` | 后端与安全 | P1 | Both | M | HTTP 缺 `IdleTimeout`、>512MB 分块上传静默截断、上传与 S3 整对象入内存 | `gateway/http.go:34,180-186,1009-1018`, `storage/storage.go:418` |
| `VV-039` | 后端与安全 | P1 | Both | S | `kit/oar/core.SpawnLineChild` 丢弃 `TaskGroup` 且 `ReadString('\n')` 无行长上限 | `kit/oar/core/process.go:784-880,947-956` |
| `VV-040` | 后端与安全 | P0 | Both | S | `POST /mcp` 完整认证绕过（`_ = bearerToken`）及无上限 JSON-RPC 批处理 DoS | `gateway/http.go:1026-1044`, `domains/mcp.go:127-178` |
| `VV-041` | 后端与安全 | P0 | Both | S | `note.embed.unfurl` 未启用 `NewSSRFSafeClient`，存在 DNS Rebinding SSRF 漏洞 | `internal/note/unfurl.go:48-61,93-123`, `domains/note.go:1411` |
| `VV-042` | 后端与安全 | P0 | Both | M | `RepoService`/`IssueService` 路径穿越、远程任意目录 `git init` 与无上限 `os.ReadFile` | `domains/repo.go:159-237,301-313`, `domains/issue.go:949-1035` |
| `VV-043` | 后端与安全 | P0 | Both | M | 回环缺 `Host` 校验、`machine/ws` 查询串泄密+跳过 Origin、微信重定向与配对安全缺陷 | `gateway/http.go:375-395`, `bridge.go:489-526`, `connector_weixin.go:221` |
| `VV-044` | 后端与安全 | P1 | Both | L | 业务状态散落侧车 JSON 文件与内存影子 Map，违背「单一 SQL 存储」红线 | `domains/game.go:41`, `repo.go:41`, `remote_store.go:30`, `agent.go:162` |
| `VV-045` | UI 与设计系统 | P1 | Both | M | `design/tokens.json` 与 `kit/ui/components/tokens.go` 双源分裂且直接冲突 | `design/tokens.json:167,331`, `kit/ui/components/tokens.go:205-441` |
| `VV-046` | UI 与设计系统 | P1 | Human | L | 95.9% 绕过字号 Token（377+ 半像素野字号）与 98.9% 绕过字重 Token | `internal/desktop/views/notes.go`, `board.go`, `projects.go` 等 |
| `VV-047` | UI 与设计系统 | P2 | Human | M | 74.7% 绕过圆角 Token（102+ 非阶梯值与 `99`/`999` 混用），破坏同心圆角 | `kit/ui/`, `internal/desktop/views/` |
| `VV-048` | UI 与设计系统 | P2 | Human | M | 6 个模块散落 48+ 处硬编码 RGB/RGBA 脱离语义调色板 | `media.go:272`, `farm.go:197`, `avatar.go:478`, `engine_logo.go:104` |
| `VV-049` | UI 与设计系统 | P1 | Human | M | `nfPalette` 缺 `Elevated` 导致暗黑模式下设置卡、选中分段与白板浮条塌陷 | `notes.go:42-100,142`, `settings.go:760-772`, `notes_whiteboard.go:581` |
| `VV-050` | UI 与设计系统 | P1 | Human | S | 12 处硬编码浅色画布填充与 4 处浅色阴影在暗黑模式下刺眼或消失 | `notes.go:3445,7138-7160`, `notes_whiteboard.go:584`, `board.go:3285` |
| `VV-051` | UI 与设计系统 | P1 | Human | S | 4 处可量化 WCAG 2.1 AA 对比度不达标（2.03:1–3.88:1） | `settings.go:1481`, `video.go:1522`, `board.go:1448`, `papertrails.go:474` |
| `VV-052` | UI 与设计系统 | P2 | Human | S | 语义色越界：代表「进行中」的蓝色渗入静态 `AgentPill` 与正文链接 | `kit/ui/components/avatar.go:448-454`, `tokens.go:334,406` |
| `VV-053` | UI 与设计系统 | P2 | Human | S | 全局 0 处等宽数字 `style.FontFeatures("tnum")`，KPI/计数跳动失齐 | `primitives.go:395`, `papertrails.go:272`, `dashboard.go:395` |
| `VV-054` | UI 与设计系统 | P2 | Human | M | 96.8% 文本节点未显式设 `LineHeight`（29/895），CJK 行距跨平台漂移 | `kit/ui/components/tokens.go:160-221`, `internal/desktop/views/` |
| `VV-055` | UI 与设计系统 | P1 | Human | M | 9/14 页面手写标题栏缺右侧安全区，`MaxWidth`/边距/标题字号全面跳变 | `dashboard.go:112`, `projects.go:2115`, `notes.go:2962`, `settings.go:498` |
| `VV-056` | UI 与设计系统 | P1 | Both | L | 核心基础件多份重复（3 套分段控件、`nf*` 平行组件、`ModalDialog` 0 调用、无 Spinner） | `papertrails.go:22`, `registry.go:512`, `notes.go:109`, `overlay.go:141` |
| `VV-057` | UI 与设计系统 | P1 | Human | M | 桌面端 169 个 `ButtonBase` 0% 有焦点环/按压态、23.1% 缺 Hover 态 | `internal/desktop/views/*.go`, `kit/ui/components/primitives.go` |
| `VV-058` | UI 与设计系统 | P2 | Human | S | 选中/焦点态动态增删边框或切换字重导致 2px 布局抖动（违背「选中零位移」） | `papertrails.go:93`, `shell.go:1069`, `registry.go:548`, `primitives.go:223` |
| `VV-059` | UI 与设计系统 | P2 | Human | M | 整套 `DefaultMotion` 动效 Token 0 调用方，所有状态切换生硬瞬跳 | `kit/ui/components/tokens.go:65-141`, `papertrails.go:473-511` |
| `VV-060` | UI 与设计系统 | P2 | Human | M | 图标 77 实心 vs 37 描边割裂、0.56px 发丝线、18 种杂乱尺寸及 Unicode 凑数 | `kit/ui/components/icons_data.go`, `icons.go:191-204`, `projects.go:4365` |
| `VV-061` | UI 与设计系统 | P2 | Human | M | 3.17 MB 未读高清/1× 头像膨胀 + Retina 反被拉糊；2.33 MB `postcard.png` 与 14 张未接厂商图 | `assets/avatars.go:11`, `shell/avatars.go:44`, `assets/providers/` |
| `VV-062` | UI 与设计系统 | P1 | Human | L | 22 文件 601 处硬编码中文 + 27 处 `if zh` + 全英文 `Cmd+K` 与 `kit/ui` 占位符 | `channels.go:216-567`, `settings.go:154-289`, `shell.go:580-604` |
| `VV-063` | UI 与设计系统 | P2 | Human | S | `locales/` 键元数据不对称 + 6 处无类型 `Sprintf` + 农场隐喻外溢 + 暴露 `island.rs` 与本机路径 | `locales/en.json`, `settings.go:973`, `runtimes.go:1632` |
| `VV-064` | 交互与人机体验 | P1 | Human | M | `LayerStack.HandleOutsideClick` 0 接线，`CommandPalette` 缺聚焦、遮罩无效且超 12 项盲选 | `kit/ui/components/layer_stack.go:213`, `widgets/overlay.go:381-455` |
| `VV-065` | 交互与人机体验 | P1 | Human | S | 界面标示的 `⌘J` 快切被 `Cmd+J` 劫持且无键盘导航，Settings `?` 快捷键行是死元素 | `channels.go:849`, `channels_chatui.go:678-755`, `settings.go:735-757` |
| `VV-066` | 交互与人机体验 | P1 | Human | M | 所有视图 0 处调用 `s.Env.Layers.Push`，Composer 浮层与弹窗失焦后无视 `Esc`/外部点击 | `chat_composer.go:2240-2252`, `board.go:3320-3360`, `shell.go:656` |
| `VV-067` | 交互与人机体验 | P2 | Human | S | 左侧导航栏顺序与 `Cmd+1..7` 绑定错位（含未上栏的 Inbox），且硬编码 macOS `Cmd`/`⌘` | `internal/desktop/shell/shell.go:65-75,582-595,644-651` |
| `VV-068` | 交互与人机体验 | P1 | Both | M | 核心交互原语缺焦点环与 ARIA 语义状态（`AccessChecked`/`Selected`/`Expanded` 全为 0） | `kit/ui/components/primitives.go`, `papertrails.go:32-120,473-511` |
| `VV-069` | 交互与人机体验 | P1 | Human | S | Projects 历史回溯编辑后未重置永久劫持上下键；全局单草稿跨会话/频道串味 | `chat_composer.go:2196-2233`, `projects.go:114`, `channels.go:1978` |
| `VV-070` | 交互与人机体验 | P1 | Human | S | Channels `@`/`#` 补全无键盘选择（回车误发半截消息），多图粘贴丢弃第 2..N 张 | `channels.go:1981-2013`, `channels_chatui.go:991-1074` |
| `VV-071` | 交互与人机体验 | P1 | Human | M | Notes 块编辑器缺 `Cmd+Z` 文档级撤销、「取消」不回滚已改块、`/` 与 `@` 菜单无键盘操作 | `internal/desktop/views/notes.go:1640-1695,4733-5053` |
| `VV-072` | 交互与人机体验 | P2 | Human | M | 可复用组件 `widgets.BlockEditor` 设 `IgnoreInput(true)` 无法点击定位、缺选区与剪贴板 | `kit/ui/widgets/editor.go:385-468` |
| `VV-073` | 交互与人机体验 | P0 | Human | M | Agents/Notes/Channels 高危删除无确认，丢错后清空输入并伪造绿字成功（含假 ID） | `agents.go:730-1012`, `notes.go:2531-2555`, `channels_chatui.go:1449` |
| `VV-074` | 交互与人机体验 | P1 | Human | M | `ToastStack` 缺信号与过期定时器（关闭不重绘），Settings/Projects/ChatSwarm 广泛静默吞错 | `widgets/overlay.go:24-126`, `settings.go:1242`, `chat_swarm.go:871-988` |
| `VV-075` | 交互与人机体验 | P1 | Human | M | 断连横幅无重试按钮；多栏 `NoShrink` 侧栏累计 1,338px 挤压小屏且布局不持久化 | `shell.go:679-689,728-733`, `projects.go:2104,3483`, `video.go:1024` |
| `VV-076` | 交互与人机体验 | P1 | Human | M | Swift 灵动岛子进程崩溃无 `cmd.Wait()` 留僵尸、永不重连、`Close()` 粗暴 `SIGKILL` 吞 `stderr` | `internal/desktop/platform/island_helper.go:113-253`, `island.go:96-217` |
| `VV-077` | 交互与人机体验 | P2 | Human | M | Swift 灵动岛死锁内建屏、自动隐藏菜单栏遮挡、隐藏态仍监听全局鼠标且 0 VoiceOver 适配 | `apps/island/Sources/VibeValleyIsland/Island.swift:53-147,503-521` |
| `VV-078` | 交互与人机体验 | P2 | Human | S | Swift 灵动岛硬编码中英混排文案（`"去处理"`/`"去拍板"` vs `"+N more"`）且溢出页脚不可点 | `IslandVisuals.swift:530-535`, `Island.swift:652-664` |
| `VV-079` | 交互与人机体验 | P0 | Both | S | CLI `debug *` 丢弃参数全返 `debug.snapshot`；`doctor` 把 `"unavailable"` 误判为可用 | `internal/cli/run_domains.go:613-614`, `internal/cli/run_infra.go:753` |
| `VV-080` | 交互与人机体验 | P1 | Both | M | CLI `note export -o` 无效、多命令丢 `<id>`、`--dry-run` 放行上传、`attachment get` 污染 `--json` | `internal/cli/run_domains.go:373-598`, `internal/cli/client.go:471-497` |
| `VV-081` | 交互与人机体验 | P1 | Agent | M | VDP 4 类 Agent 陷阱：未知 slice 回退 Board、`highlight` 假成功、HTTP/WS 错封不对称、`Cmd` 失配 | `internal/desktop/vdp/vdp.go:220-226,586-628`, `introspect.go:908-920` |
| `VV-082` | 架构与工程基建 | P1 | Both | M | 10 个 Go 包（24,799 生产 LOC）对全部 4 个 `cmd/*` 二进制完全不可达 | `internal/media/*`, `internal/agent/runtime*`, `kit/agent/{eval,orchestrator}` |
| `VV-083` | 架构与工程基建 | P1 | Both | L | `kit/pele` 67,694 生产 LOC（全 `kit/` 30.5%）仅服务 1 处 4 符号调用，4 子系统 0 调用 | `kit/pele/`, `internal/rich/widget.go:990-998` |
| `VV-084` | 架构与工程基建 | P2 | Both | M | `kit/audio` 95% 死代码、`kit/gfx` 强拖 3.6K 死包、双轨 Markdown 与 5 处重复 `oksvg+rasterx` | `kit/audio/dsp/`, `kit/gfx/gfx.go:81-112`, `kit/markdown/pacer.go` |
| `VV-085` | 架构与工程基建 | P1 | Both | M | 5 个重型编解码/WASM 依赖仅服务死包 `internal/media/*`；`pgx`/`fsnotify` 条件编译未测 | `go.mod:7,14,16-19,23` |
| `VV-086` | 架构与工程基建 | P0 | Both | S | 生产二进制链接 Go `"testing"` 包与 1,231 行 `conformance.go`，污染正式程序 `-test.*` | `kit/agent/durable/conformance.go:13`, `cmd/vibevalley/main.go:22` |
| `VV-087` | 架构与工程基建 | P1 | Human | S | macOS `.app` 重复打包 44.2 MB Go 二进制（`server` + `cli` 已内嵌于主程序），总包 114 MB | `justfile:122-124,192`, `dist/VibeValley-Alpha.app` |
| `VV-088` | 架构与工程基建 | P0 | Both | M | `ci.yml` 漏跑 5 项关键检查；`release.yml` 跳过测试、无 `.app`/dylib/签名/公证/发布 | `.github/workflows/ci.yml`, `.github/workflows/release.yml` |
| `VV-089` | 架构与工程基建 | P1 | Both | M | `justfile` 硬编码 `mygo@v1.0.0-beta.6` 易漂移、3 段内联 Python 污 `$HOME`、ad-hoc 签名冲突更新器 | `justfile:6,136-196,233-292`, `updater.go:350,803` |
| `VV-090` | 架构与工程基建 | P1 | Both | L | 0 Benchmark/Fuzz、0 `t.Parallel()`、36 `time.Sleep`、6 零测包、Swift UI 零测与僵化 `tests/compat/` | `tests/compat/`, `apps/island/Sources/VibeValleyIsland/` |
| `VV-091` | 规范与 Agent 友好 | P0 | Both | L | 94.0% `docs/`（47/50 篇）仍写已删 Rust/GPUI/TSX 架构，严重误导人机协同 | `docs/architecture.md:1-78`, `docs/development.md:1-102` |
| `VV-092` | 规范与 Agent 友好 | P0 | Both | S | 根 `README.md`、`NOTICE` 与 `.gitattributes` 错写栈/命令/法务路径并漏标生成文件 | `README.md:9-123`, `NOTICE:9-50`, `.gitattributes:1` |
| `VV-093` | 规范与 Agent 友好 | P1 | Agent | S | 5 篇纯死技术栈文档仍留在 `docs/` 并挂在 `docs/README.md`，污染语义检索 | `docs/style/rust-async-concurrency.md`, `nsh-tsx.md`, `primitives.md` |
| `VV-094` | 规范与 Agent 友好 | P0 | Agent | M | 4/5 Skills 教 Agent 跑已删 Rust/TS 命令，且 2 项上下文硬预算已超标 | `.agents/skills/{vv-acceptance,vv-pr,vv-arch,mygo-maintenance}/` |
| `VV-095` | 规范与 Agent 友好 | P0 | Both | S | `.vibevalley/{setup,check}`、`.vscode/*`、PR 模板与 `sync-assets.sh` 全指向已删工具链 | `.vibevalley/check`, `.vibevalley/setup`, `.vscode/settings.json` |
| `VV-096` | 规范与 Agent 友好 | P1 | Both | M | 115 断链 + 3 失效锚点；根 `AGENTS.md` 含 3 幽灵目录且漏 `locales/`；安全策略三口径冲突 | `AGENTS.md:8,12,18`, `SECURITY.md:6`, `docs/AGENTS.md:10` |
| `VV-097` | 规范与 Agent 友好 | P1 | Agent | M | `capabilities.md` 少 8 接口且含 49 raw key；全库 0 处 OpenAPI / JSON Schema / `schema` 命令 | `docs/reference/capabilities.md:3,53-59`, `internal/cli/commands.go` |
| `VV-098` | 规范与 Agent 友好 | P1 | Both | M | `ward doctor` 恒返 0（146 热点无棘轮），`ward guard` 存在 6 大结构盲区 | `cmd/ward/guard.go:172-398`, `cmd/ward/main.go:85`, `config.go:49-64` |
| `VV-099` | 规范与 Agent 友好 | P1 | Agent | L | 27 个 >2,000 行巨型文件（最大 `notes.go` 7,244 行 / ~59K Tokens）撑爆上下文；缺 `ward.toml`/`CODEOWNERS`/`just setup` | `notes.go`, `projects.go`, `protocol/note.go`, `justfile` |
| `VV-100` | 规范与 Agent 友好 | P2 | Both | S | 目录与 Git 卫生失修：5 `.DS_Store`、226MB `dist/`、漏忽略 `build/`、过期 `mockups` 与错名分支 | `.gitignore:1-32`, `mygo.json:5`, `design/mockups/`, `git branch` |

---

## 一、构建红灯、运行时缺陷与并发竞态（`VV-001` – `VV-009`）

### VV-001 · 工作区当前无法编译：`renderIssueDetailModal` 调用签名失配
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: 执行 `go vet ./...` 与 `mygo vet .` 均直接报错退出（exit 1）：`internal/desktop/views/board.go:1192:37` 报错 `not enough arguments in call to w.renderIssueDetailModal`，实际传参 `(*shell.Shell, components.Palette, protocol.IssueId)`，但定义期望 `(*shell.Shell, components.Palette, *protocol.BoardSlice, []protocol.Issue, *protocol.Issue)`。当前工作区有 22 个未提交改动文件，主构建已处于断路状态。
- **现状影响（人 / Agent 视角）**: 桌面端与测试套件无法编译通过；任何新接手的 Agent 运行 `just check` 都会在第一步被非自身引入的编译错误拦死，消耗排障回合。
- **改进方向（概念方案）**: 补齐 `board.go:1192` 的切片与工单解析参数（或将 `renderIssueDetailModal` 收敛为只接收 `issueID` 并在内部解析），立即恢复主工作区可编译状态。
- **验收判据**: `go vet ./...` 与 `go test ./internal/desktop/views/...` 返回 exit 0。

### VV-002 · `ward modernize` 门禁红灯（5 处发现阻塞 `just check` 与 CI）
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: 执行 `go run ./cmd/ward modernize` 返回 exit 1，共 5 处违规：`internal/desktop/views/notes.go:4451`（`modernize/stringscutprefix`：应以 `strings.CutSuffix` 替换 `HasSuffix + TrimSuffix`）、`internal/server/domains/issue.go:771`（`modernize/mapsloop`：应以 `maps.Copy` 替换循环拷贝）、`internal/server/domains/issue.go:962, 988, 1015`（`modernize/stringsseq`：应遍历 `strings.SplitSeq`）。`justfile:19` 与 `.github/workflows/ci.yml:30` 均将其列为硬门禁。
- **现状影响（人 / Agent 视角）**: 开发者与 Agent 未改一行代码就会在默认门禁 `just check` 中失败，触发「两败停手」规则并污染 PR 审查信号。
- **改进方向（概念方案）**: 清理上述 5 处过时写法，并在本地 pre-commit / CI 保持 `ward modernize` 零容忍绿灯。
- **验收判据**: `go run ./cmd/ward modernize` 输出 `0 findings` 且返回 exit 0。

### VV-003 · `NoteService.PruneExcessNoteChangesBatch` SQL 引用不存在的 `"id"` 列
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: `internal/storesql/note.go:829-831` 中 `(*NoteService).PruneExcessNoteChangesBatch` 调用 `pruneExcessPerParentBatch(ctx, s.db.writer(), "note_change", "id", "note_id", "seq", keepPerNote, limit)`（定义见 `internal/storesql/helpers.go:176-199`），生成的 SQL 为 `DELETE FROM "note_change" WHERE "id" IN (SELECT "id" ...)`。但 `internal/storesql/migrations.go:87-98` 的 `note_change` 建表 DDL 列为 `(note_id, seq, kind, batch_id, actor, targets, payload, created_at)`，主键为 `PRIMARY KEY (note_id, seq)`，根本不存在 `id` 列。
- **现状影响（人 / Agent 视角）**: 一旦接入定时清理或手动调用，SQLite 必报 `no such column: id`，PostgreSQL 必报 `column "id" does not exist`，笔记变更历史无法裁剪。
- **改进方向（概念方案）**: 参照 `internal/storesql/session.go:1666-1710`（`PruneExcessActiveEventsBatch`）改为按复合键 `(note_id, seq)` 删除，并补充基于真实 schema 的单元测试。
- **验收判据**: 新增 `TestNoteServicePruneExcessNoteChangesBatch` 在 SQLite（及 `team` 标记下的 PG）上校验超限记录被精准删除且无 SQL 错误。

### VV-004 · 4 处跨层契约与接线断路（封面 URL、媒体路径、Vivian 密钥、远程机器列表）
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  1. `internal/note/storage.go:285` `coverWire` 生成 `Url: "/api/v1/notes/%s/cover?v=%d"`（复数 `notes`），而 `internal/server/gateway/http.go:310` 与 `internal/server/gateway/remote.go:909`（`isSignableMediaPath`）仅匹配单数 `/api/v1/note/{id}/cover`。
  2. `internal/server/router.go:166` 的 `NativeEndpointMediaInputFile` 返回 `<home>/media_staging/<id>`，而 `UploadMediaInput` 实际写入 `Storage` 根目录 `<home>/attachments` 下的 `media_inputs/<id>`（`internal/server/app.go:152`、`internal/server/domains/media.go:82`）。
  3. `internal/server/app.go:208-216`（`CreateAppWithOverrides`）调用 `runtimebridge.OpenBridge` 时未传 `KeySource` 与 `OnMachineChange`，导致内置 `vivian` 永远拿到空密钥 `func() string { return "" }`（`bridge.go:219`）。
  4. `internal/server/domains/agent.go:1884-1911`（`AgentService.MachineList`）仅返回本机节点，从未合并 `Bridge.MachineRegistry` 中已连接的远程执行机。
- **现状影响（人 / Agent 视角）**: 笔记封面 URL 404 且远程签名失败；原生媒体文件路径指向不存在的目录；内置主助手 `vivian` 读不到已配置的 DeepSeek 密钥；远程节点在 `SessionsSlice.Machines` 中隐身。
- **改进方向（概念方案）**: 统一封面路径为 `/api/v1/note/%s/cover`；由存储后端反推 `NativeEndpointMediaInputFile` 实际路径；在 `CreateAppWithOverrides` 注入 `settingSvc.EffectiveDeepSeekKey` 与 `OnMachineChange`，并将 `Bridge.MachineList()` 汇入 `AgentService.MachineList`。
- **验收判据**: 端到端集成测试覆盖：笔记封面 HTTP 200、上传媒体后原生路径文件可读、`vivian` 读取配置密钥、远程机器注册后出现在 `SessionsSlice.Machines`。

### VV-005 · `decodeWebPDimensions` 运算符优先级 Bug 致 VP8X WebP 尺寸失真
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/note/storage.go:230-231` 写作 `w := 1 + int(b[24]) | (int(b[25]) << 8) | (int(b[26]) << 16)`（高度同理）。Go 语言中 `+` 的优先级高于按位或 `|`，当 `b[24] == 0xff` 时 `1 + 255 = 256`，与 `(b[25] << 8)` 做按位或会丢弃进位，算出的宽高完全错误。
- **现状影响（人 / Agent 视角）**: 所有宽或高为 `256` 倍数（如 `1024×768`、`512×512`、`2048×1024`）的 VP8X WebP 图片在笔记排版中返回错乱尺寸，导致拉伸或裁切。
- **改进方向（概念方案）**: 显式加括号改为 `1 + (int(b[24]) | (int(b[25]) << 8) | (int(b[26]) << 16))`。
- **验收判据**: 补充 `decodeWebPDimensions` 单元测试，覆盖 `256×256`、`1024×768`、`1600×900` 等低字节为 `0xff` 的 VP8X 样本。

### VV-006 · `Bridge.SendTurn` 并发轮次覆盖与 Goroutine 永久悬挂
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/server/runtimebridge/live_sessions.go:464-523` 中 `(*Bridge).SendTurn` 直接覆盖 `ms.active = turn`（`481-483`），未对已有活跃轮次互斥或报错。更严重的是，`ms.sess.Prompt` 报错返回（`500-510`）以及 `ctx.Done()` 取消返回（`515-522`）两条路径均未将 `ms.active` 清回 `nil`。
- **现状影响（人 / Agent 视角）**: 同一会话并发收到两条消息（如用户双击或定时任务与聊天撞车）时，后发轮次覆盖 `ms.active`，`pumpLiveSession` 永远不会关闭前一个 `turn.done`，导致第一个 `SendTurn` goroutine 永久悬挂泄漏，且前一轮的流式 delta 错串到第二轮输出槽。
- **改进方向（概念方案）**: 在 `ms.active != nil` 时显式拒绝并发（或加按会话粒度的串行 turn 队列/锁），并在 `SendTurn` 中通过 `defer` 仅当 `ms.active == turn` 时将其安全置空。
- **验收判据**: 在 `CGO_ENABLED=1 go test -race ./internal/server/runtimebridge/...` 下新增并发 `SendTurn` 与中途取消用例，确认无竞态、无 goroutine 泄漏、无 delta 串流。

### VV-007 · `WatchTopic.Publish` 锁外序列化后无条件覆写，存在乱序快照回退竞态
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: `internal/server/feed/feed.go:46-67, 178-211` 中，各业务域先调用 `store.NextSeq(ctx)` 分配递增 `seq`，再调用 `(*WatchTopic[T]).Publish(seq, data)`。`Publish` 在无锁状态下执行 `json.Marshal(data)`，随后无条件调用 `w.latest.Store(snap)`（`56`），未校验 `snap.Seq > current.Seq`。同时 SSE 端在 `internal/server/gateway/http.go:694, 759` 按 `snap.Seq > lastSent` 过滤。
- **现状影响（人 / Agent 视角）**: 若 goroutine A 拿到 `seq=10`、goroutine B 拿到 `seq=11`，B 先序列化完成写入 `latest`，A 后完成并覆盖回 `seq=10`，桌面端状态立即倒退，SSE 客户端也会漏掉 `seq=11` 更新。
- **改进方向（概念方案）**: 用 CAS 循环或 topic 级串行 publish 锁拒绝 `snap.Seq <= cur.Seq` 的过期快照，或将 `NextSeq` 与序列化统一收口到单线程 coalescing flusher 中。
- **验收判据**: 新增并发乱序调用 `WatchTopic.Publish` 的 `-race` 测试，断言 `latest.Seq` 严格单调递增永不回退。

### VV-008 · `GameService` 向无锁 `StateFeed` 发布未深拷贝的可变 Map/Slice（并发读写崩溃）
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: `internal/server/domains/game.go:113-148, 218-263` 中，`(*GameService).progressLocked` 与 `publishLocked` 直接将内部字段 `g.ledger.Counts`（map）、`g.ledger.Purchased`（slice）、`g.ledger.Decorations`（slice）以及 `p.Counts`/`p.Files`/`p.Commands` 的原始引用放进 `FarmFrame` 并发布至 `StateFeed.PublishFarm`（同时在持有 `g.mu` 期间执行 `saveLocked()` 磁盘落盘与 `NextSeq(ctx)` SQLite 写入）。而桌面 UI 与 `DebugService.BundleExport`（`debug.go:365`）无锁读取 `Farm().Load()`。
- **现状影响（人 / Agent 视角）**: 任意并发的 `ShopBuy` 或 `AwardCoins` 修改 `g.ledger.Counts` 时，与 UI/SSE 并发读取撞车会直接触发 Go 运行时不可恢复的 `fatal error: concurrent map read and map write` 崩溃。
- **改进方向（概念方案）**: 构造 `FarmFrame` 前对所有 map/slice 执行 `maps.Clone`/`slices.Clone` 深拷贝，并将 `saveLocked` 落盘、`NextSeq` 与 `PublishFarm` 移出 `g.mu` 临界区。
- **验收判据**: 在 `-race` 下并发执行 `AwardCoins`/`ShopBuy` 与 `Feed.Farm().Load()` + JSON 序列化，零数据竞态且零崩溃。

### VV-009 · `kit/agent/durable` `invokeHandlerSafe` 静默吞掉 Panic 值与堆栈
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `kit/agent/durable/scheduler.go:1027-1035` 中 `invokeHandlerSafe` 在 `defer` 里执行 `if r := recover(); r != nil { panicked = true }`，既未记录 `r` 的值，也未采集 `debug.Stack()`，亦未把错误信息回填给 `err`。
- **现状影响（人 / Agent 视角）**: 持久化 Agent 任务一旦 panic，只留下一个无原因、无堆栈的失败标记，无论是人还是诊断 Agent 都无法定位崩溃根因。
- **改进方向（概念方案）**: 捕获 `r` 与 `debug.Stack()`，以 `slog.Error` 输出结构化崩溃日志，并返回含 panic 摘要的格式化错误写入 `durable_task.error_text`。
- **验收判据**: 单元测试触发 handler panic，断言返回的 `error` 与日志包含 panic 消息与调用栈帧。

---

## 二、桌面端性能、渲染管线、内存与冷启动（`VV-010` – `VV-029`）

### VV-010 · 单一全局 `Shell.Rev` 过度失效，局部 `bump*()` 反调 `s.Bump()` 摧毁细粒度响应性
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: `internal/desktop/shell/shell.go:317-324` 的 `Shell.Bump()` 递增唯一全局信号 `s.Rev` 并调用 `s.Host.Invalidate()`；`Shell.View`（`617-760`）把左侧导航栏（`663-669`）、顶部提示条（`679-689`）、路由主体（`699-707`）、右侧分屏（`720-723`）和 Toast（`754-759`）全部订阅到 `s.Rev.Get()`。`internal/desktop/views/registry.go:283-311` 更将 10 个路由直接包在 `s.Rev.Get()` 的粗粒度 `myui.Dynamic` 中。更具讽刺意味的是，已自建局部信号的 `notesViewState.bump`（`notes.go:644-652`）、`boardExtraState.bumpChrome/bumpModal/bumpModalMeta`（`board.go:205-225`）、`projectsViewState.bump`（`projects.go:280-287`）、`videoViewState.bump`（`video.go:300-307`）全部在末尾无条件反调 `s.Bump()`。
- **现状影响（人 / Agent 视角）**: 任意一处局部状态或 6 路切片中任何一路变动，都会强制整窗从左栏到当前视图全树重建——直接导致流式对话掉帧、输入卡顿与局部 UI 瞬态丢失。
- **改进方向（概念方案）**: 将 `s.Rev` 拆分为 6 路按 `SliceMask` 精确触发的切片信号（`BoardSeq`/`SessionsSeq`/`CollabSeq`/`InboxSeq`/`OpsSeq`/`FarmSeq`）及独立外壳信号（`RouteSig`/`SidebarSig`/`SplitSig`/`ConnSig`）；彻底切断各视图局部 `bump*()` 对 `s.Bump()` 的反调。
- **验收判据**: 新增响应性单测：仅推进 `Farm` 切片时 `/projects` 与左栏重建次数为 0；在 `/notes` 内编辑文字时 `Shell.View` 顶层重建次数为 0。

### VV-011 · 单切片变更触发全量 6 切片快照、双重 `WakeFromBackground` 与冗余 Island 序列化
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: `cmd/vibevalley/inproc_adapter.go:59-96`（line `92`）中 `GatewayAdapter.SubscribeSlices` 收到任意单个切片通知即调用 `a.SnapshotBundle()` 打包全部 6 路切片；随后 `cmd/vibevalley/main.go:332-337` 的 `onWake` 先调 `sh.SyncIsland()` 再调 `sh.WakeFromBackground()`。而 `sh.SyncIsland()`（`shell.go:298-314`）无视变更切片类型，每次都执行 `BuildGlanceFromSlices`（全量扫描排序工单与会话），再在 `IslandController.ApplyGlance`（`island.go:189-220`）中先对 `helper.Show(next)` 执行 `json.Marshal` 才在 `island_helper.go:163-170` 去重，且第 `218` 行 `c.notifyChange()` 又会再次回调 `sh.WakeFromBackground()`（`shell.go:153`）。
- **现状影响（人 / Agent 视角）**: 每来 1 个后端切片事件就引发 2 次 UI 线程全局 `s.Bump()`、1 次无意义的工单/会话全量排序和 1 次岛屿 JSON 序列化，在流式或农场高频刷新下放大 CPU 占用。
- **改进方向（概念方案）**: `inproc_adapter.go` 按单个 `SliceKind` 增量投递；`onWake(mask)` 仅在 `Board|Sessions|Inbox` 变化时更新 Island；先用 `DiffGlance` 判定有实质变化后再 `json.Marshal` 和通知，并移除重复的 `WakeFromBackground()`。
- **验收判据**: 触发 1 次 `Farm` 切片更新，校验 `SyncIsland` 调用次数为 0、UI 唤醒次数为 1。

### VV-012 · 200ms 活跃会话 RPC 轮询在切离 `/projects` 后仍以 5Hz 驱动全局重建
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/desktop/views/projects.go:1451-1535` 中 `ensureStreamPoller` 启动 `200ms` 的 `time.NewTicker`，循环调用 `fetchSessionEventsAndWake`（完整 RPC + JSON 解码），只要 `changed || ended` 就调用 `s.WakeFromBackground()`（`1452`）。该轮询仅在切换会话或会话结束时停止，切换路由离开 `/projects` 后仍持续运行。
- **现状影响（人 / Agent 视角）**: 只要后台有任意长任务在跑，即使用户已切到 `/board`、`/notes` 或 `/settings`，应用仍以每秒 5 次的频率发 RPC 并触发全窗全局重建，持续消耗 CPU 与电量。
- **改进方向（概念方案）**: 将增量会话事件改为通过既有 `StateFeed`/SSE 推送取代 200ms 轮询；过渡期内仅递增 `projectsViewState.rev`（禁止全局 `s.Rev`），且当当前路由非 `/projects` 时暂停前端高频轮询。
- **验收判据**: 活跃会话运行期间切至 `/settings`，观察 5 秒内 `/projects` RPC 轮询与全局 `s.Rev` 增长均为 0。

### VV-013 · Channels 时间线单次 `s.Rev` 重复 4 次 Map 分配与 $O(M \log M)$ 稳定排序
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/channels.go:1338, 1617, 1730, 1838` 中，`renderChannelTimelinePane` 内 4 个独立订阅 `s.Rev.Get()` 的动态闭包各自调用 `w.snapshotChannelTimeline(s)`（`1229-1317`）。每次调用又触发 `snapshotChannelView`（`583-651`，新建 `mentionCountByChannel` map）、拷贝 `LocalMessages`、过滤 `Mentions`，并执行 `slices.SortStableFunc(chanMsgs, ...)`（`1283-1297`）。
- **现状影响（人 / Agent 视角）**: 任意全局 `s.Rev` 跳动都在 UI 主线程上重复执行 4 遍频道列表扫描、消息拷贝与排序，大频道滑动与输入明显发粘。
- **改进方向（概念方案）**: 以 `(collab.Seq, activeChannelID, localMsgSeq)` 为键在 `channelComposerExtra` 或 `myui.Memo` 中缓存一次时间线快照，4 个子区域共享同一只读切片。
- **验收判据**: 单测验证同一 `collab.Seq` 下连续渲染 4 个时间线子闭包仅触发 1 次 `SortStableFunc`。

### VV-014 · 白板指针移动以 60–120Hz 触发全局 `s.Bump()` 且交互态未启用 `FastShadows`
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/desktop/views/notes_whiteboard.go:520-544` 的 `OnPointer` 只要产生任意 `wb.ControllerEffect`（含悬停、拖拽、手绘笔迹采样）就调用 `st.bump(s)`（`543`），进而递增 Notes 全部 4 个局部信号与全局 `s.Rev`（`notes.go:644-652`）。同时第 `559-564` 行传给画布的 `&wb.FramePaintInput{...}` 从未设置 `FastShadows: true`，导致每帧每张卡片都在 `kit/whiteboard/paint_elements.go:29-38` 中执行完整高斯模糊 `p.Shadow(...)`。
- **现状影响（人 / Agent 视角）**: 在白板中移动鼠标或画线时，左栏、笔记侧边栏与白板 HUD 以最高 120Hz 被全量重建，同时 GPU 每帧承担全量模糊阴影开销，帧率骤降。
- **改进方向（概念方案）**: 指针交互仅重绘白板 Canvas 表面而不调 `st.bump(s)`（仅工具/选区/撤销栈变化时刷新 HUD）；平移、缩放、拖拽期间将 `FastShadows` 置为 `true`。
- **验收判据**: 白板拖拽 60 帧期间 `Shell.Rev` 增量 = 0，且交互态 `FramePaintInput.FastShadows == true`。

### VV-015 · 全部核心列表/时间线/看板/笔记块/表格 0 虚拟化，已有 `VirtualList` 闲置
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: `kit/ui/widgets/list.go:22`（`VirtualList`）与 `:63`（`DataTable`）已有完整实现，但生产代码调用次数为 **0**（仅 `widgets_test.go` 调用）。五大高频视图均在 `ScrollContainer` 内使用普通 `myui.Column` 全量渲染全部条目：`chat_feed.go:151-166`（全部对话轮次）、`channels.go:1666-1709`（全部频道消息）、`board.go:1636-1650, 1898-1900`（全部看板卡片与列表行）、`notes.go:3711-3718`（全部 `DocBlocks`）、`notes_base.go:676`（全部 Base 表格行）。
- **现状影响（人 / Agent 视角）**: 随工作区历史增长（数百条对话、上百工单或长文档），每次响应式重建与排版成本呈 $O(N)$ 线性暴涨，长会话滚动与打字显著卡顿。
- **改进方向（概念方案）**: 定高列表/表格（Board 列表/泳道、Base 表格、频道侧栏）优先切换 `VirtualList`/`DataTable`；变高列表（ChatFeed、频道时间线、Notes 文档块）引入带高度缓存的视口窗口化渲染。
- **验收判据**: 注入 500 条消息/工单的压测基准下，单帧构建节点数保持在视口可见范围（<40 项）且重建耗时 <4ms。

### VV-016 · 增量解析器 `StreamDocEngine` 0 调用方，流式 Markdown 退化为 $O(M \times T)$ 全量重解析
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/rich/stream_doc.go:158-401` 已实现 $O(n)$ 冻结已提交块的 `StreamDocEngine`，但全库生产调用方为 **0**。`internal/rich/markdown.go:588-595`（`renderMarkdownChunk`）因此每次渲染都新建 `NewStreamDocEngine` 从字节 0 全量重解析。在 `chat_feed.go:68-78` 中，`myui.Dynamic` 每次流式 tick 都重绘全部 $M$ 条历史消息，且 `BuildChatFeedEntries(opts.Events)` 在 `chat_feed.go:77` 和 `chat_feed.go:224`（`chat-turn-navigator`）各执行 1 次（每帧双倍构建）。
- **现状影响（人 / Agent 视角）**: 30 轮对话中最新一轮流式输出 500 个 token 时，30 篇 Markdown 文档会在 UI 线程被完整重解析 500 次（总计 15,000 次全量解析），造成持续高 CPU 与输出抖动。
- **改进方向（概念方案）**: 按 `(sessionID, eventSeq)` / `messageID` 维护有界 LRU 的 `*rich.StreamDocEngine` 缓存，使历史消息只解析 1 次、当前流式消息仅增量解析尾部 $O(\Delta)$；`ChatFeed` 与 `chat-turn-navigator` 共享单次 `BuildChatFeedEntries` 结果。
- **验收判据**: 新增 30 轮 × 500 token 流式 Benchmark，增量解析总耗时与内存分配较当前下降 >85%。

### VV-017 · `CodeBlock`/`DiffView` 无虚拟化、每帧全量字节拷贝哈希及 `RenderSplitPane` 重复算 Diff
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `kit/ui/widgets/code_shiki.go:10-38`（`ShikiHighlight`）每次渲染仍新分配整份 `[]CodeLine`/`[]CodeToken`；`kit/ui/widgets/code.go:28` 通过 `h.Write([]byte(opts.Code))` 对整段代码做 `string -> []byte` 堆拷贝，且满 256 项后 `clear(codeBlockStateCache)`（`38`）整表清空；`CodeBlock`（`229-300`）与 `DiffView`（`596-685, 782-794`）逐行全量构造 `myui.Row`+`RichText` 无虚拟化；`internal/desktop/views/registry.go:444-461`（`RenderSplitPane`）在每次全局 `s.Rev` 变动时从头重算 $O(m \cdot n)$ `ComputeLineDiff(oldContent, content)`。
- **现状影响（人 / Agent 视角）**: 打开 2,000 行代码或 Diff 文件时，每次无关状态刷新都触发数十至数百毫秒 UI 卡顿与巨量 `myui.Span` GC 压力。
- **改进方向（概念方案）**: 以 `maphash.String` 零拷贝哈希缓存高亮后的 `[]CodeLine` 与 `[]DiffLine`；对 `CodeBlock`/`DiffView` 启用行级虚拟化；在 `RenderSplitPane` 中按 `(filePath, oldContent, content)` 记忆化 `ComputeLineDiff`。
- **验收判据**: 2,000 行 Diff 渲染 Benchmark 单帧 <4ms，重复刷新时 `ComputeLineDiff` 命中缓存 0 重算。

### VV-018 · 16 MB `Env.LayoutCache` 与 `Env.Arena` 为死代码且 `BeginFrame()` 不按帧触发
- **元数据**: 优先级 `P2` · 受益方 `Both` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: `kit/ui/ui.go:18-34` 为每个环境预分配 `FrameArena` 与 `1024` 项 / `16 MB` `LayoutCache`。`kit/ui/surfaces/viewer.go:72` 与 `internal/rich/markdown.go:510` 虽在选项中接收该字段但从未读取（全库 0 处生产调用 `Env.Arena` 或 `LayoutCache.Shape*`）。此外 `s.Env.BeginFrame()` 放在 `shell.go:629` 的 `shellOuterKey` `DynamicOn` 内，仅在主题/语言切换时才触发，从未按帧重置。
- **现状影响（人 / Agent 视角）**: 浪费启动内存且让 DevTools 的 LayoutCache 面板永远为空；日后若有人接入 `Env.Arena`，在主题不变前将无限泄漏内存。
- **改进方向（概念方案）**: 要么将 `LayoutCache` 真正接入文本排版热路径（白板 `drawTextAligned`、Dolly `paintNodeUI`）并将 `BeginFrame()` 挂到真实帧边界，要么按减法原则移除这两项死基础设施。
- **验收判据**: 要么 DevTools 显示非零命中率且每帧重置 `Arena`，要么删除死字段后 `just check` 通过。

### VV-019 · 持锁 `projectsViewState.mu` 执行 `git show` 子进程（最高卡死 UI 6 秒）
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/projects.go:748-815` 中 `refreshRepoDiskState` 在第 `749` 行加锁 `st.mu.Lock()`，随后在持锁状态下调用 `st.syncActiveRepoSelectionLocked(repo)`（`775`）。当右侧标签为 `rightTabChanges` 时，第 `808` 行调用 `loadRealGitFileDiff(wt, *found)`（`projects_git.go:289-325`），派生 1–2 个 `git show` 子进程（单次超时 `gitCmdTimeout = 3s`，`projects_git.go:45-63`）。
- **现状影响（人 / Agent 视角）**: 子进程运行期间，所有需要读 `st.mu` 的 `/projects` 渲染与输入事件（包括 `ChatFeed` 快照）全部被互斥锁阻塞，在大型或冷仓库下 UI 直接冻结数百毫秒至 6 秒。
- **改进方向（概念方案）**: 在锁内仅拷贝选中的 `(wt, change)` 快照后立即 `Unlock()`，无锁执行 `loadRealGitFileDiff`，完成后重新加锁核对选区未变再写回 `DiffOldText`/`DiffNewText`。
- **验收判据**: 审查与并发测试确认 `st.mu` 临界区内零外部子进程调用与零磁盘 I/O。

### VV-020 · `projects_git.go` 10+ 串行 `git` 进程、未跟踪大文件无上限 `os.ReadFile` 与主线程同步 Stage
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/projects_git.go:66-112`（`inspectRealGitRepo`）串行 fork 10+ 次 `git` 子进程；`parseRealGitStatus`（`194-256`）对每个未跟踪文件（`??`）调用 `countFileLines`（`280-286`），直接执行**无大小限制**的 `os.ReadFile(fullPath)`（`281`）只为数换行符。同时 `projects.go:4875-4884, 4917-4920` 在点击变更文件或 Stage/Unstage 按钮时，于 UI 主协程同步执行 `loadRealGitFileDiff`/`gitStageFile`/`gitUnstageFile`。
- **现状影响（人 / Agent 视角）**: 仓库里多出一个 500 MB 未跟踪产物时，每次刷新立刻引发 500 MB 内存尖刺与 GC 卡顿；点击暂存或查看 Diff 直接阻塞界面。
- **改进方向（概念方案）**: `countFileLines` 先 `os.Stat` 跳过二进制及 >1 MB 文件并流式分块计数；合并 `git status --porcelain=v2 --branch` 并并行执行独立只读查询；将点击 Diff 与 Stage/Unstage 全部移入 `st.Tasks` 异步执行。
- **验收判据**: 仓库含 200 MB 未跟踪文件时 `inspectRealGitRepo` 堆分配 <5 MB；点击 Stage/Diff 在 UI 线程耗时 <1ms。

### VV-021 · Dashboard 渲染路径逢任意 `Bridge.Epoch()` 变动即在 UI 线程同步发起无超时 RPC
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/dashboard.go:231` 在渲染过程中同步调用 `resolveMorningDigest`（`747-779`）与 `resolveRetroReport`（`1239-1271`）。两者缓存键绑定到全局 `s.Bridge.Epoch()`（任意 6 路切片变动都会自增），一旦失配即在 UI 主协程执行无超时的 `s.Bridge.Call(context.Background(), "issue.digest.get" / "issue.retro.get", ...)`（`759, 1251`）。
- **现状影响（人 / Agent 视角）**: 停留在 `/dashboard` 时，哪怕只是后台农场或 200ms 会话轮询触发一次切片变化，都会在渲染线程上打一次同步 RPC + JSON 解码，远程模式下直接造成数秒卡死。
- **改进方向（概念方案）**: 缓存键收窄为 `board.Seq`；渲染期只读当前缓存值，过期时派发带超时的后台 `TaskGroup` 异步刷新并局部唤醒。
- **验收判据**: `/dashboard` 渲染期 `Bridge.Call` 同步调用次数为 0；非 `Board` 切片变更不触发 `digest`/`retro` 重拉。

### VV-022 · Video 导出（MP4/PNG/SVG）阻塞主事件循环且重复启动 Goja VM 二次渲染
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/video.go:874-892` 导出按钮 `OnClick` 在 UI 主线程同步调用 `exportPosterFrame`（`2296-2328`）、`exportFramePNG`（`2330-2363`）与 `exportVideoMP4`（`2365-2405`，最多执行 9,000 帧 `oksvg+rasterx` 栅格化 + `ffmpeg` 编码）。此外 `exportPosterFrame` 先算完 SVG（`2302`），又在 `2307` 行调用 `dolly.InspectSource` 重新拉起一遍 `goja` JS 虚拟机（`kit/dolly/runtime.go:147`）并二次渲染整帧 SVG，只为取一个 SHA-256 哈希。
- **现状影响（人 / Agent 视角）**: 点击导出 MP4/PNG 会让整个原生应用卡死数秒至数分钟，触发 macOS 彩虹转圈与「无响应」。
- **改进方向（概念方案）**: 将所有 Dolly 导出与脚本求值迁入可取消的 `TaskGroup` 并通过 `OnProgress` 回传进度；`exportPosterFrame` 直接对已生成的 `svg` 字节算 SHA-256。
- **验收判据**: 导出 MP4 期间窗口仍可流畅拖动、切换路由与点击取消；`exportPosterFrame` 仅初始化 1 次脚本求值。

### VV-023 · Channels/Board/Settings ~30 处 `OnClick` 在 UI 线程同步执行无超时网络/DB RPC
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: 对比已正确异步化的 `callConnectorRPC`（`settings.go:212`，走 `TaskGroup` + 15s 超时），`channels.go`（`198, 238, 263, 273, 291, 306, 316, 334, 344, 354, 364, 374, 388, 407, 426, 436, 446, 456, 493, 509, 519, 536, 549, 566` 共 24 处）、`board.go`（`307, 340, 398, 438` 共 4 处）与 `settings.go`（`144, 170`：`UpdateProviderConfig`、`VerifyProviderConfig`）均在 UI 线程直接调 `s.Bridge.Call(context.Background(), ...)`。其中 `VerifyProviderConfig` 会同步发起外部 LLM API 网络探测，`UploadChannelAttachment`（`channels.go:452-466`）同步做 Base64 编码 + RPC + 图像解码。
- **现状影响（人 / Agent 视角）**: 远程模式或外部 LLM 验证慢响应时，一次点击即可令整个桌面端失去响应；因无 context 超时且 `RemoteTransport.client` 无超时，弱网下会永久卡死。
- **改进方向（概念方案）**: 抽象统一的 `Shell.RunRPCAsync(op, req, timeout, onDone)` 辅助方法（带 `TaskGroup`、默认超时与 loading 态），全面迁移上述 ~30 处同步 `OnClick` 调用。
- **验收判据**: `ward guard` 新增规则禁止 `internal/desktop/views/` 在非异步上下文中使用 `context.Background()` 调用 `Bridge.Call`。

### VV-024 · Markdown 本地图片渲染期同步 Syscall 双读与 65 项整表清空缓存
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `internal/rich/markdown.go:305-357`（`ResolveMarkdownImageSrc` / `resolveReadableLocalFile`）在每次渲染时于 UI 线程同步执行 `filepath.Abs`、`filepath.EvalSymlinks`、`os.Stat`、`os.Open`、`f.Close`。随后的 `loadCachedLocalImage`（`34-71`）再次 `os.Stat`（`35`），缓存未命中时同步 `os.ReadFile`（`46`）+ `myui.DecodeImage`（`50`）+ `ReadLocalImageDimensions`（`54`，二次开文件读头）。缓存同时常驻原始 `raw []byte` 与解码像素，超过 65 条即调用 `clear(localImgCache)`（`65-67`）整表清空。
- **现状影响（人 / Agent 视角）**: 含多张高清截图的对话或笔记在每次 `s.Rev` 刷新时触发大量同步文件系统调用与数百毫秒卡顿，且双倍占用内存，满 65 张图后瞬间雪崩式全量重解码。
- **改进方向（概念方案）**: 图像路径解析与解码移至异步 worker（渲染期先占位）；从已解码对象直接取宽高，缓存丢弃 `raw []byte`，替换为按字节权重淘汰的 LRU（复用 `kit/cache`）。
- **验收判据**: 渲染含 100 张本地图片的对话流时，UI 线程零 `os.ReadFile`/`DecodeImage` 调用，缓存内存占用受字节上限约束且无整表抖动。

### VV-025 · 内嵌服务端同步冷启动阻塞 `mygo.App.Run()`（`OpeningView` 失效）+ 启动期预编译无用着色器
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: `cmd/vibevalley/main.go:142` 在调用 `mygo.App.Run()`（`226`）之前同步执行 `bootDesktopApp` → `bootEmbeddedServer`（`472-529`）→ `server.CreateApp`（`internal/server/app.go:127-247`），完整跑完锁文件、SQLite 打开与迁移、11 个域服务初始化、`runtimebridge.OpenBridge`、TCP 监听和 `SnapshotBundle()` 后才创建窗口——也使 `shell.go:658` 的 `OpeningView` 在内嵌模式下永远不可达。此外 `registry.go:211, 223` 在启动期预分配从未被 `farm.go` 使用的 `FarmPixel` Canvas，并调用 `compileFarmPostShader()` → `kit/pixel/shader.go:212-242` 一次性编译全部 3 个 Kage 着色器，且 `NewCanvasSurface()`（`255-261`）还分配了一张未使用的 `480×270` `ui.Canvas`。
- **现状影响（人 / Agent 视角）**: 双击图标后窗口迟迟不出现（数百毫秒至 >1 秒黑屏/无反馈），冷启动体验远逊于原生标杆应用，且平白浪费 GPU 着色器编译时间与两张离屏纹理。
- **改进方向（概念方案）**: 立即调用 `mygo.App.Run()` 并在 `ConnBooting` 态于 <50ms 内渲染 `OpeningView`，将 `bootEmbeddedServer` 放入后台 goroutine 完成后切入 `ConnReady`；删除死 `Workbench.FarmPixel` 与 `CanvasSurface.Canvas`，按需懒编译 3 个 Kage 着色器。
- **验收判据**: 冷启动 Time-to-First-Window <100ms；未打开 `/farm` 时 Kage 着色器编译次数为 0。

### VV-026 · 远程模式 `RemoteTransport.HydrateAll` 串行拉取 6 切片（6×RTT）且 `http.Client` 无超时
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/bridge/remote.go:42` 初始化 `&http.Client{}` 未设置任何 `Timeout` 或 `Transport` 超时；`HydrateAll`（`89-102`）以 `for` 循环顺序发起 6 次 `GET /api/v1/slice/{name}`，前一个解码完才发下一个。
- **现状影响（人 / Agent 视角）**: 在 Tailscale/WAN（80–150ms RTT）下首屏水合与断线重连白白付出 6×RTT（0.5–1 秒+）；遇到半开连接或失联宿主机时请求无限挂死。
- **改进方向（概念方案）**: 使用 `errgroup`/`TaskGroup` 并发拉取 6 切片（或新增单次 `/api/v1/slice/bundle` 接口），并为非 SSE 请求配置明确的 connect/response 超时。
- **验收判据**: 100ms 人工延迟下 `HydrateAll` 总耗时从 ~600ms 降至 ~120ms；失联服务端在超时窗口内稳定返回错误。

### VV-027 · Pixelcore 软渲染热循环：2,330 万次 `math.Pow/s` + 840 万次同步 Oklab 建表
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `/farm` 以 30fps 在 UI 主线程持有 `rt.mu` 调用 `ShadeFrame`（`kit/pixel/light.go:38-285`、`internal/desktop/views/farm.go:355-365`）。每帧 `129,600` 像素逐点调用 3 次 `SRGBByteToLinear`（`math.Pow(..., 2.4)`）与 3 次 `LinearToSRGBByte`（`math.Pow(..., 1/2.4)`，`kit/pixel/palette.go:43-61`）= **每帧 777,600 次、每秒 2,330 万次 `math.Pow`**，叠加高光 `math.Pow`、13 步阴影 raymarch、全图点光源 `math.Sqrt` 及每帧 2.6 MB `GBuffer.CopyFrom`（`renderer.go:110`）。此外首次进入 `/farm` 或点击昼夜时段按钮时，`ensureLUT`（`renderer.go:92-98`）在 UI 线程同步执行 `BuildPaletteLut`（`palette.go:120-215`），遍历 `32³ = 32,768` 格 × `~256` 调色板 = **840 万次** `LinearToOklab`（3×`math.Cbrt`）暴力搜索。
- **现状影响（人 / Agent 视角）**: 打开农场即飙升单核 CPU 与风扇噪音，首次进页及切换黎明/白昼/黄昏/夜晚时界面明显卡死数百毫秒。
- **改进方向（概念方案）**: 用静态 `[256]float32` 与 `[4096]uint8` 查找表彻底消灭全部 2,330 万次 `math.Pow/s`；点光源仅遍历光源包围盒而非全图 129,600 像素；构建期预烘焙 4 张静态 32³ 调色板 LUT（或后台异步构建）并将 `shadeArt` 移入双缓冲后台渲染协程。
- **验收判据**: 新增 `BenchmarkPixelShadeFrame` 与 `BenchmarkBuildPaletteLut`：单帧着色 <3ms（消除全部 `math.Pow`），切时段零 UI 阻塞。

### VV-028 · Dolly 60fps 每帧重解析 + 99.5 MB/帧 Bloom；白板 5.2 万贝塞尔 `GridDots` + 7×N 扫描
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `L` · 影响面 `Package`
- **源码与量化证据**:
  - **Dolly**：`kit/dolly/render.go:450-639`（`PaintFrame`/`paintNodeUI`）在 60fps 播放时每帧重新运行 `style.ParsePathData`、`gfx.PathOpsToUIPath`（`585-586`）、`p.ShapeText`（`559, 615`）与 CSS 变量颜色解析（`620-639`）；`video.go:660-670` 画廊 12+ 卡片每次重绘都跑完整 `PaintFrame` 而非静态缩略图；离线导出 `ApplyBloomRGBA`（`render.go:677-735`）在 1080p 下每帧分配两块 `[]float64` 共 **99.5 MB** 堆内存并跑 $O(W \cdot H \cdot R)$ 朴素卷积，`applyVignetteRGBA`（`764-786`）逐像素 `math.Hypot` 后又立刻平方，`escapeAttr`/`escapeXMLText`（`663-671`）每节点新建 `strings.NewReplacer`。
  - **Whiteboard**：`kit/whiteboard/painter.go:109-125`（`GridDots`）在 `1440×900`、`stepPx=10` 时每帧拼出含 **~13,000 个圆（~52,000 段三次贝塞尔）** 的巨型路径；`collectVisibleIndices`（`129-145`）线性全扫忽略已有的 `SpatialIndex`；`PaintBoardIntoPainterAnimated`（`paint_elements.go:171-266`）每帧重算 `ResolveArrowLabelPositions` 并对全部 $N$ 个元素执行 **7 遍循环**（`238-265`）；草图（`413-434, 533-535`）与墨迹（`1069-1089`）每帧从零重算轮廓，零 `*ui.Path` 缓存。
- **现状影响（人 / Agent 视角）**: 视频时间轴播放与画廊滚动掉帧、MP4 导出吃爆内存；白板超过 100 元素或开点阵/手绘模式时缩放平移严重卡顿。
- **改进方向（概念方案）**: 为 Dolly 节点与白板草图/墨迹元素缓存编译后的 `*ui.Path`/排版结果，画廊卡片缓存 `*myui.Bitmap` 缩略图；Bloom 改用可复用的半分辨率 `[]float32` 滑动窗口盒滤波，Vignette 去 `math.Hypot`；白板按 `visibleIndices` 一次分桶至 7 pass，`GridDots` 改用平铺着色器或实例化绘制。
- **验收判据**: Dolly 1080p Bloom 单帧分配从 99.5 MB 降至 <8 MB；白板 200 元素 + 点阵缩放稳定 ≥60fps。

### VV-029 · 桌面端资源泄漏集群：`Workbench.Close` 未调、`ReleaseTransientTargets` 空实现、无界 Avatar 与 GSE 内存尖刺
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  1. `cmd/vibevalley/main.go:78-111`（`DesktopApp.Close`）从未调用 `d.Workbench.Close()`，导致 Ghostty PTY 子进程与 `StreamTasks` 退出时泄漏。
  2. `internal/desktop/views/projects_pty.go:416-444` 的 `Workbench.Close()` 仅关闭 `SplitTerm` 与 `StreamTasks`，漏关其余 6+ 个 `TaskGroup`（`st.Tasks`、`boardExtras.tasks`、`notesStates.tasks`、`runtimesStates.tasks`、`agentsStates.tasks`、`settingsExtras.tasks`），且从未清理 12 个包级全局 `map[*Workbench]*...` 注册表。
  3. `kit/pixel/renderer.go:85-90`（`ReleaseTransientTargets`）计算了 `freed` 字节数却只改了两个布尔值，从未置空 `staticGBuf`/`frameGBuf`/`cachedLUT`/`lightScratch`/`artRGB`；`notes.go:335-336, 549-550` 仅为 668×160 静态封面常驻一整套 ~10 MB `CanvasSurface`。
  4. `kit/ui/components/avatar.go:19, 36-86`（`avatarBitmapPool sync.Map`）与 `internal/desktop/platform/island_visuals.go:331-353`（`islandAvatarCache`）无界增长，且前者以原始 `name+"|"+role` 为键对同一批 12 张内嵌 PNG 重复解码 64 KB 位图；`internal/agent/memory/gse.go:104-119` 首次加载词典时构建 36 万项中间 `map[string]float64` 造成数十 MB 堆尖刺。
- **现状影响（人 / Agent 视角）**: 长时间挂机或多次重启/单测残留孤儿终端进程与 goroutine，RSS 持续缓慢攀升，休眠回收机制形同虚设。
- **改进方向（概念方案）**: 在 `DesktopApp.Close` 调用 `Workbench.Close()`；将 12 个包级全局 map 收入 `Workbench` 结构体并统一释放全部 `TaskGroup`/PTY；真正置空 `PixelRenderer` 瞬态大数组，Notes 封面改为一次性烘焙静态位图；Avatar 缓存按规范资源 stem 建有界 LRU；`gse.go` 流式构建词典免去中间大 map。
- **验收判据**: 生命周期测试启动并关闭 `DesktopApp` 后无残留 goroutine/PTY；调用 `ReleaseTransientTargets()` 后相关指针均为 `nil`。

---

## 三、后端服务、存储引擎与安全边界（`VV-030` – `VV-044`）

### VV-030 · 已实现的 7 套 DB/磁盘清理器从未接入调度，表数据、媒体配额与附件无限膨胀
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/server/orchestration.go:88-113` 中 `StartOrchestration` 每 20 秒执行 `tickOnce`，但只调用 `Outbox.ReclaimExpiredLeases` 与 `connector.PruneHistory`。全库已写好却 **0 处生产调用** 的清理器包括：`OutboxService.PruneDoneBatch`（`internal/storesql/outbox.go:100`）、`SessionService.PruneDepartedEventsBatch`（`session.go:1551`）、`PruneExcessActiveEventsBatch`（`session.go:1666`）、`PruneSettledInboxBatch`（`session.go:2048`）、`NoteService.PruneExcessNoteChangesBatch`（`note.go:829`，另见 `VV-003`）、`StorageService.ListSweepableMediaInputIDs`（`storage.go:298`）与 `storage.SweepOlderThan`（`internal/server/storage/storage.go:461`）。此外 `issue_activity`、`durable_entry`、`durable_signal` 与 `<home>/turn-attachments/<id><ext>`（`internal/server/domains/agent.go:1575-1608`）完全没有清理路径。
- **现状影响（人 / Agent 视角）**: `server.db` 与磁盘附件永不瘦身；一旦触及 `domains/media.go:26-27` 的硬配额（256 槽 / 4 GiB），所有媒体上传将永久失败，且 SQLite 查询随历史膨胀持续退化。
- **改进方向（概念方案）**: 在 `Orchestration` 接入分频后台维护循环（如每 5 分钟/每小时小批量分片清理），串联全部 7 套 SQL/存储清理器并补齐 `turn-attachments` 与 `durable_*` 留存策略。
- **验收判据**: 集成测试注入过期 outbox/event/media_input/turn-attachment 数据并触发维护 tick，校验 DB 行数、配额与磁盘文件按留存策略回收。

### VV-031 · 多张热表缺少二级索引，20 秒定时清理与删频道在 SQLite 单写锁上全表扫描
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: `internal/storesql/migrations.go:189-191, 430-434, 450-481, 506-521` 显示：
  - `connector_inbound` 与 `connector_outbox` 无 `created_at` 索引，但 `ConnectorService.Prune`（`storesql/connector.go:545-559`）每 20 秒（`orchestration.go:90, 111`）在 SQLite 单写连接上执行 `DELETE ... WHERE ... created_at < ?`。
  - `media_input` 与 `media_input_pin` 没有任何二级索引（`506-521`），导致 `FailUploadingMediaInputs`（按 `phase`）、`ListSweepableMediaInputIDs`（按 `expires_at`/`phase`）、`ReleaseMediaInputPins`（按 `holder`，而主键是 `(input_id, holder)`）全表扫描（`storesql/storage.go:272-333`）。
  - `issue` 缺少 `(parent, closed_at, number)` 与 `acceptance_note_id` 索引（`storesql/issue.go:627, 643, 921, 941`）；`session_inbox` 缺少 `channel_id` 索引（`storesql/channel.go:315-320`）。
- **现状影响（人 / Agent 视角）**: 每 20 秒在 SQLite 单写锁上全表扫描删数据，会持续阻塞业务写入并放大长尾延迟；频道删除与看板窗口查询随数据量线性恶化。
- **改进方向（概念方案）**: 新增前向数据库迁移补齐上述 8 组索引（含部分索引），并将 `ConnectorService.PruneHistory` 频率从 20 秒降至每小时。
- **验收判据**: 对上述 6 条 SQL 执行 `EXPLAIN QUERY PLAN`，确认全部命中 `SEARCH ... USING INDEX` 无 `SCAN TABLE`。

### VV-032 · `ChannelService`/`PublishCollab` 严重 N+1 与双倍全表查询（100 频道 ~202 次 SQL）
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/server/domains/channel.go:167-182` 中 `(*ChannelService).List` 先执行 `AllChannels(ctx)`，再在循环里调 `rowToChannel`（`60-83`），为每个频道/话题单独执行 1 次 `ReadCursor(ctx, localUserParticipant, r.ID)`（`1 + N` 次 SQL）。更糟的是 `PublishCollab`（`759-785`）先调 `c.List(ctx)`（`1 + N`），再调 `connector.Statuses(ctx)` → `weixinStatusOf`（`connector.go:317`）→ `Orchestration.ChannelName`（`orchestration.go:124`），后者又调用了**第二遍 `o.channels.List(ctx)`**（合计 `2 + 2N` 次 SQL）。同时 `findChannel`（`channel.go:145-156`）每次单频道点查都调用 `AllChannels(ctx)` 全表扫描。
- **现状影响（人 / Agent 视角）**: 100 个频道/话题时，每发 1 条消息就会同步打出 ~202 次 SQL 查询，严重拖慢消息发送并占满 SQLite 读连接。
- **改进方向（概念方案）**: 在 `storesql.ChannelService` 中新增单条 `LEFT JOIN channel_participant` 查询一次性返回频道及已读游标；新增主键点查 `GetChannel(ctx, id)` 替换 `findChannel` 与 `Orchestration.ChannelName`。
- **验收判据**: 100 频道数据集下测得 `PublishCollab` 触发 SQL 查询数 ≤5 次（从 ~202 次下降 >97%）。

### VV-033 · 看板排序 `placeIssueInLane` 非事务 N+1 逐条提交且全表拉取
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/server/domains/issue.go:384-467` 中 `(*IssueService).placeIssueInLane` 每次拖拽重排都会调用 `SQL.Issue.All` 拉出全表工单，在 Go 层筛选同泳道兄弟节点，随后在两个循环（`413, 461`）里**不包事务**地逐条调用 `s.store.SQL.Issue.Put(ctx, &siblings[i])`。
- **现状影响（人 / Agent 视角）**: 拖拽密集泳道中的一张卡片会触发 $N$ 次独立的 `BEGIN IMMEDIATE` + WAL fsync；中途报错或并发移动会留下部分更新、非单调错乱的 `rank`。
- **改进方向（概念方案）**: 改为仅按 `WHERE status = ? ORDER BY rank, number` 查询目标泳道，并将所有受影响行的 `rank` 更新合并进单次 `db.RunTx` 写事务。
- **验收判据**: 泳道内 50 张卡片重排仅产生 1 次 SQLite 写事务；模拟中途失败时所有 `rank` 保持原子不变。

### VV-034 · PostgreSQL `READ COMMITTED` 下 `MAX()+1` 唯一键竞态与 `RunTxRetry` 无退避自旋
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `kit/agent/durable/sql.go:1187`（`InsertSignal`）执行 `(SELECT COALESCE(MAX("insert_seq"), 0) + 1 FROM "durable_signal")` 写入唯一索引 `durable_signal_order (insert_seq)`；`internal/storesql/channel.go:932-933`（`InsertMessageInTx`）执行 `(SELECT COALESCE(MAX("number"), 0) + 1 FROM "channel_message" WHERE "channel_id" = ?)` 写入唯一索引 `channel_message_channel_number_uidx`。同时 `kit/db/tx.go:304-340`（`RunTxRetry`）在命中 `IsRevisionConflict` / `IsBusyOrLocked` 时立即 `continue` 零退避自旋。
- **现状影响（人 / Agent 视角）**: 在团队版 PostgreSQL 默认 `READ COMMITTED` 隔离级别下，并发发送频道消息或并发写信号会读到相同 `MAX` 并直接抛 `23505` 唯一约束冲突；零退避重试在锁竞争下进一步放大活锁风暴。
- **改进方向（概念方案）**: `durable_signal.insert_seq` 改用 PG `SEQUENCE`/`BIGSERIAL`（或 `seq_counter`）；`InsertMessageInTx` 在 PG 侧通过 `SELECT ... FOR UPDATE` 锁定父 `channel` 行递增 `last_number`；`RunTxRetry` 增加带抖动的指数退避。
- **验收判据**: 16 并发协程同时向同一频道发消息与写信号，在 PG 与 SQLite 下均 0 失败且序号严格连续。

### VV-035 · LLM 流式输出逐 Token 触发 $O(N^2)$ SQLite 写入风暴与全切片 `PublishSessions` 广播
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: `internal/server/domains/live_runtime.go:160-212` 中，`onThinkingDelta`（`160`）与 `onTextDelta`（`187`）在**每个 token delta** 上都将**整段累积缓冲**写入 SQLite（`w.upsert(ev)` → `Session.UpsertEventsBatch`），并同步调用 `w.agent.PublishSessions(context.Background())`（`183, 210`）。每次 `PublishSessions`（`agent.go:1915-1926`）又执行全表 `Session.All` + 第二次 SQLite 写事务 `store.NextSeq(ctx)`（`store.go:67-75`）+ 全量 `SessionsSlice` JSON 序列化。与此同时，`StateFeed.MarkDirty`/`TakeDirty`（`internal/server/feed/feed.go:157-167`）已写好却 0 生产调用。
- **现状影响（人 / Agent 视角）**: 1 条 500 token（~10 KB）的回复触发 1,000+ 次 SQLite 写事务并向 WAL 写入 ~2.5 MB（$O(N^2)$）；2 个并发 Agent 以 50 tok/s 输出即可打满 SQLite `MaxOpenConns=1` 单写锁，并以 100 次/秒向 SSE 轰炸全量切片 JSON。
- **改进方向（概念方案）**: 流式文本/思考缓冲按 100–250ms 节流落盘（工具调用与轮次结束时立即刷盘）；激活 `StateFeed.MarkDirty`/`TakeDirty` 驱动的 50–100ms 合并投影协程，彻底取代同步逐 token 全切片广播。
- **验收判据**: 模拟 500 token 流式输出，SQLite 写事务数从 >1,000 次降至 <30 次，总 WAL 写入量下降 >90%。

### VV-036 · `PublishBoard` 在同步 RPC 路径执行 3 路全表扫描 + 磁盘 Git 读取 + WAL 写入
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/server/domains/issue.go:884-903` 中，每次工单编辑、评论或状态变更都同步执行 `PublishBoard`：依次调用 `SQL.Issue.All`、`SQL.Session.All`、`ChannelService.List`（`1 + N` 查询）、`RepoService.List`（`domains/repo.go:103-127, 315-341`，在持有 `r.mu.RLock()` 期间对每个仓库执行 `os.ReadDir`、`os.Stat(".git")` 与 `os.ReadFile(".git/HEAD")`）、`store.NextSeq`（SQLite 写入）、`core.ProjectBoard` 及全量 `BoardSlice` JSON 编码。
- **现状影响（人 / Agent 视角）**: 每一次工单 RPC 响应时间都被绑死在全库扫描 + 本地文件系统遍历 + WAL 写入 + 全量序列化上，看板操作体感迟钝。
- **改进方向（概念方案）**: 将 `PublishBoard` 改为 `StateFeed.MarkDirty(SliceMaskBoard)` 后台合并投影；使用已有 `SQL.Issue.BoardWindow` 替代全表 `All`；对仓库摘要加 TTL/事件失效缓存避免每次扫 `.git/HEAD`。
- **验收判据**: 工单更新 RPC 响应路径零文件系统读取，P95 延迟在 200 工单 + 20 仓库基准下 <15ms。

### VV-037 · `Router.subCan` 取消函数内存泄漏，7 路订阅忽略过滤载荷且 `note.*` 错接 `Collab`
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/server/router.go:40-44, 72-138` 中 `(*Router).Subscribe` 每次将新订阅者的 `cancel` 追加到切片 `r.subCan`（`84`）且**永不移除**；第 `136` 行 `_ = payload` 直接丢弃全部 7 种订阅的过滤参数（`channelId`/`noteId`/`sessionId`/`issueId`），不做 `Seq` 去重并全量广播原始切片 JSON；第 `92-93` 行将 `note.follow`/`note.suggestion.follow`/`note.presence.follow` 错绑到 `SliceKindCollab`（聊天频道切片），而 `internal/server/domains/note.go:1412` 的 `storesqlNoteHost.MarkDirty` 更是空函数 `{}`。
- **现状影响（人 / Agent 视角）**: 长跑服务端随 SSE 重连不断泄漏上下文链与内存；笔记订阅者收不到任何笔记协同/光标变更，反而持续收到无关的聊天频道全量数据。
- **改进方向（概念方案）**: 将 `r.subCan` 改为 `map[uint64]context.CancelFunc` 并在退出 `defer` 中删除；为 7 路订阅实现按实体 ID 过滤与 `lastSeq` 去重，并为 `note.*` 建立真实的笔记变更/在线状态事件通道。
- **验收判据**: 1,000 次 SSE 建连断连后 `len(r.subCan) == 0`；`note.follow` 仅接收目标 `noteId` 的真实变更事件。

### VV-038 · HTTP 缺 `IdleTimeout`、>512MB 分块上传静默截断，且上传与 S3 读取整对象入内存
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  - `internal/server/gateway/http.go:180-186`（`bindAndServe`）仅设 `ReadHeaderTimeout: 15s`，未设 `IdleTimeout`（keep-alive 空闲连接永不回收）。
  - `http.go:34` 定义 `maxMediaUploadSize = 512_000_000`（十进制），而 `domains/media.go:25` 定义 `maxMediaUploadBytes = 512 << 20`（`536,870,912` 二进制）。`handleMediaInputUpload`（`http.go:1009-1018`）仅对非分块请求检查 `ContentLength` 并传入 `io.LimitReader(r.Body, maxMediaUploadSize)`（缺少 `+1`），致使 `media.go:437` 的超限判断永不可达——超过 512,000,000 字节的 chunked 上传会被**静默截断**并标记为 `ready` 的损坏文件。
  - `UploadMediaInput`（`media.go:432`）用 `io.ReadAll` 将最高 512 MiB 整包读入内存；`internal/server/storage/storage.go:418-424`（`S3Backend.Open`）即使面对 `HEAD` 或 HTTP Range 请求也将整份 S3 对象读成 `[]byte`。
- **现状影响（人 / Agent 视角）**: 大文件分块上传悄无声息损坏数据；2–4 个并发上传或视频拖拽读取即可导致服务端 OOM。
- **改进方向（概念方案）**: 设置 `IdleTimeout: 120s`；统一 512 MiB 常量并以 `http.MaxBytesReader` / `LimitReader(limit+1)` 显式拒绝超限；上传改流式落临时文件 + `io.TeeReader` 边写边算哈希；`S3Backend` 支持 HTTP Range 透传。
- **验收判据**: 分块上传 `512 MiB + 1 B` 返回 `413 Payload Too Large`；上传 200 MB 文件时服务端堆峰值增长 <16 MB。

### VV-039 · `kit/oar/core.SpawnLineChild` 泄漏 `TaskGroup` 且 `ReadString('\n')` 无行长上限
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `kit/oar/core/process.go:784-880, 947-956` 中 `SpawnLineChild` 创建局部 `tasks := kitcore.NewTaskGroup(context.Background())`（`784`）派生 4 个协程（`wait`/`reaper`/`stderr`/`stdout`），却未将 `tasks` 保存到 `LineChild` 也从未调用 `tasks.Shutdown`。同时 `stderr`（`828`）与 `stdout`（`848`）均调用无上限的 `br.ReadString('\n')`。
- **现状影响（人 / Agent 视角）**: 外部 Agent 子进程退出或被杀后，读取协程可能滞留、`context.WithCancel` 永不释放；一旦子进程输出超大无换行 JSON/二进制流，进程将无限分配内存直至 OOM。
- **改进方向（概念方案）**: 将 `tasks` 持有在 `LineChild` 上并在 `Kill`/退出路径调用 `tasks.Shutdown`；参照 `kit/net.DefaultMaxSSELineBytes` 引入有界行读取器（如 8–16 MiB 上限）。
- **验收判据**: 单元测试模拟子进程输出 32 MiB 无换行数据，确认读取器按上限报错退出且无 goroutine 泄漏。

### VV-040 · `POST /mcp` 存在完整认证绕过（忽略 `bearerToken`）及无上限 JSON-RPC 批处理 DoS
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/server/gateway/http.go:1026-1044`（`handleMCP`）中，若省略 `Authorization` 头或传入任意非 `vv_loc_`/`vv_dev_` 字符串（如 `Bearer x`），逻辑落入 `else { bearerToken = rawToken }` 并直接转发给 `h.ports.MCP.HandleHTTP`。而 `internal/server/domains/mcp.go:127-129` 第一行即 `_ = bearerToken`——**完全不做任何令牌校验**。同时 `mcp.go:136-150` 处理 JSON-RPC 数组批处理 `[...]` 没有任何条数上限（16 MiB 请求体可塞入数万次 `issue_create`/`note_create`/`channel_send`）。
- **现状影响（人 / Agent 视角）**: 本机任意未授权进程无需 `vv_loc_` 密钥即可直接调用 `POST /mcp` 读取全部笔记、工单、Agent 列表，并注入频道消息或通过超大批量请求打挂服务。
- **改进方向（概念方案）**: 在 `handleMCP` 强制校验 `h.matchesLocalToken(rawToken)`（或经验证的专用会话/MCP 令牌），缺失或无效一律返回 `401 Unauthorized`；对 JSON-RPC 批处理长度设置硬上限（如 32 条）。
- **验收判据**: 未携带有效 Bearer 调用 `POST /mcp` 返回 `401`；发送 33 条批处理请求返回 JSON-RPC invalid request 错误。

### VV-041 · `note.embed.unfurl` 未启用已有 `NewSSRFSafeClient`，存在 DNS Rebinding SSRF 漏洞
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/server/domains/note.go:1411` 中 `storesqlNoteHost.Fetcher()` 返回 `nil`，导致 `internal/note/unfurl.go:48-61`（`NewUnfurler`）回退到普通 `&http.Client{Timeout: 8s, CheckRedirect: ...}`（继承 `http.DefaultTransport`、允许环境代理、无自定义 `DialContext`），尽管仓库中 `kit/net/ssrf.go:204` 已实现 `NewSSRFSafeClient`。而 `ValidateUnfurlURL`（`unfurl.go:93-123`）只检查字面 IP 与 `.localhost`/`.local`/`.internal`/`.arpa` 后缀，不校验 DNS 解析结果。且 `internal/protocol/endpoints.go:684` 允许 `CallerRemote` 与 `CallerSession` 调用 `note.embed.unfurl`。
- **现状影响（人 / Agent 视角）**: 远程设备或 Agent 传入 `http://127.0.0.1.nip.io:<port>/...`、`http://169.254.169.254.nip.io/...` 或 DNS Rebinding 域名即可绕过校验，探测本机/内网服务并窃取页面 `<title>`/`<meta>`。
- **改进方向（概念方案）**: 将 `NewUnfurler` 默认客户端替换为 `kitnet.NewSSRFSafeClient(unfurlFetchTimeout, 0)`（固定 DNS 解析后的连接 IP、`Proxy: nil`、保留每跳重定向校验）。
- **验收判据**: 单元测试使用解析到 `127.0.0.1` 的自定义 resolver 验证 `Unfurl` 必被拦截，拒绝连接环回/私网/链路本地地址。

### VV-042 · `RepoService`/`IssueService` 路径穿越、远程任意目录 `git init` 与无上限 `os.ReadFile` DoS
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/protocol/endpoints.go:521-525` 允许 `CallerRemote` 调用 `repo.mount`、`repo.language.list`、`repo.template.list` 与 `repo.activity.get`。但 `internal/server/domains/repo.go:301-313`（`resolvePath`）直接 `filepath.Join(r.reposDir(), id)` 未校验 `..` 或路径分隔符——传入 `id: "../../.."` 调用 `repo.language.list` 会 `filepath.WalkDir` 遍历宿主机任意目录并对每个文件无上限 `os.ReadFile(p)`（`227`）。`RepoService.Mount`（`159-182`）允许远程调用者挂载 `/` 或 `$HOME/.ssh` 并在 `InitGit: true` 时执行 `git init <path>`（`174`）。`internal/server/domains/issue.go:949-974`（`resolveRepoDir`）同样接受 `..` 与任意绝对路径传给 `git -C`（且 `populateGitChanges` 第 `1022` 行对每个改动文件 N+1 派生 `git diff`）。
- **现状影响（人 / Agent 视角）**: 已配对的远程设备或恶意调用可越权探测宿主机目录、触发 OOM/CPU DoS，甚至在宿主机任意路径执行 `git init`。
- **改进方向（概念方案）**: 将 `repo.mount` 权限收紧为仅 `CallerUser` 并拒绝敏感/根目录；在 `resolvePath` 与 `resolveRepoDir` 强制走 `core.RootedPath` 拦截 `..` 与绝对路径；`RepoService.Languages` 限制单文件大小与总文件数；`populateGitChanges` 改为单次 `git diff` 流解析。
- **验收判据**: 安全单测验证 `id="../.."` 必返回 `400/403`，`CallerRemote` 调用 `repo.mount` 返回 `403`。

### VV-043 · 边界安全组合缺陷：回环缺 `Host` 校验、`machine/ws` 查询串泄密、微信重定向与配对漏洞
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  1. `internal/server/gateway/http.go:375-395`（`isLoopbackOriginAllowed`）未校验 `r.Host`（全 `internal/server/` 均无 `Host` 校验），DNS Rebinding 页面（`http://evil.com:7433` → `127.0.0.1`）发同源 `GET` 可通过检查访问无认证 `/api/v1/health`（`495`）与签名媒体端点（`476`）。
  2. `GET /api/v1/machine/ws`（`http.go:254-261`）绕过统一鉴权，直达 `internal/server/runtimebridge/bridge.go:489-526`（`MachineWSHandler`），其允许在 `?token=` URL 查询串传长期 `vv_dev_` 凭证（直接违背 `http.go:461-462` 禁令），且第 `524` 行设置 `InsecureSkipVerify: true` 关闭 WebSocket `Origin` 校验。
  3. `internal/server/domains/connector_weixin.go:221-233, 342-347, 470-507` 使用默认 `&http.Client{}` 自动跟随重定向并携带 `Authorization: Bearer`，且登录流程盲信响应 JSON 中的 `RedirectHost`（允许明文 `http://`）与 `BaseURL` 作为后续鉴权基址，无域名白名单。
  4. `internal/server/gateway/remote.go:390-427, 533-552, 832-863` 中，配对码比对用非常量时间 `==`（`850`），`ExchangePairCode` 在 `AuthorizeAPI` 之前就先销毁配对码（`538-551`），`failedAttempts`（`843`）为全局单计数器（任意 IP 输错 10 次即可全局锁死合法配对），且 `Enable` 在绑端口与落盘期间释放 `m.mu` 存在并发竞态。
- **现状影响（人 / Agent 视角）**: 面临 DNS Rebinding、长期机器凭证泄入日志、微信机器人凭证被 MITM 劫持/降级明文、以及远程配对被单点 DoS 锁死四重风险。
- **改进方向（概念方案）**: `isLoopbackOriginAllowed` 强制校验 `r.Host` 为环回主机；`machine/ws` 移除 `?token=` 并开启严格 Origin 检查；微信客户端禁用自动重定向并强制 `https://` + `*.qq.com`/`*.weixin.qq.com` 白名单；配对码改 `core.ConstantTimeEqual`、先鉴权再消耗、按 IP 限流并串行化 `Enable`/`Disable`。
- **验收判据**: 分别补充 4 组安全回归单测覆盖非环回 `Host` 拒接、`?token=` 拒接、非白名单微信基址拒接、以及单 IP 爆破不影响他方配对。

### VV-044 · 多域状态散落侧车 JSON 文件与内存影子 Map，违背「单一 SQL 存储」红线
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: `AGENTS.md` 红线明确规定「持久化只经 `internal/storesql`，不维护内存影子库」。但实际代码中 `GameService`（`domains/game.go:41` → `records/game.json`）、`RepoService`（`domains/repo.go:41` → `records/repos.json`）、`SQLRemoteStore`（`domains/remote_store.go:30` → `records/remote.json`）以及 `AgentService`（`domains/agent.go:162-165, 251-265` → `runtime-settings.json`、`mcp-hosts.json`、`agents/*.json`）均在 `server.db` 之外另建 JSON 侧车文件并维护内存影子表，且 `domains/agent.go` 在 1,996 行巨型文件中以一把粗粒度 `a.mu` 跨磁盘 I/O 锁住所有无关操作。
- **现状影响（人 / Agent 视角）**: 崩溃时与 `server.db` 产生非事务脑裂；在 PostgreSQL 团队版多节点部署下，本机 JSON 文件无法跨节点同步；粗锁 `a.mu` 串行化无关 RPC 拖慢吞吐。
- **改进方向（概念方案）**: 将 `game`、`repos`、`remote_config`、`runtime_settings`、`mcp_hosts`、`agents` 统一迁入 `internal/storesql` 表（或统一 KV/实体表）实现单源事务持久化，同时按子域拆分 `domains/agent.go` 细化锁粒度。
- **验收判据**: 清理上述 6 类侧车 JSON 写入，在 SQLite 与 `-tags team` PG 下均通过重启一致性测试。

---

## 四、UI 美观度、设计系统、暗黑模式与多语言资产（`VV-045` – `VV-063`）

### VV-045 · `design/tokens.json` 与 `kit/ui/components/tokens.go` 双源分裂且存在直接冲突
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: 9 处 Go/Swift 注释（`kit/ui/components/tokens.go:16,77,143,180,189,299,371`、`island_visuals.go:20`、`IslandVisuals.swift:8`）宣称与 `design/tokens.json` 保持同步，但仓库内**零代码生成、零漂移测试**读取 `design/tokens.json`。已出现多处显式矛盾：
  - `semantic.light.link`：`tokens.json:167` 为 `"#1c1917"`，而 `tokens.go:334` 为蓝色 `0x2c6aa3`；`dark.link`：`tokens.json:253` 为 `"#ecebe8"`，而 `tokens.go:406` 为 `0x6aa6dc`。
  - `semantic.light.float`/`raise`：`tokens.json:174-175` 为暖石影 `"#1c191724"`/`"#1c191714"`，`tokens.go:345-346` 却改为纯黑 `0x000000` 透明影。
  - `geometry.fontFamily.sans`：`tokens.json:331` 写 `"PingFang SC"`，而 `tokens.go:210` 改用 `"system-ui, -apple-system, ..."`，且 `cmd/ward/guard.go:644-652` 直接明令禁止在 `system-ui` 后使用 `PingFang SC`。
  - `Palette` 多出 15 个 `tokens.json` 中不存在的 Go 独有字段（`AddedBg`/`Card`/`InfoInk`/`Track`/`Well` 等），而 `tokens.json` 的 `shell.*` 令牌未同步到 Go；`tokens.go:2` 注释仍写 `mygo v1.0.0-beta.4`（实际 `beta.6`）。
- **现状影响（人 / Agent 视角）**: 改设计稿 Token 不会生效到桌面端与灵动岛；AI Agent 按 `design/tokens.json` 写 UI 会直接撞上 `ui-typography-ssot` 禁令或产生色差。
- **改进方向（概念方案）**: 用 Go 生成器从 `design/tokens.json` 统一生成 `tokens_gen.go` 与 Swift Token（或在 `kit/ui/components` 增加解析 `tokens.json` 的一致性单测），先统一 `link`/`float`/`raise`/`fontFamily.sans` 与 15 个语义色。
- **验收判据**: `go test ./kit/ui/components/...` 中新增 `TestTokensJSONParity` 断言 `design/tokens.json` 与 `LightPalette`/`DarkPalette`/`DefaultRadii`/`DefaultTypography`/`DefaultMotion` 100% 一致。

### VV-046 · 95.9% 绕过字号 Token（377+ 半像素野字号）与 98.9% 绕过字重 Token
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: 扫描全部非测试 `kit/ui/` 与 `internal/desktop/` 文件：`style.FontSize(...)` 仅 **37 次**使用 `DefaultTypography.Size*`，却有 **858 次**硬编码数字（**95.9% 绕行**），其中 `notes.go` 134 处、`board.go` 80 处、`projects.go` 71 处、`chat_feed.go` 70 处、`chat_composer.go` 63 处、`settings.go` 63 处、`runtimes.go` 52 处。更有 **377+ 处**不在 `design/tokens.json:335-344` 8 阶刻度（`11, 12, 13, 14, 16, 20, 24, 30`）内，大量出现半像素值：`11.5`（151×）、`12.5`（86×）、`10.5`（83×）、`10`（30×）、`13.5`（21×）。`style.FontWeight(...)` 仅 **5 次**走 Token，**436 次**硬编码（**98.9% 绕行**）。
- **现状影响（人 / Agent 视角）**: 标题、正文、次级元数据、角标之间层级模糊，界面显得「散、碎、缺乏高级感」，且半像素字号在 1×/2× 屏上字形渲染发虚。
- **改进方向（概念方案）**: 提供 `components.TextStyle(scale, weight, color)` 组合助手，将 377+ 处野字号吸附回 8 阶标准刻度，并在 `ward guard` 增加字号/字重字面量禁令。
- **验收判据**: `internal/desktop/views/` 内原始 `style.FontSize(<literal>)` 与 `style.FontWeight(<literal>)` 降为 0。

### VV-047 · 74.7% 绕过圆角 Token（102+ 非阶梯圆角、`99` vs `999` 混用），破坏同心圆角
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: 非测试 `kit/ui/` 与 `internal/desktop/` 中 `style.Radius(...)` 使用 `DefaultRadii.*` 仅 **108 次**，硬编码数字 **319 次**（**74.7% 绕行**，典型见 `notes.go:212`、`notes_whiteboard.go:580,604`、`settings.go:846,856,1480`、`board.go:3330`、`video.go:679`、`projects.go:4353`）。其中 **102+ 处**使用不在 `tokens.json:318-324`（`3, 4, 6, 8, 12`）内的任意值：`5`（39×）、`10`（35×）、`7`（14×）、`2`（8×）、`9`（4×）、`14`（2×），胶囊圆角同时混用 `999`（15×）与 `99`（5×）。
- **现状影响（人 / Agent 视角）**: 破坏 Papertrails 嵌套同心圆角几何关系（`docs/design/01-philosophy-and-tokens.md:10`），相邻卡片、输入框与胶囊显得拼凑不协调。
- **改进方向（概念方案）**: 在 `DefaultRadii` 补充 `Full = 999`，将 319 处字面量收拢至 `DefaultRadii.{XS,SM,MD,LG,XL,Full}` 并用 `ward guard` 锁定。
- **验收判据**: 全库 `style.Radius(<literal>)` 归零，所有嵌套容器满足 `r_outer = r_inner + padding`。

### VV-048 · 6 个模块散落 48+ 处硬编码 RGB/RGBA 调色板，脱离语义色体系
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  - `internal/desktop/views/media.go:272-289`：8 处硬编码 `style.RGB`（`0x25351E`, `0xECF3E4` 等，未复用 `p.OkSoft` `#e8f0de`）。
  - `internal/desktop/views/farm.go:197-213`：`resolveFarmHudPalette` 中 13 处硬编码 `RGB/RGBA`。
  - `kit/ui/components/avatar.go:478-484`：`channelTilePalette` 20 处硬编码 `hexRGB`。
  - `kit/ui/components/engine_logo.go:104,113,125,155`：4 处硬编码品牌色；`notes.go:572-574`：3 处仅适配浅色的协同光标 RGB（`0x4D7A2A` 在暗色画布上对比度骤降）；`video.go:680,687`：硬编码时长徽章背景与前景色。
- **现状影响（人 / Agent 视角）**: 每次微调主题色温，这 6 块区域都会脱节成为视觉「孤岛」，协同光标等在暗黑模式下可读性显著退化。
- **改进方向（概念方案）**: 将分类柔色（`VioletSoft`/`VioletInk`）、浮层遮罩色（`OverlayBg`/`OverlayInk`）与双模式 `PeerPalette` 正式收编进 `design/tokens.json` 与 `components.Palette`。
- **验收判据**: `internal/desktop/views/` 内零裸 `style.RGB`/`style.RGBA`（除显式标注的品牌/画布预览常量外）。

### VV-049 · `nfPalette` 缺少 `Elevated` 层级，暗黑模式下卡片、选中分段与白板浮条塌陷进画布
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/desktop/views/notes.go:42-100` 定义的私有 `nfPalette` 缺少 `elevated` 字段，并将 `canvasBg` 映射为 `p.Page`（暗色 `#191816`）。导致 `settingsCard`（`settings.go:760-772`，14 处调用，注释甚至写着 `bg-elevated`）、`nfSegmentedControl` 选中胶囊（`notes.go:142`，13 处调用）、`renderNotesSuggestionCard`（`notes.go:3442`）、`nfWhitePill`（`notes_whiteboard.go:581`，4 处）与 `wb-minimap`（`notes_whiteboard.go:693`）在暗黑模式下全部以 `#191816` 叠在 `#191816` 背景上。
- **现状影响（人 / Agent 视角）**: 暗黑模式下设置分组、选中分段按钮、建议卡片与白板浮条完全失去层级阶梯，视觉一片死黑发闷，违背 `rail → side → page → elevated` 四层表面体系。
- **改进方向（概念方案）**: 彻底删除 `nfPalette`，统一直传 `components.Palette`，所有浮起卡片、选中分段和白板 HUD 一律使用 `p.Elevated`（暗色 `#22201d`）。
- **验收判据**: 暗黑模式 VDP 截图确认 Settings 卡片、Notes 分段选中态与白板浮条均呈现清晰 `#22201d` vs `#191816` 阶梯。

### VV-050 · 12 处硬编码浅色画布填充与 4 处浅色阴影在暗黑模式下刺眼或消失
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/notes.go:7138-7160`（`media-annotated-canvas`）在 `Draw` 回调中无视 `p.Dark` 硬编码 12 处浅色填充（`0xF6F5F0`, `0xEDEBE4`, `0xD8D4CA`, `0x2F2C28`, `0xFAFAF8`, `0xC8C4BC`, `0xEBE2D2`）。此外 4 处浮层面板硬编码浅色暖黑阴影而非 `p.Float`：`notes.go:3445`（`0x1C,0x19,0x17, 0.08`）、`notes_whiteboard.go:584, 696`（`0.10`）、`board.go:3285`（`0.14`）。
- **现状影响（人 / Agent 视角）**: 暗黑模式下打开标注媒体预览会猛然弹出一大块刺眼白纸，同时看板速览弹窗、建议卡和白板小地图的投影在暗底上彻底消失。
- **改进方向（概念方案）**: 将 12 处画布填充改为 `p.Page`/`p.Side`/`p.Elevated`/`p.LineStrong`/`p.Ink`，4 处阴影统一改用 `p.Float` 或 `components.FloatingCard`。
- **验收判据**: 暗黑模式打开标注媒体与看板速览弹窗，无刺眼白底块且浮层具备清晰投影边界。

### VV-051 · 4 处可量化 WCAG 2.1 AA 对比度不达标（2.03:1 – 3.88:1）
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: 按 WCAG 2.1 相对亮度公式精确计算：
  1. **Settings 微信二维码加载态（暗黑模式）**：`settings.go:1481` 强制 `style.RGB(255,255,255)` 白底，`1495-1498` 用暗色 `c.muted`（`#b0aba4`）绘字 → **2.28:1**（远低于 AA 4.5:1）。
  2. **Video 关键帧菱形（浅色模式）**：`video.go:1522` 用 `p.Wheat`（`#e5a93c`）在浅色 `p.Page`（`#fcfcfb`）上绘制 `"◆"` → **2.03:1**（低于图形 3.0:1）。
  3. **Board 拖拽卡片文字（浅色模式）**：`board.go:1448` 用 `p.Leaf`（`#74a046`）在 `p.Page` 上绘列名 → **2.98:1**（`p.OkInk` `#3b6125` 为 6.14:1）；`1458` 用 `p.Ink.Alpha(0.55)` 绘标题 → **3.88:1**（低于 4.5:1）。
  4. **ToggleSwitch 滑块圆点**：`kit/ui/components/papertrails.go:474-485` 将 `p.PaperCream`（`#fffaf0`）绘在 `LightPalette.Idle`（`#aca59e`）上为 **2.34:1**，在 `DarkPalette.Accent`（`#7fae4f`）上为 **2.50:1**（均低于 UI 组件 3.0:1）。
- **现状影响（人 / Agent 视角）**: 暗色模式扫码加载文字几乎看不清，浅色模式关键帧、拖拽态与开关滑块发灰发虚，降低整体精致度与可读性。
- **改进方向（概念方案）**: 强制白底二维码容器内显式用深色字（`LightPalette.Muted`/`p.BarkDark`）；关键帧/拖拽态改用 `p.WarnInk`/`p.OkInk`/`p.Muted`；暗色激活态开关滑块改 `p.OnAccent`（`#191816`）并加深浅色关闭轨道。
- **验收判据**: 新增 `TestPaletteWCAGContrast` 校验上述 4 组前景/背景组合文本 ≥4.5:1、UI 图形 ≥3.0:1。

### VV-052 · 语义色越界：代表「进行中」的蓝色渗入静态 `AgentPill` 与超链接
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `docs/design/01-philosophy-and-tokens.md:9, 68-70` 明确约定：`water`（蓝）专用于「进行中」，超链接须用正文色 + 下划线而非蓝色，实体/成员代号须用中性胶囊。但 `kit/ui/components/avatar.go:448-454`（`AgentPill`）用 `p.InfoSoft` + `p.InfoInk`（蓝色）渲染 `W-01` 等静态代号，且 `tokens.go:334, 406` 将 `Link` 改为蓝色 `#2c6aa3`/`#6aa6dc`。
- **现状影响（人 / Agent 视角）**: 稀释了 Papertrails「一主色 + 四严语义」的暖纸美学辨识度，让空闲成员看起来像「执行中」，与暖石中性色冲突。
- **改进方向（概念方案）**: `AgentPill` 代号改用 `p.TagNeutralBg` + `p.Muted` + `1px p.TagNeutralBorder`；`Link` 回归 `#1c1917`/`#ecebe8` 搭配下划线样式。
- **验收判据**: 截图与单测确认 `AgentPill` 与 `Link` 不再使用蓝色系。

### VV-053 · 全局 0 处等宽数字（`style.FontFeatures("tnum")`），KPI/计数/角标跳动失齐
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: `mygo/style` 原生支持 `style.FontFeatures("tnum")`，且 `docs/design/01-philosophy-and-tokens.md:72` 与 `CountPill` 注释（`kit/ui/components/primitives.go:395`）均明确要求 `tabular-nums`。但全库 `kit/ui/` 与 `internal/desktop/` 中 `style.FontFeatures` 调用次数为 **0**，影响 `CountPill`（`primitives.go:411`）、`ProgressRing`（`papertrails.go:272`）、`renderDashboardKpiCard`（`dashboard.go:395`）、`segmentedTabs`（`registry.go:583`）与左栏未读徽章（`shell.go:1099`）。
- **现状影响（人 / Agent 视角）**: 实时计数器、进度分母（`1/3`）、看板列统计和时间戳在数字变动时横向抖动，表格列数字无法垂直对齐。
- **改进方向（概念方案）**: 为上述计数/KPI/进度/时间戳原语统一注入 `style.FontFeatures("tnum")`。
- **验收判据**: `grep -rn 'FontFeatures("tnum")' kit/ui internal/desktop` 覆盖全部数字原语。

### VV-054 · 96.8% 文本节点省略 `style.LineHeight`，CJK 多行排版松紧失调且跨平台漂移
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: `kit/ui/components/tokens.go:160-163, 213-221` 在 `DefaultTypography` 中为每个字号配对了精密行高（`1.2727`–`1.5714`），但全库 **895 处** `style.FontSize` 中仅有 **29 处**显式调用了 `style.LineHeight`（**96.8% 遗漏**），连核心原语 `EmptyCard`、`NoticeStrip`、`ToastStack`、`ModalDialog`、`settingsSectionTitle` 也未设置。
- **现状影响（人 / Agent 视角）**: 多行中文描述、空状态引导与错误提示依赖操作系统默认字距，在 macOS/Windows 上出现挤压或过松的视觉断裂。
- **改进方向（概念方案）**: 通过 `components.TextScaleAttrs(scale)` 同时输出 `FontSize` 与 `LineHeight`，在 `kit/ui` 原语和视图多行文本中强制成对使用。
- **验收判据**: `kit/ui/components` 与 `kit/ui/widgets` 内所有多行文本原语 100% 显式携带 `LineHeight`。

### VV-055 · 9/14 页面手写标题栏缺安全区，相邻路由 `MaxWidth`/边距/标题字号全面跳变
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: 14 个视图中仅 5 个（`board.go:960`, `channels.go:1346`, `inbox.go:203`, `video.go:378,760`, `sessions.go:79`）使用 `components.Toolbar`；其余 9 个（`dashboard.go:112`, `projects.go:2115`, `notes.go:2962`, `media.go:356`, `runtimes.go:179`, `agents.go:301`, `settings.go:498`, `devtools.go:85` 等）各自手写 `DragWindow()` 标题栏，均未叠加 `TitleBar().Get().Right` 右侧安全区（`papertrails.go:362-368`），且混用 7 种水平边距（`8/10/12/14/16/24/32`）。内容区出现 8 种任意 `MaxWidth`（`668/720/760/780/820/920/980/1024`）、6 种滚动内边距、7 种主标题字号（`22/20/17/14.5/14/13.5`）。
- **现状影响（人 / Agent 视角）**: 在左栏连续点击不同页面时，顶部标题栏高度、左边距与内容对齐线来回跳动，毫无统一产品壳体秩序；Windows 下顶部右侧按钮还会撞上窗口控制钮。
- **改进方向（概念方案）**: 全量收拢至 `components.Toolbar` + 共享 `components.PageBody(prose|manage, p, fn)`，严格执行双宽度与统一标题刻度。
- **验收判据**: 14 个路由全部复用 `components.Toolbar`，切换左栏任意相邻路由时标题栏基线像素位移 = 0。

### VV-056 · 核心基础件严重多份重复（3 套分段、`nf*` 平行套件、`ModalDialog` 0 调用、无 Spinner/Skeleton）
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  - **3 套互不兼容的分段控件**：`components.SegmentedControl`（`papertrails.go:22-120`）、`segmentedTabs`（`registry.go:512-594`，15 处）、`nfSegmentedControl`（`notes.go:109-170`，13 处），三者在高度（30 vs 28）、字号（13 vs 12）、图标尺寸与暗色激活背景上各行其是。
  - **49+ 处平行私有组件**：`nfOliveButton`（`notes.go:172`）、`nfCleanSearchInput`（`notes.go:206`，无清空钮与焦点框）、`nfWhitePill`/`wbDockIconBtn`（`notes_whiteboard.go:573,589`）、`settingsCard`/`settingsTogglePill`（`settings.go:760,829`，非按钮 `myui.Row` 硬编码颜色与 `Radius(99)`）、`softChip`/`countPill`（`registry.go:681-726`）。
  - **被架空的共享组件**：`widgets.ModalDialog`（`overlay.go:141`）**0 生产调用**（`board.go:2324,3271,3320` 手写 3 个弹窗用裸 `ZIndex(900)`）；`components.Card` 全 14 视图仅 3 次调用；`projects.go:5251` 与 `chat_feed.go:354` 手写空状态而非 `EmptyCard`；全 `kit/ui` **0 个共享 `Spinner` 或 `Skeleton` 加载组件**。
- **现状影响（人 / Agent 视角）**: 相同功能的控件在不同页面长得不一样、交互不一样；异步加载只能摆一行僵硬纯文本；新需求与 AI Agent 不知道该复用哪一套组件，继续制造第 4 套重复品。
- **改进方向（概念方案）**: 将 `segmentedTabs`/`nfSegmentedControl` 合并回 `components.SegmentedControl`，删除全部 `nf*`/`settingsTogglePill`/`countPill` 私有拷贝，弹窗统一走 `widgets.ModalDialog`，并新增 `components.Spinner` 与 `components.Skeleton`。
- **验收判据**: `notes.go`/`settings.go`/`registry.go` 中上述私有原语清零，`widgets.ModalDialog` 与 `components.SegmentedControl` 成为唯一实现。

### VV-057 · 桌面端 169 个 `ButtonBase` 中 0% 有焦点环/按压态、23.1% 缺 Hover 反馈
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: `mygo/style` 已支持 `style.Focused`、`style.FocusVisible` 与 `style.Pressed`。但扫描 `internal/desktop/` 内全部 **169 处 `myui.ButtonBase`**：**0 处（0.0%）** 定义了 `Focused`/`FocusVisible`，**0 处（0.0%）** 定义了 `Pressed`，**39 处（23.1%）** 甚至缺少 `style.Hover`。`kit/ui/components/` 内 14 处 `ButtonBase` 中也仅有 4 处有 `Focused`、**0 处**有 `Pressed`；全仓库 `style.FocusVisible` 与 `style.Pressed` 调用次数均为 **0**。
- **现状影响（人 / Agent 视角）**: 点击按钮毫无物理按压反馈，手感像静态网页切图而非原生桌面应用；键盘 Tab 导航完全看不见焦点落在何处。
- **改进方向（概念方案）**: 为 `kit/ui/components` 全部交互原语统一补齐 `Hover` + `FocusVisible(BorderColor(p.Focus))` + `Pressed(Opacity(0.86) / 微妙下沉)`，并将视图内散落的裸 `ButtonBase` 替换为共享原语。
- **验收判据**: `kit/ui/components/` 内 100% 交互原语具备 Hover/FocusVisible/Pressed 三态定义。

### VV-058 · 选中态与焦点态动态增删边框或切换字重导致 2px 布局抖动
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: 直接违背 `docs/design/08-agent-ui-guide.md:16`「选中零位移」原则：`SegmentedControl`（`papertrails.go:93-96`）与 `renderRailNavSlot`（`shell.go:1069-1072`）在选中时切换 `FontWeightRegular(400) ↔ FontWeightMedium(500)` 改变字宽；`segmentedTabs`（`registry.go:548-561`）与 `nfSegmentedControl`（`notes.go:140-150`）仅在 `active == true` 时添加 `BorderWidth(1)`；`ActionButtonWithIcon`（`primitives.go:223-227`）对 `ButtonGhost` 基础态无边框、聚焦态突加 `BorderWidth(1)`，产生 2px 跳动。
- **现状影响（人 / Agent 视角）**: 切换标签、导航或键盘聚焦幽灵按钮时，邻近文字与按钮出现肉眼可见的微抖，显著拉低界面精致感。
- **改进方向（概念方案）**: 幽灵按钮与未选中分段恒定保留 `BorderWidth(1)` + `BorderColor(style.Transparent)`；横向标签与左栏文字固定字重，仅靠前景色与背景色区分选中态。
- **验收判据**: VDP 布局测量断言切换 SegmentedControl / 导航激活态前后相邻节点 `x`/`width` 差值为 0。

### VV-059 · 整套 `DefaultMotion` 动效 Token 0 调用方，所有状态切换生硬瞬跳
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `kit/ui/components/tokens.go:65-141` 完整镜像了 `design/tokens.json:346-358` 的 `DefaultMotion`（`Fast: 120ms`, `Normal: 180ms`, `Slow: 280ms`, `Out/In/InOut/Spring` 曲线），但在 `tokens.go` 之外调用次数为 **0**。`ToggleSwitch` 滑块（`papertrails.go:502`: `Left(2) ↔ Left(14)`）、`SegmentedControl`、`CommandPalette`、`ModalDialog` 与 `ToastStack`（`overlay.go:86-457`）全部无过渡生硬瞬切。
- **现状影响（人 / Agent 视角）**: 原生桌面交互缺乏顺滑的微动效呼吸感，与设计规范宣称的 120/180/280ms Papertrails 动效编排脱节。
- **改进方向（概念方案）**: 在遵循 `MotionDisabled()` 前提下，将 `DefaultMotion` 接入 `ToggleSwitch` 滑块位移动画、`ToastStack` 进出场、`ModalDialog`/`CommandPalette` 遮罩淡入与悬停色过渡。
- **验收判据**: `ToggleSwitch`、`ToastStack` 与 `ModalDialog` 均消费 `DefaultMotion` 并在减少动态模式下自动降级为 0ms。

### VV-060 · 图标视觉割裂（77 实心 vs 37 描边）、0.56px 发丝线、18 种杂乱尺寸及 Unicode 凑数
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `kit/ui/components/icons_data.go` 114 枚图标中 **77 枚纯实心**、**37 枚纯描边**（`stroke=1.5`）。`DrawIcon`（`icons.go:191-204`）在 `Scaling(size/24, size/24)` 内直接 `StrokePath`，导致 9–12px 小图标的屏幕线宽缩至 **0.56px–0.75px**（亚像素发丝线），与同排实心图标视觉重量悬殊。视图层传入 **18 种任意尺寸**（含 6 种小数尺寸：`13.5` 14×、`11.5` 13×、`12.5` 6×、`14.5`/`10.5`/`9.5`），违背 7 阶 `IconSize` 规范（`10/12/14/16/20/24/48`）。另有 3 处用裸 Unicode 代替矢量图标：`"← "`（`projects.go:4365`）、`" ▾"`（`notes.go:6330`）、`"◆"`（`video.go:1522`）。
- **现状影响（人 / Agent 视角）**: 工具栏同一排图标粗细不一、模糊发虚，视觉质感显廉价。
- **改进方向（概念方案）**: `DrawIcon` 对小尺寸描边做光学补偿（如屏幕最小线宽 ≥1.25px），引入类型安全的 `IconSize` 枚举消除小数尺寸，并替换 3 处 Unicode 符号。
- **验收判据**: 全库 `Icon(...)` 仅使用 7 阶标准尺寸，零小数尺寸与零 Unicode 箭头/三角替代。

### VV-061 · 3.17 MB 死头像 PNG 膨胀 + Retina 反被拉糊；2.33 MB `postcard.png` 与 14 张未接厂商图
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  - `assets/avatars.go:11` 同时嵌入 29 张 256×256 PNG（**3,067.9 KB**）与 58 张 `rail/*-{1x,2x}.png`（**433.5 KB**）。但 `internal/desktop/shell/avatars.go:51, 58`（`ResolveEmbeddedAvatarPNG`）总是优先读 `rail/*-2x.png`（76×76），导致全部 29 张 256px 原图（3.07 MB）与 29 张 `-1x.png`（102 KB）共 **3.17 MB 永远不会被读取**；反而 OpeningView（`shell.go:777`, `52 DIP = 104px`）与左栏主头像（`998`, `40 DIP = 80px`）被迫把 76px 小图放大变糊。
  - `assets/site/postcard.png`（1600×900）高达 **2.33 MB**（比同目录 3200px `hero-day-3200.webp` 953 KB 还大 2.5 倍）。
  - `assets/providers/` 下已有 **14 张 128×128 厂商图标 PNG（278.7 KB）**（`anthropic.png`/`openai.png`/`deepseek.png`/`gemini.png` 等）却既未嵌入也未在 `settings.go` 模型商列表展示。
- **现状影响（人 / Agent 视角）**: 二进制平白膨胀 >3 MB 的同时 Retina 大头像发糊；设置页模型商列表光秃秃只有纯文字，白费现成美术资源。
- **改进方向（概念方案）**: 改为单套经 `pngquant`/`oxipng`/WebP 压缩的 160px/256px 头像（总体积从 3.5 MB 压至 ~300 KB 且 Retina 清晰）；压缩 `postcard.png` 至 <300 KB；嵌入并接线 `assets/providers/*.png` 到 Settings。
- **验收判据**: `assets/avatars` 嵌入体积下降 >85%，Settings 模型商行展示对应品牌图标。

### VV-062 · 22 个文件内 601 处硬编码中文 + 27 处 `if zh` 分支，叠加全英文 `Cmd+K` 与 `kit/ui` 占位符
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: 22 个桌面/Shell 文件含 **601 处硬编码中文**（`notes.go` 236、`notes_base.go` 42、`chat_composer.go` 38、`notes_whiteboard.go` 34、`channels.go` 33、`chat_model.go` 31、`chat_feed.go` 30、`settings.go` 29、`shell/avatars.go` 20 等）。其中 `channels.go:216-567` 连续 22 条操作提示与 `settings.go:154-289` 8+ 条配置提示无任何英文翻译；`shell.go:1122-1149` 硬编码 11 个中文路由名，`channels_chatui.go:185-188` 硬编码 4 个中文表情分类；`chat_feed.go`（17 处）与 `chat_composer.go`（10 处）绕过 `locales/` 手写 `if zh`。反向问题同样严重：`shell.go:580-604` 全局 `Cmd+K` 命令面板 15 条全硬编码英文，共享 `kit/ui` 组件（`overlay.go:119,209,418,429`、`list.go:26,67`、`primitives.go:319`）硬编码 `"Type a command..."`/`"No matching commands"`/`"Dismiss"`/`"Clear search"`，且 `devtools.go:141-175` 与 `video.go:2686-2714` 同句中英混血。
- **现状影响（人 / Agent 视角）**: 中文用户按 `Cmd+K` 弹出全英文面板，英文用户操作频道/设置满屏跳中文提示与全角冒号，国际化呈现半成品观感。
- **改进方向（概念方案）**: 将全部用户可见文案迁入 `locales/{en,zh-Hans}.json` 并为 `kit/ui` 注入可本地化标签结构；在 `ward guard` 启用针对 `internal/desktop/views/` 的 CJK 字面量禁令。
- **验收判据**: `en` 与 `zh-Hans` 双语言模式下遍历全部 14 路由及 `Cmd+K` 面板，零错语种文案泄漏。

### VV-063 · `locales/` 元数据不对称、6 处无类型 `Sprintf`、农场隐喻外溢及界面暴露 `island.rs` 与个人路径
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**:
  - `locales/en.json`（1,558 键）比 `locales/zh-Hans.json`（1,548 键）多出 10 个 ICU `@*.placeholders.*.type` 元数据键；6 个时间键（`dashboard1fh`, `dashboardDdAgo`, `dashboardDhAgo`, `dashboardDm`, `dashboardDmAgo`, `dashboardDs`）使用原始 C 风格 `%.1fh`/`%dd ago`，导致 `catalog_gen.go` 生成 0 参函数丧失编译期参数校验。
  - 违背 `AGENTS.md`「种地隐喻只留在农场皮肤与游戏模块」：`locales/zh-Hans.json` 在 Runtimes/Shared 核心文案中使用 `"最多同时干活"`、`"新活派不出去，等有人干完"`、`"干活的目录丢了"`，`agents.go:1718` 默认职责写 `"统筹派活"`。
  - **历史/私密残留直出界面**：`settings.go:973` 灵动岛预览条硬编码已删 Rust 文件名 `"改文件 · island.rs"`；`runtimes.go:1632` 默认回退 Claude 路径硬编码开发机私密路径 `"/Users/lucasay/.bun/bin/claude"`。
- **现状影响（人 / Agent 视角）**: 暴露开发者个人用户名与过时 Rust 文件名，削弱产品专业度；无类型 `Sprintf` 键易产生 `%!(EXTRA ...)` 运行时乱码。
- **改进方向（概念方案）**: 将 6 个时间键迁移为类型化 ICU `{n}` 占位符并对齐两份 JSON 键；清除核心产品文案中的 `"干活"`/`"派活"`；替换 `island.rs` 为本地化预览示例，替换 `/Users/lucasay/.bun/bin/claude` 为中性 `"claude"`。
- **验收判据**: 全库零 `/Users/` 硬编码路径与零 `island.rs` 引用；`locales/{en,zh-Hans}.json` 键数 100% 对等且无原始 `%` 占位符。

---

## 五、交互友好性、无障碍、Swift 灵动岛与 CLI/VDP 人机体验（`VV-064` – `VV-081`）

### VV-064 · `LayerStack.HandleOutsideClick` 从未接线，`CommandPalette` 缺自动聚焦、遮罩点不动且超 12 项越界盲选
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `kit/ui/components/layer_stack.go:213-235` 的 `HandleOutsideClick` 在生产代码中调用次数为 **0**（仅 `components_test.go` 调用）。`kit/ui/widgets/overlay.go:177-195`（`ModalDialog`）与 `381-415`（`CommandPalette`）渲染的全屏遮罩 `myui.Box()` 均未绑定 `OnClick`/`OnPointerDown`，导致 `CloseOnOutside: true` 彻底无效。此外 `CommandPalette` 的搜索框（`418`）未调 `.AutoFocus()`，`OnKey` 挂在不可聚焦的外层 `Box`（`381-388`），列表仅渲染前 `min(len(filtered), 12)` 项且不可滚动（`436-437`），而上下键却在全部 `len(filtered)`（`Shell.Commands()` 共 14–15 项，`shell.go:580-604`）中循环，且缺少工单/频道/笔记/仓库动态跳转项。
- **现状影响（人 / Agent 视角）**: 按 `Cmd+K` 后不能直接打字、点空白遮罩关不掉、按下方向键超过第 12 项高亮凭空消失，且命令面板仅含 14 条静态英文导航。
- **改进方向（概念方案）**: 遮罩层直接绑定 `OnPointerDown -> stack.HandleOutsideClick`；`CommandPalette` 打开时 `AutoFocus()` 搜索框并在 `OnTextKey` 处理上下/回车/Esc；结果列表改用可滚动容器带自动滚入视口；从 `Bridge` 切片动态注入工单/频道/笔记/会话搜索项。
- **验收判据**: 按 `Cmd+K` → 直接键入字符可过滤 → 下键遍历至第 15 项可见 → 点击遮罩关闭。

### VV-065 · 界面标示的 `⌘J` 频道快切与 Settings `?` 快捷键行均为死入口，QuickSwitcher 无键盘导航
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/channels.go:849` 提示 `⌘J`，`channels_chatui.go:698` 弹窗标题写 `QuickSwitcher (⌘J)`，但 `shell.go:652-655` 将 `Cmd+J` 死绑为 `s.Navigate(RouteChannels)` 从未调用 `OpenQuickSwitcher`。即使鼠标点开（`channels.go:864`），`RenderQuickSwitcher`（`channels_chatui.go:678-755`）未入 `LayerStack`、未 `.AutoFocus()` 输入框（`704`）、零 `Up/Down/Enter/Esc` 键盘导航，且硬编码 `Left(340), Width(440)`（窗口 <780px 直接裁切）。同理 `settings.go:735-757` 的 `?` 快捷键展示行是不可点击的静态 `myui.Row()`，而 `?` 实际仅在 `/board` 生效（`board.go:947`）。
- **现状影响（人 / Agent 视角）**: 用户照着界面上明写着 `⌘J` 和 `?` 的提示按键完全没反应，破坏工具软件的肌肉记忆与可信度。
- **改进方向（概念方案）**: 将 `Cmd+J` 接线到打开 `QuickSwitcher`（并自动居中、注册 `LayerStack`、`AutoFocus` + 上下回车 Esc 选择）；将 Settings `?` 行改为可点击按钮并把 `?` 快捷键提升为全局快捷键面板（`!FocusTakesText()` 时触发）。
- **验收判据**: 任意路由按 `Cmd+J` 弹出可全键盘选频道的 QuickSwitcher；非输入态按 `?` 打开全局快捷键说明。

### VV-066 · 所有视图 0 处接入 `LayerStack`，Composer 浮层与视图弹窗失焦后无视 `Esc` 与外部点击
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: 整个 `internal/desktop/views/` 目录下 `s.Env.Layers.Push` 调用次数为 **0**。`chat_composer.go:2240-2252` 仅在 `TextArea` 的 `OnTextKey` 中响应 `KeyEscape` 关闭 `ModelMenuOpen`/`ModeMenuOpen`/`TelemetryOpen`/`TaskHudOpen`——但用户点击触发按钮打开浮层时焦点已离开 `TextArea`，导致按 `Esc` 毫无反应且点击空白处无法收起。`board.go:3320-3360`（`renderBoardShortcutsModal`）与 `RenderQuickSwitcher` 同样使用裸 `Position(Absolute)` 绕过 `LayerStack`。
- **现状影响（人 / Agent 视角）**: 打开模型/权限/遥测浮层后经常「关不掉」，必须精准找回原触发按钮再点一次，体验极其别扭。
- **改进方向（概念方案）**: 在 `kit/ui/widgets` 抽象 `PopoverHost`/`OverlayLayer`，统一将所有浮层/抽屉/弹窗注册至 `s.Env.Layers`，自动获得统一 `Esc` 栈顶关闭、外部点击收起与焦点归还。
- **验收判据**: 任意视图打开模型菜单/权限菜单/快捷键弹窗后，按 `Esc` 或点击外部区域 100% 关闭并恢复焦点。

### VV-067 · 左侧导航栏顺序与 `Cmd+1..7` 绑定错位，且快捷键提示硬编码 macOS `Cmd`/`⌘`
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/shell/shell.go:65-75`（`DefaultNavItems`）视觉自上而下顺序为：0 总览、1 频道、2 看板、3 项目、4 视频、5 笔记、6 农场、7 运行时、8 成员。但 `shell.go:644-651` 绑定顺序却是：`Cmd+1`→看板、`Cmd+2`→项目、`Cmd+3`→频道、`Cmd+4`→收件箱（甚至不在左栏内！）、`Cmd+5`→笔记、`Cmd+6`→视频、`Cmd+7`→农场。同时 `shell.go:582-595` 与 `channels.go:849` 硬编码 `"Cmd+"`/`"⌘J"`，未适配 Linux/Windows 的 `Ctrl+`。
- **现状影响（人 / Agent 视角）**: 看着左栏第 1 个是频道，按 `Cmd+1` 却跳去看板；跨平台用户在非 macOS 上看到错误修饰键提示。
- **改进方向（概念方案）**: 使 `Cmd+1..N` 与 `DefaultNavItems` 视觉顺序严格单调一致（Inbox 独立设快捷键或显式入栏），并提供平台感知的 `platform.FormatShortcut` 统一渲染修饰键。
- **验收判据**: 单测校验 `Cmd+1..N` 目标路由与 `DefaultNavItems` 顺序 1:1 匹配；非 Darwin 平台输出 `Ctrl+`。

### VV-068 · 核心交互原语缺失焦点环与 ARIA/无障碍语义状态（`AccessChecked`/`Selected`/`Expanded` 全为 0）
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `kit/ui/components/primitives.go:29-75, 319-332, 486-525`（`IconButton`/`IconButtonDanger`/`SearchFieldWithHint` 清空钮/`MenuRow`）、`papertrails.go:32-120, 473-511`（`SegmentedControl`/`ToggleSwitch`）与 `shell.go:980-1109`（左栏导航钮）均缺少 `style.Focused(...)`。全 `kit/ui/` 内 `AccessChecked`、`AccessSelected`、`AccessExpanded`、`AccessRole` 设置次数均为 **0**，`ToggleSwitch` 与 `SegmentedControl` 只暴露裸 `ButtonBase` 节点。
- **现状影响（人 / Agent 视角）**: 不仅屏幕阅读器与纯键盘用户无法感知开关状态或当前激活页签，连通过 VDP 读无障碍树的 AI 验收 Agent 也无法准确判断开关是开还是关。
- **改进方向（概念方案）**: 为所有开关、分段标签、展开折叠项、导航项补齐语义角色与状态属性，并同步补齐 `FocusVisible` 样式。
- **验收判据**: VDP `Ui.query` 可直接读出 `ToggleSwitch` 的 `checked`、`SegmentedControl` 与导航栏项的 `selected` 状态。

### VV-069 · Projects 历史回溯永久劫持上下方向键，且全局单草稿跨会话/跨频道串味
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/chat_composer.go:2196-2233` 中，空输入框按 `Up` 会设置 `st.HistoryIdx = 1` 并载入上一条历史提示，但 `st.HistoryIdx` 仅在提交时重置（`chat_swarm.go:827`），用户修改草稿后从不重置。由于 `histActive := st.HistoryIdx > 0`（`2198`）持续为真，用户在多行编辑时一旦按 `Up`/`Down` 移动光标，正在修改的文字会瞬间被另一条历史覆写！此外 `projects.go:114` 的 `st.ChatDraft` 与 `channels.go:1978` 的 `w.ChannelDraft` 均是全局单一信号，切仓库、切会话或切频道后草稿原样带过去。
- **现状影响（人 / Agent 视角）**: 修改历史提示时一按上下键辛苦写的字就丢；切频道或切会话极易把半截敏感/无关提示错发到错误目标。
- **改进方向（概念方案）**: 在 `inp.OnChange` 检测到内容偏离历史项时立即重置 `HistoryIdx = 0`，且仅在光标位于首行（`Up`）或末行（`Down`）时触发历史翻阅；草稿改为按 `sessionID`/`channelID` 映射存储。
- **验收判据**: 召回历史后键入字符再按 `Up` 不覆写草稿；切换会话/频道各自保留独立草稿。

### VV-070 · Channels `@`/`#` 自动补全无键盘选择（回车误发半截消息），多图粘贴丢弃第 2..N 张
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/channels.go:2004-2013` 的 `OnTextKey` 只拦截 `KeyEnter -> sendCurrentChannelDraft()`，完全没有处理 `RenderComposerAutocomplete`（`channels_chatui.go:991-1074`）打开时的 `Up`/`Down`/`Tab`/`Enter`/`Esc`——打 `@alice` 按回车会直接把 `"@ali"` 发出频道！而且第 `997` 行 `ParseTypedChannelTrigger(draft, len(draft))` 写死末尾长度而非光标位置，在句中插 `@` 不会弹出补全。粘贴逻辑 `channels.go:1981-1989` 只取 `first := imgs[0]`，静默丢弃第 2..N 张图（而 `chat_composer.go:2036-2038` 正确遍历了全部图片）。
- **现状影响（人 / Agent 视角）**: 习惯 Slack/Discord/Projects 键盘补全的用户频繁误发未完成消息；一次粘贴多张截图莫名其妙只剩第一张。
- **改进方向（概念方案）**: 复用 Projects 的 `AutocompleteIdx` + `Up/Down/Tab/Enter/Esc` 键盘状态机，传入真实光标位置，并遍历全部粘贴图片 `imgs`。
- **验收判据**: 频道输入 `@` 后按 `Down` + `Enter` 选中候选项且不发送消息；一次粘贴 3 张图全部进入附件列表。

### VV-071 · Notes 块编辑器缺 `Cmd+Z` 文档级撤销、「取消」不回滚已改块、`/` 与 `@` 菜单无键盘操作
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `internal/desktop/views/notes.go:4787-4997`（`ta.OnTextKey`）没有面向块拆分、退格合并、删块、缩进或 Markdown 转换的 `Cmd+Z` / `Cmd+Shift+Z` 文档级撤销栈。每次按键都会在 `updateLocalBlockDraftAndScheduleSave`（`1640-1665`）中直接原地修改 `st.DocBlocks`（`1647`）并安排 450ms 自动保存；点击 **「取消」** 按钮（`notes-block-cancel`, `5042-5052`）仅清空 `st.EditingBlockID` 和 `st.editDirty = false`，**从未把 `st.DocBlocks` 恢复回 `st.lastPersistedBlocks`**（若超过 450ms 甚至已经落盘）。同时 `st.SlashMenuOpen`/`st.MentionMenuOpen`（`4770-4785`）打开时未拦截 `Up/Down/Tab/Enter`，按回车会把字面量 `"/heading"` 拆成新块。
- **现状影响（人 / Agent 视角）**: 误删或误合并段落无法撤销；点击「取消」改动却仍在（且已保存），严重伤害用户信任；`/` 斜杠命令无法纯键盘使用。
- **改进方向（概念方案）**: 引入结构化块文档撤销/重做栈并绑定 `Cmd+Z`/`Cmd+Shift+Z`；明确区分自动保存与显式取消（取消须中止定时器并回滚 `lastPersistedBlocks`）；为 `/` 和 `@` 菜单补齐键盘导航。
- **验收判据**: 拆块/删块后按 `Cmd+Z` 完整还原；编辑后点取消 `DocBlocks` 与持久化内容恢复原状；`/` 后 `Down`+`Enter` 插入目标块类型。

### VV-072 · 可复用组件 `widgets.BlockEditor` 无法点击定位光标、不支持上下移动/选区/剪贴板
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `kit/ui/widgets/editor.go:385-468` 中每个渲染块设置了 `IgnoreInput(true)`（`422`），外层列未挂鼠标按下/拖拽事件，导致完全无法用鼠标点击定位光标、拖选文本或点击切换 `ActiveBlock`（尽管 `IndexForPoint` 已在 `352` 行写好）。`OnKey`（`385-409`）也仅处理了 `Cmd+Z`/`Shift+Z`、`Enter`、`Backspace`、`Left`、`Right`，缺少 `Up`/`Down`、`Shift+方向` 选区、前向 `Delete`、`Home`/`End` 与 `Cmd+A/C/V/X`。
- **现状影响（人 / Agent 视角）**: 任何复用 `widgets.BlockEditor` 的表面都退化为只能顺序打字的玩具，无法承载真实多块编辑。
- **改进方向（概念方案）**: 接线 `IndexForPoint` 鼠标点击/拖拽命中并补齐 `Up/Down`/选区/`Delete`/剪贴板；若产品全面转向 `myui.TextAreaBase` 则直接移除未用死组件。
- **验收判据**: 要么 `BlockEditor` 单测覆盖点击定位、拖选与复制粘贴，要么彻底移除死代码。

### VV-073 · Agents/Notes/Channels 多处高危删除无确认，丢错后清空输入并伪造绿色成功提示（含假 ID）
- **元数据**: 优先级 `P0` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  - `internal/desktop/views/agents.go:740-743, 998`：单击立刻永久删除 Agent 无确认，`deleteAgentByID` 丢弃 RPC 错误（`_, _ = s.Bridge.Call(...)`）且仍从本地 `st.agents` 移除。
  - `agents.go:852-972`：6 项操作（`StopSession`/`CloseWorkspace`/`ApproveTool`/`CreateEval`/`Comment`/`MoveToReview`）全部 `_, _ = s.Bridge.Call(...)` 忽略错误，清空用户输入（`921, 945`）并**无条件展示 `p.OkInk` 绿色成功横幅**（`972`）。更离谱的是 `ApproveTool`（`887-892`）写死占位参数 `TaskId: "latest", ToolCallId: "pending"`。
  - `notes.go:6135` → `deleteNoteFileRPC`（`2531-2555`）：单击直接删笔记文件无确认，忽略 RPC 错误（`2534`）并展示硬编码中文成功提示 `"已删除文件 "`。
  - `channels_chatui.go:1449-1451`（消息悬浮删除钮）与 `channels.go:2673-2675`（删除 Cron）均单击永久删除无确认且忽略错误。
- **现状影响（人 / Agent 视角）**: 手滑一下永久销毁 Agent、文件、消息或定时任务；后端明确报错拒绝时，前端不但吞掉用户刚打的长文案，还反手亮绿灯骗用户「成功了」。
- **改进方向（概念方案）**: 对所有破坏性删除接入二次确认（或可撤销软删）；检查每处 RPC 返回的 `err`，失败时保留输入草稿并弹出危险态 Toast/Banner；`ApproveTool` 解析真实待审批 `TaskId`/`ToolCallId`。
- **验收判据**: 注入 RPC 失败桩时，上述全部操作显示错误提示、不清空表单、不改动本地列表，删除按钮点击首次仅弹确认。

### VV-074 · `ToastStack` 缺响应信号与过期定时器（关闭不重绘），且多视图广泛静默吞错
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: `kit/ui/widgets/overlay.go:24-126` 中 `ToastStack` 仅持普通 `[]ToastItem`，无 `Signal` 也无过期定时器——点击关闭钮（`119-121`）调 `ts.Dismiss(it.ID)` 不会触发界面重绘，已关闭或已过期的 Toast 会卡在屏幕上直到其他事件碰巧刷了 `s.Rev`。全应用仅 3 处调过 `s.Toasts.Push`（`board.go:632`, `channels_chatui.go:538`, `notes.go:7042`），且从未用于报错。与此同时，`settings.go:1242`（`AttachRemote`）、`1377`（`InstallUpdateAndRestart`）、`projects.go:1225`（`SessionCloseWorkspace`）、`5432-5433`（`RepoValidate`/`RepoMount` 失败后仍向本地塞入幻影仓库！）以及 `chat_swarm.go:871,888,905,960,988`（5 处模型/力度/权限切换失败后仍乐观展示新值）均静默丢弃错误。
- **现状影响（人 / Agent 视角）**: 用户点连远程、点更新重启、点挂载仓库或切模型失败时毫无感知，甚至看到与服务端完全脱节的「幽灵成功态」。
- **改进方向（概念方案）**: 为 `ToastStack` 绑定响应式版本号与自动过期调度；在 `Shell` 提供统一 `NotifyError(title, err)`，全量补齐上述静默吞错处的错误反馈与乐观态回滚。
- **验收判据**: 点击 Toast 关闭钮 1 帧内消失、超时自动消退；模拟 `SessionSetConfig`/`RepoMount` 失败时界面弹出错误 Toast 且不写入本地幻影状态。

### VV-075 · 断连横幅无重试按钮；多栏 `NoShrink` 侧栏累计 1,338px 挤压小屏且布局不持久化
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  - `shell.go:679-689` 在 `connStatus == bridge.ConnFailed` 时传入空 `actionLabel` 与 `nil` 回调（`687`），并用硬编码全角 `"："` 拼接错误，用户只能干瞪眼没有重试或跳设置入口。
  - `shell.go:101, 143` 定义了 `SplitRatio = 0.65` 却从未读取，`729` 行把分屏写死为 `Width(420)` 且无拖拽手柄。在 `/projects` 路由下，固定 `NoShrink(true)` 栏累计：`76px`（左栏）+ `256px`（左侧栏 `projects.go:2104`）+ `376px`（右侧栏 `3483`）+ `420px`（分屏）+ `210px`（Swarm 侧栏 `chat_swarm.go:360`）= **1,338px**（`/video` 也达 `640px`）。且 `SidebarOpen`/`SplitPaneOpen`/`SplitRatio` 与各侧栏宽度重启即丢失。
- **现状影响（人 / Agent 视角）**: 1280×800 笔记本或半屏分屏时，核心对话/编辑区被压成一条缝甚至水平裁切；每次重启都要重新关侧栏；断网重连缺少一键入口。
- **改进方向（概念方案）**: 断连横幅补齐「重试连接」与「远程设置」按钮；接线 `SplitRatio` 为可拖拽分隔条；窗口宽度 <1100px 时自动折叠次级侧栏；将壳体与侧栏布局持久化至本机状态库。
- **验收判据**: 1024×768 窗口下 `/projects` 主内容区宽度 ≥480px 无横向裁切；重启后侧栏开关与分屏比例保持不变。

### VV-076 · Swift 灵动岛子进程崩溃留僵尸进程、永不重连，`Close()` 直接 `SIGKILL` 吞 `stderr`
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `internal/desktop/platform/island_helper.go:113-253` 与 `island.go:96-217` 中，当 `VibeValleyIsland` 崩溃或被外部杀掉时，`writeLoop`（`204-206`）与 `readLoop`（`219-227`）静默退出——两者均不调 `cmd.Wait()`（在父进程退出前持续留存 `<defunct>` 僵尸进程），也不通知 `IslandController` 清空 `c.helper`，导致后续 `Start()` 直接早退（`island.go:98-102`），灵动岛整次会话永久死亡且不回退 `IslandBackendMyGoFlyout`。`Close()`（`244-250`）在 `stdin.Close()` 后紧接着调 `cmd.Process.Kill()`，直接破坏 `main.swift:2-3` 设计的优雅 EOF 退出；`StartIslandHelperProcess`（`113`）未接管 `stderr` 也未透传 `--font`。
- **现状影响（人 / Agent 视角）**: 灵动岛偶发崩溃后悄无声息彻底失联，既无日志也无自愈，还遗留僵尸进程。
- **改进方向（概念方案）**: 增加监督 goroutine 执行 `cmd.Wait()` 回收子进程并记录 `stderr`，实现有上限的指数退避重启（连续失败 N 次自动降级至 MyGo Flyout）；`Close()` 给予 300ms EOF 宽限后再发 `SIGKILL`。
- **验收判据**: 手动 `kill -9` 灵动岛进程后 2 秒内自动拉起并同步最新 Glance，无僵尸进程残留。

### VV-077 · Swift 灵动岛死锁内建屏、自动隐藏菜单栏遮挡、隐藏态全系统轮询鼠标且 0 VoiceOver 支持
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  - `apps/island/Sources/VibeValleyIsland/Island.swift:503-521`（`islandScreen()`）无条件挑选首个 `CGDisplayIsBuiltin(id) != 0` 的屏幕，无视用户主屏/活跃菜单栏在外接显示器上。
  - `apps/island/Sources/IslandCore/Geometry.swift:57-60` 在非刘海屏且开启「自动隐藏菜单栏」（`menuBarHeight == 0`）时，将 `stripHeight` 回退为 `24pt` 并置于 `mainMenuWindow + 3` 层级（`Island.swift:57`），直接盖住浏览器顶部居中标签或窗口标题栏。
  - `Island.swift:139-147` 永久挂载全局 `NSEvent.addGlobalMonitorForEvents(matching: [.mouseMoved, .leftMouseDragged, .rightMouseDragged])`，即便 `!panel.isVisible` 隐藏状态下仍随全系统鼠标移动不断派发 `syncPointerHover()` 到主队列。
  - 整个 `apps/island/` 目录 **0 处** `.accessibilityLabel`/`.accessibilityHint`/`.accessibilityValue`；`IslandPanel` 返回 `canBecomeKey = false`（`68`）且主胶囊用 `.onTapGesture`（`608`）而非语义 `Button`。
- **现状影响（人 / Agent 视角）**: 外接主屏用户看不到提醒，自动隐藏菜单栏用户顶部控件被遮挡，隐藏状态仍空耗唤醒，残障/旁白用户完全无法读取或操作灵动岛。
- **改进方向（概念方案）**: 增加屏幕策略设置（内建/活跃屏/主屏）与快捷隐藏/静音；仅在 `panel.isVisible` 时动态挂摘全局鼠标监听；主胶囊改语义 `Button` 并补全 VoiceOver 标签。
- **验收判据**: 隐藏态下移动鼠标 `syncPointerHover` 触发次数为 0；Accessibility Inspector 可完整读出胶囊与行项文案及动作。

### VV-078 · Swift 灵动岛硬编码中英混排文案（`"去处理"`/`"去拍板"` vs `"+N more"`）且溢出页脚不可点击
- **元数据**: 优先级 `P2` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: 虽然 `apps/island/Sources/IslandCore/Messages.swift:131` 明确约定「文案由宿主下发，灵动岛只负责展示」，但 `IslandVisuals.swift:532` 仍硬编码中文 `row.tone == .stuck ? "去处理" : "去拍板"`；反过来 `Island.swift:656` 又硬编码英文 `Text("+\(overflow) more")`，且该溢出页脚是不可点击的普通 `HStack`（超过 6 条提醒无法点进去看全部）。
- **现状影响（人 / Agent 视角）**: 英文模式弹中文 CTA、中文模式弹英文 `"+3 more"`，且用户点溢出提示没有任何响应。
- **改进方向（概念方案）**: 将行项 CTA 与溢出文案纳入 `HostIslandGlance`/`Strip` 协议由 Go 侧按 `locales/` 下发；将溢出页脚改为可点击 `Button`，发送 `{"open": "inbox"}` 跳回主应用。
- **验收判据**: 中英文切换下灵动岛零错语种硬编码，点击溢出页脚可激活主窗口并导航至收件箱/看板。

### VV-079 · CLI 静默假成功：`debug *` 全部丢弃参数返 `debug.snapshot`；`doctor` 把 `"unavailable"` 误判为可用
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**:
  1. `internal/cli/run_domains.go:613-614` 将 `debug discover`、`debug version`、`debug targets`、`debug state`、`debug call <method> <params>` 五条命令全部路由到同一桩分支：`return callRawPrint(ctx, client, "debug.snapshot", nil)`，彻底丢弃 `Method`/`Params` 且从未探测本地 `debug.json` VDP 端点，还返回 exit 0！
  2. `internal/cli/run_infra.go:753`（`runDoctor`）检测运行时可用性写作 `strings.Contains(string(rt.Installation), "available") || ...`——因为 **`"unavailable"` 包含子串 `"available"`**，所有未安装/不可用运行时全被误判为已安装！且 `DoctorCmd.Metrics`（`commands.go:97`）从未被读取。
- **现状影响（人 / Agent 视角）**: 开发者或自动化 Agent 跑 `vibevalley debug call Ui.query ...` 或 `vibevalley doctor` 全部拿到看似正常（exit 0）的虚假结果，直接误导自动化诊断与验收。
- **改进方向（概念方案）**: 为 `debug *` 接线真实 `env.DiscoverLocalDebugEndpoints` 与 HTTP/WS VDP 客户端（无活跃门禁时返回非零退出码）；`runDoctor` 将 `rt.Installation` 解码为强类型结构体精确比对 `== "available"`，并实现或移除 `--metrics`。
- **验收判据**: 单测验证 `Installation: "unavailable"` 时 `doctor` 报告未安装；`debug call` 正确转发参数并在无 VDP 门禁时返回非零退出码。

### VV-080 · CLI 契约失信：多命令静默丢弃 `-o`/`<id>`、`--dry-run` 放行上传、`attachment get` 污染 `--json`
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**:
  - `internal/cli/run_domains.go:373-381`（`note export <id> -o <path>`）从未读取 `root.Note.Export.Output`，只往 stdout 打 JSON 不写文件。
  - `run_domains.go:437, 474, 485`（`note base-upsert`/`file batch`/`suggestion create`）只发 `json.RawMessage(...JSON)`，直接丢弃用户必填的 `<id>` 位置参数；`issue watch [id]`（`81-88`）丢弃 `[id]` 全量刷看板；`dolly`（`601-602`）与 `machine up`（`67-68`）挂在 `--help` 里却一跑就报未实现。
  - `client.go:471-497` 的全局 `--dry-run` 仅支持 2 条命令，约 35 条写命令报 `NoDryRun`，而 `media input upload`（`549-559`）与 `attachment upload`（`565-579`）甚至绕过 `client.Mutate`——**带 `--dry-run` 照常把文件上传到服务端**！
  - `attachment get <id>` 不带 `-o` 时即使开了 `--json` 也直接往 stdout 倾倒原始二进制字节（`598`）；原始 JSON 字符串参数未经 `json.Valid` 校验即发往服务端，无法返回 `ExitUsage`（2）。
- **现状影响（人 / Agent 视角）**: 依赖 CLI 脚本与 `--dry-run`/`--json` 做安全预检和流水线的 AI Agent 会遭遇静默丢文件、意外真实上传与 JSON 流损坏。
- **改进方向（概念方案）**: 补齐 `note export -o` 写盘与 `<id>` 注入、`issue watch <id>` 过滤；全部上传走 `DryRun` 拦截；`--json` 下禁止裸二进制输出；所有 JSON 参数入参前跑 `json.Valid` 返回 `ExitUsage`；隐藏或实现桩命令。
- **验收判据**: CLI 集成测试覆盖 `note export -o` 落盘、`--dry-run` 拦截上传、`--json` 拒绝裸二进制及非法 JSON 返回退出码 2。

### VV-081 · VDP 自动化协议对 Agent 调用者存在 4 类静默陷阱
- **元数据**: 优先级 `P1` · 受益方 `Agent` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**:
  1. `internal/desktop/vdp/vdp.go:610-628`（`Server.slice`）遇到任何未识别或拼错的 slice 名不报错，而是静默回退返回 `g.sh.Bridge.Board()`。
  2. `vdp.go:586-608`（`Ui.highlight`、`Ui.setInspectorMode`）返回 `ok: true`，实际仅修改无人读取的结构体字段（`g.highlight`/`g.inspector`），UI 上零渲染效果。
  3. `POST /vdp`（`vdp.go:220-226`）遇到非法 JSON 返回纯文本 `http.Error`，派发失败返回 HTTP 200 `{ok: false, error: "..."}` 无错误码；而 WS `/devtools`（`ws.go:119-131, 212`）返回结构化 JSON-RPC 2.0 `VdpError` 数字码，双传输契约不对称。
  4. `internal/desktop/vdp/introspect.go:908-920`（`parseVDPKeyChord`）将 `"cmd"`/`"command"` 映射为 `myui.Super` 而非 `myui.Cmd`，导致跨平台 Agent 发送 `"Cmd+K"` 在 Linux/Windows 上失效。
- **现状影响（人 / Agent 视角）**: 自主验收与 QA Agent 拼错切片名拿到错误数据却浑然不觉、调用高亮/审查得到假成功、HTTP 与 WS 解析逻辑被迫写两套、跨平台快捷键脚本行为分裂。
- **改进方向（概念方案）**: `Server.slice` 对未知切片返回显式错误码；HTTP `/vdp` 统一输出带数字码的结构化 JSON `VdpError`；`Ui.highlight`/`setInspectorMode` 实现真实高亮层或显式返回 `ErrNotSupported`；统一 `"cmd"`/`"mod"` 到 `myui.Cmd`。
- **验收判据**: VDP 契约测试断言未知切片返回错误码、HTTP 与 WS 错误信封字段一致、`parseVDPKeyChord("Cmd+K")` 返回 `myui.Cmd`。

---

## 六、架构收敛、Kit 瘦身、依赖、CI/CD 与测试质量（`VV-082` – `VV-090`）

### VV-082 · 10 个 Go 包（24,799 生产 LOC）对全部 4 个 `cmd/*` 二进制完全不可达
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: 基于 `go list -json ./...` 从全部 4 个入口（`cmd/vibevalley`、`cmd/vibevalley-server`、`cmd/vibevalley-cli`、`cmd/ward`）做传递可达性分析，**10 个包合计 24,799 行生产代码（占全库 5.6%）+ 5,214 行测试代码**从未被任何发布二进制导入：
  - `internal/media`（11 文件, 7,744 LOC）、`internal/media/moss`（13 文件, 7,666 LOC）、`internal/media/voice`（6 文件, 3,090 LOC — 全库 0 导入）
  - `internal/agent`（19 LOC）、`internal/agent/runtime`（642 LOC）、`internal/agent/runtime/session`（2,820 LOC）
  - `kit/agent`（112 LOC）、`kit/agent/eval`（2,266 LOC）、`kit/agent/experiments`（34 LOC）、`kit/agent/orchestrator`（406 LOC — 全库 0 导入）
- **现状影响（人 / Agent 视角）**: 拖慢 `go vet`/`go test`/`ward` 扫描，钉死 5 个重型第三方依赖，且 AI Agent 检索媒体/语音/运行时代码时频繁误改从未接入主程序的死包。
- **改进方向（概念方案）**: 遵循 `AGENTS.md`「先做减法」，明确决策每块是立即接线还是删除（依托 git 历史归档），并在 `cmd/ward` 新增 `deadpkg` 可达性门禁。
- **验收判据**: `ward guard` 可达性检查报告 0 个未豁免不可达包。

### VV-083 · `kit/pele` + `layout` 高达 67,694 生产 LOC（全 `kit/` 30.5%）仅服务 1 处 4 符号调用
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `L` · 影响面 `Package`
- **源码与量化证据**: `kit/pele`（59 文件, 61,309 LOC, 409 导出符号）+ `kit/pele/layout`（13 文件, 6,385 LOC）合计 **67,694 生产 LOC**，占全部 `kit/` 的 **30.5%** 与 `cmd/vibevalley` 链接代码量的 **15.7%**，含 33 个 `diag_*.go`（`diag_usecase.go` 4,957 LOC、`diag_gantt.go` 4,460 LOC、`diag_block.go` 2,982 LOC、`diag_c4.go` 2,975 LOC、Cynefin/Wardley/Ishikawa/Venn 等），单测比仅 **2.9%**（1,788 / 61,309）。而全 `cmd/`+`internal/` 只有 **1 处导入**（`internal/rich/widget.go:14, 990-998`），仅调用 4 个符号生成 SVG 交给 `myui.ParseSVG`；`render_mygo.go`、`hit_map.go`、`stream.go`、`render_png.go` 在生产路径均 0 调用。
- **现状影响（人 / Agent 视角）**: 显著拖累 65 MB 二进制体积与编译速度，且维护 5 万行冷门图表渲染器的边际收益极低。
- **改进方向（概念方案）**: 删除 `render_mygo.go`/`hit_map.go`/`stream.go`/`render_png.go` 四个零调用子系统，精简或按 build-tag 裁剪除核心 Mermaid（flowchart/sequence/class/state/ER/gantt/mindmap/git）外的生僻图种，并拆分超 2,000 行单文件。
- **验收判据**: `kit/pele` 非核心死代码裁剪后生产 LOC 下降 ≥40%，且 `internal/rich` 图表测试全绿。

### VV-084 · `kit/audio` 95% 死代码、`kit/gfx` 强拖 3.6K 死包、双轨 Markdown 与 5 处重复 `oksvg+rasterx`
- **元数据**: 优先级 `P2` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  1. `kit/audio`（1,165 LOC）+ `kit/audio/dsp`（8,327 LOC）= **9,492 LOC** 完整 WebAudio DSP 引擎，全库仅 `audio_devices.go:14-15` 与 `video_export.go:26` 使用 5 个 RIFF WAV 编解码函数，约 **95%（~9,000 LOC）为死代码**。
  2. `kit/gfx/gfx.go:81-112` 捆绑了 3 个 0 生产调用的门面函数，导致唯一调用方 `kit/dolly/render.go` 被迫强拖 `kit/gfx/geo3d`（874 LOC）+ `kit/gfx/marks`（2,282 LOC）+ `kit/geom`（484 LOC）共 **3,640 行死代码**入主二进制。
  3. Commit `a76610d35` 将 Notes/Viewer 切到 `mygo/ui/markdown` 后，`kit/markdown`（3,871 LOC + `goldmark`）+ `internal/rich`（2,572 LOC）双轨并存，且 `kit/markdown/pacer.go`（310 LOC）0 外部引用。
  4. **5 个包**各自重复导入 `oksvg`+`rasterx` 实现 SVG→PNG 栅格化（`kit/gfx/gfx.go:132`、`kit/canvas/svg.go:116`、`kit/chart/png.go:88`、`kit/pele/render_png.go:18`、`kit/whiteboard/export_png.go:19`）且已产生容错与清理逻辑漂移。
- **现状影响（人 / Agent 视角）**: 编译依赖网虚胖、包体膨胀、相同缺陷要在 5 处重复修、Notes 与 Chat 的 Markdown 表现持续分裂。
- **改进方向（概念方案）**: 将 `kit/audio` 瘦身为 ~450 行 WAV 包；剥离 `kit/gfx` 死门面及 `geo3d`/`marks`/`geom`；删除 `kit/markdown/pacer.go` 并评估合并 Markdown 栈；抽离唯一 SVG 栅格化辅助包。
- **验收判据**: 上述死包与重复 `oksvg` 实现清零，`cmd/vibevalley` 链接包数与体积显著下降。

### VV-085 · 5 个重型编解码/WASM 依赖仅服务死包 `internal/media/*`；`pgx`/`fsnotify` 条件编译从未验证
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**: `go.mod` 中 `wazero v1.12.0`（`go.mod:23`，仅 `internal/media/moss/opus.go:9-10`）、`abema/go-mp4`、`hajimehoshi/go-mp3`、`jfreymuth/oggvorbis`、`mewkiz/flac`（`go.mod:7,16,18,19`，仅 `internal/media/validate.go:19-22`）及 3 个间接模块仅服务完全不可达的 `internal/media/*`。另外 `jackc/pgx/v5`（`go.mod:17`，仅 `//go:build team` 下 `kit/db/postgres_team.go`）与 `fsnotify`（`go.mod:14`，仅非 Darwin `kit/vfs/watch_other.go`）在 CI 中从未编译过；`goja`/`oksvg`/`rasterx` 钉在无标签 pseudo-version 上。
- **现状影响（人 / Agent 视角）**: 扩大供应链 CVE 暴露面与 Dependabot 噪音；团队版 PG 与 Linux 文件监听分支随时可能静默编不过。
- **改进方向（概念方案）**: 随 `VV-082` 清理 5 个闲置媒体依赖；在 CI 增加 `go build -tags team ./...` 与 `GOOS=linux go build ./...` 编译校验。
- **验收判据**: `go mod tidy` 后 5 个无用依赖移除；CI 覆盖 `team` tag 与 `GOOS=linux` 编译通过。

### VV-086 · 生产二进制链接 Go `"testing"` 包与 1,231 行 `conformance.go`，污染正式程序 `-test.*` 参数
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Package`
- **源码与量化证据**: 3 个非测试 `.go` 文件导入 `"testing"`：`kit/agent/durable/conformance.go:13`（1,231 行测试套件，唯一调用方是 `durable_test.go`）、`cmd/vibevalley/main.go:22,340`（`!testing.Testing()`）、`internal/desktop/shell/shell.go:14,155,250`（`testing.Testing()`）。因此 `vibevalley` 与 `vibevalley-server` 两个正式发布二进制均链接了完整 Go `testing` 运行时与 1,231 行一致性测试代码。
- **现状影响（人 / Agent 视角）**: 污染正式二进制全局 `flag.CommandLine`（运行 `--help` 或误传参数会暴露 `-test.v`/`-test.run`/`-test.cpuprofile` 等测试旗标）并增加包体。
- **改进方向（概念方案）**: 将 `conformance.go` 重命名为 `conformance_test.go`（或独立 `durabletest` 子包），将 `main.go`/`shell.go` 的 `testing.Testing()` 改为显式依赖注入配置项。
- **验收判据**: `go list -deps ./cmd/vibevalley ./cmd/vibevalley-server | grep '^testing$'` 输出为空。

### VV-087 · macOS `.app` 内重复打包 44.2 MB Go 二进制，总包体膨胀至 114 MB
- **元数据**: 优先级 `P1` · 受益方 `Human` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: 实测 `dist/VibeValley-Alpha.app/Contents/MacOS/`：`vibevalley` **65 MB** + `vibevalley-server` **36 MB** + `vibevalley-cli` **8.2 MB** + `VibeValleyIsland` **1.2 MB** = 110.4 MB（整包 **114 MB**）。但 `cmd/vibevalley/main.go:35, 64, 121` 已同时内嵌完整 `internal/server` 与 `internal/cli`（`shouldRouteToCLI(args)`），全库 **0 处代码**会拉起 `.app/Contents/MacOS/` 里的另外两个二进制，却仍被 `justfile:122-124, 192` 重复编译、签名、打包。
- **现状影响（人 / Agent 视角）**: 每次 Alpha/正式包下载、自更新 Zip 传输与 `package-mac` 构建签名都白白多花 ~44.2 MB（近 39% 包体）。
- **改进方向（概念方案）**: 从 `.app/Contents/MacOS/` 移除冗余的 `vibevalley-server` 与 `vibevalley-cli`（若需命令行入口则用轻量 wrapper 或指向 `vibevalley` 的符号链接 + `serve` 子命令）。
- **验收判据**: 重新执行 `just package-mac` 后 `.app` 总包体降至 <72 MB，嵌入式服务与 CLI 路由测试全绿。

### VV-088 · `.github/workflows/ci.yml` 漏跑 5 项关键检查；`release.yml` 产出不可运行的半成品
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  - `.github/workflows/ci.yml:22-45`：未跑 `mygo i18n check -generated .` 与 `mygo vet .`（与 `justfile:16-17` 脱节）；全局写死 `CGO_ENABLED: "0"` 导致从未跑过 `go test -race ./...`；未跑 `go build ./cmd/...`、`-tags team`、`GOOS=linux`、`swift build -c release` 与 `govulncheck`。
  - `.github/workflows/release.yml:1-40`：打 `v*` tag 后 **0 项测试**直接编译裸二进制，不打包 `.app`、不生成 `Info.plist`/`AppIcon.icns`、**漏打必需的 `libghostty-vt.dylib`**、无 Developer ID 签名与 Apple 公证（`notarytool`）、不生成 `release.json`/SHA-512，且不创建 GitHub Release（仅上传临时 workflow artifact `vibevalley-macos-arm64`）。
- **现状影响（人 / Agent 视角）**: PR 能绿灯合并却在本地 `just check` 报错或隐藏竞态；正式发版产物用户下载后直接缺 dylib 且被 Gatekeeper 拦死，无法自动更新。
- **改进方向（概念方案）**: 同步 `ci.yml` 与 `just check` 并补齐 `go-race`、跨平台/`team` 编译、`swift build -c release` 与 `govulncheck`；改造 `release.yml` 复用统一打包脚本，接入签名、公证、装订、`release.json` 生成与 GitHub Release 发布。
- **验收判据**: CI 完整覆盖上述 6 类检查；tag dry-run 产出含 `libghostty-vt.dylib` 且通过 `codesign --verify` 的 `.app` 与 `release.json`。

### VV-089 · `justfile` 硬编码 `mygo` 版本、3 段内联 Python 污染 `$HOME`，且 ad-hoc 签名与自更新器冲突
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `justfile:6` 硬编码 `mygo@v1.0.0-beta.6`（独立于 `go.mod:13`，Dependabot 升级 `go.mod` 即产生漂移）；`justfile:85` 硬编码 `DEFAULT_VERSION="0.9.0"` 与 `mygo.json:4` 分裂；`justfile:136-149, 233-250, 263-292` 塞入 3 段内联 `python3 -c` 脚本并在构建期间向 `${HOME}/Library/Caches/mygo/natives/...` 写入全局副作用；`justfile:191-196` 采用 ad-hoc 签名（`--sign -`），但 `internal/desktop/platform/updater.go:350, 803` 对 HTTPS 更新源默认 `AllowAdhoc = false`，导致用 `just package-mac` 打出的包会被自家自更新器拒收。
- **现状影响（人 / Agent 视角）**: 纯 Go 仓库隐式依赖 `python3`、非密封构建污染宿主机家目录、升级依赖后 `just check` 静默跑错版本、HTTPS 自更新链路天然失败。
- **改进方向（概念方案）**: 改用 `go tool`（Go 1.24+ `tool` 指令）解析 `go.mod` 中唯一 `mygo` 版本；用轻量 Go 子命令替代 3 段 Python；支持可配置缓存目录与 `CODESIGN_IDENTITY` 正式签名。
- **验收判据**: `justfile` 零 `python3` 调用、零硬编码 `mygo@version`，支持 `CODESIGN_IDENTITY` 传入并通自更新器签名校验。

### VV-090 · 测试体系缺口：0 Benchmark/Fuzz、0 `t.Parallel()`、36 `time.Sleep`、Swift UI 零测与僵化 `tests/compat/`
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  - 扫描全库 **163 个 `*_test.go`**（1,042 个 `Test*`）：**0 个 `Benchmark*`**、**0 个 `Fuzz*`**、**0 处 `t.Parallel()`**、**36 处 `time.Sleep`**（分布于 24 个测试文件，如 `kit/vfs/vfs_test.go` 5 处、`chatui_test.go` 3 处、`kit/core/core_test.go` 3 处、`vdp_test.go` 80ms）。
  - **6 个 Go 包 0 测试**（含 `cmd/vibevalley-server` 203 LOC、`kit/agent/prompts` 127 LOC）；大包单测比极低：`internal/protocol` 1.5%、`kit/pele` 2.9%、`kit/genui` 3.5%、`kit/pixel` 4.6%、`internal/storesql` 10.0%；`apps/island` 主程序 `VibeValleyIsland`（**1,651 行 Swift**，占 Swift 代码 78%）**0 单测**。
  - `tests/compat/`（2,195 LOC + 1.58 MB 快照）锁死已删 Rust 时代的 37 表与 `seaql_server_migrations`，其中 `fixtures/locales_manifest.json`（9.1 KB）已彻底孤立，`tests/compat/README.md:19` 甚至写了不可能执行的 `CGO_ENABLED=0 go test -race`。
- **现状影响（人 / Agent 视角）**: 性能退化与解析器崩溃无自动防线；开启 `-race` 后 36 处 `time.Sleep` 将大量随机抖动；僵化的 Rust 兼容测试直接阻挡前向演进。
- **改进方向（概念方案）**: 为 5 大热路径补 `Benchmark*`、为不可信解析器补 `Fuzz*`；用 `testing/synctest` 或条件轮询消除 `time.Sleep` 并启用 `t.Parallel()`；将 `Island.swift` 状态机下沉至 `IslandCore` 补单测；删孤立 `locales_manifest.json` 并将有价值契约测试迁回属主包。
- **验收判据**: 至少新增 5 个核心 Benchmark 与 3 个 Fuzz 目标；`time.Sleep` 降至 ≤5 处；`CGO_ENABLED=1 go test -race ./...` 稳定全绿。

---

## 七、工程规范、文档时效、目录整洁度与 Agent 协同友好度（`VV-091` – `VV-100`）

### VV-091 · 94.0% `docs/` 文档（47/50 篇）仍描述已删的 Rust/GPUI/TSX 架构，严重误导人机协同
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: 逐篇扫描 `docs/**/*.md` 共 50 篇，**47 篇（94.0%）** 仍包含已删除的 Rust/GPUI/TSX/Vite+/nsh/Cargo 引用（`Cargo.toml`/`.rs` 42 篇、`crates/` 38 篇、`apps/mac|mobile|site` 31 篇、`GPUI`/`Tokio`/`Zod`/`Loro` 28 篇、`v-*` 24 篇、`nsh`/`TSX` 22 篇、`vp`/`vpx` 19 篇）。典型如 `AGENTS.md:3` 重点路由的 `docs/architecture.md:1-78`（Mermaid 总图仍画 `crates/store-sql`/`router.rs`/`apps/mac`/`apps/mobile`，含 42 处 `v-*` 与 41 处 `.rs`）以及 `docs/development.md:1-102`（教人跑 `vp install`、`just nsh-install`、`cargo run -p vibevalley-mac`）。
- **现状影响（人 / Agent 视角）**: 新人按文档上手第一步就报错；AI Agent 遵循 `AGENTS.md` 读 `docs/architecture.md` 后直接把已删除的 Rust crate、Tokio 并发模型和 `just` 命令带入设计方案。
- **改进方向（概念方案）**: 优先重写 Tier-1 入口文档（`docs/architecture.md`、`docs/development.md`、`docs/README.md` 与核心 `docs/subsystems/{app,core,foundation,kit,process}.md`），并在 `cmd/ward` 增加禁止遗留栈词汇门禁防止回潮。
- **验收判据**: `docs/` 中 `crates/`、`v-ward`、`vp install`、`cargo run`、`nsh`、`router.rs` 出现次数归零。

### VV-092 · 根 `README.md`、`NOTICE` 与 `.gitattributes` 错写栈/命令/法务路径并漏标生成文件
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**:
  - `README.md:9,17-21,34-82,98,108-123`：将项目定位为「原生 Rust + GPUI macOS 工作台」，安装/运行指引全为 `vp install`、`just nsh-install`、`cargo run -p vibevalley-mac`，目录树全为已删的 `crates/`、`apps/mac/`、`packages/`。
  - `NOTICE:9-50`：9 条第三方归属中 8 条指向已删除的 Rust 路径（如 `crates/runtime/src/oar/`、`crates/rich/src/icon.rs`），反而遗漏当前核心运行时（`mygo`、`modernc.org/sqlite`、`libghostty-vt.dylib`）。
  - `.gitattributes:1`：仅保留 `crates/server/src/db/generated/*.rs linguist-generated=true`，漏标 18,599 行的生成文件 `locales/catalog_gen.go`。
- **现状影响（人 / Agent 视角）**: 开源仓库第一屏即误导访问者与 Agent；Apache-2.0 法务声明失真；每次改文案 PR Diff 都会展开近两万行 `catalog_gen.go`。
- **改进方向（概念方案）**: 按 Go 1.27 + MyGo + Swift Island 重写 `README.md`；按 `go.mod` 与 `assets/` 重审 `NOTICE`；将 `.gitattributes` 更新为 `locales/*_gen.go linguist-generated=true`。
- **验收判据**: `README.md` 中全部示例命令可在当前仓库直接执行成功；GitHub Linguist 自动折叠 `locales/catalog_gen.go`。

### VV-093 · 5 篇纯死技术栈文档仍挂在 `docs/README.md`，持续污染语义检索与 Agent 上下文
- **元数据**: 优先级 `P1` · 受益方 `Agent` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**: 5 篇完全服务于已删技术栈的独立文档仍在 `docs/` 中并由 `docs/README.md` 索引：`docs/style/rust-async-concurrency.md`（6.6 KB, 46 处断链, 索引于 `docs/README.md:71`）、`docs/style/nsh-tsx.md`（5.4 KB, `:73`）、`docs/upstream/nsh-memory-issues.md`（3.5 KB, `:50`）、`docs/reference/primitives.md`（39.6 KB, 484 行已删 TS `packages/ui` 导出目录, `:49`）、`docs/subsystems/site.md`（760 B, 已删 Vite+Solid 站点, `:41`）。同时 `docs/style/` 缺乏 Go 并发（`TaskGroup`/`CGO_ENABLED=0`/`purego`）与 MyGo UI 写法指南。
- **现状影响（人 / Agent 视角）**: 超过 55 KB 的 Tokio/Loom/NSH/TSX 过时规则持续被 RAG 与 Agent 检索命中，直接污染 Go/MyGo 代码生成质量。
- **改进方向（概念方案）**: 彻底删除这 5 篇死文档并更新 `docs/README.md`，补写简练的 `docs/style/go-concurrency.md` 与自动生成的 `kit/ui` 原语参考。
- **验收判据**: 5 篇死文档移除，`docs/README.md` 零指向已删技术栈的条目。

### VV-094 · 4/5 仓库 Skills 教 Agent 跑已删命令，且 2 项上下文硬预算已超标
- **元数据**: 优先级 `P0` · 受益方 `Agent` · 工作量 `M` · 影响面 `Local`
- **源码与量化证据**: `.agents/skills/`（同时被 `.claude/skills` 软链自动加载）5 个 Skill 中 4 个失效：
  - `vv-acceptance`（`SKILL.md:14-49` 及 `references/{server,app,media}.md`）：教 Agent 运行已删 `vpx scripts/release/verify-*.ts`、`just vdp`、`cargo build -p vibevalley-server`。
  - `vv-pr`（`SKILL.md:8-49`）：教 Agent 运行已删 `vpx scripts/docs/commit-msg.ts`、`just check --only docs`、`just pr`、`cargo test -p`。
  - `vv-arch`（`SKILL.md:15-46`）：教 Agent 运行已删 `./scripts/ward.sh arch --verify` 与 `ward.toml`/`ward.lock`。
  - `create-verification-skill` & `.agents/skills/README.md`：引用 `just docs-skills`、`scripts/docs/skills.ts`、`crates/server/tests/`。
  - 同时 `docs/AGENTS.md:21` 规定的硬预算已被突破：`mygo-maintenance/SKILL.md` 达 **6,590 B**（上限 5,120 B，+28.7%），全目录达 **31,876 B**（上限 25,600 B，+24.5%）。
- **现状影响（人 / Agent 视角）**: Agent 执行 PR、验收或架构任务时第一步就会盲目调用不存在的脚本，浪费大量上下文与回合数；超标 Skill 持续挤压常驻上下文预算。
- **改进方向（概念方案）**: 按 Go/MyGo/Swift 现实重写 `vv-acceptance` 与 `vv-pr`；`vv-arch` 未实现 Go 版 `ward arch` 前暂行归档；精简 `mygo-maintenance/SKILL.md` 回 5 KB 内并在 `cmd/ward` 强制机检预算。
- **验收判据**: 所有活跃 Skill 中提到的命令 100% 可执行，单篇 ≤5 KB、总计 ≤25 KB 由 `ward` 自动护航。

### VV-095 · `.vibevalley/{setup,check}`、`.vscode/*`、PR 模板与 `sync-assets.sh` 全指向已删工具链
- **元数据**: 优先级 `P0` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**:
  - `.vibevalley/setup:5-6` 执行 `vp install --frozen-lockfile && vp run packages:build`；`.vibevalley/check:6-24` 设置 `RUSTC_WRAPPER=sccache` 并跑 `vp install` 与 `just check --base`（全部立即失败）。
  - `.vscode/extensions.json:2` 与 `settings.json:2-5` 仅推荐 TS/Oxc/Tailwind 并将 `tsdk.path` 指向不存在的 `./scripts/tsrs/tsdk`，零 Go/Swift 配置。
  - `.github/pull_request_template.md:15` 写着 `- [ ] vp check`。
  - `design/sync-assets.sh:3-4, 79` 引用 `apps/mac/resources/` 与已删 `vpx scripts/gen/mac-branding.ts`；`design/names.md:20` 指向已删 `crates/vibevalley-server/...`；`apps/island/Package.swift:2` 注释仍写 `apps/desktop src/island.ts`。
- **现状影响（人 / Agent 视角）**: 当 VibeValley 用自身来开发自身（在隔离 worktree 自动跑 `.vibevalley/setup` 与 `.vibevalley/check`）时，自举闭环在第一步就崩溃；VS Code 打开即报 TSDK 异常。
- **改进方向（概念方案）**: 将 `.vibevalley/setup` 改为 `go mod download`、`.vibevalley/check` 改为 `just check && just island-test`；更新 `.vscode/*` 为 Go+Swift；修正 PR 模板、`design/sync-assets.sh`、`design/names.md` 与 `Package.swift` 注释。
- **验收判据**: 在全新 git worktree 中直接运行 `.vibevalley/setup && .vibevalley/check` 返回 exit 0。

### VV-096 · 115 断链 + 3 失效锚点；根 `AGENTS.md` 含 3 个幽灵目录且安全策略三口径冲突
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**:
  - 扫描根文档、`docs/` 与 `.agents/` 全部 **437 条**本地 Markdown 链接：**115 条指向不存在的文件**（26.3% 断链率，含 `docs/AGENTS.md` 2 条 `crates/AGENTS.md`/`apps/AGENTS.md`、`docs/architecture.md` 10 条、`docs/development.md` 17 条），另有 **3 处失效 `#anchor`**（如 `docs/subsystems/process.md:9` 引用 `AGENTS.md#规矩`）。
  - 根 `AGENTS.md:8` 列出 3 个已删幽灵目录（`pty/`、`term/`、`termvt/`），第 `12` 行遗漏强制依赖的 `locales/`，第 `18` 行对 `just check` 的说明漏写了 `mygo i18n check`、`mygo vet` 与 `ward modernize`。
  - 安全口径三处互搏：`SECURITY.md:6` 写远程监听 `0.0.0.0:8790`、`docs/reference/capabilities.md:8` 宣称远程监听已移除、`docs/architecture.md:23` 写仅绑 Tailscale `100.64.0.0/10`（实际 `internal/server/gateway/remote.go` 950 LOC 仍在运行）。
- **现状影响（人 / Agent 视角）**: 每点 4 个文档链接就 404 一个；每次会话首轮必读的 `AGENTS.md` 误导 Agent 找不存在的 `kit/pty`；安全边界文档互相矛盾无法作为权威依据。
- **改进方向（概念方案）**: 修正 `AGENTS.md` 目录与命令、对齐 `SECURITY.md` 与 `remote.go` 真实行为；在 `cmd/ward` 实现原生 Go `ward docs`（校验全部本地链接、标题锚点、`AGENTS.md` 目录树与预算）并接入 `just check`。
- **验收判据**: `go run ./cmd/ward docs` 报告 0 断链、0 坏锚点、0 幽灵目录。

### VV-097 · `capabilities.md` 脱节（少 8 接口 + 49 raw key）且全库 0 处机器可读 API/MCP Schema 导出
- **元数据**: 优先级 `P1` · 受益方 `Agent` · 工作量 `M` · 影响面 `Cross-Layer`
- **源码与量化证据**: `docs/reference/capabilities.md:3` 仍声称由已删 `scripts/gen/capabilities.ts` 生成，对照 `internal/protocol/endpoints.go`（198 个端点）缺少 **8 个端点**（`channel.follow`、`channel.reports`、`issue.watch`、`note.follow`、`note.patch`、`note.presence.follow`、`note.suggestion.follow`、`session.watch`），且含 **49 处未翻译原始 i18n key**（如 `53-59` 行 `cap.op.runtime.mcp.*`）。同时全仓库 **0 处** OpenAPI / Swagger / JSON Schema / MCP Tool Schema 导出，CLI 仅在 `commands.go:470` 提供 `note schema`，无全局 `vibevalley schema` 或 `GET /api/v1/schema`。
- **现状影响（人 / Agent 视角）**: 外部集成者与 Agent-as-User 无法通过单一机器可读契约自省 198 个接口与 MCP 工具参数，被迫去硬啃 1,724 行 `endpoints.go` 与 4,595 行 `protocol/note.go` 源码。
- **改进方向（概念方案）**: 基于 `internal/protocol/endpoints.go` 与 `locales/zh-Hans.json` 写 Go 生成器重产 `docs/reference/capabilities.md`（零 raw key）；新增 `vibevalley-cli schema [--format openapi|jsonschema|mcp]` 与 `GET /api/v1/schema`。
- **验收判据**: `capabilities.md` 198/198 接口对齐且 0 处 `cap.op.*` 裸键；`vibevalley-cli schema --format openapi` 输出合法 OpenAPI JSON。

### VV-098 · `ward doctor` 恒返 0（146 热点无棘轮）且 `ward guard` 存在 6 大结构盲区
- **元数据**: 优先级 `P1` · 受益方 `Both` · 工作量 `M` · 影响面 `Package`
- **源码与量化证据**:
  - `cmd/ward/config.go:49` 定义 `MaxFileLines: 800`，实测 `ward doctor` 已积累 **146 个 >800 行热点（占 18.5% 非测试文件，含 `cmd/ward/guard.go` 自身 1,195 行）**，但 `cmd/ward/main.go:85` 永远返回 `0`，`justfile` 亦无 `doctor` 命令。
  - `cmd/ward/guard.go:1-1195` 存在 **6 大盲区**：(1) `layer-dag`（`250-321`）漏管 3 个 `internal/` 包（`internal/env`、`internal/rich`、`internal/workspace`）；(2) `no-map-any`（`330, 374`）跳过 `kit/` 与 `cmd/`（导致 `kit/core/secret.go` 等 5 处 `//ward:allow map-any` 成摆设）；(3) 幽灵 `time-now` 规则（4 文件写了 `//ward:allow time-now`，但 `guard.go` 从未检测 `time.Now()`，`internal/` 已有 45 处裸调用）；(4) `core-purity`（`251-264, 390-398`）放行锁与文件读取（如 `internal/core/i18n.go:11` 含 `sync.RWMutex`）；(5) `checkZeroCGO`（`172-192`）未检传递三方 CGO 依赖；(6) `config.go:54-64` 对损坏 `ward.toml` 静默回退不报错。
- **现状影响（人 / Agent 视角）**: `ward guard: 0 violations` 制造虚假安全感，巨型文件与架构侵蚀在无人察觉下持续蔓延。
- **改进方向（概念方案）**: 引入 `ward doctor --strict` + `ward.lock` 高水位棘轮（已有热点禁涨、新文件 ≤800 行）并暴露 `just doctor`；补齐上述 6 项 `ward guard` 规则并对未生效的 `//ward:allow` 报错。
- **验收判据**: 新增 6 项 `ward_test.go` 负向用例全部精准拦截，且 `just doctor` 接入 CI。

### VV-099 · 27 个 >2,000 行巨型文件撑爆 Agent 上下文；缺失 `ward.toml`/`CODEOWNERS`/`just setup`
- **元数据**: 优先级 `P1` · 受益方 `Agent` · 工作量 `L` · 影响面 `Cross-Layer`
- **源码与量化证据**: 非测试 Go 文件中 **27 个 >2,000 行**、**7 个 >3,000 行**：`internal/desktop/views/notes.go`（**7,244 LOC / 237 KB / ~59.3K Tokens**，需 9+ 次分段读取）、`projects.go`（**5,534 LOC / ~39.5K Tokens**）、`kit/pele/diag_usecase.go`（4,957 LOC）、`internal/protocol/note.go`（4,595 LOC）、`kit/pele/diag_gantt.go`（4,460 LOC）、`internal/protocol/host.go`（3,697 LOC）、`board.go`（3,507 LOC），另 5 个视图文件 >2,500 行。同时全库无声明式 `ward.toml`、无 `CODEOWNERS`、无 `ward rules --json` / `ward graph --json`、无 `just setup` / `just doctor` 环境一键预检（`package-mac` 隐式依赖 `go 1.27.3`/`swift`/`python3`/`sips`/`iconutil`/`codesign`/`ditto` 等 10 项工具）。
- **现状影响（人 / Agent 视角）**: 读一个 `notes.go` 就吃掉 ~60K 上下文，大幅推高 Agent 编辑错行、重复造轮子与合并冲突概率；新 Agent 接手无法通过紧凑清单快速获知包归属与层级约束。
- **改进方向（概念方案）**: 按内聚子域拆分 Top-7 巨型文件（如 `notes.go` 拆为 `notes_tree`/`notes_doc_editor`/`notes_toolbar`/`notes_media`，`protocol/note.go` 按 `doc`/`base`/`canvas`/`collab`/`media` 拆分）；签入紧凑声明式 `ward.toml` + `.github/CODEOWNERS`；补齐 `ward graph --json`、`just setup` 与 `just doctor`。
- **验收判据**: 消除全部 >2,000 行桌面视图与协议巨文件；`just setup && just doctor` 一键完成环境与工具链预检。

### VV-100 · 仓库目录与 Git 分支卫生失修：`.DS_Store`、226 MB `dist/`、漏忽略 `build/` 与错名分支
- **元数据**: 优先级 `P2` · 受益方 `Both` · 工作量 `S` · 影响面 `Local`
- **源码与量化证据**:
  - 磁盘散落 **5 处 `.DS_Store`**（根目录、`docs/`、`design/`、`dist/`、`.agents/notes/proposed/`）；`dist/` 驻留 **226.10 MB** 本地 `.app` 包；`mygo.json:5` 配置 `"out": "build"`，但 `.gitignore:1-32` **未忽略 `build/`**（执行 `mygo build` 立即污染 `git status`）。
  - 遗留空/孤立目录与过时产物：`.claude/worktrees`（空目录）、`.agents/notes/proposed/`（仅含 `.DS_Store`）、已跟踪的过时 `design/mockups/`（`run.sh:13` 调 `codex exec` 生成旧版 Flash 卡通稿）、未在 `docs/AGENTS.md` 记录的 11 字节 `CLAUDE.md`。
  - **Git 分支卫生**：当前活跃 Go/MyGo 开发分支仍叫 **`chore/upgrade-rust-and-js-deps`**（且挂着 22 个已改 + 7 个未跟踪的微信连接器/QR/UI 文件），本地残留 **14 个陈旧分支**（含 4 个 `backup/*` 与 Rust 时代的 `refactor/drop-seaorm-unify-sqlite`），远端残留 `origin/dependabot/cargo/rust-deps-*`。
- **现状影响（人 / Agent 视角）**: 目录搜索与备份被 226 MB 产物和 224 MB Swift `.build` 拖累；Agent 从分支名 `chore/upgrade-rust-and-js-deps` 误判当前任务意图；过时 `design/mockups/` 干扰视觉上下文。
- **改进方向（概念方案）**: 在 `.gitignore` 补入 `/build/`；清理 5 处 `.DS_Store`、空目录与过时 `design/mockups/`；在 `docs/AGENTS.md` 记录 `CLAUDE.md` 与 `.claude/skills` 约定；将当前 Go 改动迁至语义准确分支并修剪陈旧 `backup/*` 与 Rust 时代分支。
- **验收判据**: `git status` 洁净无 `build/` 或 `.DS_Store` 噪声；活跃分支名符合 `<type>/<kebab-case>` 规范。

---

## 八、分波次治理路线图与量化验收目标（5-Wave Playbook）

### 8.1 五波次执行顺序（按依赖与风险收益比排序）

| 波次 | 目标窗口 | 核心目标 | 覆盖条目 |
|---|---|---|---|
| **Wave 0** | Day 1–2 | **止血与解除阻塞**：恢复主干编译与门禁、堵住高危安全洞、修复崩溃级竞态与自举脚本 | `VV-001`, `VV-002`, `VV-003`, `VV-006`, `VV-008`, `VV-040`, `VV-041`, `VV-042`, `VV-043`, `VV-073`, `VV-079`, `VV-086`, `VV-088`, `VV-095` |
| **Wave 1** | Week 1 | **性能拐点与 Agent 认知纠偏**：打破全局 `Shell.Rev`/SQLite 写风暴/软光栅热点，重写顶层文档与 Skills | `VV-010`, `VV-011`, `VV-015`, `VV-016`, `VV-019`, `VV-022`, `VV-025`, `VV-027`, `VV-030`, `VV-032`, `VV-035`, `VV-091`, `VV-092`, `VV-093`, `VV-094`, `VV-096` |
| **Wave 2** | Week 2–3 | **界面质感与交互闭环重塑**：收回设计 Token SSOT、修复暗黑模式与 WCAG、接通 `LayerStack`/反馈/CLI/VDP | `VV-045`–`VV-051`, `VV-055`–`VV-057`, `VV-062`, `VV-064`–`VV-071`, `VV-074`–`VV-076`, `VV-080`–`VV-081` |
| **Wave 3** | Week 3–4 | **深度渲染、后端扩展性与 Kit 瘦身**：清理死包/死依赖与 44 MB 重复二进制，收敛单一 SQL 存储与测试基建 | `VV-004`, `VV-007`, `VV-012`–`VV-014`, `VV-017`, `VV-020`–`VV-021`, `VV-023`–`VV-024`, `VV-026`, `VV-028`–`VV-029`, `VV-031`, `VV-033`–`VV-034`, `VV-036`–`VV-039`, `VV-044`, `VV-082`–`VV-085`, `VV-087`, `VV-089`–`VV-090` |
| **Wave 4** | 持续棘轮 | **精细打磨与机械防回潮**：补齐等宽数字/行高/动效/图标光学补偿、拆分巨文件、上锁 `ward.lock` 与 Schema 导出 | `VV-005`, `VV-009`, `VV-018`, `VV-052`–`VV-054`, `VV-058`–`VV-061`, `VV-063`, `VV-072`, `VV-077`–`VV-078`, `VV-097`–`VV-100` |

### 8.2 核心量化 KPI 目标（Before → After）

| 指标维度 | 审计基线（Before） | 治理目标（After） | 关联条目 |
|---|---|---|---|
| **主构建与门禁健康度** | `go vet` 失败、`ward modernize` 5 错、`ci.yml` 漏 5 项 | `just check` & CI & `-race` 100% 绿灯 | `VV-001`, `VV-002`, `VV-088` |
| **冷启动首窗呈现（TTFW）** | 阻塞于完整后端启动（>500ms–1s+，`OpeningView` 失效） | <100ms 呈现 `OpeningView`，后端异步就绪 | `VV-025` |
| **流式输出与桌面响应性** | 全局 `Shell.Rev` + $O(M \times T)$ Markdown + 逐 token SQLite 写 | 按切片局部更新 + $O(\Delta)$ 增量解析 + 节流落盘（写事务 ↓>90%） | `VV-010`, `VV-015`, `VV-016`, `VV-035` |
| **Pixelcore 单帧着色开销** | 2,330 万次 `math.Pow/s` + 840 万次同步建表冻结 | 0 次 `math.Pow`，单帧 <3ms，零 UI 线程冻结 | `VV-027` |
| **macOS `.app` 包体大小** | **114 MB**（含 44.2 MB 重复二进制 + 3.17 MB 死头像） | **<65 MB**（瘦身 >42%） | `VV-061`, `VV-082`–`VV-087` |
| **设计系统合规率** | 字号 95.9% 绕行、字重 98.9% 绕行、0% 焦点/按压态、4 处 WCAG 失败 | 0% Token 绕行、100% 原语三态齐全、全界面 WCAG AA 达标 | `VV-045`–`VV-057` |
| **高危安全边界缺陷** | `/mcp` 零认证、SSRF、路径穿越、Host/WS 缺口（4 项 P0） | 0 项 P0 安全缺陷，全覆盖回归安全单测 | `VV-040`–`VV-043` |
| **不可达代码与测试基建** | 10 死包（24.8K LOC）、0 Benchmark、0 Fuzz、0 `t.Parallel()` | 0 死包、≥5 核心 Benchmark、≥3 Fuzz、`-race` 全绿 | `VV-082`, `VV-090` |
| **文档新鲜度与 Agent 协同** | 94.0% 文档过期、26.3% 断链、4/5 Skills 失效、0 Schema 导出 | 0% 过期技术栈、0 断链、100% 可执行 Skills + OpenAPI/MCP 导出 | `VV-091`–`VV-099` |
