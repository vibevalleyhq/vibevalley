# 游戏

游戏模块（`Game`）单向订阅核心状态事实，将真实交付映射为进度与反馈：只追加账本（`<home>/ledger.jsonl`）折叠金币、连胜、成就与称号，用户 git commit 数折算等级，状态迁移派生特效与地块视图。业务模块禁止依赖 `game`。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 账本落盘与折叠（`Progress`）、每日任务结算、田头小摊、等级计算与地块/特效派生 | 工单流转与交付（[工单](docs/subsystems/issue.md)）、git 扫描（[仓库](docs/subsystems/repo.md)）、3D 纸雕渲染（[农场的皮](docs/subsystems/farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/farm/src/lib.rs`、`crates/server/src/game.rs` | `Game`（经 `FarmHost` 解耦）：账本落盘、事实订阅、每日任务、小摊与空地预约 |
| `crates/core/src/game/` | 纯函数：账本折叠、金币/连胜/等级、小摊目录、每日任务与成就种子（`crates/core/data/seeds.json`） |

接口见 [capabilities.md](docs/reference/capabilities.md)（`game.*`）。

## 模型和不变量

- **只奖真实交付，不奖消耗**：金币、连胜与收成成就仅在工单合入或父子工单完成时发放，轮数、命令数与 token 消耗不计奖；任一帮工回合 `failed` 连胜归零。
- **田头小摊边界**：仅售庭院摆件与工单模板，不售并发槽位或加速道具。
- **账本唯一持久源**：`Progress` 不单存，启动按 `ledger.jsonl` 全量重折并跳过坏行；写盘失败仅记日志，绝不阻塞主业务。
- **独立切片推送**：`FarmView` 与 `GameEffect` 经独立 `SliceKind::Farm` 推送，成就与战绩按需查询。

## 为什么这样

- **事件溯源账本替代可变计数器**：保留解锁历史，调规则后重启无损重算。
- **单向订阅、业务零侵入**：核心领域不必感知游戏皮肤。

## 怎么验证

- `cargo test -p vibevalley-server --test game`、`cargo test -p vibevalley-core`。
