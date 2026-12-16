# 工单、定时与 PR 交付

管理工单（`Issue`）起草、拆单、派活、验收与完成，驱动定时任务（`Cron`）及 GitHub PR / GitLab MR 轮询。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 状态流转、泳道排位、`parent`/`blockedBy` 与 `triage` | 执行会话调度、并发上限与轨迹（[session.md](session.md)） |
| 验收表行锁、`issue.review` 与早报回溯（`digest`/`retro`） | 逻辑项目、仓库挂载与 `git worktree`（[repo.md](repo.md)） |
| `internal/server/svc/cron` 时区校验、CAS 启停与开机补跑 | `Base` 存储与公式投影内核（[note.md](note.md)） |
| `DeliveryReceipt`、`pull` 表与 PR/MR 关联投影 | 频道受众与刹车（[channel.md](channel.md)）、6 路切片（[core.md](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/issue/`、`internal/server/svc/cron/` | 工单（CRUD/评论/验收/拆单/分拣/改动检视）与定时服务（零跨 `svc` 导入，`cmd/ward` 守卫） |
| `internal/core/`、`internal/note/acceptance*.go` | 阶段与动作派生、泳道排序、DAG、里程碑/早报规则与验收表锁校验 |
| `internal/server/svc/repo/`、`internal/store/{issue,cron,pull}.go` | PR/MR 发布入口，工单、定时任务与 `pull` 表持久化 |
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
- **解耦与评论防环**：`svc/issue` 与 `svc/cron` 不导入 `agent` 或 `runtime`，跨层唤醒经 `Outbox` 与 `internal/server/orchestration.go` 编排。仅人类评论 `@mention` 触发派活，Agent 评论 `@mention` 只记审计不唤起。工单已有在途主执行会话时，`@<other_agent>` 以只读协作者加入。
- **父子拆单与 DAG**：通过 `issue.create` 指定 `parent` 与 `blockedBy` 在同一 `issue` 表生成继承 `repo` 的子工单，按 `blockedBy` 阻塞未完前置项。`triage` 结果在用户确认前仅暂存，不改原单。
- **唯一拥有者与正文真源**：工单只维护 `Owner`（拥有者），派活执行统一由 `@mention` 触发的 `Session` 表达，不再写入独立的 `AssignedAgent` 派生归属。每张工单创建即挂真实正文文档笔记（`bodyNoteId` → `structure/doc.json`），`description` 仅作只读摘要与外部写入转写入口，避免 140 字截断或双源漂移。每单另挂隐藏 `Base` 验收表（`acceptanceNoteId`），派活后锁标准行，轮次按行 ID 回写进度。仅有效 `issue_report` 且无待答问题才进待审；`issue.review` 通过归档 `done`，打回记 `Finding` 退回重做。
- **定时与审批**：`Cron` 接受 `once`/`every`/`daily`/`weekly` 与五段表达式，拒 8 年内无触发点的规则。开机合并补跑一次，启停经 `MutateCAS` 原子更新；主助手无当轮用户原话建的定时任务置 `pending` 待审。
- **PR/MR 关联投影**：`pull` 表按 `(repo, number)` 唯一投影，更新 `issue` 不应用 `INSERT OR REPLACE` 防清空 `pull.issue_id`。PR 创建由执行会话按仓库约定通过 `gh` 执行并在 `DeliveryReceipt` 中回写。

## 为什么这样

- **父子工单加隐藏 `Base` 验收表**：复用泳道、DAG 与多维表校验，省去独立计划表与易碎的 Markdown 勾选解析。
- **存意图加 `pull` 表隔离**：会话崩溃不把工单卡在僵尸态，平台轮询抖动不污染工单主表。

## 还没做的

- `#36`、`#49`。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/svc/issue/... ./internal/server/svc/cron/... ./gui/pages/board/...`
- `go run ./cmd/ward all`
