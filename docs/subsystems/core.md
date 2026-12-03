# 核心状态和接口

持久化状态以双后端数据库与 `crates/store-sql/src/service/`（`Context::service`）为唯一真源；运行中流、心跳与农场特效留内存 `LiveState`；写事务返回脏掩码 `SliceMask`，由 `StateFeed` 调 `crates/core/src/projection.rs` 产出 6 路切片。命令经薄 `Router` 穷尽分发，状态与订阅走 SSE 或进程内桥。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `SliceMask`、事务性 `Outbox`、`LiveState`、`StateFeed` 单航班 6 路切片投影与收件箱纯计算 | 各业务域表与规则（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)、[频道](docs/subsystems/channel.md)） |
| 薄 `Router` 穷尽分发、鉴权提取器、HTTP/SSE 网关、受控远程门与 CLI 映射 | 农场画面与账本（[游戏](docs/subsystems/game.md)、[农场的皮](docs/subsystems/farm.md)）、模型工具（[助手](docs/subsystems/orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/core/src/{projection,inbox}.rs` | 6 路域切片纯投影与收件箱纯计算 |
| `crates/server/src/{app,router}.rs`、`crates/server/src/context/` | 不可变装配根 `App`、薄 `Router` 与共享 `Context`（`service`/`live`/`outbox`/`feed`） |
| `crates/store-sql/src/{db,service}/` | 双后端 `Database`、迁移、包内私有实体与唯一查询层 `Service` |
| `crates/server/src/gateway/`、`crates/cli/src/` | 进程内桥、Axum HTTP/SSE 门、受控远程门与纯 HTTP CLI |

全部接口与权限见 [capabilities.md](docs/reference/capabilities.md)。

## 写入与切片推流主线

```mermaid
flowchart LR
  Req["HTTP / Bridge / CLI"] --> Router["Router (auth + trace_id + match)"]
  Router --> Domain["Domain Service"]
  Domain --> Tx["ctx.service SQL Tx + Outbox"]
  Tx -->|"SliceMask"| Gate["StateFeed + SliceWakeGate"]
  Gate -->|"dirty slices only"| Proj["core::projection (6 Slices)"]
  Proj --> Push["Bridge ACK / SSE WatchStream"]
  Domain -.->|"transient"| Live["LiveState -> /api/v1/live"]
```

## 模型和不变量

- **单一真源与 `Outbox`**：写库只经 `ctx.service`，不维护内存影子库；外部投递同事务写 `outbox_item`，提交后 `mark_dirty(mask)` 唤醒 `StateFeed`。`crates/store-sql` 外禁导 `sea_orm::` 与 `db::entity`。
- **单航班脏合并**：`StateFeed` 经 `SliceWakeGate`（受 `loom` 检验）合并脏信号，只重算命中切片并共享 `Arc<str>`，未脏切片零开销；`LiveState` 只存瞬态不落库。
- **统一信封与幂等**：命令走 `POST /api/v1/<路径>`，返回 `{ bizCode, message, data?, error? }`；`requestKey`（≤ 64 字符）5 分钟幂等缓存成功结果；`debug.*` 仅 `VIBEVALLEY_DEBUG=1` + 本机用户启用。
- **签名级鉴权**：`gateway/http/auth.rs` 在 handler 签名声明提取器（`Authenticated` / `AuthenticatedQuery` / `LocalOnly` / 机器 WS），禁在函数体散写鉴权。

### 数据库迁移策略

- **首次公开发布前**：表结构变更压扁进 `crates/store-sql/src/db/migration/` 单一幂等基线（`IF NOT EXISTS`）；开发库偏离时跑 `just db-reset` 备份并重建。
- **首次公开发布后**：切换严格前向增量迁移（已发布迁移永不原地改），SQLite 迁移前自动 `VACUUM INTO` 备份（保留 5 份），启动期 `verify_schema` 核验全表全列（`#307`）。

### 收件箱

`crates/core/src/inbox.rs` 从工单、频道提及、待批定时任务与 `pi.inbox` 实时纯算 9 类 `InboxKind`，不另建收件箱持久化表。

### SSE 流和其余路由

`GET /api/v1/slice/{name}`（带 `Accept: application/json` 或 `?once=1` 返快照，否则 SSE 续读）、`GET /api/v1/live`（`/events`）、`GET /api/v1/issue/watch/:id`、`GET /api/v1/subscribe/<name>` 与附件 `Range` / 媒体流 / `/mcp`。所有 SSE 每 20 s 心跳，断连即释放订阅。

### 受控远程访问

默认关闭，仅本机 `Caller::User` 开启，按显式地址 → Tailscale → LAN → 回环绑定独立端口（拒公网）；配对码 5 分钟一次性换领 `vv_dev_*` Bearer（库只存 SHA-256），远程门强制鉴权并拦截 `debug.*`、`/mcp` 与本机管理端点。

## 为什么这样

- **数据库单源 + `Outbox` + `LiveState`**：消除影子库漂移与高频瞬态写库，保证外部投递因果一致。
- **薄 `Router` 编译期穷尽分发 + 顶层 `service/`**：零进程内 JSON 往返，新增端点编译期暴露缺口。
- **投影填文案 + 单源能力表**：避免双端状态折叠与历史文案兼容负担。

## 还没做的

- `can` 收敛为 `user` 与 `remote`，agent 工具按角色配置：`#52`。

## 怎么验证

- `cargo test -p vibevalley-core --test projection`、`cargo test -p vibevalley-server --test contract --test start`、`cargo test -p vibevalley-cli`。
