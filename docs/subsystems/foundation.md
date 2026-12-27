# 地基与通用底座（`foundation`）

纯 Go 1.27 单模块（`CGO_ENABLED=0`）收拢 Ring 0 库 `pkg/*`、Ring 0–L4 单向 DAG、单一存储 `internal/store` 与 `pkg/cse` 代码自省门禁。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 依赖 DAG（`pkg/*` → `internal/*` → `gui/*` → `cmd/*`）与 `CGO_ENABLED=0` + `purego` | 核心状态、鉴权、多用户与设置（[核心状态](core.md)） |
| Ring 0 `pkg/*` 原语、协议驱动、图形动效、沙箱与观测 | Agent 状态机与网关（[Vivian](vivian.md)、[插件](plugin.md)） |
| 单一存储 `internal/store`（WAL、`sqlc` 与表核验） | 浏览器 CDP 与桌面护栏（[浏览器](browser.md)、[桌面](computer.md)） |
| 测试分层、中英词典与通用资源底座 | 代码自省引擎与预算（[自省](cse.md)）、双端壳层（[客户端](app.md)）、农场（[农场](farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `go.mod`、`Makefile`、`cse.toml`、`pkg/cse/`、`cmd/cse/` | 模块配置、命令入口与七维代码自省引擎 |
| `pkg/{core,git,cache,telemetry,db,net,vfs,crdt}/` | 生命周期/`TaskGroup`/时钟、Git 深模块（`doc.go` + `api.go`）、缓存、日志/指标/Perfetto、SQLite 池、HTTP/WS/SSRF、索引与 CRDT |
| `pkg/{agent,oar,browser,computer,js}/` | `vivian` 构建块、ACP/MCP 驱动、CDP 浏览器、`purego` 桌面驱动与 `moejs` 沙箱 |
| `pkg/{markdown,pinyin,shiki,pele,chart,canvas,genui,gfx,motion,audio,voiceio}/` | Markdown、拼音、高亮、Mermaid、图表、画布、GenUI、光栅、TSX 动效（`world3d`）与音视频语音 |
| `pkg/x/date/` | 全端唯一日期/时间文案格式化：时钟、日期、日期分隔、消息时间、相对时间与天数回退（显式 locale 与 now） |
| `internal/store/`、`locales/`、`assets/` | SQL 存储（含 `internal/store/client`）、中英词典与中文系统提示/素材 |

## Ring 0 → L4 单向分层拓扑

```mermaid
flowchart TD
  R0["Ring 0: pkg/* (零业务底座) · gui/design (Paper 令牌)"] --> L0["L0 纯内核: internal/protocol -> internal/game -> internal/core"]
  L0 --> L1["L1 隔离叶包与环境: internal/env · internal/note · internal/agent/pool · internal/media/storage"]
  L1 --> L2["L2 单一存储: internal/store (modernc SQLite WAL + sqlc)"]
  L2 --> L3["L3 深域引擎与无头端: internal/{agent,note/engine,media,connector,setting} · internal/client · internal/cli · gui/*"]
  L3 --> L4["L4 组合根与入口: internal/server · cmd/vibevalley* · cmd/cse"]
```

## 模型和不变量

- **单向 DAG**：`pkg/*` 不应导 `internal/*`、`gui/*` 或 `cmd/*`。L0 `internal/{protocol,game,core}` 纯同步确定性，不应调 I/O、SQL、HTTP、`go` 或 `time.Now()`。5 个深域引擎 `internal/{agent,note/engine,media,connector,setting}` 兄弟包不互导且不导 `internal/server`，跨服务协调归 L4 `internal/server`。
- **零 CGO**：源码、构建标签与传递依赖不应含 `import "C"`。宿主经 `purego` 加载系统框架、`libghostty-vt.dylib` 与语音，灵动岛走独立 Swift 进程。
- **单一存储**：服务端只经 `internal/store`（`store.Store` + 17 域 `*Repo` + `WriteTx` 原子发射 `SliceMask + DomainStamps`，含 SQLite `project` 表与 SQL `issue.List` WHERE 下推）读写 `modernc.org/sqlite` WAL（单写加读池，`VIBEVALLEY_DATABASE_URL` 可覆写），桌面布局走 `internal/store/client`。外部不应直引 `internal/store/sqlite`；钩子仅提交后触发，启动由 `verify.go` 核全表列。
- **进门解码与并发**：边界一次解码为强类型结构，门内不应传 `map[string]any`。并发统一调 `pkg/core.TaskGroup.Go`，日志与追踪经 `pkg/telemetry` 脱敏。
- **代码自省与双层 SSOT**：分层 DAG、零 CGO、单一存储、圈复杂度与扇出棘轮、术语围栏及四级上下文预算由 [代码自省引擎](cse.md)（`pkg/cse` + `cmd/cse`）强制校验。规划只留 Issue（仅写 `#NN`），现状归 `docs/subsystems/*.md`；界面文案走 `locales/`，模型提示只留中文。
- **确定性测试**：按纯规则、`scripted`、HTTP/CLI 与 `gui/*` 在最低层验证，注入 `pkg/core.Clock` 与通道同步，不应调 `time.Sleep`。

## 为什么这样

- **单栈零 CGO**：服务端、CLI、MyGo 双端与 `pkg/cse` 共用类型与编译器，省去 FFI 漂移与 C 交叉编译。
- **单存储加隔离深域引擎**：包边界阻止业务域私拼 SQL、建影子库或横向耦合。
- **机检带 `fix:` 加预算**：AST 门禁与字节上限抑制膨胀，保护常驻上下文信噪比。

## 还没做的

- 原语去重与边界收尾：`#342`。

## 怎么验证

- `make check`（`go vet`、`mygo i18n/vet`、`go run ./cmd/cse all --strict`、`go test ./...`）
- `go test ./pkg/... ./internal/store/... ./cmd/cse/...`
- `go run ./cmd/cse guard`、`go run ./cmd/cse modernize`、`go run ./cmd/cse doctor`、`go run ./cmd/cse docs`

## 智能交互界面唯一收口（`pkg/genui`）

全仓所有 Intelligent UI（ChatUI ```` ```ui ```` 围栏、频道消息、工单与笔记文档 `BlockWidget`）统一收口于 `pkg/genui` + `gui/components/rich.Render`，不设第二套 Widget 沙箱或 VDOM。桌面项目、频道与移动端聊天在 `session.send` 标记 `interactiveUI` 时，服务端将 `genui.InteractivePrompt()` 追加至会话系统提示；助手先用 Markdown 写结论与关键数字，再按需嵌入单个现代 TypeScript/TSX ```` ```ui ```` 围栏（零 DOM/HTML/CSS，由纯 Go `moejs.CompileTS` + `"vv:ui"` 虚拟 ES 模块在隔离沙箱内编译执行）：

```tsx
import { useState, Card, Grid, Metric, Chart, Slider } from "vv:ui";

export default function FiveKProgression() {
  const runs = [{ id: "R1", sec: 1690 }, { id: "R8", sec: 1540 }];
  const [idx, setIdx] = useState(1);
  const [goalMin, setGoalMin] = useState(26.0);
  return (
    <Card title="最近八次 5 公里跑成绩">
      <Grid columns={2}>
        <Metric label="当前选中" value={runs[idx].id} delta="-2:30" tone="positive" />
        <Metric label="目标线" value={`${goalMin} min`} />
      </Grid>
      <Chart
        selectedIndex={idx}
        onSelect={(hit) => setIdx(hit.index)}
        spec={{ type: "area", categories: runs.map((r) => r.id), series: [{ name: "用时", data: runs.map((r) => r.sec) }], yAxis: { format: "duration" } }}
      />
      <Slider label="目标时间" value={goalMin} min={24.5} max={28.5} step={0.5} unit="min" onChange={setGoalMin} />
    </Card>
  );
}
```

- **流式自动闭合与零权限沙箱**：`pkg/genui`（`api.go` 窄门面）通过 `HealStreamingTSX` 跟踪统一括号与 JSX 标签栈，在完整标签检查点处自动闭合未完 TSX；`moejs.Link` 仅允许解析预编译 `"vv:ui"` 模块（拦截任意外部 `import`），每次求值在独立 `pkg/js` Realm（`16 MiB` 内存、`25ms` 抢占超时、剥离 `fetch`/`fs`/`process`/`WebSocket`）内运行并一次解码为强类型 `genui.Node`。
- **跨流式分片状态和解与原生选点**：`genui.Session` 保护用户交互改写过的 `useState` 槽位不被后续流式 Token 覆盖；`gui/components/rich` 通过结构 key 保留的 `myui.For` 与持久 `Signal` 挂载控件（拖拽与键盘焦点在流式追加及围栏闭合时不中断）；`gui/components/charts.ChartCard` 经 `Scene.HitTestLocal` 原生支持 GPU 图表双环选中锚点、悬停准星浮窗与 `onSelect` 点击联动。
- **回填边界**：仅当围栏完整闭合且无语法/运行时故障时，底部「带入输入框」收集当前激活页签下可见控件（`Slider`/`Select`/`Segmented`/`Switch`/已勾选 `Diff`）的标签与纯量值，使用编辑器原生撤销，不自动发送或执行命令。
