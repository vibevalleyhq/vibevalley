# 客户端与灵动岛（`app`）

纯 Go + MyGo（`CGO_ENABLED=0`）GPU 客户端含 `internal/client`、`gui/`、桌面 `cmd/vibevalley`、移动 `cmd/vibevalley-mobile` 与 Swift 岛 `apps/island`，无 Web/Electron 壳。

MyGo 主题与公共滚动容器共用 4 pt 宽、2 pt 圆角的滑块，拖动热区沿用默认轨道宽度。工作区侧栏的 12 pt `add` 矢量图标使用 1 pt 描边。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `gui/design`（含原 `widgets`）令牌、层栈、控件与 `gui/components/*` | 图形/画布/TSX 动效与 `cse`（[地基](foundation.md)、[自省](cse.md)） |
| `gui/state` Solid-2 6 切片/`Stamps` 仓、`Draft[T]` 与 `internal/client/bridge` | 切片投影、鉴权与 `settings.json`（[核心状态](core.md)） |
| 统一 `gui/desktop`（Shell/Router/PTY）、`gui/pages/*` 14 页与统一 `gui/mobile` | 3D Low-Poly 农场 `gui/engine`（[农场](farm.md)） |
| `gui/host/*`、VDP 门（`internal/client/vdp`）与 `apps/island` | 键鼠驱动与 `KillSwitch`（[桌面](computer.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/client/{bridge,vdp}/` | 零 `mygo` 传输核（直调 / `vibevalley://pair` 续传、Go 1.27 泛型 `Bridge.Call[Req, Resp]`）与 11 端点 VDP |
| `gui/design/`、`gui/components/*` | `ThemePaper`、层栈与原 `widgets` 通用控件；8 组业务组件（`rich` 含 `genui`、`ide` 含 `workspace`+`git`、`blockeditor` 含 `blocks`+`widget`、`board`/`charts`/`chat`/`sharecard`/`trajectory`） |
| `gui/state/`、`gui/host/{platform,island,updater,workspace,device}/` | Solid-2 `myui.Store` 6 切片 + `Stamps` 仓、`Draft[T]`、`Query[T]`、宿主桥、更新、布局库（`internal/store/client`）与移动设备桥 |
| `gui/pages/*` | 14 个隔离桌面页（`inbox`/`board`/`sessions`/`channels`/`notes`/`projects`/`agents`/`runtimes`/`media`/`story`/`farm`/`dashboard`/`settings`/`dev`），零 `sync.Mutex` |
| `cmd/vibevalley/`、`gui/desktop/`、`cmd/vibevalley-mobile/`、`gui/mobile/`、`apps/island/` | 入口、统一桌面壳（`myui.Router` 共享嵌套布局 + `MaxKeepAlive = -1` 单活页、`HostOp`）、统一移动壳（`myui.Router` `SystemStack` + 6 触摸页，已移除 `gui/shell/`）与 Swift 岛（`IslandCore` + `VibeValleyIsland`） |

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

- 左侧导航栏直接展示运行与媒体库入口，不再使用更多菜单。环境列表区分就绪与启用。
- **启动与远程配对**　启动失败可查诊断并重试服务。远程访问只采用服务回包，签发后显示配对码至到期，令牌离焦即遮蔽。

- 频道首条消息上方没有分隔行时，为悬浮工具栏预留高度。桌面导航和智能体列表为文字保留独立宽度。
- **跨页定位**　[桌面导航](../design/06-desktop-architecture-and-topology.md) 统一查找与返回。总览只列前三项决策，收件箱承担处理与归档。工单、笔记和频道转入项目时先显示内容及目标，用户明确追加或另开对话后才改变草稿，不派发、不改工单阶段。项目列表按仓库关联补齐先到的项目，未确认的会话不生成本地 ID。
- **结果确认**　工单详情和移动页共同校验 `Stage.Acts` 及验收回包。预览差异不写入。拒绝或超时不会改走普通状态更新。清理未投递消息共用范围与条数确认，取消零写入。会话投递见[会话](session.md)。

- **单向分层**：`internal/*` 不应导 `mygo` 或 `gui/*`；`gui/*` 不应导 `internal/server` 或 `internal/store`（仅 `gui/host/workspace` 用 `internal/store/client`）。`gui/design` 零上层依赖；`gui/components/*` 守 Run-Once，纯组件不耦协议，渲染不跑同步 I/O。
- **页面与双端隔离**：`gui/pages/<A>` 不应导 `gui/pages/<B>`。移动端与 `cmd/vibevalley-mobile` 不应导桌面壳、服务端、SQLite、`pkg/oar`、终端或更新器（`cse guard` 拦截）。
- **令牌、两级设置与层栈**：共用 `PaperLight`/`PaperDark`/`PaperPalette`、`ProviderLogo` 与矢量图标（不用伪图标与散字重），移动加 `BottomTabs`/`BottomSheet`/`SwipeCard`；`/settings` 收敛为 5 域 12 节两级缩进树与即时/内联保存。浮层入 `gui/design/layer_stack.go`，仅栈顶收外击与 `Esc`。
- **桌面消息**　收件箱按本地日期分组。批量已读、归档和撤销只操作当前筛选内的目标。快速回复保留独立草稿。频道侧栏展示最近一条未删除消息，聊天按内容测高，引用仅展示已加载的正文或笔记标题。窄窗展开详情时收起侧栏，换频道清空搜索与置顶面板。讨论串与发送规则见[频道](channel.md)。
- **移动端任务流**：未配对时显示电脑取码路径和工作站表单。连接后保留五个底部标签，工单按入口返回，笔记跳转工单后恢复原段落，频道选择与工单次操作放底部面板。收件箱滑动和点按只打开对应对象，过期或仅桌面支持的目标原地提示。工单动作取自当前切片的 `Stage.Acts`，验收只调 `issue.review`，按工单 ID 和回包状态确认。请求失败保留意见，超时提示结果未知。
- **移动端频道**：按工作站 URL 与频道 ID 隔离输入、发送状态和重试键。切换频道卸载原消息读取，迟到结果不能替换当前正文与附件。发送超时先按 `sendKey` 查消息，同一内容重试复用原键。明确选择的频道失效后不回退到默认频道。
- **Solid-2 响应式管线、三轨状态与零页锁**：`gui/state.Store` 以 `myui.Store` + `myui.Reconcile` + `myui.ForStore` 细粒度承载 6 路切片与 `OpsSlice.Stamps`（`DomainStamps`），桌面 `Shell` 直嵌 `*state.App` 不镜像切片信号（`[no-shell-signal-mirror]`）；桌面走原生 `myui.Router` 共享嵌套布局（子路由切换不重挂外层页壳，`MaxKeepAlive = -1` 避免单例页隐藏副本与活跃浮层/监听器冲突），移动端走原生 `myui.Router` `SystemStack = true`。按变化速率分三轨——**轨 1 叶子控件与浮层**以单一 `*myui.Signal[T]` 或 Go 1.27 `Draft[T]`（`Field[F comparable]`）为唯一事实源；**轨 2 异步流、乐观写与状态机**走 L1 单源事实 → L2 纯值状态机（`Projects` `TurnMachine`、`Notes` `DocSaveMachine`、`Board` `BoardDragState`）→ L3 页面域 Signal，RPC 统一在 `RunAsync` 中直调强类型 `Bridge.Call[Req, Resp]` / `CallVoid`（`[no-untyped-bridge-call]`），乐观写带 `requestKey`/`sendKey` 待 `slice.seq >= reply.seq` 结算；**轨 3 连续 30–60Hz 舞台**（`Farm` 3D 与 `pkg/motion`）节点常驻走 `Painter.Draw` + `Element.Repaint()`。`gui/pages/*` 与 `gui/mobile` 严禁 `sync.Mutex`/`sync.RWMutex`（`[no-page-mutex]`），全部状态更新在 UI 线程完成。
- **桌面外观**　界面缩放用 MyGo `SetZoom` 同步放大当前窗口的文字与控件。自绘动效默认跟随系统的减少动态设置与 `VIBEVALLEY_NO_ANIMATION`。代码字体和字号只影响设置页的预览。
- **灵动岛与急停**：`gui/host/island/` 以 JSONL 驱 `apps/island` 同步执行会话、语音与审批。主窗与岛共享 [桌面操控](computer.md) 状态，单击急停，人工确认解除。终端由 `purego` 载 `libghostty-vt.dylib`。
- **VDP 与剥离**：UI 巡检走 `plugins/automation`（Release 加 `-tags mygo_noinspector` 剥离）；设 `VIBEVALLEY_DEBUG_PORT` 时写 `0600` 令牌开 11 门。
- **测试体系与卫生守卫**：`gui/testkit` 提供 MyGo 信号卫生断言（`Untracked`/`StaticEffects`/`OwnedWrites`/`StoreWrites`/`DisposedMemos`/`Remakes`/`Stats`）、视口边界校验与 `plugins/automation` 纯 Go Socket 客户端；`cse guard` 的 `[no-leaked-tester]` 拦截未关闭的 `myui.NewTester`；桌面核心旅程采用双驱动轻量 BDD（`gui/desktop/journey_bdd_test.go` + `tests/compat/automation_smoke_test.go`），Shell 布局与 6 路 `StateFeed` 切片采用 `rapid` 状态机属性测试（`shell_rapid_test.go`、`store_rapid_test.go`）。

## 为什么这样

- **同核异壳**：桌面内嵌服务端重多窗格与 PTY，移动重审批、对话与看板；共用 `internal/client`、`gui/state` 与 `gui/components/*`。
- **单 GPU 管线加薄岛**：工作台与 `gui/engine` 共用 GPU 管线零拷贝；岛以子进程隔 AppKit，保 `CGO_ENABLED=0`。

## 还没做的

- 音频验收与 Developer ID / TestFlight 公证：`#54`。
- 看板拖拽状态机：`#56`；DevTools V2：`#57`。

## 怎么验证

- `go test ./internal/client/... ./gui/...`
- `make check`、`make build`、`make mobile-build-sim`、`make island-test`、`make smoke-alpha`
