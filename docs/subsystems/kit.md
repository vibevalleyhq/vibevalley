# 通用应用框架（`kit`）

`pkg/`（`agent` · `audio` · `cache` · `canvas` · `chart` · `core` · `crdt` · `db` · `genui` · `gfx` · `js` · `markdown` · `motion` · `net` · `oar` · `pele` · `pinyin` · `shiki` · `telemetry` · `vfs` · `voiceio`）是零业务依赖的纯 Go（`CGO_ENABLED=0`）通用基础库层，收拢音频 DSP/缓存原语、并发与可观测性底座、SQLite 池与网络、外部/自研 Agent 引擎、虚拟文件系统、流式 Markdown/拼音检索/图表/统一画布与无限白板（`pkg/canvas` + `pkg/canvas/paint`）/GenUI/CRDT/2D 图形与时间轴驱动 TSX 动效引擎（`pkg/motion`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 零业务依赖的通用原语、协议驱动、图形/动效/像素引擎、UI 组件与可观测性底座 | 业务 `App`/`Router` 与 6 路切片（[核心状态](core.md)）、业务表实体（`internal/store`）、协议契约（`internal/protocol`）、业务工作流（[自研 agent](brain.md)） |

## 在哪

| 分组 | 顶层包 | 职责 |
|---|---|---|
| 基础原语与运行时 | `kit/core` · `kit/cache` · `kit/telemetry` | 应用生命周期、错误分类、时钟/并发原语、有界 LRU 缓存、结构化日志与 Perfetto 指标 |
| 数据、网络与文件 | `kit/db` · `kit/net` · `kit/vfs` · `kit/crdt` | 双后端 SQL 池/CAS/Outbox、HTTP/WS 网关工具、文件索引/搜索/LOC 与纯 Go CRDT 协同文档 |
| Agent 运行时 | `kit/oar` · `kit/agent` | 外部 Agent 驱动（ACP/MCP）与自研 Durable Agent 构建块 |
| 富内容与交互 | `pkg/markdown` · `pkg/pinyin` · `pkg/shiki` · `pkg/pele` · `pkg/chart` · `pkg/canvas`（含 `paint`）· `pkg/genui` · `pkg/js` | 流式 Markdown、拼音检索、语法高亮、Mermaid 布局、交互图表、统一 JSON Canvas / 无限白板、声明式 GenUI 与轻量 JS 沙箱 |
| 图形、动效与 UI | `gui/design` · `kit/gfx` · `pkg/motion`（含 `world3d`）· `kit/audio` · `kit/voiceio` | `paper` 设计系统基础组件库（MyGo headless `*Base` 薄封装、令牌、层栈与代码/Diff 控件；业务组件已归位至 `gui/components/*`，3D Low-Poly 农场引擎已收敛至 `gui/engine/`）、2D 图形核、单一时间轴驱动 TSX 动效引擎 `pkg/motion`（纯 Go `CGO_ENABLED=0` + `moejs` 内存 TSX 编译与零拷贝 `TypedArray` 桥接、`//go:embed sdk/*.ts`“1 Core `vv:motion` + 1 Pure-TSX Kit `vv:motion/kit`”含 `SplitText`/`CodeMorph`/`CursorRig`/`StageCamera`/`MorphSurface` 与 48 kHz 程序化 SFX、100% GPU Kage 滤镜/混合合成器与驻留 `cachedLayer` FBO、无锁 CoreGraphics/CoreText 离屏光栅化、单帧合并 `MTLCommandBuffer` 的 `pkg/motion/world3d` Metal PBR 3D 与自定义 Shader/Mesh 管线、原生 `AVFoundation`/`AVAssetReader` 多路硬件视频预读解码与并行 `moejs` VideoToolbox 直出）、WAV 音频与语音 I/O |

## 分层与停机顺序

```mermaid
flowchart LR
  Boot["App Boot (rollback on fail)"] --> Kit["kit/core Lifecycle"]
  Kit --> S1["1. Domains & Services"]
  S1 --> S2["2. Background Workers (context cancel + drain)"]
  S2 --> S3["3. Runtimes & Bridges"]
  S3 --> S4["4. Persistence (kit/db close)"]
```

## 模型和不变量

- **Ring 0 零业务依赖与零 CGO**：`kit/` 下所有包禁止导入任何 `internal/*` 或 `cmd/*` 包，且全仓禁止 `import "C"`（由 `cmd/ward` 静态强拦）；纯渲染/引擎包（`kit/gfx`、`pkg/motion`、`kit/chart`、`pkg/canvas`、`kit/genui`、`kit/markdown`）不依赖服务端或数据库包，可独立单测。
- **提交钩子与同键串行**：`kit/db` 事务仅在提交成功后执行后置钩子并返回脏掩码；同键写冲突经显式锁与版本校验收敛。
- **统一底座收口**：全仓共享的日志、指标、SQL 连接池、终端与 UI 原语集中沉淀在 `kit/`，避免在 `internal/` 各业务域重复造轮子。
- **`paper` 设计系统分层**：`gui/design` 以 `ThemePaper`（`PaperLight` / `PaperDark` / `PaperPalette`）作为唯一视觉令牌层，通过薄封装直接复用 MyGo `v1.0.0-beta.6` 无头 `*Base` 原语（`SegmentedBase`、`TabsBase`、`SwitchBase`、`CheckboxBase`、`DialogBase`、`PopoverBase`、`MenuBase`、`ContextMenuBase`、`TooltipBase`、`ComboboxBase`、`CollapsibleBase`、`AccordionBase` 与 `Split*`），由 MyGo 统一承担焦点环、键盘导航、无障碍 ARIA、弹层翻转与遮罩隔离。

## 为什么这样

- **纯 Go 显式组合、零代码生成魔法**：包边界直映依赖图，无宏展开黑盒，增量编译与静态分析（`cmd/ward`）毫秒级完成。
- **引擎与产品解耦**：`gui/design`、`pkg/canvas`、`kit/crdt` 等保持零业务语义，既便于单测又便于多视图复用。

## 还没做的

- 通用原语去重与边界收尾：`#342`。

## 怎么验证

- `go test ./kit/...`、`go run ./cmd/ward guard`
