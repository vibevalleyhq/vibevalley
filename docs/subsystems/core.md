# 核心状态、网关与配置（`core`）

服务端核心骨架围绕单一协议契约 `internal/protocol` 运转：写事务落入 `internal/store` 并返回脏掩码 `SliceMask`，由单航班 `StateFeed` 产出 6 路不可变切片；入口由 `internal/server/gateway` 统一执行本机/远程配对与多用户 RBAC；团队账号（`svc/user`）、运行期 `settings.json` 与 AI 供应商连接（`svc/setting`）在此闭环。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `internal/protocol` 全量端点表、强类型请求/响应、`Envelope` 与 `requestKey` 幂等 | SQLite 连接池、表结构核验与分层静态门禁（[地基](foundation.md)） |
| `SliceMask`、事务 `Outbox`、瞬态 `LiveState`、`StateFeed` 6 路不可变切片与收件箱纯投影 | 各业务域写规则（[工单与看板](issue.md)、[会话与队友](session.md)、[代码仓与工作树](repo.md)、[笔记与知识](note.md)、[频道与连接器](channel.md)） |
| `gateway` 进程内直调桥、回环 HTTP/SSE 门、受控远程配对门与入口 RBAC | 双端 UI 信号仓（[客户端](app.md)）、3D 农场账本与渲染（[农场与游戏](farm.md)） |
| Solo/Team 用户与令牌鉴权（`svc/user`）、启动配置、`settings.json` 密钥脱敏与供应商连接（`svc/setting`） | 对话模型路由（[自研 Vivian](vivian.md)）、两工具 `/mcp`（[插件与网关](plugin.md)）、音画生成执行（[媒体与动效](media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/protocol/`、`internal/env/` | HTTP/SSE/桥接/宿主契约真源、端点权限表与 `release`/`beta`/`alpha`/`dev` 通道目录及默认端口（`8787`–`8790`） |
| `internal/core/{projection,inbox}.go`、`internal/server/{projector.go,feed/}` | 6 路切片（`board`/`sessions`/`collab`/`inbox`/`ops`/`farm`）纯投影、收件箱计算与单航班 `StateFeed` |
| `internal/server/{app,config,router}.go`、`internal/server/gateway/` | 不可变组合根、只读开机 `Config`、薄 `Router`、进程内零拷贝桥、回环 HTTP/SSE 与受控远程配对门 |
| `internal/server/svc/user/`、`internal/server/svc/setting/` | Solo/Team 账号、邀请与会话/PAT 令牌服务；`settings.json` 原子读写、密钥脱敏与 AI 供应商乐观锁管理 |
| `internal/cli/` | 共享 `internal/protocol` 解码器的纯 HTTP 命令行客户端 |

## 写入、鉴权与切片推流主线

```mermaid
flowchart LR
  Caller["InProc Bridge / Loopback HTTP / Remote Device / CLI"] --> GW["gateway (Token Auth + RBAC + traceId)"]
  GW --> Router["Router (Idempotency + Exhaustive Dispatch)"]
  Router --> Svc["L3 Services (internal/server/svc/*)"]
  Svc --> Tx["internal/store Tx + Outbox / settings.json (0600)"]
  Tx -->|"SliceMask"| Feed["StateFeed (Single-Flight Dirty Merge)"]
  Feed --> Proj["Projector + internal/core (6 Immutable Slices)"]
  Proj --> Push["InProc Zero-Copy / SSE /api/v1/slice/{name}"]
  Svc -.->|"transient"| Live["LiveState -> SSE /api/v1/live"]
```

## 模型和不变量

- **单一协议契约与统一信封**：`internal/protocol` 声明全部 `POST /api/v1/<op>` 端点、角色权限与结构体；进程内桥零 JSON 直传，HTTP 统一返回 `{ bizCode, message, data?, error?, traceId }`；带 `requestKey`（≤ 64 字符）写请求缓存 5 分钟成功结果保幂等。
- **单航班脏合并与瞬态分离**：写事务提交后按 `SliceMask` 唤醒 `StateFeed` 合并重算脏切片，未脏切片零开销；外部投递同事务写 `outbox_item`；流式文本与心跳只留内存 `LiveState` 不落库。
- **纯计算收件箱**：`InboxSlice` 从待决工单、频道提及、待批定时任务与桌面接管急停态（`ComputerTakeover`，联动 [桌面操控](computer.md)）实时纯算，不建收件箱持久化表。
- **入口级鉴权与受控远程门**：鉴权在 `internal/server/gateway` 按端点统一拦截，业务服务内禁散写鉴权。服务端默认仅绑 `127.0.0.1`（桌面端口占用时回落随机端口并写 `server.json`）；远程门默认关闭，开启后仅按显式内网/Tailscale/LAN 独立端口监听，凭一次性配对码签发 `vv_dev_*` 设备令牌，并硬拦 `debug.*` 与 `/mcp`。
- **Solo 零配置与 Team 多用户同构**：Solo 模式自动播种 `user:self`，本机 `vv_loc_*` 与配对设备直读全局切片；`--team`（`VIBEVALLEY_TEAM=1`）经 `auth.bootstrap` 建首个 `owner`，支持邀请或管理员建号，PBKDF2-HMAC-SHA256 验密签发 `vv_ses_*` 与 `vv_pat_*`（仅存 SHA-256），执行 `owner`/`admin`/`member` RBAC 并按身份裁剪 `CollabSlice` 与 `InboxSlice`。
- **只读启动配置与 `0600` 原子设置**：无 `vibevalley.yaml`；通道、家目录、端口在开机时冻结为只读 `Config`。运行期设置经临时文件原子改名写 `$VIBEVALLEY_HOME/settings.json`（`0600`，坏文件转 `.bad` 空启动）；密钥封入 `Secret` 仅返来源与末四位，写入必先 `setting.validate`。
- **供应商乐观锁与三态密钥**：`svc/setting` 以 `revision` 乐观锁管理 `providers`（最多 32 条连接如 MOSS、用途绑定与联网搜索）；密钥支持省略保留、替换、置空三态；用途仅绑启用且有密钥的连接，解绑与删停同次原子提交，任务启动冻结凭据且保存不触发付费探测。

## 为什么这样

- **库单源 + `StateFeed` 6 切片**：客户端只订阅不可变快照，彻底消灭前后端双份状态折叠漂移与高频瞬态写库锁争用。
- **配置/设置/数据库三层切分**：开机参数防运行期漂移，`settings.json` 承载本机密钥与供应商乐观锁以支持无库冷启动排障，业务协作数据统一归入 SQLite。

## 还没做的

- 调用者角色收敛与按角色精细化授权 Agent 工具：`#52`。
- 首次公开发布后切换严格前向增量迁移与自动备份：`#307`。

## 怎么验证

- `go test ./internal/protocol/... ./internal/core/... ./internal/env/...`
- `go test ./internal/server/... ./internal/server/svc/user/... ./internal/server/svc/setting/... ./internal/cli/...`
