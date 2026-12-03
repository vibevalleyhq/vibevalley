# AGENTS.md：Rust 与服务端规矩

本文件只放 `crates/` 专属规矩；全局红线见根目录 [AGENTS.md](AGENTS.md)，模块边界与分层见 [架构](docs/architecture.md)。

- **持久化边界**：持久化只经 `crates/store-sql/src/service/`（`Context::service`）；`crates/store-sql/src/db/entity/` 严格一表一文件且包内 `pub(crate)` 私有，`crates/store-sql` 之外禁止导入 `sea_orm::` 或 `db::entity`，`service/` 禁止直接引用 `durable::entities`；外部投递同事务写 `Outbox`。
- **服务端分层与迁移**：`crates/server` 按业务概念平铺单数模块；`gateway/`、`router.rs` 只做鉴权与分发，规则留在领域模块。首次公开发布前数据库压扁进单一基线（用 `just db-reset` 重置开发库），发布后改走严格前向增量迁移（见 [数据库迁移策略](docs/subsystems/core.md#数据库迁移策略)）。
- **契约与生成物**：形状、端点与订阅改 `crates/protocol/src/contract`，改完跑 `just gen-protocol`（全量 `just gen`），不手改 TS 生成物；`vibevalley-core` 的 golden 变更跑 `just gen-goldens`。
- **异步与并发**：共用单一 `vibevalley_kit::rt`，异步函数与 `Drop` 禁止 `rt::block_on`（用 `close_async`）；测试用 `start_paused` + `ManualClock`，原子内核走 `just rust-loom`；`crates/rich` 重计算离线程卸载（见 [Rust 异步并发规范](docs/style/rust-async-concurrency.md)）。
- **笔记、文案与密钥**：笔记采用目录化存储、3+1 `NoteType`（`doc`、`base`、`canvas`、`media`）与 Loro 实时协同（见 [Note](docs/subsystems/note.md)）。对用户的话进 `crates/i18n/locales/`，对模型的话用中文写进 `crates/server/assets`；密钥包进 `Secret`。
- **测试与编译纪律**：服务端测试在各包 `tests/` 下用 scripted 引擎与真 git 离线跑，不写硬编码睡眠，修缺陷补 `regression` 测试。先跑 `cargo test -p <crate>`，禁止并发多个 Cargo 进程争锁，保持 `RUSTC_WRAPPER` 一致（启用 `sccache` 宜设 `SCCACHE_CACHE_SIZE=40G`）。多 Agent `workspace:"share"` 工兵阶段禁止跑 `cargo`，合并后由单集成者编译。服务端不自动重载，改 `crates/` 后须重新构建并重启。
