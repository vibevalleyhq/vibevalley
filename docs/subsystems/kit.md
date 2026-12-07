# 通用应用框架（`v`）

`v`（`v/{geom,audio,cache,core,telemetry,net,db,vfs,term,oar,agent,shiki,pele,chart,canvas,genui,markdown,component,whiteboard,gfx,dolly,diorama,ward}`）是零业务依赖的全栈原生与 AI 应用框架层，对照 Laravel 分层收拢底层零依赖几何/音频 DSP/缓存原语、运行时与可观测性底座、数据库与网关、外部/自研 Agent 引擎、终端、虚拟文件系统、流式 Markdown/图表/画布/GenUI/通用 GPUI 组件库/无限白板引擎/统一 2D+3D 图形与 Dolly 动效引擎/3D 纸雕渲染与代码库治理引擎。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Kit`、`Application`/`Lifecycle`、`EventBus`、`Broadcaster`、`Job`/`Outbox*`、`Schedule`/`TaskGroup`、SQL 池/`qb` 与 `PostCommitHooks`/CAS、`Cache`/`fs`/`process`/`storage`/`http`/`ws`/`web`/`sync`/`time`/`testing` | 业务 `Context` 与 6 路切片（[核心状态](docs/subsystems/core.md)）、业务表实体（`crates/store-sql`）、契约（`crates/protocol`）、业务工作流（[自研 agent](docs/subsystems/brain.md)） |

## 在哪

入口位于顶层 `v/` 下独立包：`v-geom`（纯 2D 几何原语，仅 `serde`）、`v-audio`（零依赖 PCM16 WAV 编码与纯 Rust WebAudio 级 DSP/混音引擎）、`v-cache`（纯同步有界 LRU / 分片 LRU / 字节权重缓存）、`v-core`（应用内核/错误分类 `ErrorClass`/`Reportable`/并发/事件/队列/文件/Git/存储）、`v-telemetry`（统一 `tracing` 初始化、脱敏轮转日志、`TimelineLayer` Perfetto 桥、卡顿黑盒与无锁枚举 `CounterId`/`GaugeId`/`HistogramId` 指标表）、`v-net`（HTTP/WS/网关/S3）、`v-db`（双后端 SQL/CAS/Outbox）、`v-vfs`（文件索引/搜索/监听/LOC）、`v-term`（PTY + VT）、`v-oar`（外部 Agent 驱动 + MCP）、`v-agent`（Durable Agent 构建块）、`v-shiki`（语法高亮）、`v-pele`（Mermaid 布局与流式渲染）、`v-chart`（纯 Rust 类 ECharts 交互图表引擎）、`v-canvas`（JSON Canvas 1.0 布局与 SVG 渲染）、`v-genui`（声明式 JSONL 增量 UI 运行时）、`v-markdown`（纯 Rust `O(n)` 流式 Markdown 边界扫描、自适应节拍器、半成品 JSON 补全与行内 span/图片分段解析）、`v-component`（零业务依赖的通用 GPUI/`nsh` 富媒体与虚拟化数据组件库，含 `VvMotionStage`）、`v-whiteboard`（零业务依赖无限白板 IR/编解码/交互/导出与渲染引擎，`default-features = false` 零 UI 供服务端复用）、`v-gfx`（统一 2D Metal 栅格化、手绘 `marks`、CSS/SVG `style` 与 3D `geo3d` 图形核）、`v-dolly`（纯 Rust Dolly 动效引擎：时间轴/缓动 `core`、Taffy 2D 场景树 `scene`、视频帧路由 `video`、QuickJS-JIT 沙箱 `runtime` 与确定性海报渲染 `poster`）、`v-pixel`（纯 Rust Pixelcore 像素渲染与拟音）与 `v-ward`（声明式四角色治理引擎）。

## 分层与停机顺序

```mermaid
flowchart LR
  App["Application::boot (rollback on fail)"] --> Kit["Arc<Kit> (embedded in Context)"]
  Kit --> S1["1. Modules"]
  S1 --> S2["2. TaskGroup (cancel + drain)"]
  S2 --> S3["3. Runtime"]
  S3 --> S4["4. Persistence"]
```

## 模型和不变量

- **Ring 0 零业务依赖与编译隔离**：禁止依赖任何 `vibevalley-*` 业务包或 ORM 实体（`v/ward/src/guard.rs` 强拦）；拆为 `v-geom`/`v-audio`/`v-cache`/`v-core`/`v-net`/`v-db` 彻底消除工具类污染与 Cargo feature 穿透重编。所有纯渲染/DSL/UI 包（`v-{gfx,dolly,diorama,chart,canvas,genui,markdown,component,whiteboard}`）一律禁止依赖 `v-core`，按需仅取 `v-geom`、`v-audio` 或 `v-cache`；异步 trait 与跨层 future 统一使用 `v_core::rt::BoxFuture`，`v_core::git` 全异步无 `block_on` 包装。
- **提交钩子与同键 CAS 重试**：`v_db::tx` 仅在事务提交成功后按 FIFO 执行 `PostCommitHooks` 并返回合并 `DirtyMask`；`KeyLock<K>` 串行同键写者重折版本冲突。
- **全仓原语收口**：`v/` 外禁止直调裸 `reqwest`/`axum`/`parking_lot`/`arc-swap`/`tokio::spawn`/`std::sync::Mutex` 等底层原语（由 `ward.toml` 与 `clippy.toml` 守卫）。

## 为什么这样

- **自建显式原语、不用过程宏**：贴合进程内桥、6 路切片与 OAR 并发模型，同时保住增量编译速度。

## 还没做的

- 全仓原语去重收尾：`#342`（`#343`–`#349`）。

## 怎么验证

- `cargo test -p v-core -p v-net -p v-db`、`just rust-loom v-core`、`just check --only audit`。
