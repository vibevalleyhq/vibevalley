# vibevalley-farm

农场与游戏规则领域包（L1）：收拢 Papertrails 农场的账本（`ledger.jsonl`）折叠、等级与成就计算、田头小摊（庭院摆件与工单模板）、每日任务自动结算、地块工位分配，以及经窄端口 `FarmHost` 解耦的 `Game` 领域服务。

零 `SeaORM`、零 `&Tx`、零 `Context` 依赖，详见 [游戏子系统文档](docs/subsystems/game.md) 与 [农场的皮](docs/subsystems/farm.md)。
