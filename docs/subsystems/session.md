# 帮工

执行会话（`Session`）是「一个队友档案干一件活」的统一运行单元，由 `crates/agent/runtime/src/runtime/session/` 管理：支持可选目录或无目录启动（`cwd: Option<PathBuf>`），经 `vibevalley_oar` 驱动本机编码环境并记录轨迹，一次触发到一次汇报为一轮 `Run`，单个 `Session` 可跨越多次 `Run` 与重启。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Session` 生命周期（创建、插话/新轮、叫停、交接、离场）与持久信箱 `session_mailbox` | 受众计算与环路刹车（[频道](docs/subsystems/channel.md)）；Git 分支与 worktree（Agent 自治） |
| 轮次触发、结局、`issue_report` 汇报、工单并发上限（全空间 6、单仓库 3）与静默检测 | 工单状态机与拆单（[工单](docs/subsystems/issue.md)）、档案探测（[档案和农机](docs/subsystems/agent.md)） |
| 游标轨迹 `session_event` 推流、`/mcp` 令牌验签与多协议环境驱动（`vibevalley_oar`） | 记忆存储（[记性](docs/subsystems/memory.md)）、远端/容器机器抽象（[运行机器](docs/subsystems/runtime.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/agent/runtime/src/runtime/session/` | `SessionEngine`、`loom` 检验代次表 `SessionGenerationTable`、持久信箱、轨迹与 `session.*` 端点 |
| `crates/agent/oar/src/` | 多环境驱动（Claude Code、Codex、Antigravity ACP、OpenCode/Grok/Kimi/CodeBuddy、Qwen/Qoder、`scripted`）、`AcpTurnMachine` 与 `oar-voyage/3` 记录 |
| `crates/server/src/agent/{drive,mcp/mod}.rs`、`crates/core/src/{chat_watch,tool_preview}.rs` | 档案转环境参数与 `/mcp` 门；Rust 侧对话流增量折叠与工具预览 |

## 会话执行主线

```mermaid
flowchart LR
  Trigger["Issue / Direct / Workspace / Daemon"] --> Mail["session_mailbox (idempotent queue)"]
  Mail --> Engine["SessionEngine + GenerationTable"]
  Engine -->|"local / remote / sandbox"| Oar["vibevalley_oar Driver (Claude / Codex / ACP / SDK / VV)"]
  Oar -->|"events + usage"| Journal["session_event (cursor stream) + oar-voyage/3"]
  Oar -->|"Bearer token"| MCP["/mcp -> issue_report / note / channel tools"]
  Journal -->|"Rust ChatWatch fold"| Client["session.watch / issue.watch"]
```

## 模型和不变量

- **统一 `AgentSession`**：工单（`Board`）、私聊（`Direct`）、工作区直连（`User`）与常驻主助手（`Daemon`，`cwd: None`）共用 `Session` 与 `session.*`/`session.watch`，零平行进程管理器；仅工单会话占并发槽位（全空间 6、单仓库 3、静默 240 s）、进收件箱与农场。
- **持久信箱**：所有输入与 `PassiveContext` 统一入 `session_mailbox`，按 `idempotency_key` 去重、删消息按 `source_message_id` 撤回；运行中插话，歇着开新轮。
- **只读与权限隔离**：`ReadOnlyReview`/`ReadOnlyCollaborator` 以 `PermissionMode::Plan` 禁写运行且不占并发槽；本地工单默认 `Bypass`（但 `ExitPlanMode`/`AskUserQuestion`/`InteractionRequested` 永不自动放行）；强隔离路由至 `RemoteMachine` / `SandboxMachine`。
- **统一落库与崩溃对账**：`session`/`session_run`/`session_mailbox`/`session_event` 共用 `seq_counter`；重启将外部在途轮次记 `interrupted` 并标 `needsReconciliation`（主动叫停不标）；`SessionGenerationTable` 与 `AcpTurnMachine` 经 `just rust-loom` 穷举检验。
- **用量与回放**：工单仅按根轮已报告 input+output token 结算（缺失省略 `spent`）；`oar-voyage/3` 记录全量帧用于离线回放全部环境驱动。

## 为什么这样

- **经 `oar` 收口多协议**：统一事件、插话、压缩与关闭语义（Antigravity 仅支持 `agy >= 1.5.0`）。
- **对话视图、工具预览与遥测只在 Rust 折叠一次**：`ChatWatch`、`ToolPreview` 与遥测计算单源输出，页面零重复折叠。
- **统一 `AgentSession` + 同事务记汇报**：避免平行进程栈，工单汇报按 `(session, run)` 去重并在重启补投。

## 还没做的

- `codebuddy`/`qwen`/`qoder` 与付费外部 CLI 的实网计费和跨版本恢复验收。

## 怎么验证

- `cargo test -p vibevalley-oar`、`cargo test -p vibevalley-server --test session --test mcp --test multi_helper`、`just rust-loom`。
