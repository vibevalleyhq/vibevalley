# 核心状态和接口

持久化状态以双后端数据库与 `internal/store`（`Service`）为唯一真源；运行中流、心跳与农场特效留内存 `LiveState`；写事务返回脏掩码 `SliceMask`，由 `StateFeed` 调 `internal/core/projection.go` 产出 6 路不可变切片。命令经薄 `Router` 穷尽分发，状态与订阅走 SSE 或进程内桥。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `SliceMask`、事务性 `Outbox`、`LiveState`、`StateFeed` 单航班 6 路切片投影与收件箱纯计算 | 各业务域表与规则（[工单](issue.md)、[帮工](session.md)、[频道](channel.md)） |
| 薄 `Router` 穷尽分发、鉴权中间件、HTTP/SSE 网关、受控远程门与 CLI 映射 | 农场画面与账本（[游戏](game.md)、[农场的皮](farm.md)）、模型工具（[助手](orchestrator.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/core/{projection,inbox}.go` | 6 路域切片纯投影与收件箱纯计算 |
| `internal/server/{app,router}.go`、`internal/server/feed/` | 不可变装配根 `App`、薄 `Router` 与单航班 `StateFeed` |
| `internal/store/` | 双后端 `Database`、迁移、表结构核验与唯一查询层 `Service` |
| `internal/server/gateway/`、`internal/cli/` | 进程内桥、HTTP/SSE 门、受控远程门与纯 HTTP CLI |

全部接口与权限见 [capabilities.md](../reference/capabilities.md)。

## 写入与切片推流主线

```mermaid
flowchart LR
  Req["HTTP / Bridge / CLI"] --> Router["Router (auth + trace_id + dispatch)"]
  Router --> Domain["Domain Service (internal/server/domains)"]
  Domain --> Tx["store Tx + Outbox"]
  Tx -->|"SliceMask"| Gate["StateFeed (dirty merge)"]
  Gate -->|"dirty slices only"| Proj["internal/core/projection (6 Slices)"]
  Proj --> Push["InProc Bridge / SSE Stream"]
  Domain -.->|"transient"| Live["LiveState -> /api/v1/live"]
```

## 模型和不变量

- **单一真源与 `Outbox`**：写库只经 `internal/store`，不维护内存影子库；外部投递同事务写 `outbox_item`，提交后按 `SliceMask` 唤醒 `StateFeed`。`internal/store` 外禁拼业务 SQL。
- **单航班脏合并**：`StateFeed` 合并并发脏信号，只重算命中切片并广播不可变快照，未脏切片零开销；`LiveState` 只存瞬态不落库。
- **统一信封与幂等**：命令走 `POST /api/v1/<路径>`，返回 `{ bizCode, message, data?, error? }`；`requestKey`（≤ 64 字符）5 分钟幂等缓存成功结果；`debug.*` 仅 `VIBEVALLEY_DEBUG=1` + 本机用户启用。
- **入口级鉴权**：`internal/server/gateway/` 按路由统一声明本机/用户/远程/机器 WS 鉴权边界，禁在业务函数体散写鉴权逻辑。

### 数据库迁移策略

- **首次公开发布前**：表结构变更压扁进 `internal/store/schema.go` 与 `migrations.go` 幂等基线（`IF NOT EXISTS`）；开发库偏离时清理重建。
- **首次公开发布后**：切换严格前向增量迁移（已发布迁移永不原地改），SQLite 迁移前自动 `VACUUM INTO` 备份（保留 5 份），启动期 `internal/store/verify.go` 核验全表全列（`#307`）。

### 收件箱

`internal/core/inbox.go` 从工单、频道提及、待批定时任务与助手待办实时纯算 `InboxKind`，不另建收件箱持久化表。

### SSE 流和其余路由

`GET /api/v1/slice/{name}`（带 `Accept: application/json` 或 `?once=1` 返快照，否则 SSE 续读）、`GET /api/v1/live`（`/events`）、`GET /api/v1/issue/watch/:id`、`GET /api/v1/subscribe/<name>` 与附件 `Range` / 媒体流 / `/mcp`。所有 SSE 周期心跳，断连即释放订阅。

### 受控远程访问与 Team 多用户模式

- **Solo 单人零配置（默认）**：`TeamMode=false` 时开机自动播种本地 Owner（`user:self`），桌面进程内与本机回环 `vv_loc_*` / 配对设备 `vv_dev_*` 免登录直用，`StateFeed` 零拷贝直读全局切片。
- **Team 单实例多用户（`--team` / `VIBEVALLEY_TEAM=1` / `postgres://`）**：首启经 `auth.bootstrap` 初始化首个 `owner`；通过 `user.invite.create` + `auth.register` 或管理员 `user.create` 增员；`auth.login` 经 PBKDF2-HMAC-SHA256 验密签发 `vv_ses_*` 会话令牌，另支持 CLI `vv_pat_*`（均只存 SHA-256）；`gateway` 实施 `owner`/`admin`/`member` 三角色 RBAC，并按调用者身份投影 `CollabSlice`（可见频道、个人未读与成员名录 `Users`）与 `InboxSlice`；预留 `user_identity` 外部身份绑定表。
- **远程配对监听**：默认关闭，仅本机 Owner 或 Team Admin 开启，按显式地址 → Tailscale → LAN → 回环绑定独立端口（拒公网），远程门强制鉴权并拦截 `debug.*` 与 `/mcp`。

## 为什么这样

- **数据库单源 + `Outbox` + `LiveState`**：消除影子库漂移与高频瞬态写库，保证外部投递因果一致。
- **薄 `Router` + 进程内直调**：桌面端同进程免网络序列化，新增端点在协议与路由表处集中对齐。
- **投影填文案 + 单源能力表**：避免客户端折叠业务状态与历史文案兼容负担。

## 还没做的

- `can` 收敛为 `user` 与 `remote`，agent 工具按角色配置：`#52`。

## 怎么验证

- `go test ./internal/core/... ./internal/store/... ./internal/server/... ./internal/cli/...`
