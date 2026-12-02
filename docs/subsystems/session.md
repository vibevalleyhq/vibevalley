# 帮工

执行会话（`Session`）是「一个队友档案干一件活」，由 `crates/execution/src/runtime/session/` 管理：包含多轮 `Run`、可选目录或无目录启动（`cwd: Option<PathBuf>`）、经 `vibevalley_oar` 驱动本机编码环境与轨迹记录。一次触发到一次汇报是一轮 `Run`，一个 `Session` 可跨越多次 `Run` 与重启。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Session` 创建、带话（插话/新轮）、叫停、交接、离场与无目录/可选目录启动 | 受众计算与环路刹车（[频道](docs/subsystems/channel.md)）；Git 分支与 worktree（Agent 自治） |
| 轮次触发、结局、`issue_report` 汇报、问题与静默检测 | 工单状态机、验收与拆单（[工单](docs/subsystems/issue.md)） |
| 工单并发上限（全空间 6、单仓库 3）与排队 | 环境探测与档案校验（[档案和农机](docs/subsystems/agent.md)） |
| 轨迹（`SessionEvent`）记录/推流与 `/mcp` 令牌 | 记忆存储（[记性](docs/subsystems/memory.md)）、主助手编排（[助手](docs/subsystems/orchestrator.md)） |

## 一次农机执行怎样复核

| 环境 | 进程协议 | 恢复时算用量 |
|---|---|---|
| Claude Code | 双向 stream-json，MCP 写 `0600` 临时文件；带 `--allow-dangerously-skip-permissions` 与 `--include-hook-events` 启动；支持运行中切换权限/模型/思考强度 | 开轮前 `get_usage` 取基线算增量；缺失标未知 |
| Codex | app-server `thread/start`、`turn/start`、`turn/steer`、`thread/compact/start`，捕获根线程标题与子线程进度 | 从恢复响应或开轮前通知取基线；子线程独立归属 |
| Antigravity（`agy >= 1.5.0`） | ACP v1+v2（关 `fs`/`terminal`），透传 `systemPrompt.append`，客户端按模式裁决权限、`interaction_*` 绝不自动放行；轮末查本地 `conversations/<id>.db` `step_type = 17` 并经 [antigravity_swarm.rs](crates/oar/src/acp/antigravity_swarm.rs) 只读观测 Swarm 与 `step_type = 127` 子代理 | 按轮 Gemini 加法语义上报 `cacheRead`/`cacheWrite`/`reasoning` 与上下文占用 |
| OpenCode / Grok / Kimi / CodeBuddy | ACP 协商会话、模型与推理强度（OpenCode `1.19.5`、Grok `1.0.92`、Kimi `2.3.2` 已实测握手；CodeBuddy 离线回放） | 新会话累加；恢复缺基线标未知 |
| Qwen Code / Qoder | SDK stream-json（离线回放；Qoder 支持 `ControlAction::Compact`），厂商 ID 写回续接 | 平面按轮累加；缺字段标未知 |

- **用量与记录**：工单只按根轮已报告 input+output token 结算（缺失省略 `spent`，USD 成本留驱动记录，[accounting.rs](crates/oar/src/accounting.rs)）。`oar-voyage/3` JSONL 按序号记录帧与生命周期并支持断点续写（[voyage.rs](crates/oar/src/voyage.rs)）。`cargo test -p vibevalley-oar` 离线回放验证全部 8 种环境。
- **工作区对话驱动 Claude Code**：`ExitPlanMode` 转永不自动批准的 `PlanProposed`（批准恢复原模式，拒答带话继续修改）；`AskUserQuestion` 拆为逐题 `InteractionRequested`（拒答任一题拒整次）；配置拒绝报 `RuntimeRefused`；`initialize` 吐 `CommandsAvailable`，压缩吐 `ContextCompacted`；工具图片存附件、钩子拦截记 `hook/notice`、`cost_usd` 记入 `EventTokens.costMicros`（回放样本在 `crates/oar/tests/fixtures/claude-*.jsonl`）。
- **Codex 子线程进度**：按业务轮次与厂商线程持久化摘要（[subagent.rs](crates/execution/src/runtime/session/subagent.rs)），日志留最近 240 步；异常退出保留断连时间，续接根线程时补读终态。

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/execution/src/runtime/session/{engine,gen_table,mailbox,db,report,runs,talk,workspace,driver,journal,mod}.rs` | `SessionEngine` 核心、`loom` 验证代次表 `SessionGenerationTable`、持久信箱 `session_mailbox`、汇报/轮次/私聊/工作区直连、游标轨迹 `session_event`（300 ms 推/1.5 s 刷盘，权限/用量立即刷盘）与全部 `session.*` 端点及 `session.watch`/`issue.watch` 流 |
| `crates/server/src/agent/{drive,mcp/mod}.rs` | 档案转环境参数；`/mcp` JSON-RPC 门与令牌验签 |
| `crates/oar/src/` | 各环境驱动（`claude`/`codex`/`acp`/`sdk`/`scripted`）、`AcpTurnMachine` 原子状态机、`oar-voyage/3` 与 `OarObserver` |

