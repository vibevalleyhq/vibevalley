# 客户端与灵动岛（`app`）

纯 Go + MyGo（`CGO_ENABLED=0`）GPU 客户端含 `internal/client`、`gui/`、桌面 `cmd/vibevalley`、移动 `cmd/vibevalley-mobile` 与 Swift 岛 `apps/island`，无 Web/Electron 壳。

MyGo 主题与公共滚动容器共用 4 pt 宽、2 pt 圆角的滑块，拖动热区沿用默认轨道宽度。工作台 124 枚矢量小图标由 MIT 协议的 Kubai Icons Line 驱动，导航栏与空状态/大卡片重点位采用 35 枚 Kubai Layered 立体分层图标；悬停图标本体或父级按钮/导航项（`design.HoverGroup`）时播放语义化微动效，静止零开销并遵守系统减少动态偏好。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `gui/design` 令牌、层栈、`*Base` 与 `gui/components/*` | 图形/画布/TSX 动效与 `ward`（[地基](foundation.md)） |
| `gui/state` 6 切片仓、乐观收敛与 `internal/client/bridge` | 切片投影、鉴权与 `settings.json`（[核心状态](core.md)） |
| `gui/desktop`（PTY、预览）、`gui/pages/*` 13 页与 `gui/mobile` | 3D Low-Poly 农场 `gui/engine`（[农场](farm.md)） |
| `gui/host/*`、VDP 门（`internal/client/vdp`）与 `apps/island` | 键鼠驱动与 `KillSwitch`（[桌面](computer.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/client/{bridge,vdp}/` | 零 `mygo` 传输核（直调 / `vibevalley://pair` 续传）与 11 端点 VDP |
| `gui/design/`、`gui/widgets/`、`gui/components/*` | `ThemePaper`、层栈、控件与 12 组组件（`rich`/`genui`/`widget`/`chat`/`board`/`git`/`trajectory`） |
| `gui/state/`、`gui/host/{platform,island,updater,workspace,device}/` | `Store`、宿主桥、更新、布局库（`internal/store/client`）与移动设备桥 |
| `gui/pages/*` | 13 页（`inbox`/`board`/`sessions`/`channels`/`notes`/`projects`/`agents`/`runtimes`/`media`/`story`/`farm`/`dashboard`/`settings`、`devtools`）与 `mobile/*` |
| `cmd/vibevalley/`、`gui/{desktop,shell/desktop}/`、`cmd/vibevalley-mobile/`、`gui/{mobile,shell/mobile}/`、`apps/island/` | 入口、窗口/5 标签壳（`HostOp`）与 Swift 岛（`IslandCore` + `VibeValleyIsland`） |

## 双端拓扑与数据流

```mermaid
flowchart LR
  subgraph Desktop["cmd/vibevalley (Desktop GPU)"]
    DShell["gui/shell/desktop + gui/desktop (HostOp + PTY)"]
    DPages["gui/pages/* (13 Isolated Pages)"]
    DState["gui/state + internal/client/bridge"]
    InProc["Embedded Server (InProc)"]
    DShell <--> DPages
    DPages <-->|"Signals / RPC"| DState
    DState <-->|"zero-copy"| InProc
  end
  subgraph Mobile["cmd/vibevalley-mobile (iOS / Android GPU)"]
    MShell["gui/mobile + gui/pages/mobile"]
    MBridge["gui/state + bridge (Remote)"]
    MShell <--> MBridge
  end
  Island["apps/island (Swift)"] <-->|"stdin/stdout JSONL (Sessions + KillSwitch)"| DShell
  DState -.->|"Remote Mode"| Gate["Remote Gate (Bearer + SSE)"]
  MBridge -->|"vibevalley://pair + Last-Event-ID"| Gate
```

## 模型和不变量

- 左侧导航栏直接展示运行与素材库入口，不再使用更多菜单。环境列表区分就绪与启用。
- **启动与远程配对**　启动失败可查诊断并重试服务。远程访问只采用服务回包，签发后显示配对码至到期，令牌离焦即遮蔽。

- 频道首条消息上方没有分隔行时，为悬浮工具栏预留高度。桌面导航和智能体列表为文字保留独立宽度。
- **跨页定位**　[桌面导航](../design/06-desktop-architecture-and-topology.md) 统一查找与返回。总览只列前三项决策，收件箱承担处理与归档。工单、笔记和频道转入项目时先显示内容及目标，用户明确追加或另开对话后才改变草稿，不派发、不改工单阶段。项目列表按仓库关联补齐先到的项目，未确认的会话不生成本地 ID。
- **结果确认**　工单详情和移动页共同校验 `Stage.Acts` 及验收回包。预览差异不写入。拒绝或超时不会改走普通状态更新。清理未投递消息共用范围与条数确认，取消零写入。会话投递见[会话](session.md)。

- **单向分层**：`internal/*` 不应导 `mygo` 或 `gui/*`；`gui/*` 不应导 `internal/server` 或 `internal/store`（仅 `gui/host/workspace` 用 `internal/store/client`）。`gui/design` 零上层依赖；`gui/components/*` 守 Run-Once，纯组件不耦协议，渲染不跑同步 I/O。
- **页面与双端隔离**：`gui/pages/<A>` 不应导 `gui/pages/<B>`。移动端与 `cmd/vibevalley-mobile` 不应导桌面壳、服务端、SQLite、`pkg/oar`、终端或更新器（`ward guard` 拦截）。
- **令牌、两级设置与层栈**：共用 `PaperLight`/`PaperDark`/`PaperPalette`、`ProviderLogo` 与矢量图标（不用伪图标与散字重），移动加 `BottomTabs`/`BottomSheet`/`SwipeCard`；`/settings` 收敛为 5 域 12 节两级缩进树与即时/内联保存。浮层入 `gui/design/layer_stack.go`，仅栈顶收外击与 `Esc`。
- **桌面消息**　收件箱按本地日期分组。批量已读、归档和撤销只操作当前筛选内的目标。快速回复保留独立草稿。频道侧栏展示最近一条未删除消息，聊天按内容测高，引用仅展示已加载的正文或笔记标题。窄窗展开详情时收起侧栏，换频道清空搜索与置顶面板。讨论串与发送规则见[频道](channel.md)。
- **移动端任务流**：未配对时显示电脑取码路径和工作站表单。连接后保留五个底部标签，工单按入口返回，笔记跳转工单后恢复原段落，频道选择与工单次操作放底部面板。收件箱滑动和点按只打开对应对象，过期或仅桌面支持的目标原地提示。工单动作取自当前切片的 `Stage.Acts`，验收只调 `issue.review`，按工单 ID 和回包状态确认。请求失败保留意见，超时提示结果未知。
- **移动端频道**：按工作站 URL 与频道 ID 隔离输入、发送状态和重试键。切换频道卸载原消息读取，迟到结果不能替换当前正文与附件。发送超时先按 `sendKey` 查消息，同一内容重试复用原键。明确选择的频道失效后不回退到默认频道。
- **客户端状态三轨模型与乐观结算**：按变化速率与并发复杂度分三轨——**轨 1 叶子控件与浮层**（弹窗、菜单、搜索框、分隔宽度与视图开关）以单一 `*myui.Signal[T]` 作唯一事实源，禁 `bool` + `Signal[bool]` 双源镜像；**轨 2 异步流、乐观写与多方不变量**走 L1 单源事实 → L2 纯值状态机（`Projects` `TurnMachine`、`Notes` `DocSaveMachine`、`Board` `BoardDragState`、`gui/state.AsyncStatus`）→ L3 页面域 Signal（走 `Shell.BumpLocal` 刷局部域，禁借 `Shell.Bump` 广播全壳）；**轨 3 连续 30–60Hz 画布与 3D 热路径**（`Farm` 3D 舞台与内嵌 `pkg/motion` 画布）收进窄锁热状态，舞台节点常驻不进 `Dynamic` 重挂载，帧推进只走 `Painter.Draw` + `Element.Repaint()`，不在帧率上写 Widget Signal。乐观写带 `requestKey`/`sendKey` 待 `slice.seq >= reply.seq` 结算；桌面切片订阅与异步 RPC 统一走 `Shell.TrackSlices`/`Shell.RunAsync`/`CallRPC`/`CallRPCAsync`，通用文本截断与字节/Token 格式化收敛在 `gui/design`。
- **桌面外观**　界面缩放用 MyGo `SetZoom` 同步放大当前窗口的文字与控件。自绘动效默认跟随系统的减少动态设置与 `VIBEVALLEY_NO_ANIMATION`。代码字体和字号只影响设置页的预览。
- **灵动岛与急停**：`gui/host/island/` 以 JSONL 驱 `apps/island` 同步执行会话、语音与审批。主窗与岛共享 [桌面操控](computer.md) 状态，单击急停，人工确认解除。终端由 `purego` 载 `libghostty-vt.dylib`。
- **VDP 与剥离**：UI 巡检走 `plugins/automation`（Release 加 `-tags mygo_noinspector` 剥离）；设 `VIBEVALLEY_DEBUG_PORT` 时写 `0600` 令牌开 11 门。
- **测试体系与卫生守卫**：`gui/testkit` 提供 MyGo 信号卫生断言（`Untracked`/`StaticEffects`/`OwnedWrites`/`StoreWrites`/`DisposedMemos`/`Remakes`/`Stats`）、视口边界校验与 `plugins/automation` 纯 Go Socket 客户端；`ward guard` 的 `[no-leaked-tester]` 拦截未关闭的 `myui.NewTester`；桌面核心旅程采用双驱动轻量 BDD（`gui/desktop/journey_bdd_test.go` + `tests/compat/automation_smoke_test.go`），Shell 布局与 6 路 `StateFeed` 切片采用 `rapid` 状态机属性测试（`shell_rapid_test.go`、`store_rapid_test.go`）。

## 为什么这样

- **同核异壳**：桌面内嵌服务端重多窗格与 PTY，移动重审批、对话与看板；共用 `internal/client`、`gui/state` 与 `gui/components/*`。
- **单 GPU 管线加薄岛**：工作台与 `gui/engine` 共用 GPU 管线零拷贝；岛以子进程隔 AppKit，保 `CGO_ENABLED=0`。

## 还没做的

- 音频验收与 Developer ID / TestFlight 公证：`#54`。
- 看板拖拽状态机：`#56`；DevTools V2：`#57`。

## 怎么验证

- `go test ./internal/client/... ./gui/...`
- `make check`、`make build`、`make mobile-build-sim`、`make island-test`、`make smoke-alpha`
