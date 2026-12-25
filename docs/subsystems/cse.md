# 代码自省引擎（`cse`）

`pkg/cse` 与 `cmd/cse`（Code Self-Examination）是仓库的零 CGO 七维反熵增自省引擎，用静态图论、AST 度量与多维单向棘轮抑制 AI 编码在回环、圈复杂度、爆炸半径、术语泄露、边界扇入扇出、旧语法回流与文档上下文膨胀上的结构退化。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 七维反熵增度量与门禁（`guard`/`modernize`/`docs`/`doctor`/`metrics`/`all`） | `sqlc` 代码生成与启动表列核验（[地基](foundation.md) `internal/store`） |
| 依赖图、子系统强连通回环、传递爆炸半径与自注册规则自省（`graph`/`rules`） | 词典代码生成与 MyGo 组件检查（`mygo i18n/vet`，[客户端](app.md)） |
| 13 命名空间高水位单向棘轮（`cse.lock`）与声明式边界配置（`cse.toml`） | Swift 灵动岛构建与测试（`make island-test`，[客户端](app.md)） |
| 发版通道元数据与 `.app` 归档安全核验（`cse pkg`） | 隔离真实进程、VDP 与媒体沙箱实机验收（`vv-acceptance`） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/cse/` | Ring 0 通用代码自省内核：单遍 `Snapshot`、Tarjan 环检测、圈复杂度/嵌套/结构体散落度量、接缝与假接口识别、术语与文件名围栏、`modernize`、文档预算与统一棘轮 |
| `cmd/cse/` | VibeValley 与 MyGo 单轨运行规则装配、`pkg/x/*` 纯度守卫、CLI（`guard`/`all`/`doctor`/`metrics`/`modernize`/`docs`/`rules`/`graph`）及 `pkg` 发版辅助 |
| `cse.toml`、`cse.lock` | 声明式阈值、四级上下文预算、Ring 0–L4 分层、`[package_docs]` 全包归属表与 13 维单向高水位棘轮账本 |
| `Makefile`、`.github/workflows/ci.yml` | 构建 `build/tools/cse`，在 `make lint`、`make check` 与 CI 中执行 `cse all --strict` |

## 单遍快照与七维自省拓扑

```mermaid
flowchart LR
  CFG["cse.toml + cse.lock"] --> SNAP
  REPO["Go 源码 · 构建标签 *.go · *_test.go · locales · docs"] -->|"1x packages.Load + 1x Disk Walk"| SNAP["Immutable Snapshot<br/>DepGraph · Types · File/FuncMetrics · Corpus"]
  SNAP --> D1["1. 回环 (分层 DAG · Tarjan 子系统 SCC · Effect/Render 自环)"]
  SNAP --> D2["2. 圈复杂度 (函数 CC<=25 · 嵌套<=5 · 单包文件数/结构体散落棘轮)"]
  SNAP --> D3["3. 爆炸半径 & 5. 扇入扇出 (pkg/x 全局纯度 · 高波及导出锁 · Ce · 1-Impl 假接口 · 死包)"]
  SNAP --> D4["4. 术语与命名 (零容忍禁伪分片文件名 · 用语表禁用词 · 农场皮肤围栏)"]
  SNAP --> D5["6. 更新语法 (Go 1.27 modernize · Deprecated Fact · slices.SortFunc)"]
  SNAP --> D6["运行与全局状态 (可变全局 var 棘轮 · WriteTx · SSOT · MyGo 单轨纪律)"]
  SNAP --> D7["7. 上下文爆炸 (L1-L2 硬上限 · L3 字节棘轮 · 孤儿文档 · 包归属覆盖)"]
  D1 & D2 & D3 & D4 & D5 & D6 & D7 --> JUDGE["双模式裁决<br/>布尔边界零容忍 + 连续指标 cse.lock 单向棘轮"]
```

## 模型和不变量

- **单遍不可变快照（`Snapshot`）**：`LoadSnapshot` 剥离宿主陈旧 `GOROOT`/`GOTOOLDIR` 并注入 `CGO_ENABLED=0`，只做 1 次 `go/packages` 类型加载与 1 次磁盘遍历，同时采集已编译包 AST/`TypesInfo`、非当前 OS 构建标签 `*.go` AST、`*_test.go` AST 及文件基线，供全部检查器并发只读复用。
- **七维反熵增防线**：
  1. **回环（`topology`）**：声明规则锁死 Ring 0 → L4 单向 DAG、5 个深域引擎横向零互导、`gui/pages/*` 跨页隔离与双端隔离；排除组合根后按 `[package_docs]` 跑 Tarjan 强连通分量（SCC）锁死跨子系统回环（`subsystem-cycle`）；UI 层拦截 `render*`/`View`、`OnHover` 及 `myui.Effect` 无条件读写同一 `Signal` 的响应式反馈死循环（`no-effect-signal-loop`）。
  2. **圈复杂度与反伪分片（`complexity` + `lexicon`）**：单文件物理上限放宽至 `1,500` 行，把复杂度控制交给单函数 `CC ≤ 25` 与最大嵌套深度 `≤ 5`；同时对 `*2.go`、`*_extra.go`、`*_more.go`、`*helper(s).go`、`*util(s).go`、`*common.go`、`*_polish.go`、`*_parity.go`、`*_alt.go` 等伪分片文件名实行**零容忍硬拦截**（`no-shard-filename`），并对单包总行数（`15,000`）、单包文件数（`30`）与单结构体跨文件散落度（`10` 个文件，`ratchet/receiver-scatter`）设棘轮，阻止用切香肠掩盖上帝结构体。
  3. **爆炸半径与全局纪律（`seams` + `runtime`）**：**唯独 `pkg/x/<name>`（及生成词典 `locales`）允许作为纯工具全局引用**，并由零容忍门禁 `pkg-x-purity` 强制其 100% 无状态（零非 `pkg/x` 本地依赖、零包级 `var`、零协程、零 `os.*` I/O、零 `time.Now()`）；**其余一切全局从严管控**——波及全仓 `≥ 30%` 的底座包导出声明数锁入 `high_blast_exports` 棘轮（禁止新包越线变全局包），全仓包级可变全局状态（`sync.Mutex`/`Map`、`atomic.*`、包级 `map`/`chan`）锁入 `mutable_globals` 棘轮。
  4. **术语泄露（`lexicon`）**：对齐 [用语表](../README.md#用语)，在 `locales/*.json` 强拦界面禁用词（`lexicon-forbidden-term`）与伪图标字符（`no-ui-glyph-chars`）；用 `skin_fences` 将种地隐喻严格圈在 `internal/game`、`gui/pages/farm` 与 `gui/engine` 内（`lexicon-skin-leak`），封锁已退役双轨符号与旧目录注释。
  5. **边界扇入扇出与假接缝（`seams` + `topology`）**：度量每包 `Ca`、`Ce` 与模块深度比 `LOC / ExportedDecls`，非组合根限制 `Ce ≤ 14`；从 `cmd/*` 遍历拦截死包（`dead-package`）；用 `go/types.Implements` 全仓匹配内部接口实现数，将 `≤ 1` 实现的假接缝锁入 `single_impl_interfaces`。
  6. **更新语法与运行纪律（`syntax` + `runtime`）**：运行 Go 1.27 `modernize.Suite`（跳过 `omitzero`）、构建标签文件 `interface{}` 检查与跨包 `Deprecated:` `analysis.Fact` 追踪，用棘轮压降 `sort.Slice`；守护单一存储 `WriteTx`、`internal/env` 与 `internal/setting` SSOT、`pkg/nativeabi` 隔离舱及 MyGo Solid-2 单轨 `Store` 与渲染线程纯度。
  7. **文档上下文爆炸（`context`）**：校验相对链接、GitHub 标题锚点与根 `AGENTS.md` 目录真实性；硬卡根 `AGENTS.md`（≤ 5 KiB）、`docs/AGENTS.md`（≤ 3 KiB）与 `.agents/skills/`（≤ 5 KiB / 25 KiB），对超 8 KiB / 15 KiB 的 L3 文档启用 `doc_bytes` 字节棘轮；强制 `docs/README.md` 零孤儿文档（`docs-orphan-file`）与 `[package_docs]` 100% 全包归属覆盖。
- **何时拆包 vs 何时分文件**：
  1. **拆闭合结构体或子包**：当一组私有字段可圈地闭合、重依赖可正交剥离，或触发 `receiver-scatter > 10` / `pkg-files > 30` / `Ce > 14` 时，应抽独立结构体或子包，禁止继续向同包挂文件。
  2. **同包分文件仅限 4 条正交轴**：平台构建标签、并列同构变体、决定/执行/渲染三段、独立领域实体；起不出领域名词就不拆，在 `1,500` 行内保持单文件内聚。

## 为什么这样

- **宽文件上限 + 严函数/散落度/命名红线**：800 行窄上限只会逼 AI 拆出 `*_extra.go` 和 36 文件共享私有字段的假模块化；放宽到 1,500 行同时卡死 `CC ≤ 25`、零容忍伪分片名与结构体散落度，才能逼出真正的深模块。
- **只给纯无状态 `pkg/x/*` 放行全局**：全局依赖和全局可变状态是爆炸半径失控的两大源头；把纯函数关进 `pkg/x/*` 享受全局复用，把其余高波及包导出面和包级可变 `var` 全部上锁。

## 怎么验证

- `go test ./pkg/cse/... ./cmd/cse/...`
- `go run ./cmd/cse all --strict`
- `go run ./cmd/cse metrics`、`go run ./cmd/cse rules --json`、`go run ./cmd/cse graph --json`
