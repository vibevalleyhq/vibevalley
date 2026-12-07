# 工单

工单（`Issue`）记录一件活从创建到关闭的全周期。`repo` 仅为可选上下文提示（可留空用于无目录任务）；服务端不代管 Git 分支、worktree 或合并，交付由 Agent 自治并回写多态 `DeliveryReceipt`（`pull_request`/`commit`/`note`/`answer`）。

## 状态和用语

界面词以 `crates/core/locales/zh/shared.json` 为准（[话放在哪](docs/subsystems/foundation.md#话放在哪)），固定术语见 [用语表](docs/README.md#用语)。写库 `status` 仅接受 `backlog`/`todo`/`done`/`canceled`，`in_progress` 与 `in_review` 由在场会话或 `lastRun` 实时派生；展示阶段 `stage` 与可执行动作 `stage.acts` 由 `crates/core` 纯函数 `issueStageOf` 计算。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 工单状态流转、父子依赖（`parent`/`blockedBy`）、排位与排队派活 | 会话执行与轨迹（[帮工](docs/subsystems/session.md)） |
| 起草（`refine`）、只读审查/协作者派发、验收表挂载与打回意见 | 仓库只读发现（[仓库](docs/subsystems/repo.md)）、档案与农机（[档案和农机](docs/subsystems/agent.md)） |
| 工单讨论路由（`IssueChat`）、多态 `DeliveryReceipt` 归档与定时任务（`Cron`） | 频道受众与环路刹车（[频道](docs/subsystems/channel.md)）、PR 轮询（[PR 与分支发布](docs/subsystems/pull.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/issue/`、`crates/server/src/orchestration/` | `Board` 建单/评论/排队/收单（零 `agent`/`runtime`/`v_agent`/`v_oar` 依赖，由 `ward.toml` `issue-domain-no-agent-runtime` 锁死）；L4 `orchestration/{issue_runtime_bridge,issue_execution,issue_chat}.rs` 承接运行时桥接与 Outbox 派单编排 |
| `crates/core/src/`、`crates/note/src/acceptance.rs` | 状态派生、合法挪动、DAG 依赖、提示生成与验收表纯规则 |
| `crates/server/src/cron/`、`crates/store-sql/src/service/{issue,cron}.rs` | 定时任务调度与双后端持久化 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`issue.*`、`cron.*`），CLI 为 `vibevalley issue ...`。

## 生命周期与流转

```mermaid
stateDiagram-v2
  [*] --> backlog: create / refine
  backlog --> todo: track (pure status, no auto-run)
  backlog --> in_progress: comment @agent / chat @#issue
  todo --> in_progress: comment @agent / chat @#issue / explicit start
  in_progress --> in_review: issue_report (no open questions)
  in_review --> todo: reject (findings)
  in_review --> done: user complete + DeliveryReceipt
  backlog --> canceled: close
  todo --> canceled: close
  in_progress --> canceled: close
  in_review --> canceled: close
```

## 模型和不变量

- **写意图、派生态，拖卡零副作用**：用户只写 `backlog`/`todo`/`done`/`canceled`；`backlog -> todo` 一律返回 `Move::Track`（纯改状态，不隐式启会话）；仅用户可将工单挪到 `done`，末轮 `failed` 禁止直接完成。
- **领域隔离与事件驱动解耦**：`issue` 领域层不直接调用 `agent`/`runtime`，仅通过同事务写入 `OutboxEvent::IssueAssigned`（`work.issue.assigned`）与 `OutboxEvent::IssueCommented`（`work.issue.commented`）通知 L4 编排层；运行时会话适配器由 `orchestration/issue_runtime_bridge.rs` 注入。
- **评论结构化 `@mention` 与异步派发解耦**：`IssueComment` 原生持久结构化 `mentions: Vec<ActorRef>`，写评论与入队 `OutboxEvent::IssueCommented` 同事务原子提交；L4 `IssueChat` 异步消费（兼容 Chat UI `@#<number>` 幂等 `send_key = "chat:<message_id>"`），并落实**防环路规则**（仅用户评论触发自动派发，Agent 评论内 `@mention` 只记录不自动唤起），每次派发写可审计的 `MilestoneKind::MentionDispatched` 活动记录。
- **先落单再派活**：即时派活先落库再启 `Session`，启动失败且干净时撤回；无并发空位时留 `todo`（`queued`），空位释放由 `Board::refresh_queue` 按看板顺序补派。
- **单轮结局只认 `issue_report`**：有效交回且无待答问题才进 `in_review`；提问/失败/中断保持 `in_progress`。
- **只读协同不抢主会话**：空闲/未开工时评论 `@<agent>` 直接派为主 worker；已有运行中主 worker 时，评论 `@<other_agent>` 以只读协作者加入（避免同工作区写冲突），进 `in_review` 时可按配额自动派 `ReadOnlyReview`（`PermissionMode::Plan`）。
- **隐藏验收表真源**：建单同步创建隐藏 `base` 验收表（`Issue.acceptanceNoteId`），派发后标准行锁定，`issue_report.checks` 按行 id 回写进度。
- **UI 模型零循环依赖**：`apps/mac/ui/features/issue/model/{cards,moves,overview}.ts` 单向收敛至 `cards.ts`（`apps/mac/ui` Tarjan `cyclicSCCs: 1 -> 0`）。

## 怎么走

1. **起草（`issue.refine`）**：把最近讨论、正文、验收标准交给 `refining` 只读会话，解析草稿写回正文与验收表；派发后正文、仓库、档案与验收标准行锁定。
2. **派活与协同**：评论 `@<agent>`、Chat UI `@#<number>` 或显式启动满足前置且有空位即启 `Session`，交回后由用户验收打回或完成。

### 完成和交付

用户挪到 `done` 时归档 `DeliveryReceipt` 并以 `SessionClose::Completed` 关在场会话，不做本地合并或 worktree 清理；`deliver: pull_request` 的已派发工单须具备 PR 凭据，开放 PR 合并/关闭后由 `Board::settle_pull` 结清。

## 定时任务

`Cron`（`cron` 表）是工单的时间触发器：支持 `once`/`every`/`daily`/`weekly`/五段 `cron`（带时区，8 年内无触发点拒建）；实时推算 `nextRun`，开机合并补跑一次；主助手后台创建非「不派帮工的 `once`」时置 `pending: true` 进收件箱 `cron-ask`（[核心状态](docs/subsystems/core.md#收件箱)）等用户审批。

## 观察执行

`GET /api/v1/issue/watch/:id`（CLI `issue watch`）先订实时事件再补最近保留轨迹，缓冲与心跳同其余 SSE 流（[SSE 流](docs/subsystems/core.md#sse-流和其余路由)），流断开不停会话。

## 为什么这样

- **控制面退出 Git 保姆层**：消除跨机器/容器状态漂移，原生支持无目录任务，只收敛 `DeliveryReceipt`。
- **原生父子工单替代独立计划服务**：复用看板、提问与 DAG 阻塞，省去平行表与面板。
- **状态存意图、阶段纯派生**：会话崩溃不致库状态卡死，完成结论与交付形态解耦。

## 还没做的

- 工单详情讨论、里程碑与轮次合为单一活动流：`#49`；Hub/Machine 解耦与按空间隔离：`#36`。

## 怎么验证

- `cargo test -p vibevalley-server --test suite issue_board::`、`cargo test -p vibevalley-core`、`just rust-health`、`just audit-hotspots`。
