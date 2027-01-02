# 工单、定时与 PR 交付

管理工单（`Issue`）起草、拆单、派活、验收与完成，驱动定时任务（`Cron`）及 GitHub PR / GitLab MR 轮询。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 状态流转、泳道排位、`parent`/`blockedBy` 与 `triage` | 执行会话调度、并发上限与轨迹（[session.md](session.md)） |
| 验收表行锁、`issue.review` 与早报回溯（`digest`/`retro`） | 逻辑项目、仓库挂载与 `git worktree`（[repo.md](repo.md)） |
| `internal/server/domain_cron.go` 时区校验、CAS 启停与开机补跑 | `Base` 存储与公式投影内核（[note.md](note.md)） |
| `DeliveryReceipt` 与 PR/MR 关联投影 | 频道受众与刹车（[channel.md](channel.md)）、6 路切片（[core.md](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/domain_{issue,cron}*.go` | 工单（CRUD/评论/验收/拆单/分拣/改动检视）与定时处理器 |
| `internal/core/`、`internal/note/acceptance*.go` | 阶段与动作派生、泳道排序、DAG、里程碑/早报规则与验收表锁校验 |
| `internal/server/domain_repo.go`、`internal/store/{issue,cron}.go` | PR/MR 发布入口，工单与定时任务持久化 |
| `gui/pages/board/` | 桌面看板拖拽状态机、分拣候选栏与工单详情视图 |

## 生命周期与交付主线

```mermaid
flowchart LR
  Trig["User / Cron / issue.create"] --> Lane["backlog / todo (intent + lane rank)"]
  Lane -->|"explicit start / human @agent"| Work["in_progress (Session + Acceptance Base)"]
  Work -->|"issue_report (no open questions)"| Rev["in_review (issue.review / reviewer)"]
  Rev -->|"findings (reject)"| Work
  Rev -->|"pass + DeliveryReceipt"| Done["done (settled)"]
```

## 模型和不变量

- 排队中的待办在详情标题栏显示时钟。展开可查等待时间和仓库提示，确认移出队列后回到待办池。

- **正文与属性**　标题、优先级分别提交变更字段。桌面端按用户身份与文件哈希保存关联正文，停笔 550 毫秒、失焦或切单时提交。冲突保留窗口内草稿，可复制或重试。空段输入 `/` 打开块菜单，列表回车续写，空项回车结束。
- **新建与评论**　新建时标题回车进入描述，描述与评论回车换行，⌘/Ctrl + Enter 提交。评论草稿按工单隔离，发送成功后清空，同文重试复用发送键。

- 新建工单可直接选择已挂载项目，起止日期分别标注。详情正文与属性区共用工单附件，上传入口位于属性区。状态菜单标明当前状态。
- **空看板**　连接就绪且首个看板切片已到达时，若工单列表、全量计数、各状态计数和列摘要都为空，未筛选的看板在中央显示「打开项目」和「先写工单」。后者聚焦标题，允许无仓库创建待办。创建表单打开时隐藏引导，首张工单到达后恢复分列和工具栏新建按钮。
- **决策与筛选**　总览可进入完整待验收列表，连续审阅只前进到下一张待验收工单。清除筛选恢复全量。看板区分空列与查询无结果，日历按本机日期分组。新建失败保留草稿，原请求重试复用创建键。

- 显示菜单的排序和字段选项随宽度换行。月历日期与工单条共用七列网格，日历和时间线按本地年月日定位今天，仍以 UTC 零点编码日期。
- **存意图、拖卡不派活**：库表存意图（`backlog`/`todo`/`done`/`canceled` 与打回态），`internal/core` 纯函数结合活跃会话与 `lastRun` 算阶段 `stage` 与动作。`backlog -> todo` 仅改排队，不隐式拉起会话。排队时间只在待办态参与判定，进入执行和复核后保留供回顾统计。退回草稿清空，重新排队时刷新。泳道拖拽按步长 `1000` 取中点，碰撞时单事务重排；末轮 `failed` 不可直接完成。
- **解耦与评论防环**：工单与定时处理器不直接耦合 `agent` 或 `runtime`，指派 Bot 时同事务写 `outbox`（topic `issue.assigned`），由 `internal/server/orchestration.go` 投递至目标 Bot 的 `inbox`。仅人类评论 `@mention` 触发唤醒（写 `inbox(subject_kind='issue')` 并投递评论指令），Bot 评论 `@mention` 只记审计不唤起。主控 Bot 可通过 `crew` 调度专长 Bot（如 Codex 原生 `computer_use` 交互验收），子会话自动落户为同工单 `owner_type='issue'` 一等会话并经 `issue.acceptance.record`（`add_finding` / `check_row` / `attach_compare`）共用工单 `Acceptance Base` 交接与对比截图。
- **父子拆单与 DAG**：通过 `issue.create` 指定 `parent` 与 `blockedBy` 在同一 `issue` 表生成继承 `repo` 的子工单，按 `blockedBy` 阻塞未完前置项。`triage` 结果在用户确认前仅暂存，不改原单。
- **唯一拥有者与正文真源**：工单只维护 `Owner`（拥有者），派活执行统一由 `@mention` 触发的 `Session` 表达，不再写入独立的 `AssignedAgent` 派生归属。`internal/note` 是 `note` 表唯一写入者，`internal/store` 禁止在写工单时伪造 `issue-*` 假行。新建工单改为**先创建真实隐藏 Doc 笔记（`bodyNoteId` → `structure/doc.json`），再单次写入工单**；写单失败补偿删除新笔记，建单成功后回挂 `entity_link`。`issue.get` 的 `description` 仅是约 140 字预览摘要，完整 Markdown / 块树一律从 `bodyNoteId` 读写；看板详情页统一使用 `BlockEditor`（移除双轨未物化编辑器）。开机启动时幂等执行 `repairSyntheticBodyNotes`，将历史 `version=0/seq=0` 的合成假行升级为真实隐藏 Doc 笔记并清除孤儿假行。每单另挂隐藏 `Base` 验收表（`acceptanceNoteId`），派活后锁标准行，轮次按行 ID 回写进度。仅有效 `issue_report` 且无待答问题才进待审；`issue.review` 通过归档 `done`，打回记 `Finding` 退回重做。
- **定时与巡检**：`Cron` 接受 `once`/`every`/`daily`/`weekly` 与五段表达式，拒 8 年内无触发点的规则。开机合并补跑一次，启停经 `MutateCAS` 原子更新；内置巡检 `cron_patrol` 默认关闭，开启后静默 `HEARTBEAT_OK` 仅结算 `inbox`。
- **PR/MR 交付**：PR 创建由执行会话按仓库约定通过 `gh` 执行并在 `DeliveryReceipt` 中回写（已移除冗余 `pull` 镜像表）。

## 为什么这样

- **父子工单加隐藏 `Base` 验收表**：复用泳道、DAG 与多维表校验，省去独立计划表与易碎的 Markdown 勾选解析。
- **存意图加双信箱解耦**：会话崩溃不把工单卡在僵尸态，指派与通知经 `outbox` → `inbox` 可靠投递且不阻塞工单写事务。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/... ./gui/pages/board/...`
- `go run ./cmd/cse all`
