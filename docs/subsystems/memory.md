# 记忆

每个档案在 `server.db` `memory` 表拥有跨会话、跨仓库、跨重启的持久记忆（`Memory`）：开工前召回，回合结束写入本轮经验与工单摘要。Rust 版不接外部来源（Nowledge Mem、EverOS）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 记忆增删查、去重、300 条淘汰、中文分词（`gse`）、相关性召回（`pick`）、页面预览（`memory.recall`）与记性工具 | 召回拼入提示词、轨迹与已召回记录（[帮工](docs/subsystems/session.md)）、技能书（[档案和农机](docs/subsystems/agent.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/execution/src/memory/{mod.rs,rules.rs,gse.rs}`、`crates/server/src/agent/tool/memory.rs` | `Memories` 读写 `memory` 表与 `memory.*`；`rules.rs` 纯函数切词、评分召回、去重、淘汰与脱敏；`gse.rs` 分词（词典 + HMM）；档案记忆工具 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`memory.*`）。

## 模型和不变量

- **按档案共用 `memory` 表**：同档案多 `Session` 共享记忆；界面条目记 `author: "user"`，提示标「用户交代」，Agent 整理不应覆盖。
- **类型、容量与去重**：`note` 来自 `issue_report.remember`/`memory_create`/用户；`issue` 为回合结束自动生成（每 `Session` 更新同一条）。单条 ≤ 300 字符（UTF-16），每档案 ≤ 300 条，超限同事务淘汰最久未召回条目；同仓库完全相同或 `memoryLikeness` ≥ `0.8` 跳过写入。
- **纯函数召回（`pick`）与脱敏**：排除当前 `Session` 已召回 ID 及自写条目，跨仓库条目应共享 ≥ 3 个词；评分 `种类分 + 范围分 + min(共有词数, 8)×0.5 + exp(-距上次召回天数 / 30)` 加文本相关度；单次 ≤ 8 条、总长 ≤ 1600 字（`issue` ≤ 3 条）。出站文本经 `rules.rs` 脱敏。`crates/server/src/agent/drive.rs` 开会话召回拼入 `【你记得的】`，正常结束写入 `note`/`issue`。
- **整理事务原子性**：单笔 SeaORM 事务替换 Agent 笔记并保留用户笔记，任一条失败整组回滚（[记忆实体](crates/store-sql/src/db/entity/memory.rs) · [回滚回归](crates/server/tests/memory.rs)）。

## 为什么这样

- **显式字段提交 + 纯函数分词召回**：免除回合后模型总结延迟，`gse` 毫秒级可确定性回归；浏览收敛在 `/settings/memory`，放弃独立 `/tree` 视图。
- **待办与验证**：用户画像与对话提炼 `#51`；测 `crates/execution/src/memory/rules.rs` 与 `crates/server/tests/memory.rs`。
