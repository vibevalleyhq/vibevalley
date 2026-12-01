# vibevalley-work

工作协同与外部连接领域包（L1）：收拢工作区仓库与 GitHub/GitLab 发布探针（`repo`）、定时调度与到期求值（`cron`）、外部 IM 连接器桥接（`connector`：微信、飞书、QQ），以及田头频道/讨论串/提及与投递策略（`channel`）。

零 `SeaORM`、零 `&Tx`、零 `Context` 上帝对象、零 `runtime` 执行会话依赖（对齐 `#259`），详见 [架构总览](docs/architecture.md) 与 [频道和通知](docs/subsystems/channel.md)。
