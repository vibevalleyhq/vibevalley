# 核心状态、网关与配置（`core`）

服务端按 `internal/protocol` 运转：`store.Store`（`*Repo` + `WriteTx`）提交后原子发射 `SliceMask + DomainStamps`，`StateFeed` 投出 6 切片，`internal/server/gateway` 收口鉴权。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `internal/protocol` 契约、`Envelope` 与 `requestKey` 幂等 | SQLite 池与静态门禁（[地基](foundation.md)） |
| `SliceMask`、`DomainStamps`、`Outbox`、`LiveState`、`StateFeed` 与收件箱 | 域写规则（[工单](issue.md)、[会话](session.md)、[仓库](repo.md)、[笔记](note.md)、[频道](channel.md)） |
| `gateway` 进程内桥、HTTP/SSE、远程配对门与 RBAC | 信号仓（[客户端](app.md)）、农场（[农场](farm.md)） |
| 账号（`domain_user.go`）、`Config`、`settings.json` 与供应商（`internal/setting`） | 路由（[Vivian](vivian.md)）、`/mcp`（[插件](plugin.md)）、音画（[媒体](media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/protocol/`、`internal/env/` | 契约、权限表、`release`/`beta`/`alpha`/`dev` 目录与端口（`8787`–`8790`） |
| `internal/core/{projection*,inbox}.go`、`internal/server/{projector.go,feed/}` | `board`/`sessions`/`collab`/`inbox`/`ops`/`farm` 纯函数投影（含 `ProjectSessionViews` 与 `ProjectOpsMediaSummary`）、收件箱与 `StateFeed`（RPC 边界 `FlushPendingSync`） |
| `internal/server/{app,config,router}.go`、`internal/server/domain_*.go`、`internal/server/gateway/` | 组合根、`Config`、`Router`、扁平 CRUD 处理器（零 `svc/` 夹层、零内存项目影子表）与 `gateway` |
| `internal/store/`（`store.Store` + `*Repo`） | `WriteTx` 原子 `SliceMask + DomainStamps`、SQLite `project` 表与 SQL `issue.List` WHERE 下推 |
| `internal/server/domain_user.go`、`internal/setting/` | 账号、`settings.json` 与供应商锁 |
| `internal/cli/` | HTTP CLI |

## 写入、鉴权与切片流

```mermaid
flowchart LR
  Caller["InProc Bridge / Loopback HTTP / Remote Device / CLI"] --> GW["gateway (Token Auth + RBAC + traceId)"]
  GW --> Router["Router (Idempotency + Exhaustive Dispatch)"]
  Router --> Svc["5 Deep Domains & Flat CRUD (0 svc/)"]
  Svc --> Tx["store.Store + *Repo WriteTx + Outbox / settings.json (0600)"]
  Tx -->|"SliceMask + DomainStamps"| Feed["StateFeed (Single-Flight Dirty Merge)"]
  Feed --> Proj["Projector + internal/core (6 Slices + OpsSlice.Stamps)"]
  Proj --> Push["InProc Zero-Copy / SSE /api/v1/slice/{name}"]
  Svc -.->|"transient"| Live["LiveState -> SSE /api/v1/live"]
```

## 模型和不变量

- **契约与幂等**：`internal/protocol` 声明全部 `POST /api/v1/<op>`、强类型 `Descriptor[Req, Resp]`、权限与结构。桥直传结构（`Bridge.Call[Req, Resp]`），HTTP 返 `{ bizCode, message, data?, error?, traceId }`；`Router` 缓存 `requestKey`（≤ 64 字符）写结果 5 分钟。
- **原子脏掩码、域戳与单真源存储**：所有持久写入经 `store.Store` + `*Repo`（42 张 SQLite 表）在 `WriteTx` 内落库（含独立 SQLite `project` 表与 SQL `issue.List` WHERE 下推，彻底移除 `internal/server/svc/*` 夹层及内存项目缓存，由 `cse` `[no-svc-memory-shadow]` 强制守护），提交成功才原子发射 `SliceMask + DomainStamps`（回滚零触发）唤醒 `StateFeed` 单航班重算脏切片并推进 `OpsSlice.Stamps`。跨域与外部投递同事务写统一 `outbox` 表；流式与心跳只留 `LiveState`。
- **统一 `inbox` 与唯一实时订阅**：`inbox` 表统一承载用户通知/建议/审批与 Bot 串行工作队列，`InboxSlice` 结合待决工单与 ACL 过滤后的 `UserMentions` 投影（移出频道成员同步取消活跃 `inbox` 项）。实时订阅仅保留瞬态 `note.presence.follow`（已移除 6 条假增量流）。
- **入口鉴权与远程门**：`gateway` 按端点鉴权，服务内不应散写。默认绑 `127.0.0.1`（占用换随机端口写 `server.json`）。远程门默认关；开后只绑内网/Tailscale/LAN 独立端口，凭一次性配对码发 `vv_dev_*`，拦 `debug.*` 与 `/mcp`。
- **Solo 与 Team**：Solo 自建 `user:self`，本机 `vv_loc_*` 与配对设备读全局切片。`--team`（`VIBEVALLEY_TEAM=1`）经 `auth.bootstrap` 建首个 `owner`，由邀请或管理员建号；`domain_user.go` 以 PBKDF2-HMAC-SHA256 验密发 `vv_ses_*` 与 `vv_pat_*`（仅存 SHA-256），按 `owner`/`admin`/`member` 裁 `CollabSlice` 与 `InboxSlice`。
- **配置与设置**：无 `vibevalley.yaml`，通道、宿主与端口冻为只读 `Config`。`internal/setting` 原子写 `$VIBEVALLEY_HOME/settings.json`（`0600`，坏则转 `.bad`）；密钥入 `Secret` 仅返来源与末 4 位，写前应过 `setting.validate`。
- **供应商乐观锁与发现**：`internal/setting` 以 `revision` 锁管 `providers`（`items` + `kind` + 场景 `{provider, model}` 绑定，含 MOSS 与联网搜索），密钥分保留、替换、置空三态。`provider.id` 禁含 `/`、删除自动解绑，`custom` 必配 `baseUrl`；保存不跑付费探测，显式 `provider.verify` 经上游免费 `/models` 发现并合并手工模型且刷新 Vivian 就绪态，Vivian 默认模型收口至主对话场景配置。

## 为什么这样

- **单源加 `StateFeed`**：客户端只订不可变快照，消除前后端双态漂移与瞬态写库争锁。
- **三层切分**：`Config` 防运行期漂移，`settings.json` 独立存密钥与锁以便无库排障，协作数据归 SQLite。

## 怎么验证

- `go test ./internal/protocol/... ./internal/core/... ./internal/env/...`
- `go test ./internal/server/... ./internal/setting/... ./internal/cli/...`