## 模型和不变量

- **领域无关 `AgentSession`（含常驻主助手）**：工单（`Board`）、私聊（`Direct`）、工作区直连（`User`）与常驻主助手（`Daemon`，`cwd: None`）统一用 `Session` 与 `session.*`/`session.watch`，零平行 `orchestrator.*` 栈。仅工单会话占并发槽位（全空间 6、单仓库 3、静默 240 s）、进收件箱与农场。
- **持久信箱 `session_mailbox`**：输入、私聊、工单评论与常驻主助手投递（含 `wakes: false` `PassiveContext`）统一入队，按 `idempotency_key` 去重，删消息按 `source_message_id` 撤回；干活中插话，歇着开新轮。
- **只读协作模式**：`ReadOnlyReview` / `ReadOnlyCollaborator` 以 `DirectCwd(ReadOnly)` + `PermissionMode::Plan` 禁写运行，不占并发槽位、不写 `Issue.assignments`。
- **本地权限与远端隔离**：本地工单默认 `Bypass`（Claude `--allow-dangerously-skip-permissions`、Codex `danger-full-access`、ACP `InteractionRequested` 永不自动放行、自研 `vibevalley` 文件工具经 `RootedPath` 限 `cwd` 内）；强隔离或远端算力经 `MachineRegistry` 路由至 `RemoteMachine` 或 `SandboxMachine`（[运行机器](docs/subsystems/runtime.md)），WS 断线借 `afterSeq` 无损续传。
- **4 表统一落库与重启恢复**：`session`、`session_run`、`session_mailbox`、`session_event` 共用 `seq_counter`；重启将在途外部轮次记 `interrupted` 并同事务标 `needsReconciliation`（主动叫停不标）。`SessionGenerationTable` 与 `AcpTurnMachine` 经 `just rust-loom` 穷举检验。

## 和谁打交道

- 工单（`Board`）、频道与 `DeliveryRouter`（`KeyedLane<ParticipantId, _>` 统一投递）、档案与记忆（`Drivers` 选环境并召回记忆）。

## 为什么这样

- **经 `oar` 收口多协议**：统一事件、插话与关闭接口；Antigravity 仅支持 `agy >= 1.5.0`。
- **对话视图、工具预览与遥测只在 Rust 折叠一次**：`ChatWatch`（[chat_watch.rs](crates/core/src/chat_watch.rs)）增量拼接 `ChatProjectionDelta`（金样 `chat_watch.json` 守住前后端一致）；`ToolPreview`（[tool_preview.rs](crates/core/src/tool_preview.rs)）产出补丁、ANSI 裁剪（400 行）与子代理折叠；`waterfall_of` 与 `settled_session_telemetry` 单源计算耗时与遥测，页面零折叠。
- **统一 `AgentSession` + 同事务记汇报**：不拆平行进程管理器，工单串汇报按 `(session, run)` 去重并在重启时补投。

## 还没做的

- MCP 连接观察暂不在计划内；`codebuddy`/`qwen`/`qoder` 及付费外部 CLI 实网计费与跨版本恢复尚未在实网账户验收。

## 怎么验证

- `crates/server/tests/{issue_board,issue_family,multi_helper,session,mcp}.rs`、`crates/server/tests/session/{workspace,subagent_progress}.rs`、`crates/oar/src/tests.rs`、`crates/oar/tests/{antigravity_acp,antigravity_swarm,live}.rs`、`apps/mac/ui/workspace/workspace.test.tsx`。
