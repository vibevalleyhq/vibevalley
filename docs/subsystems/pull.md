# PR 与分支发布

`pull` 模块（`Pull`）负责已有分支 PR/MR 发布（`repo.pr.submit`）、开放状态轮询、GitHub CI/评审轮询与 `vv://github/...` 快照读取。独立分支（`issue_id = null`）与工单 PR 共用 `pull` 表。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 检出预检、按 SHA 推送、GitHub/GitLab.com PR/MR 创建复用、`pull` 表持久化、状态/CI/评审轮询与快照 | 仓库克隆与 `gh` 权限缓存（[仓库](docs/subsystems/repo.md)）、工单交付流转（[工单](docs/subsystems/issue.md#完成和交付)）、资源权限裁剪（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/server/src/issue/pull/`、`crates/server/src/repo/publish.rs` | `Pull` 入口、分页快照与失败日志、CI/评审去重轮询；`Publisher` 预检、`.vibevalley/check` 与按 SHA 推送 |
| `crates/store-sql/src/service/issue.rs`、`crates/server/src/agent/mcp/resource.rs` | `pull` 表持久化/主 PR 投影与 `vv://github/<repo>/pulls/<n>` 接入 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`repo.pr.submit`）。

## 发布与轮询主线

```mermaid
flowchart LR
  User["User (Local Only)"] --> Pre["Precheck (clean tree + merge-tree + .vibevalley/check)"]
  Pre --> Push["Push <SHA>:refs/heads/<branch> + gh/glab PR"]
  Push --> DB["pull table (unique repo, number)"]
  DB -->|"every pr_poll_seconds"| Poll["refresh + CI fingerprint + bot_round_key dedup"]
  Poll -->|"merged / closed"| Settle["Board::settle_pull_async"]
```

## 模型和不变量

- **本机用户边界与非破坏性发布**：`repo.pr.submit` 仅允本机 `user`（HTTP 拒 Bearer，不暴露给 Agent）；按共用 Git 目录串行，拒脏树/detached HEAD/默认分支/多远端；显式按 `<SHA>:refs/heads/<branch>` 推送，不强推、不代写提交、不切分支。
- **同表按需投影**：`pull` 表按 `(repo, number)` 唯一，`issue` 表不存冗余 `pull_request` 列，由 `prefers_pull_for_issue` 批量投影。
- **完整快照与轮询去重**：任一分页失败即放弃整次快照；同次 Review 与行内评论共享 `bot_round_key` 记入 `known_events` 防重复触发；PR 合并/关闭时清 `known_events` 并结清工单。

## 为什么这样

- **PR 独立成模块 + `ON CONFLICT DO UPDATE`**：隔离平台 CLI 与轮询逻辑；`issue` 更新不用 `INSERT OR REPLACE`，防止触发外键 `ON DELETE SET NULL` 清空 `pull.issue_id`。

## 怎么验证

- `cargo test -p vibevalley-server --test publish`、`cargo test -p vibevalley-server issue::pull`。
