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
  L0 --> L1["L1 隔离叶包与环境: internal/env · internal/note · internal/agent/pool · internal/media/storage"]
  L1 --> L2["L2 单一存储: internal/store (modernc SQLite WAL + sqlc)"]
  L2 --> L3["L3 深域引擎与无头端: internal/{agent,note/engine,media,connector,setting} · internal/client · internal/cli · gui/*"]
  L3 --> L4["L4 组合根与入口: internal/server · cmd/vibevalley* · cmd/ward"]
```

## 模型和不变量

- **单向 DAG**：`pkg/*` 不应导 `internal/*`、`gui/*` 或 `cmd/*`。L0 `internal/{protocol,game,core}` 纯同步确定性，不应调 I/O、SQL、HTTP、`go` 或 `time.Now()`。5 个深域引擎 `internal/{agent,note/engine,media,connector,setting}` 兄弟包不互导且不导 `internal/server`，跨服务协调归 L4 `internal/server`。
- **零 CGO**：源码、构建标签与传递依赖不应含 `import "C"`。宿主经 `purego` 加载系统框架、`libghostty-vt.dylib` 与语音，灵动岛走独立 Swift 进程。
- **单一存储**：服务端只经 `internal/store`（`store.Store` + 17 域 `*Repo` + `WriteTx` 原子发射 `SliceMask + DomainStamps`，含 SQLite `project` 表与 SQL `issue.List` WHERE 下推）读写 `modernc.org/sqlite` WAL（单写加读池，`VIBEVALLEY_DATABASE_URL` 可覆写），桌面布局走 `internal/store/client`。外部不应直引 `internal/store/sqlite`；钩子仅提交后触发，启动由 `verify.go` 核全表列。
- **进门解码与并发**：边界一次解码为强类型结构，门内不应传 `map[string]any`。并发统一调 `pkg/core.TaskGroup.Go`，日志与追踪经 `pkg/telemetry` 脱敏。
- **`ward` 与 SSOT 预算**：`ward` 拦架构违规、膨胀与断链并附 `fix:`，含单轨架构守卫：`[no-page-mutex]`（禁页内 `sync.Mutex`/`RWMutex`）、`[no-untyped-bridge-call]`（禁 `gui/` 无类型 RPC）、`[no-shell-signal-mirror]`（禁 `gui/desktop.Shell` 镜像切片信号）、`[no-svc-memory-shadow]`（禁 `internal/server/svc/*` 与内存项目缓存）、`[no-legacy-slice-seq]`、`[no-direct-bridge-slice-read]`、`[no-legacy-router-branch]`、`[no-page-global-bump]`、`[no-raw-store-tx]` 与 `[no-legacy-dual-track]`。规划只留 Issue（仅写 `#NN`），现状归 `docs/subsystems/*.md`。预算：`AGENTS.md` ≤ 5 KB，子系统 3.5–6 KB（8 KB 软预警），`.agents/skills/` 单篇 ≤ 5 KB、总 ≤ 25 KB。界面文案走 `locales/{zh,en}/`，模型提示只留中文。
- **确定性测试**：按纯规则、`scripted`、HTTP/CLI 与 `gui/*` 在最低层验证，注入 `pkg/core.Clock` 与通道同步，不应调 `time.Sleep`。

## 为什么这样

- **单栈零 CGO**：服务端、CLI、MyGo 双端与 `cmd/ward` 共用类型与编译器，省去 FFI 漂移与 C 交叉编译。
- **单存储加隔离深域引擎**：包边界阻止业务域私拼 SQL、建影子库或横向耦合。
- **机检带 `fix:` 加预算**：AST 门禁与字节上限抑制膨胀，保护常驻上下文信噪比。

## 还没做的

- 原语去重与边界收尾：`#342`。

## 怎么验证

- `make check`（`go vet`、`mygo i18n/vet`、`go run ./cmd/ward all --strict`、`go test ./...`）
- `go test ./pkg/... ./internal/store/... ./cmd/ward/...`
- `go run ./cmd/ward guard`、`go run ./cmd/ward modernize`、`go run ./cmd/ward doctor`、`go run ./cmd/ward docs`

## ChatUI 交互回答

桌面项目聊天在 `session.send` 标记 `interactiveUI`。打开运行时会话时，服务端把组件说明追加到角色提示，保留用户原文。助手先用 Markdown 写结论和假设，再按需输出顶层 `ui` 围栏。叶子组件自闭合，容器起止标签各占一行，先声明控件再引用变量。

```ui
<Slider label="运行器" bind="n" min="1" max="6" initial="3"/>
<Metric label="耗时（分钟）" value="2+2*ceil(12/n)"/>
<Tabs>
<Tab label="方案比较">
<Chart label="预计分钟" categories="串行|并行" values="26|2+2*ceil(12/n)" bind="plan"/>
<Table columns="方案|运行器">
<Row cells="=plan|=n"/>
</Table>
</Tab>
<Tab label="改动建议">
<Diff label="启用依赖缓存" bind="cache" before="cache: false" after="cache: true"/>
</Tab>
</Tabs>
```

- `pkg/genui.ComponentCatalog` 为唯一事实源，同时驱动 `ComponentStream` 校验与服务端 `genui.InteractivePrompt()`。每行一个 XML 标签，支持 `Slider`（可选 `unit`）、`Switch`、`Select`（选项用 `|` 分隔）、`Metric`（可选 `format`）、`Progress`、`Chart`（一等 `KindChartChoice`）、`Diff`（一等 `KindDiff`）、`Tabs`/`Tab`、`Grid`、`Table`/`Row`。每行 ≤ 4096 字节，每块 ≤ 64 KiB、64 个组件。公式沿用 GenUI 纯 Go 表达式引擎（容忍可选前导 `=`），拒绝未声明绑定、未知属性、脚本和动作。
- 顶层 Tabs 包含 1–8 个带唯一标签的 Tab。`<Grid columns="2">` 包含 1–3 列，窄屏自动减列，Grid 不嵌套。容器必须闭合且非空。Chart 按 `|` 配对 2–12 个分类和数值公式，点击条形选择分类，默认第一项。Table 有 2–4 列，最多 24 行 Row，单元格以 `=` 开头时随绑定重算。
- Diff 使用模型提供的前后片段，每侧最多 32 行，以 `&#10;` 换行。代码按字面显示，不读取或应用文件。默认未勾选，回填仅包含已勾选项的标签和选中状态。切页保留各页编辑，隐藏页不参与回填。
- `rich.VvStreamingMarkdownFunc` 与 `gui/components/rich`（内聚 GenUI 渲染）通过按结构 key 保留的 `myui.For` 复用 `genui.Session`，流式分片追加与围栏闭合过程均不卸载已挂载控件（拖拽与键盘焦点不中断），仅改写前缀、缓存淘汰或重启后重置。`AllowInteractiveUI`（桌面项目、频道与移动端聊天开启；笔记与引用块渲染为代码）与 `OnInsertSelection`（仅决定是否显示底部回填按钮）解耦。
- 语法错误、求值失败或围栏中断时禁用回填，保留已生成部分。显式点击「带入输入框」只插入当前可见控件的标签和值，使用编辑器原生撤销，不发送消息、不执行命令。命令草稿拒绝插入。
