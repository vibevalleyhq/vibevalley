# 地基与通用底座（`foundation`）

纯 Go 1.27 单模块（`CGO_ENABLED=0`）收拢 Ring 0 库 `pkg/*`、Ring 0–L4 单向 DAG、单一存储 `internal/store` 与 `cmd/ward` 静态门禁。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 依赖 DAG（`pkg/*` → `internal/*` → `gui/*` → `cmd/*`）与 `CGO_ENABLED=0` + `purego` | 核心状态、鉴权、多用户与设置（[核心状态](core.md)） |
| Ring 0 `pkg/*` 原语、协议驱动、图形动效、沙箱与观测 | Agent 状态机与网关（[Vivian](vivian.md)、[插件](plugin.md)） |
| 单一存储 `internal/store`（WAL、`sqlc` 与表核验） | 浏览器 CDP 与桌面护栏（[浏览器](browser.md)、[桌面](computer.md)） |
| `cmd/ward`（`guard`/`modernize`/`doctor`/`docs`）、测试分层、词典与预算 | 双端壳层（[客户端](app.md)）、农场（[农场](farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `go.mod`、`Makefile`、`ward.toml`、`cmd/ward/` | 模块配置、命令入口与 AST 静态门禁 |
| `pkg/{core,cache,telemetry,db,net,vfs,crdt}/` | 生命周期/`TaskGroup`/时钟、缓存、日志/指标/Perfetto、SQLite 池、HTTP/WS/SSRF、索引与 CRDT |
| `pkg/{agent,oar,browser,computer,js}/` | `vivian` 构建块、ACP/MCP 驱动、CDP 浏览器、`purego` 桌面驱动与 `moejs` 沙箱 |
| `pkg/{markdown,pinyin,shiki,pele,chart,canvas,genui,gfx,motion,audio,voiceio}/` | Markdown、拼音、高亮、Mermaid、图表、画布、GenUI、光栅、TSX 动效（`world3d`）与音视频语音 |
| `internal/store/`、`locales/`、`assets/` | SQL 存储（含 `internal/store/client`）、中英词典与中文系统提示/素材 |

## Ring 0 → L4 单向分层拓扑

```mermaid
flowchart TD
  R0["Ring 0: pkg/* (零业务底座) · gui/design (Paper 令牌)"] --> L0["L0 纯内核: internal/protocol -> internal/game -> internal/core"]
  L0 --> L1["L1 隔离域与环境: internal/env · internal/agent · internal/media · internal/note"]
  L1 --> L2["L2 单一存储: internal/store (modernc SQLite WAL + sqlc)"]
  L2 --> L3["L3 隔离服务与无头端: internal/server/svc/* · internal/client · internal/cli · gui/*"]
  L3 --> L4["L4 组合根与入口: internal/server · cmd/vibevalley* · cmd/ward"]
```

## 模型和不变量

- **单向 DAG**：`pkg/*` 不应导 `internal/*`、`gui/*` 或 `cmd/*`。L0 `internal/{protocol,game,core}` 纯同步确定性，不应调 I/O、SQL、HTTP、`go` 或 `time.Now()`。L1 `internal/{note,media,agent}` 与 L3 `internal/server/svc/*` 兄弟包不互导，跨服务协调归 L4 `internal/server`。
- **零 CGO**：源码、构建标签与传递依赖不应含 `import "C"`。宿主经 `purego` 加载系统框架、`libghostty-vt.dylib` 与语音，灵动岛走独立 Swift 进程。
- **单一存储**：服务端只经 `internal/store` 读写 `modernc.org/sqlite` WAL（单写加读池，`VIBEVALLEY_DATABASE_URL` 可覆写），桌面布局走 `internal/store/client`。迁移由 `internal/store/sqlite/migrations/NNNN_<name>.up.sql` 自动发现并记入 `schema_migrations`，启动由 `verify.go` 以 `schema.sql` 为单源核全表列并拦截超前版本库；外部不应直引 `internal/store/sqlite`，钩子仅提交后触发。
- **进门解码与并发**：边界一次解码为强类型结构，门内不应传 `map[string]any`。并发统一调 `pkg/core.TaskGroup.Go`，日志与追踪经 `pkg/telemetry` 脱敏。
- **`ward` 与 SSOT 预算**：`ward` 拦架构违规、膨胀与断链并附 `fix:`。规划只留 Issue（仅写 `#NN`），现状归 `docs/subsystems/*.md`。预算：`AGENTS.md` ≤ 5 KB，子系统 3.5–6 KB（8 KB 软预警），`.agents/skills/` 单篇 ≤ 5 KB、总 ≤ 25 KB。界面文案走 `locales/{zh,en}/`，模型提示只留中文。
- **确定性测试**：按纯规则、`scripted`、HTTP/CLI 与 `gui/*` 在最低层验证，注入 `pkg/core.Clock` 与通道同步，不应调 `time.Sleep`。

## 为什么这样

- **单栈零 CGO**：服务端、CLI、MyGo 双端与 `cmd/ward` 共用类型与编译器，省去 FFI 漂移与 C 交叉编译。
- **单存储加隔离 `svc/*`**：包边界阻止业务域私拼 SQL、建影子库或横向耦合。
- **机检带 `fix:` 加预算**：AST 门禁与字节上限抑制膨胀，保护常驻上下文信噪比。

## 还没做的

- 原语去重与边界收尾：`#342`。

## 怎么验证

- `make check`（`go vet`、`mygo i18n/vet`、`go run ./cmd/ward all --strict`、`go test ./...`）
- `go test ./pkg/... ./internal/store/... ./cmd/ward/...`
- `go run ./cmd/ward guard`、`go run ./cmd/ward modernize`、`go run ./cmd/ward doctor`、`go run ./cmd/ward docs`
