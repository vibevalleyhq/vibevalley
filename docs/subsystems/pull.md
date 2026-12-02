# PR 与分支发布

`pull` 模块（`Pull`）负责已有分支 PR/MR 发布（`repo.pr.submit`）、开放状态轮询（`refresh`）、GitHub CI/评审轮询（`poll`）与 `vv://github/...` 快照读取（`snapshot`）。独立分支（`issue_id = null`）与工单 PR 共用 `pull` 表。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 检出预检、按 SHA 推送、GitHub/GitLab.com PR/MR 创建复用（`publish`）、`pull` 持久化（含 `known_events`）、状态/CI/评审轮询（`refresh`/`poll`）与分页快照（`snapshot`） | 仓库克隆与 `gh` 权限缓存（[仓库](docs/subsystems/repo.md)）、工单状态机与交付路由（[工单](docs/subsystems/issue.md#完成和交付)）、工作区归属（[帮工](docs/subsystems/session.md)）、`vv://github/...` 权限裁剪（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/issue/pull/{mod.rs,snapshot.rs,poll.rs}`、`crates/work/src/repo/publish.rs` | `Pull` 入口、GraphQL/REST 分页快照与失败 Actions 日志、CI SHA-256 指纹与同轮机器人评审去重（`bot_round_key`）；`Publisher` 检出校验、`.vibevalley/check` 与 `<SHA>:refs/heads/<branch>` 推送（`gh`/`glab`） |
| `crates/store-sql/src/{service/issue.rs,db/entity/pull.rs,db/migration/}`、`crates/server/src/agent/mcp/resource.rs` | `pull` 表实体迁移（`unique (repo, number)`、`issue_id on delete set null`、`known_events` JSON）、`IssueService`（`prefers_pull_for_issue`/`pulls_by_issue_map`）与 `vv://github/<repo>/pulls/<n>` 接入 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`repo.pr.submit`）。

## 模型和不变量

- **同表存储与按需投影**：`pull` 表按 `(repo, number)` 唯一，`issue_id` 可空；空间内检出归仓库名，否则记 `<owner>/<repo>`。`prefers_pull_for_issue` 选主 PR（开放优先，次按更新时间与编号），由 `pulls_by_issue_map` 批量投影，`issue` 表不存 `pull_request` 列。
- **本机用户边界与非破坏性发布**：`repo.pr.submit` 仅允许 `user`，HTTP 拒 Bearer，不暴露给主助手与执行会话。按共用 Git 目录串行，拒脏工作树、detached HEAD、分支/SHA 不符、默认/base 分支、多远端、读写不一致与 URL 重写；显式按 `<SHA>:refs/heads/<branch>` 推送，不强推、不代写提交、不切分支。`dryRun` 仅返 `check: "preview"`；正式发布先 fetch、`merge-tree` 预检冲突并跑 `.vibevalley/check`（PATH 优先目标 `node_modules/.bin`，无脚本记 `not-run`），复核未变后推送并写 `pull` 表。
- **完整快照与轮询去重**：每 `github.pr_poll_seconds` 秒（默认 180 秒）`refresh` 查询 `open` 记录，变为 `merged`/`closed` 时清空 `known_events` 并调 `Board::settle_pull_async`；`poll` 拉取快照（任一分页失败即放弃整次快照），计算 CI 指纹并用 `gh run view --job <id> --log-failed` 取失败日志，同次 Review 及其行内评论共享 `bot_round_key` 写入 `pull.known_events`（跳过本人自发评论）。

## 为什么这样

- **PR 独立成模块 + `ON CONFLICT DO UPDATE`**：兼顾工单、独立分支与 GitLab.com，隔离平台 CLI 与轮询；`issue` 更新不用 `INSERT OR REPLACE`，防 SQLite 触发 `on delete set null` 清空 `pull.issue_id`/`cron.issue_id`/`note.issue`。
- **验证**：`crates/server/tests/publish.rs` 与 `crates/server/src/issue/pull/tests.rs`。
