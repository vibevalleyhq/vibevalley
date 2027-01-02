# 客户端与灵动岛（`app`）

纯 Go + MyGo（`CGO_ENABLED=0`）GPU 客户端：`internal/client`、`gui/`、`cmd/vibevalley`、`cmd/vibevalley-mobile` 与 Swift 岛 `apps/island`，无 Web/Electron 壳。滚动条共用 4 pt 宽、2 pt 圆角滑块；侧栏 `add` 图标 12 pt / 1 pt 描边。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `gui/design` 令牌、层栈、控件与 `gui/components/*` | 图形/画布/动效与 `cse`（[地基](foundation.md)、[自省](cse.md)） |
| `gui/state` 6 切片/`Stamps` 仓、`Draft[T]` 与 `internal/client/bridge` | 切片投影、鉴权与 `settings.json`（[核心状态](core.md)） |
| `gui/desktop`、`gui/pages/*` 14 页与 `gui/mobile` | 3D 农场 `gui/engine`（[农场](farm.md)） |
| `gui/host/*`、VDP 门（`internal/client/vdp`）与 `apps/island` | 键鼠驱动与 `KillSwitch`（[桌面](computer.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/client/{bridge,vdp}/` | 零 `mygo` 传输核（直调 / `vibevalley://pair` 续传、`Bridge.Call[Req, Resp]`）与 11 端点 VDP |
| `gui/design/`、`gui/components/*` | `ThemePaper`、层栈与控件；8 组组件（`rich` 统一收口 `genui`、`ide`、`blockeditor`、`board`/`charts`/`chat`/`sharecard`/`trajectory`） |
| `gui/state/`、`gui/host/{platform,island,updater,workspace,device}/` | Solid-2 `myui.Store` 6 切片 + `Stamps`、`Draft[T]`、`Query[T]`、宿主桥、更新、布局库（`internal/store/client`）与设备桥 |
| `gui/pages/*` | 14 个隔离桌面页（`inbox`/`board`/`sessions`/`channels`/`notes`/`projects`/`agents`/`runtimes`/`media`/`story`/`farm`/`dashboard`/`settings`/`dev`），零 `sync.Mutex` |
| `cmd/vibevalley/`、`gui/desktop/`、`cmd/vibevalley-mobile/`、`gui/mobile/`、`apps/island/` | 桌面壳（`myui.Router` 嵌套布局、`MaxKeepAlive = -1`、`HostOp`）、移动壳（`SystemStack` + 6 页）与 Swift 岛 |

## 双端拓扑与数据流

```mermaid
flowchart LR
  subgraph Desktop["cmd/vibevalley (Desktop GPU)"]
    DShell["gui/desktop (Shell + myui.Router LRU + HostOp + PTY)"]
    DPages["gui/pages/* (14 Isolated Pages, 0 Mutex)"]
    DState["gui/state (myui.Store + Draft[T]) + bridge.Call[Req,Resp]"]
    InProc["Embedded Server (InProc)"]
    DShell <--> DPages
    DPages <-->|"Solid-2 Store / Typed RPC"| DState
    DState <-->|"zero-copy"| InProc
  end
  subgraph Mobile["cmd/vibevalley-mobile (iOS / Android GPU)"]
    MShell["gui/mobile (myui.Router SystemStack + 6 Screens, 0 Mutex)"]
    MBridge["gui/state + bridge (Remote)"]
    MShell <--> MBridge
  end
  Island["apps/island (Swift)"] <-->|"stdin/stdout JSONL (Sessions + KillSwitch)"| DShell
  DState -.->|"Remote Mode"| Gate["Remote Gate (Bearer + SSE)"]
  MBridge -->|"vibevalley://pair + Last-Event-ID"| Gate
```

## 模型和不变量

- **导航与启动**：侧栏直展运行与媒体库；环境区分就绪与启用。启动失败可查诊断重试；远程访问仅采服务回包，签发后展示配对码至到期，令牌离焦遮蔽。频道首条无分隔行时为悬浮工具栏留高，导航与智能体列表保留独立文字宽度。
- **跨页定位与结果确认**：[桌面导航](../design/06-desktop-architecture-and-topology.md)统一查找与返回。总览仅列前三项决策，收件箱管处理归档。转入项目仅展示内容与目标，确认后才改草稿（不派发、不改阶段）。项目按仓库补齐，未确认会话不生本地 ID。工单详情与移动页共校 `Stage.Acts` 及验收回包，预览不写入，拒绝/超时不退化为普通更新。清理未投递消息共确认范围与条数（见[会话](session.md)）。
- **单向分层与双端隔离**：`internal/*` 禁导 `mygo`/`gui/*`；`gui/*` 禁导 `internal/server`/`internal/store`（仅 `gui/host/workspace` 用 `internal/store/client`）；`gui/design` 零上层依赖；`gui/components/*` 守 Run-Once、不耦协议、不跑同步 I/O。`gui/pages/<A>` 禁导 `gui/pages/<B>`；移动端禁导桌面壳、服务端、SQLite、`pkg/oar`、终端或更新器（`cse guard` 拦截）。
- **令牌、设置与层栈**：共用 `PaperLight`/`PaperDark`/`PaperPalette`、`ProviderLogo` 与矢量图标；移动用 `BottomTabs`/`BottomSheet`/`SwipeCard`。`/settings` 为 5 域 12 节两级树与即时/内联保存。浮层走 `gui/design/layer_stack.go`，仅栈顶收外击与 `Esc`。
- **桌面消息**：收件箱按本地日期分组，批量操作/撤销仅限当前筛选，快速回复独立草稿。频道侧栏展最近未删消息，按内容测高，引用仅展已加载正文或笔记标题；窄窗展详情收侧栏，换频道清搜索与置顶（见[频道](channel.md)）。
- **移动端任务流与频道**：未配对展示取码路径与表单；连接后五底栏，工单按入口返回，笔记跳转后恢复原段落，次操作入底部面板。收件箱仅开对应对象，且对会话待审批项提供内联批准/拒绝（`session.respondPermission`）；验收只调 `issue.review` 并按 ID 与回包确认，失败留意见、超时提示未知。频道标题优先展示 `ch.Title`，按 URL 与频道 ID 隔离状态和重试键，切换卸载读取防迟到覆盖，超时先按 `sendKey` 查消息，频道失效不回退默认。
- **Solid-2 三轨状态与零页锁**：`gui/state.Store` 以 `myui.Store` + `myui.Reconcile` + `myui.ForStore` 承载 6 切片与 `OpsSlice.Stamps`；桌面 `Shell` 直嵌 `*state.App` 不镜像信号（`[no-shell-signal-mirror]`）。桌面 `myui.Router` 共享布局（`MaxKeepAlive = -1`），移动 `SystemStack = true`。三轨：轨 1 控件/浮层用单 `*myui.Signal[T]` 或 `Draft[T]`；轨 2 异步/乐观写/状态机（`TurnMachine`/`DocSaveMachine`/`BoardDragState`）经 `RunAsync` 直调 `Bridge.Call[Req, Resp]`（`[no-untyped-bridge-call]`），带 `requestKey`/`sendKey` 待 `slice.seq >= reply.seq` 结算；轨 3 连续舞台（`Farm`/`pkg/motion`）走 `Painter.Draw` + `Repaint()`。`gui/pages/*` 与 `gui/mobile` 禁 `sync.Mutex`（`[no-page-mutex]`），全在 UI 线程更新。
- **外观、灵动岛与 VDP**：缩放用 `SetZoom`；动效默认跟随减少动态与 `VIBEVALLEY_NO_ANIMATION`；代码字体/字号仅影响设置页预览。`gui/host/island/` 以 JSONL 驱 `apps/island` 同步会话/语音/审批（`PendingAction != nil` 或 `SessionActionWait` 置 `tone="waiting"` 与 `needsHuman=true`，并按 Bot 尊重 `RingTone` 与 `ShowRuntimeBadge`），按 `OpsSlice.Stamps.Agents` 同步 Bot 目录并经 `assets` 统一解析预设 Papertrails 头像与引擎图标（内容哈希落盘 `<home>/cache/island-assets`），同时共享 [桌面操控](computer.md) 急停；终端用 `purego` 载 `libghostty-vt.dylib`。巡检走 `plugins/automation`（Release 用 `-tags mygo_noinspector` 剥离）；`VIBEVALLEY_DEBUG_PORT` 写 `0600` 令牌开 11 门。
- **测试体系**：`gui/testkit` 校验信号卫生、视口边界与自动化客户端；`[no-leaked-tester]` 拦未关 `myui.NewTester`；核心旅程用 BDD（`journey_bdd_test.go` + `automation_smoke_test.go`），Shell 与切片用 `rapid`（`shell_rapid_test.go`、`store_rapid_test.go`）。

## 为什么这样

- **同核异壳**：共用 `internal/client`、`gui/state` 与 `gui/components/*`；桌面重多窗格与 PTY，移动重审批、对话与看板。
- **单 GPU 管线加薄岛**：主窗与 `gui/engine` 零拷贝；岛以子进程隔 AppKit，保 `CGO_ENABLED=0`。

## 怎么验证

- `go test ./internal/client/... ./gui/...`
- `make check`、`make build`、`make mobile-build-sim`、`make island-test`、`make smoke-alpha`
