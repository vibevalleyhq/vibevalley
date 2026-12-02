# vibevalley-store-sql

双后端 SQL 持久化适配包（L2，SQLite + PostgreSQL）：收口全仓 31 张业务表的严格一表一文件 `SeaORM` 实体（`db/entity/`，包内 `pub(crate)` 私有隔离）、前向增量迁移（`db/migration/`）、读写分离连接池与写事务句柄（`Database`、`Tx`），以及对外暴露纯领域类型的聚合数据服务 `Service`（`service/`）。

所有上层业务包与服务端均不得直接导入 `sea_orm::*` 或 `db::entity`，详见 [基础架构子系统文档](docs/subsystems/foundation.md)。
