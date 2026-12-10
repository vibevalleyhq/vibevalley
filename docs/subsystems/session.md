# 帮工

执行会话（`Session`）是「一个队友档案干一件活」的统一运行单元，由 `internal/agent/runtime/` 与 `internal/server/runtimebridge/` 管理：支持可选目录或无目录启动，经 `kit/oar` 驱动本机编码环境并记录轨迹，一次触发到一次汇报为一轮 `Run`，单个 `Session` 可跨越多次 `Run` 与重启。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Session` 生命周期（创建、插话/新轮、叫停、交接、离场）与统一持久收件箱 `session_inbox` | 受众计算与环路刹车（[频道](channel.md)）；Git 分支与 worktree（Agent 自治） |
| 轮次触发、结局、`issue_report` 汇报、工单并发上限（全空间 6、单仓库 3）与静默检测 | 工单状态机与拆单（[工单](issue.md)）、档案探测（[档案和农机](agent.md)） |
| 游标轨迹 `session_event` 推流、`/mcp` 令牌验签与多协议环境驱动（`kit/oar`） | 记忆存储（[记性](memory.md)）、远端/容器机器抽象（[运行机器](runtime.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/agent/runtime/`、`internal/server/runtimebridge/` | 会话运行时、持久信箱、轨迹与在线探测/会话桥接 |
| `kit/oar/` | 多环境驱动（Claude Code、Codex、Antigravity ACP、OpenCode/Grok/Kimi/CodeBuddy、Qwen/Qoder、`scripted`）、`kit/oar/acp` 与 `kit/oar/mcp` |
| `internal/store/session.go`、`internal/core/{chat_watch,tool_preview,trajectory_fold}.go` | 双后端会话持久化；Go 侧对话流增量折叠与工具预览 |

## 会话执行主线

```mermaid
flowchart LR
  Trigger["Issue / Direct / Workspace / Daemon"] --> Mail["session_inbox (idempotent queue)"]
  Mail --> Engine["Session Runtime + Generation Guard"]
  Engine -->|"local / remote / sandbox"| Oar["kit/oar Driver (Claude / Codex / ACP / SDK / VV)"]
  Oar -->|"events + usage"| Journal["session_event (cursor stream)"]
  Oar -->|"Bearer token"| MCP["/mcp -> issue_report / note / channel tools"]
  Journal -->|"Go ChatWatch fold"| Client["session.watch / issue.watch"]
```

## 模型和不变量

- **统一 `AgentSession` 与逻辑项目归属**：工单（`Board`）、逻辑项目（`Project`，支持 `0..N` 个可选 `Repository` 载体与零仓库会话）、私聊（`Direct`）、工作区直连（`User`）与常驻主助手（`Daemon`，无目录）共用 `Session` 与 `session.*`/`session.watch`，零平行进程管理器；仅工单会话占并发槽位（全空间 6、单仓库 3、静默 240 s）、进收件箱与农场。
- **统一持久收件箱**：所有频道投递、会话输入与 `PassiveContext` 统一落入 `session_inbox`，按 `idempotency_key` 去重、删消息按 `source_message_id` 同事务撤回；运行中插话，歇着开新轮。
- **只读与权限隔离**：只读审查与只读协作者以 `Plan` 禁写模式运行且不占并发槽；本地工单默认 `Bypass`（但 `ExitPlanMode`/`AskUserQuestion`/`InteractionRequested` 永不自动放行）；强隔离路由至 `RemoteMachine` / `SandboxMachine`。
- **统一落库与崩溃对账**：`session`/`session_run`/`session_inbox`/`session_event` 共用单调序号；重启将外部在途轮次记 `interrupted` 并标 `needsReconciliation`（主动叫停不标）。
- **用量与回放**：工单仅按根轮已报告 input+output token 结算（缺失省略 `spent`）；完整帧记录用于离线回放全部环境驱动。

## 为什么这样

- **经 `kit/oar` 收口多协议**：统一事件、插话、压缩与关闭语义（Antigravity 仅支持 `agy >= 1.5.0`）。
- **对话视图、工具预览与遥测只在 Go 折叠一次**：`ChatWatch`、`ToolPreview` 与遥测计算单源输出，桌面视图零重复折叠。
- **统一 `AgentSession` + 同事务记汇报**：避免平行进程栈，工单汇报按 `(session, run)` 去重并在重启补投。

## 还没做的

- `codebuddy`/`qwen`/`qoder` 与付费外部 CLI 的实网计费和跨版本恢复验收。

## 怎么验证

- `go test ./kit/oar/... ./internal/agent/runtime/... ./internal/server/runtimebridge/... ./internal/core/...`
