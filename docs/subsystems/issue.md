# 工单

工单（`Issue`）记录一件活从创建到关闭的全周期。`repo` 仅为给 Agent 的可选上下文提示（可留空用于无目录任务）；服务端不代管 Git 分支、worktree 或合并，交付由 Agent 自治，工单只接收多态交付凭据 `DeliveryReceipt`（`pull_request`/`commit`/`note`/`answer`）。执行会话可换人，工单 ID 不变；工单分「聊清楚」「安排活」「完成」三段。

## 状态和用语

界面文案以 [shared.json](crates/i18n/locales/zh/shared.json) 为准（[话放在哪](docs/subsystems/foundation.md#话放在哪)）；农场词只用于农场与游戏，固定术语见[用语表](docs/README.md#用语)。

| 层级 | 字段 | 取值 | 来源 |
|---|---|---|---|
| 流程状态 | `status` | `backlog`、`todo`、`in_progress`、`in_review`、`done`、`canceled` | 用户写库；`in_progress`/`in_review` 从在场会话或 `lastRun` 派生 |
| 展示阶段 | `stage.state` / `stuck` | `draft`/`queued`/`working`/`asking`/`reviewing`/`stuck`/`done`/`canceled`；`conflict`/`failed`/`interrupted`/`quiet` | `issueStageOf` 实时算 |
| 可执行动作 | `stage.acts`、`lead` | `start`/`answer`/`reject`/`complete`/`acknowledge`/`resolve`/`resume`/`cure`/`tell`/`stop`/`close`/`reopen` | `issueStageOf` 算，带请求参数 |
| 完成/取消 | `delivered`、`deliveryReceipt`、`canceled` | `merged`/`pull_request`/`submitted`/`kept`/`none`；`pull_request`/`commit`/`note`/`answer`；`dismissed`/`lost` | 关单或 `issue_report` 回写（[完成和交付](docs/subsystems/issue.md#完成和交付)） |
| 轮次/会话 | `Run.outcome`、`Session.phase` | `completed`/`failed`/`interrupted`；`working`/`done`/`failed`/`resting`/`closed` | 运行期更新 |

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 工单模型、状态派生、父子依赖（`parent`/`blockedBy`）与合法流转 | 会话执行与轨迹（[帮工](docs/subsystems/session.md)） |
| 起草（`refine`）、派活、排队重试、拆单（`split`）、换人、重开与取消 | 仓库只读发现与 Git 状态（[仓库](docs/subsystems/repo.md)）；档案选择（[档案和农机](docs/subsystems/agent.md#模型和不变量)） |
| 验收、打回意见、问题清理与[验收表](#验收表) | 频道受众、环路刹车与投递表（[频道](docs/subsystems/channel.md)） |
| `issue.comment.create`、工单串与单轮汇报、`Board::tell_message` 与[蓄水池和路由](#蓄水池和路由) | 席位清理与私聊（[帮工](docs/subsystems/session.md)） |
| 多态 `DeliveryReceipt` 归档、`deliver` 校验、关单与[定时任务](#定时任务) | 农场地块（[农场的皮](docs/subsystems/farm.md)）；PR 轮询（[PR 与分支发布](docs/subsystems/pull.md)）；分支/worktree 自治 |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/issue/board/mod.rs`、`{edit,family,refine,acceptance}.rs` | `Board` 建单/流转/`tell`/排队/收单/取消（零 `vibevalley_git`）；编辑/删除/验收/拆单/起草/验收表挂载 |
| `crates/note/src/acceptance.rs`、`crates/store-sql/src/service/issue.rs` | 验收表纯函数规则；双后端持久化与 `DeliveryReceipt` 编解码 |
| `crates/core/src/{status,moves,deps,refine,brief,pr}.rs` | 状态派生、合法挪动 `Issue.moves`、DAG 依赖、起草/派活提示与 PR 纯规则 |
| `crates/server/src/issue/{mod,chat}.rs`、`crates/work/src/cron/`、`crates/core/src/cron/mod.rs` | `issue.*` 端点、`IssueChat`（订阅 `EventBus` 与 `Chat::dispatches()`）；定时任务表与时间规格 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`issue.*`、`cron.*`），CLI 为 `vibevalley issue ...`。

## 模型和不变量

- **写状态收口在 `setStatus`**：用户仅可挪至 `backlog`/`todo`/`done`/`canceled`；`in_progress`/`in_review` 实时派生。`issue` 表用 `ON CONFLICT(id) DO UPDATE` 保全 `cron`/`pull` 外键，`SpaceState.issues` 留未关与最近 50 张已关工单。
- **排位与引用**：看板挪卡取相邻 `rank` 中值单行 `UPDATE`（越界 ±2e9 时事务重排，步长 1024）。引用统一走 `IssueRef::parse`（去前导 `#`，先比 id 再比规范十进制编号）。`IssueScope`（`all`/`active`/`backlog`/`review`/`closed`）单源于 `crates/protocol`。
- **先落单再派活与 `Mandate`**：即时派活先写 `issue` 再开 `Session`，启动失败且干净时撤回。`Mandate` 绑不可变 `originTriggerId`，主助手附言限 30 词，仅 `autoSubmitPr` 允许自动提 PR，`maxBotReviewRounds` 限自动评审轮数。
- **结构化 `issue_report` 与阶段分离**：单轮结局只认 `issue_report`（状态、问题、验收表 `checks`、`answer`、记忆、`prSubmit`）。提问/失败/中断保持 `in_progress`，有效交回且无待答问题才进 `in_review`；仅用户可将工单挪到 `done`，末轮 `failed` 禁止挪到 `done`。
- **原生父子 DAG 与 `entity_link`**：`parent`/`blocked_by` 留 `issue` 表（允许无仓库拆单）；`related`/`duplicate`/`primary_project`/`in_project`/`primary_thread`/`discusses` 与 `origin = 'agent'` 边收于 `entity_link`。
- **多帮工只读协同**：非自研单进 `in_review` 且 `reviewedAt` 为空时，有启用 `reviewer` 且未超轮数上限则自动派 `RunMode::ReadOnlyReview`（`PermissionMode::Plan`，禁写）只读审查；讨论串 `@<agent>` 派 `RunMode::ReadOnlyCollaborator` 回贴汇报，不抢占主会话。

## 怎么走

1. **起草（`issue.refine`）**：选定档案 → 把最近 40 条讨论（上限 24,000 字符）、正文、验收标准与问题交给 `refining` 只读会话（不建 worktree）→ 解析草稿 JSON 写回正文与验收表并关会话。派发后正文/仓库/档案与验收标准行锁定，标题/优先级/`deliver`/`deliveryReceipt` 关单前仍可改。
2. **派活与排队（`issue.status.update` → `todo`）**：前置满足且有并发上限空位即启 `Session` 并开串；无空位留在 `todo`（`stage: queued`），空位释放时 `Board::refresh_queue` 按看板顺序补派。

### 完成和交付

用户挪到 `done` 时，服务端归档 `DeliveryReceipt` 并以 `SessionClose::Completed` 关在场会话，不做本地合并或 worktree 清理：

1. 合并请求与工单已有 `deliveryReceipt`（`commit` 同步写 `delivery_evidence.merged_commit`）。
2. 已派发且 `deliver: pull_request` 须具备 `Issue.pull_request` 或 `DeliveryReceipt::PullRequest`，否则返回 `server.issue.deliveryNeedsPr`。
3. 按凭据与 PR 状态落 `delivered`（`pull_request`/`submitted`/`merged`/`kept`/`none`）。
4. `issue/pull` 按 `github.pr_poll_seconds` 轮询开放 PR，合并/关闭时调 `Board::settle_pull` 结清工单（[PR 与分支发布](docs/subsystems/pull.md)）。

### 验收表

每张工单建单时建隐藏 `base` 子笔记「验收表」（`Issue.acceptanceNoteId`），正文嵌入 `baseEmbed`；`Issue.acceptance` 存进度，随表写入同步更新。列与锁定规则见 [笔记 · 验收表](docs/subsystems/note.md#511-验收表工单验收的唯一真源)。派发前可替换标准行（同文保 id 与结果）；`issue_brief` 列出全部行供执行与审查；帮工经 `issue_report.checks` 回写，`vv_issue_evidence` 挂截图，派发后标准行锁定。旧 `criteria`/`checks` 列已删除，无兼容层。

### 蓄水池和路由

频道写消息时 `channel/dispatch.rs` 同事务写 `channel_delivery`；L4 `IssueChat`（`crates/server/src/orchestration/issue_chat.rs`）按工单串行消费，经 `Board::tell_message` 交帮工（运行中插话、歇着开新轮、排队随单交出）并结算 `mark_seen` + 👀。定时任务到期由 `orchestration/cron.rs` 准备固定工单并 `tell`。

### 详情、看板与视图

- **讨论与 GitHub 卡**：讨论复用工单串（`issue.conversation.get`），轨迹按需加载；`issue.github.list` 汇总 PR 凭据与正文链接（去重，交付优先），有 `gh` 时缓存 60 s 补元数据。
- **拖放与统一 `DisplayMenu`**：除同列与起草中开工外均允许拖放；带活跃会话/子单拖入关闭或 PR 单缺凭据时弹确认。`boardSummary` 与 `IssueHistory.summary` 由 `crates/core` 统一投影。前端用单一持久化 `BoardLook`（`vibevalley.board.look`）与 `DisplayMenu` 管 `board`/`list`/`timeline`/`calendar` 四视图的分组（`groupBy`/`hierarchy`）、排序、密度与 9 个展示槽位，无整卡悬停气泡。状态名统一读 `shared.status.<status>`，标签建议读 `BoardSummary.tags`。

## 和谁打交道

- **帮工**：`Runtime` 经 `SessionDriver` 在可选 `cwd` 跑轮次，`Journal` 记轨迹。
- **频道与工具**：`IssueChat` 订 `Chat::dispatches()` 与 `EventBus`；工具在 `crates/server/src/agent/tool/issue.rs`。
- **仓库**：仅做仓库提示解析与按需只读 diff；`issue/` 与 `runtime/` 零 `vibevalley_git` 依赖。

## 为什么这样

- **控制面退出 Git 保姆层**：消除跨机器/容器状态漂移，原生支持无目录任务，只收敛 `DeliveryReceipt`。
- **原生父子工单替代独立计划服务**：复用看板、提问与 DAG 阻塞，省去平行表与面板。
- **状态存意图、阶段纯派生**：帮工崩溃不致库状态卡死；完成结论与交付凭据解耦，统一多形态交付。

## 还没做的

- 工单详情讨论、里程碑、步骤与轮次合为单一活动流：`#49`。
- Hub/Machine 解耦与按空间隔离：`#36`。

## 怎么验证

- `crates/server/tests/{issue_board,multi_helper,issue_family,issue_edits,issue_acceptance,issue,cron}.rs`、`crates/note/src/acceptance.rs`。
- `crates/core/src/{core,tests_round2}.rs`、`crates/core/tests/projection.rs`；`apps/mac/ui/app/{scenarios,interactions}.test.tsx`。

## 定时任务

定时任务（`Cron`，`cron` 表，`issue_id` 外键 `ON DELETE SET NULL`，经 `Board::use_cron_of_issue` 投影）是工单的时间触发器：到期更新 `last_run`，准备固定工单（复用/重开/新建）交给帮工或频道主助手。

- **五种规格（`CronWhen`）**：`once`（跑完自关）、`every`、`daily`、`weekly`、五段 `cron`，带时区（缺省本机）；8 年内无触发点直接拒绝。
- **实时推算下次运行**：`nextRun` 严格晚于 `last_run`（或创建时间），DST 跳过顺延、重复取首次；重开不补跑关闭期间。
- **权限门禁（`needsOK`）**：用户或当轮受用户委托（`Actor.forUser`）创建立即生效；主助手后台创建仅「不派帮工的 `once`」生效，其余置 `enabled: false, pending: true` 进收件箱 `cron-ask`（[核心状态](docs/subsystems/core.md#收件箱)）等用户点头。
- **单工单复用与补跑**：未指定档案交频道主助手，指定档案须指定仓库；开机扫 `next_run <= now` 合并补跑一次，避免高频任务淹没看板。

## 观察执行

`GET /api/v1/issue/watch/:id` 是本机 SSE 流（CLI `issue watch`）：先订实时事件再补最近会话保留轨迹（每批最多 241 条），新会话或交回时补读历史；`gap.before` 标历史起点，`omittedSessions` 标省略会话数。缓冲、心跳与积压断开同其余 SSE 流（[SSE 流](docs/subsystems/core.md#sse-流和其余路由)）。客户端按会话、`seq`、`revision` 去重，`IssueStageKind::wants_user` 与关单决定 `settled`；流断开不停会话。
