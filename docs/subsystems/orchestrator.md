# 主助手

主助手（`Orchestrator`）是与用户直接对话的常驻编排 `AgentSession`（`SessionController::Daemon`、`cwd: None`、内置 `vibevalley` 环境）：接收需求、创建与指派工单、跟进进度并转告结果。主助手不读改代码、不跑命令，按 `role: "orchestrator"` 档案启动常驻，经进程内 MCP `ToolRouter` 挂载业务工具，共用 `session.*` 端点与流。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 输入拼装（来源头、时间、`situationDelta`、记忆增量、汇报摘要）、多主助手管理、共用工具集（`agent/tool/`）与用户授权门禁 | 唤醒刹车与队列（[帮工](docs/subsystems/session.md)）、业务执行（[工单](docs/subsystems/issue.md)、[频道](docs/subsystems/channel.md)）、对话循环与压缩（[自研 agent](docs/subsystems/brain.md)）、挑档案（[档案和农机](docs/subsystems/agent.md#模型和不变量)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/agent/orchestrator/{mod.rs,words.rs}` | `Orchestrator`（每档案一个持久 `vibevalley_agent` 对话、`execution.db` + `records/<id>.jsonl`）；来源头、现状增量与长汇报截断（提示在 `assets/orchestrator/prompts.json`） |
| `crates/server/src/agent/{tool/,mcp/resource.rs}` | 共用工具与单一宽松解析（`catalog.rs` + `assets/tools/descriptions.json`，按域拆为 `issue`/`chat`/`content`/`plan`/`memory`）；`resource_read` 解析 `vv://` 并按会话裁剪只读权限 |

接口统一在 [capabilities.md](docs/reference/capabilities.md) 的 `session.*`（`stop`/`compact`/`runCode`/`eval.create`/`approval.{list,resolve}`/`watch`）。

## 模型和不变量

- **常驻 `Daemon` 与统一信箱**：默认 `orchestrator` 不应删除或改角色；多主助手共用 `session`/`session_mailbox`/`session_event` 表。`DeliveryRouter` 经 `AgentAdapter` 投递至 `Orchestrator::deliver_channel_async`：`wakes: true` 写 `MailboxSource::ChannelOrchestrator` 并唤醒，`wakes: false` 持久追加 `MailboxSource::PassiveContext` 供下轮排空；忙时排队，下轮合并进同一现状窗口。
- **路由归属、现状增量与截断**：未 `@` 他人消息、巡查与未指定执行人的定时任务归 `Channel.orchestrator`（未设归默认主助手）；显式 `@`、私聊或指派工单归对应主助手。首轮或压缩后发完整现状，其余发变化行（过半重发全文）。首行标 `[来源：用户|群聊|工单|定时任务|巡查]`；非用户群聊超 800 字截断附地址，用户发言不截断。回复生成完毕整条落库并结算 `channel_delivery`；笔记共编走 3+1 目录化存储与 Loro 协同，指派给主助手的工单完成后进 `in_review`。
- **工具契约、授权与审批事务**：工具名/Schema 以 Rust 为准，宽松解析写一处，失败不执行。`resource_read` 只读，主助手可读全局，执行会话仅可读自身、父工单、显式 `blockedBy` 工单及所在频道。`Route.user` 仅批次含用户原话时为真，拦截 `cron_create`（后台存 `pending`）与媒体工具。需确认工具挂起任务，工作台与 CLI 共用 `session.approval.{list,resolve}`，单事务核对三 ID、写决定唤醒并清待批项（幂等，[审批端点](crates/server/src/agent/orchestrator/execution.rs) · [决策事务](crates/agent/src/extensions/governance.rs)）。

## 为什么这样

- **编排与对话循环分离、工具对齐协议、代码硬拦未授权操作**：`vibevalley_agent` 管循环与压缩；统一工具名消别名漂移；硬拦防提示注入；代码调研交 `deliver: answer` 工单以保前缀缓存。
- **待办与验证**：`#53`（授权分档）、`#52`（`toolsets`/技能）、`#48`（早报）；测 `crates/server/tests/{orchestrator,participant_delivery,mcp}.rs`（`session.eval.create` 落盘 `<home>/evals/<id>.json`）。
