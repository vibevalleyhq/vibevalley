# 工单、定时与 PR 交付

管理工单（`Issue`）起草、拆单、派活、验收与完成，驱动定时任务（`Cron`）及 GitHub PR / GitLab MR 轮询。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 状态流转、泳道排位、`issue.split`、`blockedBy` 与 `triage` | 执行会话调度、并发上限与轨迹（[session.md](session.md)） |
| `issue.refine`、验收表行锁、`issue.review` 与早报回溯（`digest`/`retro`） | 逻辑项目、仓库挂载与 `git worktree`（[repo.md](repo.md)） |
| `internal/server/svc/cron` 时区校验、CAS 启停与开机补跑 | `Base` 存储与公式投影内核（[note.md](note.md)） |
| `DeliveryReceipt`、`repo.pr.submit`、`pull` 表与 PR/MR 状态/CI/评审轮询 | 频道受众与刹车（[channel.md](channel.md)）、6 路切片（[core.md](core.md)） |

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
  Trig["User / Cron / issue.split"] --> Lane["backlog / todo (intent + lane rank)"]
  Lane -->|"explicit start / human @agent"| Work["in_progress (Session + Acceptance Base)"]
  Work -->|"issue_report (no open questions)"| Rev["in_review (issue.review / reviewer)"]
  Rev -->|"findings (reject)"| Work
  Rev -->|"repo.pr.submit"| PR["pull table (GitHub PR / GitLab MR poll)"]
  Rev -->|"pass + DeliveryReceipt"| Done["done (settled)"]
  PR -->|"merged / closed"| Done
```

## 模型和不变量

- **存意图、拖卡不派活**：库表存意图（`backlog`/`todo`/`done`/`canceled` 与打回态），`internal/core` 纯函数结合活跃会话与 `lastRun` 算阶段 `stage` 与动作。`backlog -> todo` 仅改排队，不隐式拉起会话。排队时间只在待办态参与判定，进入执行和复核后保留供回顾统计。退回草稿清空，重新排队时刷新。泳道拖拽按步长 `1000` 取中点，碰撞时单事务重排；末轮 `failed` 不可直接完成。
- **解耦与评论防环**：`svc/issue` 与 `svc/cron` 不导入 `agent` 或 `runtime`，跨层唤醒经 `Outbox` 与 `internal/server/orchestration.go` 编排。仅人类评论 `@mention` 触发派活，Agent 评论 `@mention` 只记审计不唤起。工单已有在途主执行会话时，`@<other_agent>` 以只读协作者加入。
- **父子拆单与 DAG**：`issue.split` 在同一 `issue` 表生成继承 `repo` 并挂 `parent` 的子工单，按 `blockedBy` 阻塞未完前置项。`triage` 结果在用户确认前仅暂存，不改原单。
- **隐藏 `Base` 验收表**：每单挂隐藏 `Base` 验收表（`acceptanceNoteId`）与可选正文笔记（`bodyNoteId`）。`refine` 写回正文与标准，派活后锁标准行，轮次按行 ID 回写进度。仅有效 `issue_report` 且无待答问题才进待审；`issue.review` 通过归档 `done`，打回记 `Finding` 退回重做。
- **定时与审批**：`Cron` 接受 `once`/`every`/`daily`/`weekly` 与五段表达式，拒 8 年内无触发点的规则。开机合并补跑一次，启停经 `MutateCAS` 原子更新；主助手无当轮用户原话建的定时任务置 `pending` 待审。
- **PR/MR 发布与轮询去重**：`repo.pr.submit` 仅向本机 `user` 开放（拒 Bearer 与 Agent）。接口串行预检干净树、`merge-tree` 无冲突、非默认分支与单远端，再按 `<SHA>:refs/heads/<branch>` 推送并建或复用 PR/MR（不强推、不代提、不切分支）。`pull` 表按 `(repo, number)` 唯一投影，更新 `issue` 不应用 `INSERT OR REPLACE` 防清空 `pull.issue_id`。轮询分页失败整次丢弃，机器人评审按 `bot_round_key` 去重，PR/MR 合并或关闭后自动完成工单。

## 为什么这样

- **父子工单加隐藏 `Base` 验收表**：复用泳道、DAG 与多维表校验，省去独立计划表与易碎的 Markdown 勾选解析。
- **存意图加 `pull` 表隔离**：会话崩溃不把工单卡在僵尸态，平台轮询抖动不污染工单主表。

## 还没做的

- `#36`、`#49`。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/svc/issue/... ./internal/server/svc/cron/... ./gui/pages/board/...`
- `go run ./cmd/ward all`
