# 工单

一件活从创建到关闭是一张工单（`Issue`）：
- `repo` 仅作为给 Agent 的可选上下文提示（可留空用于无目录问答、调研或笔记任务）；服务端彻底退出 Git/Worktree 保姆层，分支隔离、验证与 PR 交付全权交还 Agent 自治，工单只接收并持久化结构化多态交付凭据 `DeliveryReceipt`（`pull_request` / `commit` / `note` / `answer`）。帮工 `Session` 可换人，工单 ID 不变。
- 工单分**聊清楚**、**安排活**、**完成**三段，在农场里画成一块地。

## 状态和用语

每个取值在界面上叫什么，以词典 [shared.json](crates/i18n/locales/zh/shared.json)（英文在 `crates/i18n/locales/en/shared.json`）为准，前后端共用，这里不抄（[话放在哪](docs/subsystems/foundation.md#话放在哪)）。种地隐喻词仅用于像素农场与游戏模块，由 `scripts/docs/stale-names.ts` 检查；固定术语（问题、验收意见、改动、子工单、空位）见[用语表](docs/README.md#用语)。

| 层级 | 字段 | 取值 | 来源 |
|---|---|---|---|
| 流程状态 | `status` | `backlog`、`todo`、`in_progress`、`in_review`、`done`、`canceled` | 用户设置存库；`in_progress` 与 `in_review` 从在场 `Session` 或 `lastRun` 派生 |
| 展示阶段 | `stage.state` | `draft`、`queued`、`working`、`asking`、`reviewing`、`stuck`、`done`、`canceled` | `issueStageOf` 实时计算 |
| 受阻原因 | `stage.stuck` | `conflict`、`failed`、`interrupted`、`quiet` | `issueStageOf` 实时计算 |
| 可执行动作 | `stage.acts`、`lead` | `start`、`answer`、`reject`、`complete`、`acknowledge`、`resolve`、`resume`、`cure`、`tell`、`stop`、`close`、`reopen` | `issueStageOf` 计算，自带点击后发送的请求参数 |
| 完成交付 | `delivered`、`deliveryReceipt` | `delivered`: `merged`、`pull_request`、`submitted`、`kept`、`none`；`deliveryReceipt`: `pull_request` / `commit` / `note` / `answer` | 完成关单或帮工通过 `issue_report` / `issue_update` 回写（[完成和交付](docs/subsystems/issue.md#完成和交付)） |
| 取消原因 | `canceled` | `dismissed`、`lost`（工作目录丢失） | 取消关单时写入 |
| 单轮结局 | `Run.outcome` | `completed`、`failed`、`interrupted` | 单次 `Run` 结束时写入 |
| 会话阶段 | `Session.phase` | `working`、`done`、`failed`、`resting`、`closed` | 会话生命周期更新 |

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 工单模型、状态派生、原生父子依赖（`parent` / `blockedBy`）与合法状态流转 | 会话如何跑一轮、轨迹日志记录（[帮工](docs/subsystems/session.md)） |
| 起草（`refine`）：派帮工只读看代码或上下文生成草稿并写回工单 | 仓库只读发现与桌面侧栏 Git 状态（[仓库](docs/subsystems/repo.md)） |
| 派活、排队重试、拆分子工单（`split`）、换人、重开与取消 | 档案选择算法（[档案和农机](docs/subsystems/agent.md#模型和不变量)） |
| 验收、打回意见、问题清理与验收表（按行 id 自评、人工验收与 before/after 证据，[验收表](#验收表)） | 频道受众计算、环路刹车与持久投递表（[频道](docs/subsystems/channel.md)） |
| 一件活的路由（[蓄水池和路由](#蓄水池和路由)）：`issue.comment.create`、工单开串与单轮汇报、`issue.report` 补投、按工单异步投递 `Board::tell_message`、派活队列与每张工单的各轮 | 帮工席位清理、删频道守卫与私聊帮工（[帮工](docs/subsystems/session.md)） |
| 完成与交付：接收并持久化多态 `DeliveryReceipt`、按 `deliver` 校验 PR 凭据、关闭会话与工单 | 农场地块渲染（[农场的皮](docs/subsystems/farm.md)）；分支/`git worktree` 创建、合并与冲突解决（由 Agent 自治） |
| 定时任务（[定时任务](#定时任务)）：规格、到期、补跑与用户点头，每个定时任务固定一张工单 | 会话生命周期（[帮工](docs/subsystems/session.md)）；本地仓库发现与 diff 查询（[仓库](docs/subsystems/repo.md)）；分支发布与 PR 轮询（[PR 与分支发布](docs/subsystems/pull.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/issue/board/mod.rs` | `Board`：建单、挪状态（`move_to` / `move_with_receipt_async`）、对帮工说话（`tell`）、叫停、排队（`refresh_queue`）、交付收单（`complete_for_issue_async`）与取消；不含任何 `vibevalley_git` 或 worktree 逻辑 |
| `crates/server/src/issue/acceptance.rs`、`crates/note/src/acceptance.rs` | 建单时建验收表并嵌进正文、派发前替换标准行、读表给派活说明与审查；表的列、锁定、按行写与进度是纯函数 |
| `crates/server/src/issue/edit.rs`、`family.rs`、`refine.rs` | 改字段、删单、验收（`edit`、`remove`、`review`）；纯 DAG 父子拆单（`split`）；起草（`refine`）和读回草稿 |
| `crates/store-sql/src/service/issue.rs` | 工单持久化与多态 `DeliveryReceipt` 编解码（与 `delivery_evidence` 同列兼容存储，同时支持 SQLite 与 PostgreSQL） |
| `crates/execution/src/runtime/session/engine.rs`、`runs.rs` | 帮工与每一轮（支持 `cwd: Option<PathBuf>` 无目录启动）：见 [帮工](docs/subsystems/session.md) |
| `crates/core/src/status.rs`、`moves.rs` | 状态派生、展示阶段与可执行动作；合法挪动（`status_move`），投影成 `Issue.moves`：每个可去的状态和这次挪动算哪种 `IssueMove`，看板拖放只读它、不自己判断 |
| `crates/core/src/deps.rs`、`refine.rs`、`brief.rs`、`pr.rs` | 父子依赖与 DAG；起草的提示与读回；对帮工说的话；PR 的纯规则 |
| `crates/server/src/issue/mod.rs`、`chat.rs` | `issue.*` 端点（含 `issue.comment.create`）与 `IssueChat`：经异步 `EventBus`（`issue-watch`）开串/续串（`open_threads`、`handed_on`）、单轮贴汇报与 `issue.report` 重放，并按工单串行异步消费 `Chat::dispatches()` 调用 `Board::tell_message` |
| `crates/work/src/cron/`、`crates/core/src/cron/mod.rs` | 定时任务：增删改与到期（`server.db` 的 `cron` 表，`issue_id references issue(id) on delete set null`，经 `Board::use_cron_of_issue` 投影）；时间规格与 `next_run` |

接口见 [capabilities.md](docs/reference/capabilities.md)（`issue.*`），CLI 命令为 `vibevalley issue ...`。

## 模型和不变量

- **生命周期统一走 `setStatus` 状态机**：用户只能将工单移至 `backlog`、`todo`、`done`、`canceled`；`in_progress` 与 `in_review` 从在场会话实时派生。
- **核心状态保留活跃与近期工单**：全量工单收拢进单张 `issue` 表（内嵌 `delivery_evidence` 与 `queued_words` 列，工单编号走共享 `seq_counter`，建表与查询位于 `crates/store-sql/src/db/{schema,queries,generated}/work_issue.*`；`PutIssue` 使用 `ON CONFLICT(id) DO UPDATE` 避免清空 `cron`、`pull`、`artifact` 的 `ON DELETE SET NULL` 外键；`Issue.cron` 与 `Issue.pull_request` 由各自模块经 `Board::use_cron_of_issue`、`Board::use_pull_of_issue` 同步投影，不在 `issue` 表存冗余列）；`SpaceState.issues` 保留未关工单及最近关闭的 50 张工单（含子工单，`keepClosedIssues`）。
- **写操作收敛为「挪状态」与「说话」，建单与留言规则内聚在 `Issue`**：流转调 `issue.status.update`，评论调 `issue.comment.create`。`Board::create` 收拢仓库推导、父单继承与派发；端点和工具只做解码与格式化。
- **看板挪一张工单只写一行**：`edit`（`issue/edit.rs`）在相邻两张未派发工单的 `rank` 之间取中值（排在两端时加减 1024），一次 `UPDATE`、一次发布；间距用完或超出 ±2,000,000,000 时才在一个事务里按 1024 的步长重排全部未派发工单。
- **引用解析统一在服务内完成**：接口支持传入 `#41`、`41`、工单 id（如 `i41`）或曾执行该工单的 `Session` ID。`IssueRef::parse`（`crates/protocol`）是唯一的读法：去掉空白和前导 `#`，余下的串与工单 id 原样比对，只有规范十进制数（`41`，不含 `041`、`issue-41`）才再按编号比对；服务端的 `find_issue_by_ref`、MCP 资源与工具，以及桌面笔记里的工单引用（经 `vibevalley/rich` 的 `parseIssueRef`）都用它。
- **作用域只有一份定义**：`IssueScope`（`all`、`active`、`backlog`、`review`、`closed`）在 `crates/protocol` 定义成员，`active` 即未关闭的全部状态，与不带状态的 `issue.list` 相同；生成的 `ISSUE_SCOPE_STATUSES` 给桌面工具栏与手机筛选共用，两端按 `IssueScopeValues` 的顺序给出全部作用域。
- **先建工单身份，再派帮工**：即时派活先写 `issue` 表拿编号再开 `Session`，启动失败且工作区干净时撤回新单，已有改动则保留现场。
- **授权边界 `Mandate`**：工单绑定不可变的 `originTriggerId`，助手建单附言硬限 30 词；仅当 `autoSubmitPr` 为真时允许自动提 PR，`maxBotReviewRounds` 限制自动响应评审轮数。
- **单轮结局只认结构化 `issue_report`**：帮工通过 `issue_report` 提交状态、问题、`checks`（按验收表行 id）、`answer`、记性与 `prSubmit`，不解析自由正文。
- **执行情况与生命周期分开**：提问、失败、中断及未明确交回的休息会话保持 `in_progress`，`stage` 提供回答、重试、继续动作；有效交回且没有待答问题才进入 `in_review`。看板、详情与 CLI 都读取同一投影；CLI 的 `issue show --watch` 在提问或受阻阶段也返回，stderr 同时给出生命周期和阶段。
- **PR 状态轮询与同轮评审归并**：由独立模块 `issue/pull` 承担（[PR 与分支发布](docs/subsystems/pull.md)），`pull` 表及 `pull.known_events` JSON 列记录开放 PR、CI 指纹与同轮机器人评审去重（`bot_round_key`）；状态变为 `merged` 或 `closed` 时自动清空 `known_events` 并通知 `Board::settle_pull_async` 结清工单。
- **交付物类型 `deliver` 与多态交付凭据 `DeliveryReceipt`**：`deliver` 声明期望交付形态（`change`、`pull_request`、`branch`、`answer`）；帮工可在 `issue_report` / `issue_update` 中回写多态 `DeliveryReceipt`（`pull_request { url, number, branch, summary }`、`commit { sha, branch, summary }`、`note { note_id, title, summary }`、`answer { summary }`），用户关单（`issue.status.update` → `done`）时亦可补充或覆盖凭据。
- **原生父子工单与纯 DAG 依赖**：通过 `parent` 与 `blockedBy` 表达任务拆解与前置依赖阻塞，允许无仓库工单拆单；服务端不做父子分支自动合并或文件冻结，各子工单由执行会话自治交付各自凭据。
- **统一单向关联层 `entity_link`（非阻塞、多项目与讨论串挂载）**：工单与关联工单（`related` 按 `min(A, B) -> max(A, B)` 规范单行存储、`duplicate`）、多项目归属（`primary_project` 主槽位 + 0..N 个 `in_project`，聚合水合到 `Issue.projects`）、按需主讨论串（`primary_thread`）、野生频道挂载（`discusses`）以及 Agent 发现边（`origin = 'agent'` 且附必填 `reason`）统一存储在 `entity_link`（`EntityLinkService`）中；结构硬依赖 `parent` 与 `blocked_by` 仍留在 `issue` 表。
- **已完成只由用户点头**：单轮 `completed` 只进 `in_review`，助手或自动审查 `issue_review` 通过只记 `reviewedAt`；最后一轮为 `failed` 时禁止挪到 `done`。
- **多帮工只读协同**：
  - **自动审查（`in_review`）**：非自研或非自查工单进入 `in_review`（`reviewedAt` 为空且未暂停）时，若存在已启用的 `reviewer` 档案且 `mandate.maxBotReviewRounds` 仍有额度，自动以只读模式（`RunMode::ReadOnlyReview`、`PermissionMode::Plan`、屏蔽写工具）派发审查会话；审查员仅可读取工单与改动（`issue_diff_get`）并调用 `issue_review` 通过或附 `findings` 打回，不可修改代码，不写 `assignments`；轮次状态持久化在 `issue.auto_review` 列。
  - **工单串 `@<agent>` 只读协同**：工单讨论消息解析 `@<agent>`（忽略邮箱/代码块内符号），将匹配的非主执行档案以只读协同会话（`RunMode::ReadOnlyCollaborator`）接入同一上下文检查并回贴汇报，不唤醒、不打断也不抢占主执行会话与串主权。

## 怎么走

**起草（`issue.refine`）**

1. 用户对 `backlog` 工单发一句话，服务端按当前指派、仓库历史或 `chooseAgent` 选定帮工档案。
2. 将用户输入写入同一工单串；最近 40 条讨论（最多 24,000 字符）、当前正文、验收表的标准行及问题一起交给 `refining` 会话。若工单带本地仓库提示则以该目录作为只读上下文，否则以无目录模式启动，不创建 worktree，不进 `issue_assignment_execution`。
3. 帮工返回草稿 JSON 块（标准在 `acceptance` 字段）与问题；服务端解析写回工单，标准替换验收表的标准行，并在工单串展示整理后的需求，随后关闭起草会话。
4. 用户确认派发时，当前正文和验收表（每行带行 id）进入执行说明。执行后不能直接编辑正文、仓库或帮工，验收表的标准行锁定（结果、证据、对比照常可写，可加补充行）；标题、优先级、交付方式与 `deliveryReceipt` 关单前都能改；补充与退回意见进入同一工单串，不静默替换目标。

**派活与排队（`issue.status.update` → `todo`）**

1. 挪到 `todo` 时排进队；若传入新 `agent` 则先换人。
2. 若前置依赖已满足且有空位，立即启动 `Session` 并开启工单串。
3. 若无空位，工单留在 `todo`（`stage: queued`）；`Board::refresh_queue` 在空位释放时按看板顺序自动补派；对排队工单说的话随它一起交给帮工。

### 完成和交付

用户将工单挪到 `done` 时，服务端只记录最终多态 `DeliveryReceipt` 与 `delivered` 标记并关闭活跃会话，不再执行服务端本地合并或 worktree 清理：

1. **多态凭据归档**：合并本次请求附带的 `deliveryReceipt` 与工单上已有的 `deliveryReceipt`；`commit` 凭据同步写入 `delivery_evidence.merged_commit`。
2. **PR 交付校验（`deliver: pull_request`）**：已派发且 `deliver: pull_request` 的工单，需具备 `Issue.pull_request` 或 `DeliveryReceipt::PullRequest` 方可完成；未提供时返回 `server.issue.deliveryNeedsPr`。
3. **交付落点（`delivered`）**：根据凭据类型与 PR 状态自动落为 `pull_request` / `submitted` / `merged` / `kept` / `none`，并在同一流程中以 `SessionClose::Completed` 关闭在场帮工会话。
4. **PR 轮询结清**：`issue/pull` 每 `github.pr_poll_seconds` 秒轮询开放 PR；合并或关闭时调用 `Board::settle_pull` 结清关联工单并补全 `DeliveryReceipt::PullRequest`（[PR 与分支发布](docs/subsystems/pull.md)）。

**跟 PR**：由独立模块 `issue/pull` 承担（`refresh`、`poll`、`snapshot`，见[PR 与分支发布](docs/subsystems/pull.md)）。

### 验收表

验收标准只存在一张表里：每张工单建单时（含拆单的子工单与新手工单）带一张 `base` 子笔记「验收表」，`Issue.acceptanceNoteId` 指向它，正文「验收标准」一节嵌着它；`Issue.acceptance` 是表的进度（通过、不通过、待验、不适用、总数），由 `crates/core` 的 `acceptance_progress` 从表算出、随表的每次写入记到 `issue` 行，看板卡片与详情表头读它。列、预设与锁定规则见 [笔记 · 验收表](docs/subsystems/note.md#511-验收表工单验收的唯一真源)。

- **建单与起草**：`IssueRequest.acceptance`（字符串列表）是表的第一批标准行，`acceptancePreset` 选通用或 UI 走查；派发前 `IssueUpdate.acceptance` 与起草的 `acceptance` 替换标准行，文字相同的行保留行 id 与结果。
- **派活说明**：`vibevalley_core::prompts::issue_brief` 在正文后列出全部行（`- r1 [标准] …`），正文里的嵌入行不进说明；自动审查与结果评分读同一张表。
- **回写**：帮工的 `issue_report.checks` 按行 id 写结果、证据和对比；`vv_issue_evidence` / `vibevalley issue evidence` 把截图挂到某行 before 或 after；工单讨论里贴的图片可在消息下「设为改前图」挂到某行；人在详情页直接改表，或点「开始走查」逐行看对比并用 P / F 写结果。派发后标准行锁定，由服务端拒绝。
- **没有兼容**：`criteria` / `checks` 已从契约、表结构（迁移 `m20261202_100001_issue_acceptance_table` 删列）、工具与页面删除；迁移前的工单没有验收表（`acceptanceNoteId` 为空）。

### 蓄水池和路由

Rust 版由频道的纯策略（`channel/dispatch.rs`）在写消息时同步落盘 `channel_delivery`，L4 编排层的 `IssueChat`（`crates/server/src/orchestration/issue_chat.rs`）按工单独立异步消费 `Issue` 与唤醒的 `Session` 投递，连同该会话早前待发消息经 `Board::tell_message` 交给工单的帮工（干活中插进这一轮，歇着就开下一轮；排队中随工单一起交出），成功后结算投递并记 `mark_seen` + 👀。定时任务到期时由 `orchestration/cron.rs` 准备它固定的那张工单并 `tell`。

### 详情与讨论

详情显式展示当前需求、验收表（正文里的嵌入处画成可编辑的整张表，表头是进度）、交付结果和讨论记录。讨论使用 Channel 的工单串，换人、重试、退回不更换历史来源；`issue.conversation.get` 查询持久化的串位置，消息分页读取并订阅更新。执行轨迹只在展开时加载，不进入讨论消息。

PR/MR 创建或更新后在串内记录真实链接；关联保存在 Issue，消息以工单和 URL 构成的 `sendKey` 持久化去重，提交与轮询串行。完成后的 PR 状态继续更新，但不触发工作区清理。完成按钮统一表达验收，实际交付行为由服务端按 `deliver` 判定。

详情里的 GitHub 卡片来自 `issue.github.list`：服务端收集工单自己的 PR、PR 交付凭据，以及说明和正文笔记里出现的 github.com PR 与 Issue 链接，按 URL 去重（交付优先），再用 `gh` 补标题、状态、分支、增删行数和 CI 结果（缓存 60 秒）；没有 `gh` 或离线时只带仓库、编号和链接。页面只负责展示：交付来源的卡片放在「交付结果」里，并代替同一个 PR 的交付凭据；提及来源的卡片放在其后的「GitHub」分组；点卡片在浏览器打开。

看板拖放不拦用户：除了「已经是这个状态」和「正在起草时开工」，任何卡都能拖到任何列。拖进待办时，有负责人才算开工（`start`）；没有负责人或负责人是外部接入的队友，只换列（`track`），等派了人再开工。这一轮失败的工单也能直接拖到完成或取消。唯一保留的验收门槛是交付方式为 PR 的工单：已派过活又没有 PR 时，完成需要在关闭确认里附交付凭据，否则拖到取消。带着活跃会话或子工单的卡拖到完成或取消，先弹关闭确认；其他卡直接落下。

建单、改字段、挪状态、起草和看改动的规则由 `work/issue` 的带类型函数提供；HTTP 端点和助手工具调用同一份函数，工具不经 Hub 再调工单接口。

状态的显示名只有一处：`shared.status.<status>`，下拉、列头、胶囊、筛选和命令面板都读它；`vpx scripts/gen/i18n.ts check` 拦住任何按全部状态逐个命名的副本。新工单弹窗第一行显示并可改状态与优先级，从列头「+」进入时预填该列状态，建好后按同一状态迁移落位。标签建议来自服务端：`BoardSummary.tags` 按使用次数、再按最近使用排序（`crates/core` 的 `ranked_tags`），页面只按输入过滤并提示新建。筛选多一个负责人维度（地址里的 `owner`：`me` 是本机用户，其余是 `kind:id`），属本地界面状态，在页面过滤；命令面板「此页」的「只看我负责的」就是 `/issues?owner=me`。

### 视图展示槽位与统一 DisplayMenu

看板切片的 `boardSummary` 总是存在：卡片种类、泳道、预览与排期跨度只读 `BoardIssueSummary` 与 `BoardSummary.schedule`（`crates/core` 的 `board_summary` 与 `schedule.rs`）；`issue.history.list` 的每一行也带同一投影（`IssueHistory.summary`），所以「显示更早」的已关闭工单不靠页面推算。用户该回答什么在 `IssueStage.prompt`，随每张工单的 `stage` 一起下发。甘特图拖动后在本地保留拖到的跨度，直到服务端下发下一份排期。

工单页面（`apps/mac/ui/features/issue`）通过单一持久化的 `BoardLook`（`model/display.ts`，键 `vibevalley.board.look`，经 Zod `orFallback` 向后兼容缺省/局部历史配置）统一驱动四种视图（`board`、`list`、`timeline`、`calendar`），由工具栏右上角 `DisplayMenu`（`views/DisplayMenu.tsx`）集中托管排版与字段开关，工具栏仅保留作用域、搜索、属性筛选与视图切换：

- **分组与层级**：`groupBy`（`none` / `repo` / `owner` / `agent` / `priority` / `parent`）在看板与列表间共享泳道/折叠组；`grouping`（`status` / `repo` / `agent` / `none`）用于 `groupBy === "none"` 时的列表分组；`hierarchy`（`all` / `top_level` / `parents_only`）控制子工单展开或折叠到父卡内行。
- **排序与密度**：`ordering`（`manual` / `priority` / `updated` / `created`）与 `density`（`comfortable` / `compact`）同步调节看板卡片/列距、列表行高（`min-h-9.5` vs `min-h-7.5`）、甘特图行高（`38px` vs `30px`）及日历格高度。
- **固定展示槽位（`fields.*`）**：`number`（`#N`）、`priority`（`PriorityMark` / 优先级圆点）、`repo`（仓库标签）、`owner`（`OwnerMark` 负责人头像）、`agent`（`CardFace` 执行角色与未指派提示）、`tags`（`TagPills`）、`dates`（紧凑截止/计划日期与列表更新时间）、`progress`（`ProgressMark` 子工单/标准进度）与 `preview`（看板附件/对比缩略图），默认全开并支持一键重置（保留当前视图标签）。
- **无整卡悬停浮层**：看板卡片与列表行容器不挂载整段详情悬停气泡，仅保留状态、附件计数、依赖与父单等字段级微提示；Quick-Peek 顶栏状态徽标与详情侧栏共享 `cardStatusLabel` / `todoStatusLabel`（需求池草稿统一显示「草稿」）。

## 和谁打交道

- **帮工（oar 和档案）**：`Runtime` 经 `SessionDriver`（`crates/execution/src/runtime/session/driver.rs`，服务端给的是 `crates/server/src/agent/drive.rs`）把指派的档案变成农机和参数，在可选 `cwd`（或无目录模式）里跑一轮；轨迹由 `crates/execution/src/runtime/session/journal.rs` 记。
- **频道、助手、工具**：`IssueChat` 订阅频道的 `Chat::dispatches()` 与 `Hub` 的异步 `EventBus`（`issue-watch`）维护工单串、汇报与 `Board::tell_message` 投递；助手和帮工的工单工具在 `crates/server/src/agent/tool/issue.rs`。
- **仓库（`crates/work/src/repo/`）**：仅用于可选仓库提示解析与按需只读 diff 查询；`crates/server/src/issue/**` 与 `crates/execution/src/runtime/**` 零 `vibevalley_git` 依赖。

## 为什么这样

- **控制面退出 Git/Worktree 保姆层，Agent 全权自治**：服务端不再替 Agent 创建/清理 worktree 或自动合并分支，消除跨机器/容器状态漂移，同时原生支撑无仓库、无目录的调研、笔记与守护任务；工单只收敛结构化多态 `DeliveryReceipt`。
- **大活拆成原生父子工单，不设独立的计划服务**：子工单直接复用普通工单的看板、提问与 DAG 阻塞，省去平行的计划服务、表和面板。
- **状态只存用户意图，展示阶段与按钮由纯函数派生**：`in_progress`、`in_review`、`stage` 和 `acts` 实时算出，帮工崩溃不会导致库状态卡死。
- **完成结论与交付凭据解耦**：将 `done`/`canceled` 与 `delivered` / `deliveryReceipt` 分离，使 PR、本地提交、笔记与调研结论共用一套状态机。

## 还没做的

- 工单详情的讨论、里程碑、步骤与轮次合为一条活动流：`#49`。
- Hub/Machine 解耦与按空间隔离：`#36`。

## 怎么验证

- `crates/server/tests/issue_board.rs`、`crates/server/tests/multi_helper.rs`：从待办到合并、失败与修、提问、中断续上、取消、排队与空位、按仓库的上限、重启接续、冲突、检查失败退回、调研单、留分支、没动静，以及自动只读审查、讨论 `@<agent>` 只读协同与 Hoe Handoff 单写锁交接。
- `crates/server/tests/issue_family.rs`：父子拆单、验收子工单与冻结文件、起草。
- `crates/server/tests/issue_edits.rs`：改字段、排位与删单。
- `crates/server/tests/issue_acceptance.rs`、`crates/note/src/acceptance.rs`：验收表随建单建出并嵌进正文、派发后标准锁定、`issue_report` 按行写、证据挂到 before/after、看板带进度。
- `crates/server/tests/issue.rs`、`crates/server/tests/cron.rs`：经端点走一张工单；定时任务的增删、拒绝与到期。
- `crates/core/src/core.rs`、`crates/core/src/tests_round2.rs` 与 `crates/core/tests/projection.rs`：状态派生、挪动、切片投影与依赖的纯函数。
- `apps/mac/ui/app/scenarios.test.tsx`、`apps/mac/ui/app/interactions.test.tsx`：工单多密度看板、详情与核心写路径防回归测试（`nsh/test`）。

## 定时任务

定时任务（`Cron`，存在 `server.db` 的 `cron` 表，`issue_id references issue(id) on delete set null` 并建 `cron_by_issue` 索引，经 `Board::use_cron_of_issue` 投影到 `Issue.cron`）是工单的时间触发器：每次到期，更新运行时间，随后准备它固定的那张工单（最近建的那张，或重开，或新建），交给帮工，或在它的频道交给助手。接口见 [capabilities.md](docs/reference/capabilities.md)（`cron.*`，其中 `cron.update` 仅对用户与 `remote` 开放），服务端在 `crates/work/src/cron/`（`mod.rs`、`db.rs`）与 `crates/store-sql/src/db/{schema,queries,generated}/work_cron.*`，时间规则在 `vibevalley-core::cron`。

- **五种时间规格（`CronWhen`）**：`once`、`every`、`daily`、`weekly` 与五段式 `cron`（`once` 跑完自动关闭）；每项携带 IANA 时区或偏移量，缺省取本机时区；8 年内无合法触发时刻的表达式（如 2 月 30 日）直接拒绝。
- **下次运行时间不落库，实时从 `last_run` 推导**：`nextRun` 计算严格晚于 `last_run`（未运行过则取创建时间）的下一个匹配分钟；夏令时跳过的时刻顺延，重复的时刻取第一次；重新开启已关闭的周期任务时将 `last_run` 设为当前时间，不补跑关闭期间的时刻。
- **助手非当轮授权创建的周期或派工任务须等用户同意（`needsOK`）**：用户创建、或助手在含用户原话的当轮（`Actor.forUser` 为真）创建的任务立即生效；助手在后台回合自行创建时，仅「不派帮工的 `once` 回头看」直接生效；其余存为 `enabled: false, pending: true`，在收件箱（[核心状态](docs/subsystems/core.md#收件箱)）生成 `cron-ask` 待用户点击同意。
- **一个定时任务固定复用一张工单**：未指定帮工档案时指派给所属频道助手；指定帮工档案时必须同时指定仓库。
- **扫描与补跑**：开机后定时筛出 `next_run <= now` 的已启用任务（错过多次只合并补跑一次）。
- **为什么一个定时任务绑定一张工单**：避免高频任务淹没看板，让历次运行记录归集在同一条工单串下；

## 观察执行

`GET /api/v1/issue/watch/:id` 是本机的 SSE 观察流，CLI `issue watch` 使用它。路由（`crates/server/src/gateway/http/mod.rs`）只解析工单引用；`issue.watch` 订阅（`crates/execution/src/runtime/session/mod.rs`）先订阅实时事件，再读折好的工单和会话，补最近会话的保留轨迹。历史以批次发送（每批最多 241 条），实时发送 `SessionEvent`；新会话和进入交回阶段时补读历史，使尚未推送的末尾草稿也在退出前交出。`gap.before` 标明保留历史的起点；归档会话没有保留日志时发送不带 `before` 的 `gap`。`omittedSessions` 标明省略的较早会话数。

缓冲、心跳和积压断开和其余 SSE 流一样（[SSE 流](docs/subsystems/core.md#sse-流和其余路由)），客户端重连补读。客户端只按会话、事件 `seq`、`revision` 去重，不比较不同连接的 Core 帧序号；宿主重启不改变轨迹的持久序号。状态来自服务端；`IssueStageKind::wants_user`（页面读生成的 `ISSUE_STAGE_WANTS_USER`）、完成和取消决定 `settled`，CLI 不重新判断业务进度。观察流结束只释放队列与连接，不停会话。JSONL（`--json`）字段和退出方式见命令行 `vibevalley issue watch --help`（`crates/cli/src/domains/work/issue.rs`）。
