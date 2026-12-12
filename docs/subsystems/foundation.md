# 地基与通用底座（`foundation`）

服务端、CLI、MyGo GPU 双端与静态治理工具共用的纯 Go 1.27 单模块（`CGO_ENABLED=0`）工程骨架：收拢 Ring 0 零业务通用库 `pkg/*`、Ring 0→L4 单向分层 DAG、单一持久化真源 `internal/store`、`cmd/ward` 静态治理引擎与双层 SSOT 防线。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| Go 1.27 单模块依赖 DAG（`pkg/*` → `internal/*` → `gui/*` → `cmd/*`）与 `CGO_ENABLED=0` + `purego` 守卫 | 核心状态投影、网关鉴权、多用户与运行期设置（[核心状态](core.md)） |
| Ring 0 `pkg/*` 通用原语、协议驱动、图形/动效引擎、沙箱与可观测性底座 | 自研 Agent 状态机与两工具插件网关（[自研 Vivian](vivian.md)、[插件与网关](plugin.md)） |
| 单一持久化真源 `internal/store`（纯 Go SQLite WAL、`sqlc` 封装与表结构核验） | 浏览器 CDP 与桌面键鼠业务护栏（[浏览器操控](browser.md)、[桌面操控](computer.md)） |
| `cmd/ward` 四合一治理（`guard`/`modernize`/`doctor`/`docs`）、测试分层、双语词典与双层 SSOT 预算 | MyGo 双端壳层（[客户端](app.md)）、3D 农场场景（[农场与游戏](farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `go.mod`、`Makefile`、`ward.toml`、`cmd/ward/` | Go 1.27 单模块配置、任务入口与 AST 静态治理引擎（`guard` / `modernize` / `doctor` / `docs`） |
| `pkg/{core,cache,telemetry,db,net,vfs,crdt}/` | 生命周期/`TaskGroup`/确定性时钟、同步缓存、脱敏日志/指标/Perfetto、SQLite 池、HTTP/WS 与 SSRF、工作区索引与 CRDT |
| `pkg/{agent,oar,browser,computer,js}/` | 自研 `vivian` 构建块、ACP/MCP 外部驱动、纯 Go CDP 浏览器引擎、`purego` 桌面操控引擎与 `moejs` TS/JS 沙箱 |
| `pkg/{markdown,pinyin,shiki,pele,chart,canvas,genui,gfx,motion,audio,voiceio}/` | 流式 Markdown、拼音、高亮、Mermaid 布局、图表、画布/白板、GenUI、2D 光栅、时间轴 TSX 动效（含 `world3d`）与音视频语音 I/O |
| `internal/store/`、`locales/`、`assets/` | 唯一 SQL 持久化层（含客户端库 `internal/store/client`）、中英双语词典与内置中文系统提示/素材 |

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

- **单向无环 DAG 与横向隔离**：`pkg/*` 禁导 `internal/*`、`gui/*` 或 `cmd/*`；L0（`internal/{protocol,game,core}`）纯同步确定性，禁 I/O、SQL、HTTP、`go` 与 `time.Now()`；L1（`internal/{note,media,agent}`）与 L3（`internal/server/svc/*`）严禁兄弟包互导，跨服务协调上收至 L4 `internal/server`。
- **全仓 `CGO_ENABLED=0` 与 `purego` 桥接**：全仓源码、构建标签文件及第三方传递依赖禁 `import "C"`；系统框架、`libghostty-vt.dylib` 与原生语音统一经 `purego` 动态加载，灵动岛以独立 Swift 进程通信。
- **单一存储真源封装**：服务端持久化独占 `internal/store`（`modernc.org/sqlite` WAL，单写串行 + 读连接池，`VIBEVALLEY_DATABASE_URL` 可覆写路径），桌面布局独占 `internal/store/client`；生成包 `internal/store/sqlite` 禁跨包直引，事务钩子仅提交成功后触发，启动期 `verify.go` 校验全表全列。
- **进门解码一次与托管并发**：外部输入在边界一次解码为强类型结构，门内禁传 `map[string]any`；并发统一走 `pkg/core.TaskGroup.Go`（禁裸 `go`），日志与追踪经 `pkg/telemetry` 脱敏输出。
- **`cmd/ward` 治理与双层 SSOT 预算**：`ward`（`guard`/`modernize`/`doctor`/`docs`）静态拦截架构违规、热点膨胀与断链旧名，每条报错附 `fix:`。未上线规划只留 Issue（仓内仅 `#NN` 索引），现状即时收敛进 `docs/subsystems/*.md`；严守根 `AGENTS.md`（≤ 5 KB）、子系统文档（3.5–6 KB，8 KB 软预警）与 `.agents/skills/`（单篇 ≤ 5 KB、总计 ≤ 25 KB）预算。用户文案走 `locales/{zh,en}/`，模型提示仅留中文。
- **确定性测试分层**：按纯规则、模块 `scripted` 运行时、HTTP/CLI 集成与 `gui/*` 视图在最低可测层验证，注入 `pkg/core.Clock` 与通道同步，禁硬编码 `time.Sleep`。

## 为什么这样

- **纯 Go 1.27 单栈 + `CGO_ENABLED=0`**：服务端、CLI、MyGo GPU 双端与 `cmd/ward` 共用一套类型与编译器，消除跨语言 FFI 契约漂移与 C 交叉编译负担。
- **单一 `internal/store` + 隔离 `svc/*`**：用编译期包边界杜绝各业务域私拼 SQL、维护影子库或横向耦合。
- **机检带 `fix:` + 硬字节预算**：以毫秒级 AST 门禁和减法预算对抗 AI 加法偏置，保护常驻上下文信噪比。

## 还没做的

- 通用原语去重与边界收尾：`#342`。

## 怎么验证

- `make check`（涵盖 `go vet`、`mygo i18n/vet`、`go run ./cmd/ward all --strict` 与 `go test ./...`）
- `go test ./pkg/... ./internal/store/... ./cmd/ward/...`
- `go run ./cmd/ward guard`、`go run ./cmd/ward modernize`、`go run ./cmd/ward doctor`、`go run ./cmd/ward docs`
