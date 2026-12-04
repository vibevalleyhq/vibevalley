# 记忆

每个档案在 `server.db` `memory` 表拥有跨会话、跨仓库、跨重启的持久记忆（`Memory`）：开工前纯函数召回，回合结束写入本轮经验与工单摘要；不接外部记忆服务。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 记忆 CRUD、去重、300 条淘汰、`gse` 中文分词与相关性召回（`pick`）、脱敏与记忆工具 | 提示词拼装与轨迹记录（[帮工](docs/subsystems/session.md)）、技能书（[档案和农机](docs/subsystems/agent.md)） |

## 在哪

`crates/agent/runtime/src/memory/`（`Memories`、纯规则 `rules.rs` 与 `gse.rs` 分词）、`crates/server/src/agent/tool/memory.rs`。接口见 [capabilities.md](docs/reference/capabilities.md)（`memory.*`）。

## 模型和不变量

- **按档案共享与用户主权**：同档案多 `Session` 共享 `memory` 表；界面录入记 `author: "user"`，Agent 整理事务绝不覆盖用户条目。
- **容量、去重与脱敏**：单条 ≤ 300 字、每档案 ≤ 300 条（超限同事务淘汰最久未召回）；同仓库相似度 ≥ 0.8 跳过写入；出站文本经 `rules.rs` 脱敏。
- **纯函数召回与原子整理**：排除当前会话已召回与自写条目，单次召回 ≤ 8 条、总长 ≤ 1,600 字；整理替换在单笔事务执行，任一失败整组回滚。

## 为什么这样

- **显式提交 + 纯函数 `gse` 召回**：免除回合后模型总结延迟，毫秒级可确定性回归；浏览收口在 `/settings/memory`，不另建独立图谱页。

## 还没做的

- 用户画像与对话提炼：`#51`。

## 怎么验证

- `cargo test -p vibevalley-execution memory`、`cargo test -p vibevalley-server --test memory`。
