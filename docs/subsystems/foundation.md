# 地基

服务端、命令行、GPU 桌面端与辅助工具共用的工程骨架：Go 1.27 单模块（`CGO_ENABLED=0`）无环分层装配、强类型协议契约、双后端 SQL 底座、`ward` 静态治理与测试分层。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| Go 模块依赖边界（`kit/` → `internal/` → `cmd/`）、`CGO_ENABLED=0` 守卫与 `cmd/ward` 静态门禁 | 各通用包细节（[通用框架](kit.md)）与业务规则（各子系统文档） |
| 协议契约单源（`internal/protocol/`）与双后端 SQL 底座（`internal/store/`） | 核心状态推流与路由（[核心状态](core.md)） |
| 测试金字塔、双语词典（`locales/` + `internal/core/i18n.go`）与模型提示（`assets/`）分工 | 桌面页面分层（[客户端](app.md)）、用语标准（[用语表](../README.md#用语)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `go.mod`、`Makefile`、`cmd/ward/`、`ward.toml` | Go 1.27 单模块配置、任务入口与静态治理引擎（`guard`/`doctor`/`modernize`/`docs`） |
| `kit/`、`internal/protocol/`、`internal/store/` | Ring 0 通用框架（[kit](kit.md)）、强类型协议契约与双后端持久化服务 |
| `internal/server/{app,router}.go`、`internal/core/` | 不可变组合根、薄路由与中英双语词典/纯投影 |
| `locales/`、`assets/`、`apps/island/` | 中英翻译表、内置模板/音频/像素素材与 macOS Swift 灵动岛 |

## 分层拓扑与依赖流

```mermaid
flowchart TD
  Kit["kit/: core · net · db · vfs · term · oar · agent · ui · pixel · gfx · crdt · ..."] --> L0["L0 Pure Core: internal/protocol · internal/core · internal/env"]
  L0 --> L1["L1 Product Domains: internal/agent · media · note · rich · workspace"]
  L1 --> L2["L2 Store: internal/store (SQLite WAL / PostgreSQL)"]
  L2 --> L3["L3 Hosts: internal/server · internal/cli · gui/* · cmd/*"]
```

## 模型和不变量

- **单向无环 DAG 与 `CGO_ENABLED=0`**：依赖严格遵守 `kit/` → `internal/{protocol,core,env}` → 业务域（禁横向互赖）→ `internal/store` → `internal/{server,desktop,cli}` → `cmd/`；`internal/server/gateway/` 禁导业务域；`internal/server/app.go` 不可变装配，无运行时反射注册；全 Go 仓禁止 `import "C"`（系统桥接与动态库如 `libghostty-vt.dylib` / Opus 统一经 `purego` 加载），由 `cmd/ward` 强拦。
- **进门解码一次与强类型错误**：HTTP、`HostOp`、文件与厂商响应在入口一次解码为强类型 Go 结构体，门内禁传弱类型 `map[string]any` 或 `any` 透传业务对象；密钥封装为 `Secret` 防日志泄漏；各包定义强类型错误码并由服务端统一映射为 `ApiError` + `BizCode`。
- **统一可观测性（Log · Metric · Tracing）**：生产代码经 `kit/telemetry` 输出结构化日志（脱敏轮转）与 Perfetto 时间线，指标走无锁计数器/直方图；HTTP 入口承接 `x-trace-id` 并回写 `Envelope.traceId` 与响应头。
- **确定性并发与时钟注入**：并发原语与生命周期收敛到 `context.Context` + `kit/core`；挂钟支持注入测试时钟，避免不可控真实时间依赖。

### 契约规则和数据库

- **单一 Go 协议真源**：`internal/protocol/` 定义全部 HTTP/SSE/桥接/宿主请求响应结构体、端点表与统一 `Envelope`；进程内桥直传强类型结构零 JSON 往返，远程门与 CLI 共享同一套解码器；Swift 灵动岛仅消费极简局部状态协议。
- **双后端 SQL（SQLite + PostgreSQL）**：`kit/db` + `internal/store` 共用 `Database`；默认内嵌纯 Go SQLite（WAL + 单写连接串行写），`-tags team` 并配置 `VIBEVALLEY_DATABASE_URL` 切 PostgreSQL；启动期 `verify.go` 核验表结构。

### 测试金字塔

行为在最低可测层验证，禁硬编码 `time.Sleep` 等待异步状态（使用确定性时钟、通道同步与隔离临时目录）：

| 层 | 入口 | 位置 |
|---|---|---|
| 规则 | 纯函数单测与 golden 对比 | `internal/core/*_test.go`、`internal/note/*_test.go` |
| 模块 | 真 git + `scripted` 运行时 | `internal/server/*_test.go`、`internal/agent/...` |
| 整体 | 进程内/真 HTTP 服务端与 CLI | `internal/cli/*_test.go`、`tests/` |
| 桌面/移动/3D引擎/灵动岛 | MyGo 视图/宿主/3D 引擎单测 + XCTest | `gui/...`、`apps/island/Tests/` |

### 话放在哪

对用户展示的文案放 `locales/{zh,en}/` 并经 `internal/core/i18n.go` 加载（桌面视图禁硬编码业务文案）；给模型看的系统提示仅用中文写进 `assets/` 与 `internal/agent/profile/`，要求模型按用户语言回复。

## 为什么这样

- **纯 Go 1.27 + `CGO_ENABLED=0` 单栈**：服务端、CLI、MyGo GPU 桌面端与治理工具共享同一套类型与编译器，消除跨语言 FFI/契约生成漂移，交叉编译与增量构建极快。
- **单一 `internal/store` 独占表定义**：集中管迁移（`pkg/db/{sqlite,postgres}/migrations/*.up.sql`，含 `0009` 团队用户/令牌/邀请/私有频道策略表）、事务与 `sqlc` 强类型查询边界，杜绝业务域各自拼 SQL 导致的状态漂移。
- **模型提示仅留中文**：省去双语提示调优与评测漂移。

## 怎么验证

- `make check`（涵盖 `go vet`、`mygo i18n/vet`、`ward all --strict`、`go build -tags team`、`go test ./...`）
- `go run ./cmd/ward doctor`、`go run ./cmd/ward modernize`
- `make build`、`make island-test`
