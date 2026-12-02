# 游戏

游戏模块（`Game`）单向订阅核心状态事实，将真实交付映射为进度与反馈：只追加账本（`<home>/ledger.jsonl`）折叠金币、连胜、成就、称号与档案战绩；用户 git commit 数折算等级；状态迁移派生特效 `GameEffect` 与地块视图 `FarmView`。业务模块不应依赖 `game`。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 账本提取（`entries_for`）与折叠（`Progress`）、每日任务结算、田头小摊 | 工单流转、验收与合并（[工单](docs/subsystems/issue.md)） |
| 等级计算（`level_for_commits`）、commit 统计调度、地块视图与槽位/特效（`plot_of`/`view_of`/`effects_of`） | git 扫描实现（[仓库](docs/subsystems/repo.md)）、3D 纸雕渲染与音效（[农场的皮](docs/subsystems/farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/farm/src/lib.rs`、`crates/server/src/game.rs` | `Game`（经 `FarmHost` 解耦）：账本落盘、事实订阅、每日任务结算、小摊（`shop_list_async`/`shop_buy_async`）、commit 调度（`count_commits`）、称号（`choose_title`）与空地预约（`want`）；`server/src/game.rs` 为宿主桥接 |
| `crates/core/src/game/{progress.rs,shop.rs,daily.rs,mod.rs}` | 纯函数：账本折叠与金币（`harvest_coins`）；小摊目录；每日任务；等级、地块、帧视图、特效、槽位（`free_station`/`stationed`）与成就（`crates/core/data/seeds.json`） |

接口清单见 [capabilities.md](docs/reference/capabilities.md)（`game.shop.list`、`game.shop.buy`、`game.achievement.list`、`game.title.set`）。

## 模型和不变量

- **只奖真实交付，不奖消耗**：金币、连胜与收成成就仅在工单合入主分支或父子工单完成（`merged`/`family`）时发放，运行轮数、命令数与 token 消耗不计奖。每日任务按本地日历日从 4 类质量指标（过审检查、认真评审、干净交付、完成工单）确定性轮换 3 项，按日去重，达标后幂等追加 `dailySettled` 记入账本。
- **田头小摊边界**：仅售**庭院摆件**（`decoration`，进 `FarmView.decorations`）与**工单模板**（`template`，进 `repo.template.list`），不应出售并发槽位或加速道具；购买校验余额与去重后追加 `LedgerEntry::Purchased`。
- **账本唯一持久源**：`Progress` 不单存，启动按 `ledger.jsonl` 全量重折并跳过坏行；写盘失败仅记日志，不阻塞主业务。
- **金币、连胜与成就**：单工单合入 `round((30 + min(提交数 × 5, 30)) × min(2, 1 + 0.1 × (连胜 - 1)))`；`family` 为 `30 + 10 × 已合入子工单数`；成就解锁给 20（新手）/ 10·30·60（铜·银·金）/ 50（彩蛋）金币。合入连胜 `+1`，任一帮工回合 `failed` 连胜归零并触发 `penalty`。`seeds.json` 含五类成就，除新手任务外均可用 `game.title.set` 佩戴。
- **等级与独立切片**：`Lv.n` 升 `Lv.n+1` 需 `10 × n` 个用户 commit；首次统计基线不弹升级横幅，后续跨级发 `levelUp`。`FarmView` 与 `GameEffect` 经独立 `SliceKind::Farm`（`FarmFrame`）推送；成就与战绩按需经 `game.achievement.list` 查询。

## 怎么走

1. **监听记账**：订阅事实提取条目，追加 `ledger.jsonl` 后施加 `progressChanged`。
2. **统计 commit**：启动就绪、每 2 分钟及 `sessionReported` 后 15 秒统计仓库用户 commit，变化时更新 `progressChanged.commits`。
3. **空地预约**：点空地附 `station`（0–5），`Game.want` 保留 10 秒，期间新派帮工自动移至该地块。

## 为什么这样

- **事件溯源账本替代可变计数器**：保留解锁日期与战绩，调整计分规则后重启无损重算。
- **单向订阅、业务零侵入**：核心领域不必感知游戏系统。

## 怎么验证

- `crates/server/tests/game.rs`：金币与连胜计算、账本重折与坏行跳过、commit 去重、小摊持久化与切片联动、每日任务去重结算。
