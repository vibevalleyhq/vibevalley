# 地基

服务端、命令行、原生应用与脚本共用的工程骨架：Cargo 四环与 pnpm 工作区、L0–L4 无环装配、Rust 契约单源生成、双后端数据库与测试分层。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| Cargo/pnpm 工作区依赖边界、服务端扁平单数分层与 `v-ward` 静态门禁 | 各包对外细节（各包 `README.md`）与业务规则（各子系统文档） |
| 契约真源生成（`crates/protocol` → `packages/protocol`）与双后端 SQL 底座 | 核心状态推流与路由（[核心状态](docs/subsystems/core.md)） |
| 测试金字塔、词典（`crates/core`）与模型提示（`assets/`）分工 | 页面分层（[客户端](docs/subsystems/app.md)）、用语标准（[用语表](docs/README.md#用语)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `Cargo.toml`、`justfile`、`v/ward/`、`ward.toml`、`ward.lock` | 工作区、四角色治理引擎与声明式边界/棘轮/数目字水位 |
| `pnpm-workspace.yaml`、`vite.config.ts`、`scripts/` | TS catalog、oxlint、生成器与文档/发版脚本 |
| `v/`、`crates/protocol/`、`crates/store-sql/` | Ring 0 通用框架（[v](docs/subsystems/kit.md)）、契约源与双后端持久化服务 |
| `crates/server/src/{app,router}.rs`、`crates/core/` | 不可变组合根、薄路由与中英双语词典 |

## 分层拓扑与契约流

```mermaid
flowchart TD
  V["v/: core · net · db · vfs · term · oar · agent · shiki · pele · gfx · diorama · ward"] --> L0["L0 Pure Core: crates/protocol · crates/core"]
  L0 --> L1["L1 Product Domains: note · media · agent · rich · whiteboard · workspace"]
  L1 --> L2["L2 Store: store-sql (sql_table! isolated)"]
  L2 --> L3["L3 Hosts: server (App -> Router -> Gateway) · cli · apps/mac"]
  L0 -->|"just gen-protocol"| TS["packages/protocol (shapes / schema / endpoints / client .gen.ts)"]
```

## 模型和不变量

- **四环与 L0–L4 无环 DAG**：服务端按基础设施 → 能力底座 → 深业务域（禁横向互赖）→ 助手装配 → `orchestration/` 组织；`gateway/` 禁导业务域；`create_app` 不可变装配，无运行时 handler `HashMap` 与晚绑定钩子（`v/ward/src/guard.rs` 与 `ward.toml` 强拦）。
- **进门解码一次与强类型错误**：HTTP、`HostOp`、文件与厂商响应在入口 serde 解码，门内禁传 `serde_json::Value`；密钥包入 `Secret`；生产代码禁 `Result<T, String>` 与 `.map_err(stringify)`（`rust_result_string = 0`、`rust_map_err_stringify = 0`），各 crate 声明强类型错误枚举，依赖 `v-core` 的 crate 实现 `ErrorClass`/`Reportable`，服务端统一经 `report_to_api`（`mirror_enum!`）映射为 `ApiError` + `BizCode`。
- **统一可观测性（Log · Metric · Tracing）**：Rust 生产代码禁裸 `eprintln!`/`println!`，统一 `tracing` 规范字段（`error = %e`、`duration_us`、`session_id`），经 `v_telemetry::init` 自动挂载零分配开关的 `TimelineLayer` 桥接 Perfetto；指标通过 `v-telemetry` 无锁固定数组枚举 `CounterId`/`GaugeId`/`HistogramId` 记录；HTTP 入口承接合法 `x-trace-id` 并回写 `Envelope.traceId` 与响应头；TS 前端与包统一经 `@vibevalley/protocol` 的 `createLogger`/`reportIgnored`/`setLogSink` 输出（禁裸 `console.*` 与静默 `.catch(() => {})`，全仓 8 项清零棘轮由 `ward.toml` + `ward.lock` 锁死）。
- **共享运行时与确定性并发**：全进程共用 `v_core::rt`（禁 `pollster`、生产路径 `block_on` 仅限入口根、`no-block-on-in-prod` 与 `redundant_async_suffix = 0` 由 `ward.toml` 强拦）；纯渲染与引擎包（`v-gfx`、`v-pixel`、`v-whiteboard`、`v-chart`、`v-canvas`、`v-genui`、`v-markdown`、`v-component`）彻底不依赖 `v-core`，按需仅依赖零 Tokio 的 `v-geom`/`v-audio`/`v-cache`；挂钟注入 `Clock`/`ManualClock`，4 个原子内核走 `just rust-loom`。

### 契约规则和数据库

- **Rust 生成 TS**：改 `crates/protocol/src/contract/` 后跑 `just gen-protocol`，不手改生成物；进程内桥用 `trusted(link)` 免解码，远程门用 `validated(link)` 走 Zod；共享计算留在 Rust，禁 TS 孪生实现。
- **双后端 SQL（SQLite + PostgreSQL）**：`v_db`（`SqlPool` + `qb`）共用 `Database`；SQLite 开 WAL + 读写池分离（单连接串行写），传 `VIBEVALLEY_DATABASE_URL` 切 PG；启动期 `verify_schema` 核验表结构。

### 测试金字塔

行为在最低可测层验证，禁硬编码睡眠（Rust 用 `start_paused`/`ManualClock`/`TurnGate`，异步测试统一顶层一次 `v_core::testing::async_test`，`test_fragmented_block_on = 0`，TS 禁 `setTimeout`）；投影与笔记规则对照 golden（`just gen-goldens`）：

| 层 | 入口 | 位置 |
|---|---|---|
| 规则 | 纯函数 | 各 crate `#[cfg(test)]` |
| 模块 | 真 git + `scripted` 运行时 | `crates/server/tests/` |
| 整体 | 真 HTTP 服务端 | `crates/server/tests/start.rs`、`crates/cli/tests/cli.rs` |
| 页面/像素农场 | `nsh/test` 与 `v-pixel` / `diorama` 单测 | `apps/mac/ui/`、`v/pixel/` |

### 话放在哪

对用户的话进 `crates/core/locales/{zh,en}/`（TS 禁硬编码中文，`web.*` 经 `crates/rich` 嵌入）；对模型的话只用中文写进 `crates/server/assets/`，要求模型按用户语言回复。

## 为什么这样

- **扁平单数装配 + `store-sql` 独占表定义**：目录直映无环 DAG，避免多层人工分组与分散查询难审计。
- **声明式预编译治理引擎 `v-ward`**：单遍持久索引 `.ward/index.v1` + 声明式 `ward.toml` + 单向收紧 `ward.lock`，消除脚本胶水与 N-API 进程开销。
- **模型提示仅留中文**：省去双语提示调优与评测漂移。

## 怎么验证

- `just check --only rust,audit,ts,gen,docs`、`just gen-protocol-check`、`just gen-i18n-check`。
