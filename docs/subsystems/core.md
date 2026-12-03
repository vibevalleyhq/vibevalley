# 核心状态和接口

持久化状态以双后端数据库与顶层 `service/`（`Context::service`）为唯一真源；运行中流、心跳与农场特效留内存 `LiveState`；写事务返回脏掩码 `SliceMask`，由 `StateFeed` 调 `crates/core/src/projection.rs` 产出 6 路切片。命令经薄 `Router`（`router.rs`）与 `POST /api/v1/*` 进入，状态与订阅走 SSE。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `SliceMask`、事务性 `Outbox`、`LiveState`、`seq` 与 6 路切片（`Board`/`Sessions`/`Collab`/`Inbox`/`Ops`/`Farm`）的 `StateFeed` 单航班投影与推流 | 业务表与业务规则（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)、[频道](docs/subsystems/channel.md)、[定时任务](docs/subsystems/issue.md#定时任务)） |
| 切片聚合摘要与收件箱纯计算（`crates/core/src/inbox.rs`） | 农场画面与游戏账本（[游戏](docs/subsystems/game.md)、[农场的皮](docs/subsystems/farm.md)） |
| 全部 HTTP/SSE 路由（`/api/v1/slice/{name}`、`/live`、`/events`、观察流、订阅流与 `GET`/`PUT`） | 频道/Note/观察流内部事件内容与 `/mcp` 工具 |
| `ENDPOINTS`/`NATIVE_ENDPOINTS`、`Router` 穷尽分发、`can`、`CallerContext`、`requestKey`、`dryRun`、`InvokeObserver`、`FaultGate`、`HostDebugBridge`、`GatewayPorts` 与 CLI 映射 | 各域业务实现与模型工具（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/core/src/{projection,inbox}.rs` | 6 路纯投影（含 `BoardSummary`/`MediaSummary`/`ChannelSummary`）、离线 `SliceBundle` 与收件箱纯计算 |
| `crates/server/src/{main,app,router}.rs` | 启动与不可变 `App`/`App::close`；约 200 行薄 `Router`（`check_can`、`trace_id`、`FaultGate`、`InvokeObserver`、穷尽分发） |
| `crates/server/src/{log,context}/`、`crates/store-sql/src/{db,service}/` | 日志/追踪、`Context`（`service`/`task`/`live`/`outbox`/`feed`/`clock`）；双后端 `Database`、36 张实体与唯一查询层 `Service` |
| `crates/protocol/src/{contract,native,envelope}.rs` | 契约形状、切片、`LiveEvent`、`DebugKit`、[remote.rs](crates/protocol/src/contract/remote.rs)、`host.rs`、`EndpointId`、`SUBSCRIPTIONS`、`BizCode` 与 `ApiError` |
| `crates/server/src/gateway/{api,bridge,http,remote}/`、`crates/cli/src/` | `GatewayPorts`、GPUI 桥、Axum 网关（4 类鉴权提取器、上传/Range、机器 WS、SSE、`/mcp`）、远程门与纯 HTTP CLI |

全部接口与权限见 [capabilities.md](docs/reference/capabilities.md)。

## 模型和不变量

### 状态真源、瞬态与切片投影

- **单一真源与 `Outbox`**：写库只经 `ctx.service`，不维护内存影子库；外部投递同事务写 `outbox_item`，提交后 `ctx.mark_dirty(mask)` 唤醒 `StateFeed`。`crates/store-sql/src/{db,service}/` 外禁止 `sea_orm::` 与 `db::entity` 导入。
- **瞬态进 `LiveState`**：实时步骤、心跳与农场特效只写内存 `LiveState`，不入库。
- **单航班脏合并与 6 路切片**：`StateFeed` 经 `SliceWakeGate`（受 `loom` 检验）合并脏信号，仅对命中切片查库并投影为共享 `Arc<str>` JSON 写入 `tokio::sync::watch`，未脏切片零开销。文案仅在投影时填入；`BoardSummary`/`MediaSummary`/`ChannelSummary` 只含结构化枚举与计数。`SliceBundle` 仅用于离线夹具。
- **薄 `Router` 与 `DebugKit`**：无条件分配非零 `trace_id` 并跨 `spawn_traced` 传播 span；`debug.*` 仅 `VIBEVALLEY_DEBUG=1` + `Caller::User` 启用（否则 `BizCode::Refused`），诊断包统一脱敏；桌面远程调试走 VDP（[客户端](docs/subsystems/app.md#本地轻应用与-vdp-远程调试)）。

### 数据库迁移策略

- **首次公开发布前（pre-1.0 / 首个公开 alpha/beta 标签之前）**：允许将服务端表结构变更压扁为 `crates/store-sql/src/db/migration/` 下的单一基线迁移，不堆叠历史增量迁移或旧数据清洗脚本；所有基线 `CREATE TABLE` / `CREATE INDEX` 与 FTS5 / GIN DDL 均带 `IF NOT EXISTS`，保证在已最新本机库上重跑幂等。本机开发库偏离基线时运行 `just db-reset`（默认备份 `~/.vibevalley-dev/server.db` 为 `server.db.bak-<timestamp>` 并删除 `-wal`/`-shm`，不触碰其他通道除非显式传参或设 `VIBEVALLEY_HOME`），下次启动干净重建。
- **首次公开发布后**：切换为严格前向增量迁移（由 `seaql_server_migrations` / `seaql_migrations` 跟踪，已发布迁移永不原地修改）；SQLite 存在待执行迁移时启动自动执行 `VACUUM INTO` 备份至 `<home>/backup/`（滚动保留 5 份），配合写表 `revision` 乐观锁与启动期 `verify_schema` 全表全列校验守住升级安全（#307）。

### 收件箱

`crates/core/src/inbox.rs` 从当域任务、频道提及、待批定时任务与 `pi.inbox` 实时纯算 9 类 `InboxKind`（带稳定 id、`who` 与预填 `words`）：`review`、`ask`、`fix`、`interrupted`、`conflict`、`quiet`、`mention`、`cron-ask`、`budget_reached`。子任务自动合入不单独生 `review`；页面经 `freshOf`（`apps/mac/ui/features/inbox/fresh.ts`）过滤首次存量，避免重复响铃。

### SSE 流和其余路由

| 路径 | 初始与后续推送 | 消费者 |
|---|---|---|
| `GET /api/v1/slice/{name}`（6 路） | `Accept: application/json` 或 `?once=1` 返快照；SSE 支持 `Last-Event-ID`/`?after=<seq>`，经 `WatchStream` 脏合并推送 | HTTP 客户端、CLI |
| `GET /api/v1/live`（别名 `/events`） | 订阅 `LiveState` 推送 `SessionEvent`、`Notice`、`Runtime` | 页面 |
| `GET /api/v1/issue/watch/:id` | 任务状态、保留轨迹与缺口（[观察执行](docs/subsystems/issue.md#观察执行)） | `issue watch` |
| `GET /api/v1/subscribe/<name>?payload=` | 校验 `Subscription::CAN`（无权 `403`）后按 `after` 补齐并流推；首帧前拒绝回 JSON 错误 | `channel.{follow,reports}`、`note.{follow,suggestion.follow,presence.follow}`、`session.watch`、`issue.watch` |

其余路由：`GET /api/v1/attachment/<id>`（支持 Bearer/`?token=` 与 HTTP `Range`）、`PUT/GET /api/v1/media/input/<id>/content`、`GET /api/v1/media/speech/<id>/stream`、`/mcp`。所有 SSE 每 20 s 发 `: ping` 心跳，断连即释放源订阅；写接口返回 `seq` 供页面结算乐观意图。

### HTTP 接口与命令行

- **统一 `POST /api/v1/<路径>` 与全信封**：`.` 换 `/`；成功返 `200 { bizCode: 0, message: "ok", data? }`，失败按六位 `BizCode`（`100xxx`–`700xxx`）经 `BIZ_CODE_META` 映射 HTTP 状态码与 `{ bizCode, message, error?: { next?, settings? } }`。
- **Axum 鉴权提取器（`gateway/http/auth.rs`）**：`Authenticated`（Bearer 或本机 `from_the_farm`）、`AuthenticatedQuery`（另允 `?token=`，媒体路由拒 `SCOPE_REMOTE_MACHINE`）、`LocalOnly`（仅本地回环 `/mcp`，拒 `vv_dev_`）、`machine_ws::upgrade`（强校验 `SCOPE_REMOTE_MACHINE`）。流式上传限 512 MB / 300 s，分段下载用 64 KiB `ReaderStream`。
- **幂等、开关与试跑**：`requestKey`（≤ 64 字符）5 分钟幂等缓存成功结果；开关用幂等 `*.set`；破坏性操作配对 `preview*` 试跑；拒绝附 `error.next`；CLI 为纯 HTTP 客户端，按 `--server` > `auth.json` > `server.json` 解析地址并支持 `auth`/`remote` 子命令。

### 受控远程访问

- **默认关闭与绑定优先级**：仅本机 `Caller::User` 可调 `remote.enable`，按显式 `bindAddr` → 在线 Tailscale IPv4（`100.64.0.0/10`）→ 本机私网 LAN IPv4（`lan.rs`）→ `127.0.0.1` 绑定独立端口（通道端口 `+ 100`，拒绑定公网/通配，除非 `VIBEVALLEY_REMOTE_ALLOW_ALL=1`）。
- **配对与权限**：`remote.pair.create` 生成 5 分钟一次性配对码与 `vibevalley://pair` 深链（支持 `SCOPE_REMOTE_CLIENT` / `SCOPE_REMOTE_MACHINE`）；`remote.pair.exchange` 受速率限制，核验后作废配对码并签发 `vv_dev_*` Bearer（`remote_device` 只存 SHA-256）。除配对换领外远程门强制 Bearer 鉴权（`Caller::Remote`），已撤销或未知令牌返 `401`；严格拦截 `debug.*`、`/mcp` 及全部 `Caller::User` 专属管理端点。

## 怎么走

1. **写入与切片更新**：请求入 `Router`（鉴权/追踪/分发）→ 域经 `ctx.service` 事务落库并同事务写 `Outbox` → `ctx.mark_dirty(mask)` 唤醒 `StateFeed` → `SliceWakeGate` 单航班投影写 `watch` → HTTP 走 `WatchStream`、桥走单帧 ACK 推流。
2. **启停**：`main → log::init → create_app`（建库、不可变构造各域与 `Router`）→ 挂后台任务至 `TaskGroup`、接回在场会话并补投 `Outbox` → `gateway::serve` 写 `server.json` → 停机调 `App::close()` 排空任务并关库（SQLite 执行 `wal_checkpoint(TRUNCATE)`）。

## 和谁打交道

- 标脏域：`issue`/`runtime`/`channel`/`note`/`cron`/`agent`/`game`；消费 `Outbox`/`LiveState`：`runtime`/`agent`/`channel`/`connector`/`note`/`game`；客户端：`apps/mac`（桥）、`apps/mobile`（远程门）、`vibevalley` CLI（HTTP）。

## 为什么这样

- **数据库单源 + `Outbox` + `LiveState`**：消除影子库双写漂移与高频瞬态写库，保证外部投递因果一致。
- **薄 `Router` 编译期穷尽分发 + 顶层 `service/`**：零进程内 JSON 往返，新增端点编译期暴露缺口，双后端查询集中治理。
- **投影填文案 + `POST /api/v1/<op>` + SSE**：避免双端状态折叠与历史文案兼容负担，能力表单源派生 `capabilities.md`。

## 还没做的

- `can` 收敛为 `user` 与 `remote`，agent 工具按角色配置：`#52`。

## 怎么验证

- `crates/core/tests/projection.rs`、`crates/server/tests/{contract,start}.rs`、`crates/cli/tests/cli.rs`。
