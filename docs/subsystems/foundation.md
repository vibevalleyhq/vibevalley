# 地基

服务端、命令行、原生应用与脚本共用的工程骨架：Cargo 与 pnpm 工作区、深模块、边界一次解码、契约生成、双后端数据库（SQLite + PostgreSQL）与测试分层。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| Cargo 工作区（22 成员）、pnpm 工作区、依赖版本、构建与检查 | 各包对外约定（各自 `README.md` / `lib.rs`） |
| 服务端扁平单数业务域与接入网关（`gateway/`、`service/`） | 业务行为（各子系统文档） |
| 契约（`crates/protocol` Rust 源与生成的 `packages/protocol`） | 核心状态与路由（[核心状态](docs/subsystems/core.md)） |
| 双后端数据库（SQLite + PostgreSQL）与表归属 | 业务表含义与家目录文件（[架构](docs/architecture.md#存了什么)） |
| 测试分层、替身环境、词典（`crates/i18n`）与模型提示（`assets/`）分工 | 页面分层（[客户端](docs/subsystems/app.md)）、用语标准（[用语表](docs/README.md#用语)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `Cargo.toml`、`rust-toolchain.toml`、`justfile`、`xtask/` | Rust 工作区、原子命令视图与 `cargo xtask`（`flow`/`boundaries`/`ratchets`/`protocol`/`loom`/`arch-audit`/`changed`、跨层导航 `trace`/`map`/`deps`/`ssot` 与零新依赖 QA `crap`/`dry`/`mutate`/`uml`/`viewer`） |
| `pnpm-workspace.yaml`、`vite.config.ts`、`scripts/{gen,audit,docs,release}/` | TS catalog、oxfmt/oxlint、生成脚本（词典/令牌/97 枚 reicons/图标）与审计/文档/发版脚本 |
| `crates/server/src/{main,app,boot,router}.rs` | `main → log::init → create_app → boot → gateway::serve`；不可变组合根 `App` 与 `App::close`；约 200 行薄 `Router`（`check_can`、`trace_id`、`FaultGate`、`InvokeObserver`、穷尽分发，`GatewayPorts` 承接非 RPC 流） |
| `crates/store-sql/src/{db,service}/`、`crates/server/src/{context,storage,log,orchestration,gateway}/` | 双后端 `Database`、迁移、一表一文件 36 张实体与唯一查询入口 `Service`（`Context::service`）；L4 `orchestration/` 与零业务域导入的 `gateway/` |
| `crates/protocol/src/{contract,home.rs}`、`packages/protocol/src/` | Rust 契约源与 `ts-rs` 生成物（`shapes.gen.ts`/`schema.gen.ts`/`endpoints.gen.ts`/`client.gen.ts`）；`@vibevalley/protocol/remote` 纯 Fetch 传输 |
| `crates/mcp/`、`crates/core/`、`crates/kit/` | 纯 MCP 协议与 SEP-2640（不含 agent 探测）；纯规则中心；Ring 0 基础组件包（[kit](docs/subsystems/kit.md)，含共享 Tokio `rt`） |
| `crates/rich/`、`crates/engines/{onig,pele,shiki,export}`、`crates/i18n/`、`apps/mac/crates/workspace/` | 原生富内容与底层引擎（`export` 导出自包含 HTML）；词典（`web.*` 由 `crates/rich` 嵌入）；桌面外壳 `state.db` |

## 模型和不变量

### 仓库、模块与异步错误

- **Cargo 四环工作区（22 成员）**：Ring 0 `kit` → Ring 1 `protocol/core/i18n` → Ring 2 `mcp/git/files/oar/machine/agent/runtime/rich` 与 `engines/*` → Ring 3 `server/cli`、`apps/mac`、桌面支撑 `diorama/terminal/workspace` 与 `xtask`。TS 版本集中于 `pnpm-workspace.yaml` catalog，跨包须走 `@vibevalley/*`。
- **L0–L4 无环 DAG 与严格数据边界**：服务端按 L0 基础设施 → L1 能力底座 → L2 深业务域（互不环引）→ L3 助手装配 → L4 `orchestration/` 组织；`gateway/` 禁导业务域；`crates/store-sql/src/{db,service}/` 外禁止 `sea_orm::` 与 `db::entity` 导入；`create_app` 按序不可变构造，无运行时 handler `HashMap` 与 `attach_*` 晚绑定；`xtask/src/arch_audit.rs` 与 [boundaries.rs](xtask/src/boundaries.rs) 强制拦截（架构原则见[模块设计](docs/style/module-design.md)）。
- **统一主体与单实例锁**：操作主体统一为 `Actor`（`user`/`agent(role, forUser)`/`system`）；同一家目录由锁文件保证单一工单板，其余进程只读快照。
- **边界解码一次与错误处理**：HTTP、宿主 `HostOp::from_wire`、文件与厂商响应均在入口 serde 解码，门内禁传 `serde_json::Value`；密钥包入 `Secret`；对外拒绝用带 `bizCode` 的 `ApiError`，内部用 `thiserror` enum。
- **共享运行时、追踪与虚拟时钟**：全进程共用 `vibevalley_kit::rt`（自动装 `rustls` `ring`，无 `pollster`）；热读用 `arc-swap`，锁用 `parking_lot`，超时子进程用 `run_command_with_timeout`，停机经 `App::close()` 排空 `TaskGroup`。`Router` 无条件分配非零 `trace_id` 并跨 `spawn_traced` 传播。单调时钟用 `current_or_global_handle()` + `tokio::time::Instant`，挂钟注入 `Clock`/`ManualClock`；4 个原子并发内核（`WakeGate`/`TeardownGate`/`AcpTurnMachine`/`SessionGenerationTable`）独立经 `just rust-loom` 检验。
- **零新依赖 `xtask` 导航与 QA**：仅依 `serde`/`serde_json`，提供 `trace`/`map`/`deps`/`ssot` 诊断与 `crap`/`dry`/`mutate`/`uml`/`viewer` 质量门禁。

### 契约、规则和数据库

- **Rust 为源生成 TS**：改 `crates/protocol/src/contract/` 后跑 `just gen-protocol` 同步生成 `shapes.gen.ts`、`schema.gen.ts`（`satisfies Codec<T>`）、`endpoints.gen.ts` 与 `client.gen.ts`，所有生成文件不手改。
- **门内信任、跨进程 Zod**：桌面进程内桥用 `trusted(link)` 免解码；手机远程门用 `validated(link, onReject)` 经 Zod 解码，`Transport` 之上不见 `unknown`（`scripts/audit/ssot.ts` 守卫）。
- **共享计算单源于 Rust**：跨端一致的派生值优先随切片投影下发（`assignedAgent`/`sessions`/`SessionView`），枚举判断生成表，编辑态同步计算走 `vibevalley/rich` `VvCore`，禁止 TS 孪生实现。
- **双后端数据库（SQLite + PostgreSQL）**：服务端与 `durable::SeaOrmStorage` 共用 `Database`（SeaORM 2.0.4 + SeaQuery）。SQLite 模式开 WAL、外键与 `busy_timeout`，拆只读池（≤ 6 连接）与单连接串行写（`BEGIN IMMEDIATE`），停机执行 `wal_checkpoint(TRUNCATE)` 与 `optimize`；传 `VIBEVALLEY_DATABASE_URL` 时切 PostgreSQL。启动自动跑前向增量 `Migrator::up` 并由 [verify.rs](crates/store-sql/src/db/verify.rs) 核验表结构（禁止原地修改已发布迁移）。工单账本与持久执行共用写事务与保存点（[store.rs](crates/agent/src/durable/store.rs)）。宿主 `state.db` 同用 SeaORM + SeaQuery（[schema.rs](apps/mac/crates/workspace/src/store/schema.rs)）。

Apple Silicon release WAL 批提交 p95 延迟（μs，60 次/线程，11 轮中位数，[commit_latency.rs](crates/agent/examples/commit_latency.rs)）：

| 并发写者 | 原 rusqlite 批提交 | SQLx 批提交 |
|---|---|---|
| 1 | 42 | 90 |
| 3 | 276 | 509 |
| 6 | 754 | 1027 |

### 测试金字塔

行为在最低可测层验证，高层只验接线；禁止睡眠等待（Rust 用 `until`/`TurnGate`，TS 禁 `setTimeout`）；投影与笔记规则对照 golden（`just gen-goldens` 更新）。

| 层 | 入口 | 位置 |
|---|---|---|
| 规则 | 纯函数 | 各 crate `#[cfg(test)]` |
| 模块 | 真 git + `scripted` 环境 | `crates/server/tests/*.rs` |
| 整体 | 真 `vibevalley-server` HTTP | `crates/server/tests/start.rs`、`crates/cli/tests/cli.rs` |
| 页面/纸雕 | `nsh/test` 与 `diorama` 单测 | `apps/mac/ui/**/*.test.{ts,tsx}`、`apps/mac/crates/diorama/` |

### 话放在哪

- **用户文案进词典**：`crates/i18n/locales/{zh,en}/<ns>.json`，TS 禁硬编码中文（`no-cjk-literal`）。`web.*` 由 `crates/rich` 嵌入暴露原生 `VvI18n`，生产 UI 不打入 JS 词典；`just gen-i18n` 供 Node/无宿主测试用；`vpx scripts/gen/i18n.ts check` 查缺键、未用键、英文残值与占位符。语言存于 `settings.json` `locale`。
- **模型提示在 `assets/`**：`crates/server/assets/{orchestrator/prompts.json,tools/}` 用中文写、不进词典，要求模型按用户语言回复。

## 怎么走

- **改表**：改 `crates/store-sql/src/db/{entity/<table_name>.rs,migration/}` 与 `service/`，验证双后端（`cargo test -p vibevalley-server --features postgres --test dual_db`）；宿主改 [schema.rs](apps/mac/crates/workspace/src/store/schema.rs) 跑 `cargo test -p vibevalley-workspace`（[开发指南](docs/development.md)）。
- **改接口**：改 `crates/protocol/src/contract/` → `just gen-protocol` → 实现业务域异步方法并在 [router.rs](crates/server/src/router.rs) 穷尽分发 → `just gen-capabilities`。

## 为什么这样

- **单 Rust 服务端 + 扁平单数装配**：消除多层人工分组与运行时路由表，目录直映无环 DAG，`service/` 独占 SeaORM 便于静态审计。
- **独立 `vibevalley-mcp` 与零新依赖 `xtask`**：不污染前后端契约，也不把 agent 探测塞进协议包；纯 `std` 词法分析保持秒级编译。
- **统一 SeaORM + 共享运行时 + 定向 `loom`**：兼顾单机零配置 SQLite 与企业 PostgreSQL；避免跨运行时连接析构异常；仅 4 个原子内核做穷举检验。
- **模型提示仅留中文**：避免双语提示调优与评测漂移。

## 怎么验证

- `just check --only rust` / `audit`（15 条 `arch-audit` 与并发棘轮）/ `ts` / `mac` / `mobile` / `gen,docs`。
- `cargo xtask trace|map|deps|ssot` 与 `cargo xtask crap|dry|mutate|uml`。
- `just gen-protocol-check`、`just gen-icons-check`、`just gen-i18n-check`。
