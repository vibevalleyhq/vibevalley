# AGENTS.md：Rust 与服务端规矩

仅放 `crates/` 专属且静态门禁未覆盖的约定；全局红线见 [AGENTS.md](AGENTS.md)，架构见 [architecture.md](docs/architecture.md)。

- **产品形态 Feature（`solo` / `team`）**：业务层仅分两种产品形态——默认 `solo`（`default = []`，Server + Client 一体部署，内置 SQLite，仍支持通过 `cli` 在远端机器运行 Agent）与叠加 `team`（`--features team`，仅 `crates/server` / `crates/store-sql` 暴露，用于 Server / Client / CLI 分离部署并拉起 `v-db/postgres` 等多人能力）；`v/*` 底层通用包保持技术正交，`fake`/`loom`/`ts-gen`/`shot`/`nsh-dev`/`eval` 仅作内部研发开关。
- **持久化与迁移**：外部投递同事务写 `Outbox`。首次公开发布前数据库压扁进单一基线（`just db-reset`），发布后走严格前向增量迁移（[数据库迁移策略](docs/subsystems/core.md#数据库迁移策略)）。
- **契约与生成物**：形状、端点与订阅改 `crates/protocol/src/contract`，改完跑 `just gen-protocol`（全量 `just gen`），不手改 TS 生成物；`vibevalley-core` golden 变更跑 `just gen-goldens`。
- **并发与测试**：测试用 `start_paused` + `ManualClock`，原子内核走 `just rust-loom`（[Rust 异步并发规范](docs/style/rust-async-concurrency.md)）。服务端测试在各包 `tests/` 下用 scripted 引擎与真 git 离线跑，修缺陷补 `regression` 测试。
- **笔记、文案与密钥**：笔记采用目录化存储、3+1 `NoteType`（`doc`、`base`、`canvas`、`media`）与 Loro 协同（[Note](docs/subsystems/note.md)）。对用户文案进 `crates/core/locales/`，对模型提示词用中文写进 `crates/server/assets`；密钥包进 `Secret`。
- **编译纪律**：先跑 `cargo test -p <crate>`，禁并发多 Cargo 进程争锁，保持 `RUSTC_WRAPPER` 一致；多 Agent `workspace:"share"` 工兵阶段不跑 `cargo`，合并后统一编译；改 `crates/` 后须重启服务端。
