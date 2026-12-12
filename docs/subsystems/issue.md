# 工单、定时与 PR 交付

工单子系统（`Issue`）管理任务从起草、父子拆单、排队派工、隐藏 `Base` 验收表核验到最终结清的全周期，并统一收敛周期性时间触发器（`Cron`）与分支/GitHub PR/GitLab MR 发布轮询链路。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 工单状态流转、泳道中点排位、父子拆单（`issue.split`）、`blockedBy` DAG 依赖与积压分拣（`triage`） | 执行会话调度、并发槽位与轨迹流（[会话、队友与运行机](session.md)） |
| 起草（`issue.refine`）、隐藏 `Base` 验收表行锁定、审查结论（`issue.review`）与早报回溯（`digest`/`retro`） | 逻辑项目分组、仓库挂载与 `git worktree` 隔离（[项目与代码仓库](repo.md)） |
| 定时任务（`internal/server/svc/cron`）时区校验、CAS 启停与开机补跑 | `Base` 多维表目录存储与公式投影内核（[笔记、多维表与无限白板](note.md)） |
| 多态 `DeliveryReceipt` 归档、本机分支预检推送（`repo.pr.submit`）、`pull` 表持久化及 PR/MR 状态/CI/评审轮询 | 群聊受众计算与环路刹车（[频道与外部连接器](channel.md)）、6 路切片推送（[核心状态](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/issue/`、`internal/server/svc/cron/` | 隔离工单（CRUD/评论/评审/拆单/分拣/Git 差异检视）与定时任务服务（零跨 `svc` 导入，由 `cmd/ward` 守卫） |
| `internal/core/`、`internal/note/acceptance*.go` | 状态与动作派生、泳道排序、DAG 依赖、里程碑/早报纯规则与隐藏验收表锁定校验 |
| `internal/server/svc/repo/`、`internal/store/{issue,cron,pull}.go` | 分支 PR/MR 发布入口，以及工单、定时任务与 `pull` 表双后端持久化 |
| `gui/pages/board/` | MyGo 桌面看板拖拽状态机、分拣建议栏与工单详情视图 |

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

- **写意图、派生态，拖卡零隐式派工**：持久层存意图状态（`backlog`/`todo`/`done`/`canceled` 及打回在途态），展示阶段 `stage` 与可执行动作由 `internal/core` 纯函数结合活跃会话与 `lastRun` 计算；`backlog -> todo` 仅改排队状态不隐式拉起会话；泳道拖拽按步长 `1000` 取中点排位，密集碰撞时单事务重排；末轮 `failed` 禁止直接结单。
- **领域零耦合与评论防环路**：`svc/issue` 与 `svc/cron` 不直接引用 `agent`/`runtime`，跨层唤醒经 `Outbox` 与 `internal/server/orchestration.go` 编排；仅人类评论中的 `@mention` 触发自动派发，Agent 评论内 `@mention` 只记审计活动不自动唤起；工单已有运行中主 worker 时，`@<other_agent>` 自动以只读协作者加入防并发写冲突。
- **父子拆单与 DAG 依赖复用看板**：`issue.split` 直接在同一 `issue` 表生成继承 `repo` 并挂接 `parent` 的子工单，配合 `blockedBy` DAG 阻塞前置未完任务；`triage` 分拣建议在用户确认前保持非破坏性暂存。
- **隐藏 `Base` 验收表真源与评审闭环**：每单挂隐藏 `Base` 验收表（`acceptanceNoteId`）与可选说明笔记（`bodyNoteId`）；`refine` 写回正文与标准，派工后标准行即锁定，执行轮次按行 ID 回写进度；仅有效 `issue_report` 且无待答问题才进待审，`issue.review` 通过归档 `done`，打回则记结构化 `Finding` 与评论退回重做。
- **定时校验与后台审批护栏**：`Cron` 支持 `once`/`every`/`daily`/`weekly` 与五段表达式（拒绝 8 年内无触发点规则），开机合并补跑一次，启停经 `MutateCAS` 原子更新；主助手后台无用户当轮原话创建的周期任务自动置 `pending` 待审。
- **本机非破坏性 PR/MR 发布与轮询去重**：`repo.pr.submit` 仅对本机 `user` 开放（拒 Bearer 与 Agent），串行预检干净树、`merge-tree` 无冲突、非默认分支与单远端后按 `<SHA>:refs/heads/<branch>` 推送并创建/复用 GitHub PR 或 GitLab MR（不强推、不代写提交、不切分支）；`pull` 表按 `(repo, number)` 唯一按需投影（`issue` 更新禁 `INSERT OR REPLACE` 防外键清空 `pull.issue_id`）；轮询分页失败整次丢弃，机器人评审按 `bot_round_key` 去重，PR/MR 合并或关闭后自动结清工单。

## 为什么这样

- **父子工单 + 隐藏 `Base` 验收表**：复用看板泳道、DAG 阻塞与多维表校验，省去独立计划表与脆弱的 Markdown 勾选解析。
- **状态存意图 + `pull` 表隔离**：会话崩溃不会把库卡死在僵尸态；平台 CLI 与轮询抖动不污染工单主表。

## 还没做的

- `#36`、`#49`。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/svc/issue/... ./internal/server/svc/cron/... ./gui/pages/board/...`
- `go run ./cmd/ward all`
