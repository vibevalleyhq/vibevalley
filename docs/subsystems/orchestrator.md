# 主助手

主助手（`Orchestrator`）是与用户直接对话的常驻编排 `AgentSession`（`SessionController::Daemon`、`cwd: None`、内置 `vibevalley` 环境）：接收需求、创建与指派工单、跟进进度并转告结果，不直接读改代码或跑命令。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 输入拼装（来源头、`situationDelta`、记忆增量、长汇报截断）、多主助手管理、共用业务工具集与用户授权门禁 | 唤醒刹车与队列（[帮工](docs/subsystems/session.md)）、对话循环与压缩（[自研 agent](docs/subsystems/brain.md)）、工单/频道业务（[工单](docs/subsystems/issue.md)、[频道](docs/subsystems/channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/agent/orchestrator/` | 常驻主助手封装、现状增量拼装、审批事务与评测落盘 |
| `crates/server/src/agent/{tool/,mcp/resource.rs}` | 共用业务工具（单处宽松解析）与 `vv://` 只读资源权限裁剪 |

接口统一走 `session.*`（见 [capabilities.md](docs/reference/capabilities.md)）。

## 编排与授权主线

```mermaid
flowchart LR
  Deliv["DeliveryRouter (Channel / Issue / Cron)"] -->|"wakes=true"| Mail["session_mailbox"]
  Deliv -.->|"wakes=false"| Passive["PassiveContext (drained next turn)"]
  Mail --> Orch["Orchestrator (Daemon Session)"]
  Orch -->|"ToolRouter + vv://"| Gate{"Route.user / Approval?"}
  Gate -->|"authorized"| Domain["Issue / Channel / Note / Media"]
  Gate -->|"needs confirm"| Appr["session.approval.{list,resolve}"]
```

## 模型和不变量

- **常驻 `Daemon` 与现状增量**：默认 `orchestrator` 不可删改，多主助手共用 `session*` 表；首轮或压缩后发完整现状，其余发变化行；非用户群聊超 800 字截断附地址，用户原话不截断。
- **路由归属**：未 `@` 他人消息、巡查与未指定执行人的定时任务归 `Channel.orchestrator`（缺省归默认主助手）；显式 `@`、私聊或指派工单归对应主助手。
- **代码硬拦未授权操作**：`Route.user` 仅当批次含用户原话时为真，拦截后台 `cron_create`（转 `pending`）与媒体生成工具；需确认工具挂起经 `session.approval.{list,resolve}` 单事务核对唤醒；`resource_read` 对执行会话裁剪为仅自身/父单/`blockedBy`/所在频道。

## 为什么这样

- **编排与对话循环分离、代码硬拦防注入**：循环与压缩交给 `crates/agent`，权限不靠提示词自觉，代码调研交 `deliver: answer` 工单保前缀缓存。

## 还没做的

- 授权分档 `#53`、`toolsets`/技能 `#52`、早报 `#48`。

## 怎么验证

- `cargo test -p vibevalley-server --test orchestrator --test participant_delivery --test mcp`。
