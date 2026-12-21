# 核心状态、网关与配置（`core`）

服务端按 `internal/protocol` 运转：`internal/store` 写事务返 `SliceMask`，`StateFeed` 投出 6 切片，`internal/server/gateway` 收口鉴权。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `internal/protocol` 契约、`Envelope` 与 `requestKey` 幂等 | SQLite 池与静态门禁（[地基](foundation.md)） |
| `SliceMask`、`Outbox`、`LiveState`、`StateFeed` 与收件箱 | 域写规则（[工单](issue.md)、[会话](session.md)、[仓库](repo.md)、[笔记](note.md)、[频道](channel.md)） |
| `gateway` 进程内桥、HTTP/SSE、远程配对门与 RBAC | 信号仓（[客户端](app.md)）、农场（[农场](farm.md)） |
| 账号（`svc/user`）、`Config`、`settings.json` 与供应商（`svc/setting`） | 路由（[Vivian](vivian.md)）、`/mcp`（[插件](plugin.md)）、音画（[媒体](media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/protocol/`、`internal/env/` | 契约、权限表、`release`/`beta`/`alpha`/`dev` 目录与端口（`8787`–`8790`） |
| `internal/core/{projection*,inbox}.go`、`internal/server/{projector.go,feed/}` | `board`/`sessions`/`collab`/`inbox`/`ops`/`farm` 纯函数投影（含线上 `ProjectLiveSessionViews` 与 `ProjectOpsMediaSummary`）、收件箱与 `StateFeed` |
| `internal/server/{app,config,router}.go`、`internal/server/gateway/` | 组合根、`Config`、`Router` 与 `gateway` |
| `internal/server/svc/user/`、`internal/server/svc/setting/` | 账号、`settings.json` 与供应商锁 |
| `internal/cli/` | HTTP CLI |

## 写入、鉴权与切片流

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

- **契约与幂等**：`internal/protocol` 声明全部 `POST /api/v1/<op>`、权限与结构。桥直传结构，HTTP 返 `{ bizCode, message, data?, error?, traceId }`；`Router` 缓存 `requestKey`（≤ 64 字符）写结果 5 分钟。
- **脏合并与瞬态**：提交按 `SliceMask` 唤醒 `StateFeed` 单航班重算脏切片，未脏不重算。外部投递同事务写 `outbox_item`；流式与心跳只留 `LiveState`。
- **纯算收件箱**：`internal/core` 由待决工单、提及、待批定时任务与 `ComputerTakeover`（[桌面](computer.md)）纯算 `InboxSlice`，不建表。
- **入口鉴权与远程门**：`gateway` 按端点鉴权，服务内不应散写。默认绑 `127.0.0.1`（占用换随机端口写 `server.json`）。远程门默认关；开后只绑内网/Tailscale/LAN 独立端口，凭一次性配对码发 `vv_dev_*`，拦 `debug.*` 与 `/mcp`。
- **Solo 与 Team**：Solo 自建 `user:self`，本机 `vv_loc_*` 与配对设备读全局切片。`--team`（`VIBEVALLEY_TEAM=1`）经 `auth.bootstrap` 建首个 `owner`，由邀请或管理员建号；`svc/user` 以 PBKDF2-HMAC-SHA256 验密发 `vv_ses_*` 与 `vv_pat_*`（仅存 SHA-256），按 `owner`/`admin`/`member` 裁 `CollabSlice` 与 `InboxSlice`。
- **配置与设置**：无 `vibevalley.yaml`，通道、宿主与端口冻为只读 `Config`。`svc/setting` 原子写 `$VIBEVALLEY_HOME/settings.json`（`0600`，坏则转 `.bad`）；密钥入 `Secret` 仅返来源与末 4 位，写前应过 `setting.validate`。
- **供应商乐观锁与发现**：`svc/setting` 以 `revision` 锁管 `providers`（`items` + `kind` + 场景 `{provider, model}` 绑定，含 MOSS 与联网搜索），密钥分保留、替换、置空三态。`provider.id` 禁含 `/`、删除自动解绑，`custom` 必配 `baseUrl`；保存不跑付费探测，显式 `provider.verify` 经上游免费 `/models` 发现并合并手工模型且刷新 Vivian 就绪态，Vivian 默认模型收口至 `Primary Chat`（`orchestrator`）。

## 为什么这样

- **单源加 `StateFeed`**：客户端只订不可变快照，消除前后端双态漂移与瞬态写库争锁。
- **三层切分**：`Config` 防运行期漂移，`settings.json` 独立存密钥与锁以便无库排障，协作数据归 SQLite。

## 还没做的

- 角色收敛与按角色授权 Agent 工具：`#52`。
- 公开发布后切前向增量迁移与备份：`#307`。

## 怎么验证

- `go test ./internal/protocol/... ./internal/core/... ./internal/env/...`
- `go test ./internal/server/... ./internal/server/svc/user/... ./internal/server/svc/setting/... ./internal/cli/...`
