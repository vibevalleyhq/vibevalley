# 客户端与灵动岛（`app`）

客户端采用「无头传输内核 `internal/client` + 统一 UI 与宿主层 `gui/` + 桌面端 `cmd/vibevalley` + 移动端 `cmd/vibevalley-mobile` + macOS Swift 灵动岛 `apps/island`」的纯 Go + MyGo（`CGO_ENABLED=0`）原生 GPU 架构：桌面默认内嵌服务端并承载多窗格终端与 3D 农场，移动端经受控远程门直连同一套 6 路不可变切片，不设 Web 或 Electron 壳。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `gui/design` Paper 设计令牌、单一锚定层栈与 MyGo 无头 `*Base` 原子封装，`gui/components/*` 响应式业务组件 | 通用图形/画布/TSX 动效底层库与 `ward` UI AST 门禁（[地基](foundation.md)） |
| `gui/state` 跨端 6 路切片响应式信号仓、乐观意图收敛与 `internal/client/bridge` 进程内/远程双模通信 | 6 路切片服务端投影、远程门鉴权与 `settings.json` 持久化（[核心状态](core.md)） |
| `gui/desktop` 窗口外壳（PTY + `libghostty-vt.dylib` 终端、伴生预览）、`gui/pages/*` 14 个隔离工作台页面与 `gui/mobile` 触控壳层 | 3D Low-Poly 赛博江南农场模拟与渲染核 `gui/engine`（[农场与游戏](farm.md)） |
| `gui/host/*` 原生宿主收口、VDP 回环调试门（`internal/client/vdp`）与 `apps/island` 灵动岛（含桌面接管急停行） | 桌面键鼠驱动、安全护栏与 `KillSwitch` 状态源（[桌面操控](computer.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/client/{bridge,vdp}/` | 零 `mygo` 依赖的无头传输内核（进程内直调 / `vibevalley://pair` 远程 SSE 续传）与 11 端点 VDP 回环调试门 |
| `gui/design/`、`gui/widgets/`、`gui/components/*` | Ring 0 `ThemePaper` 视觉令牌与单一层栈、通用控件及 12 组 Run-Once 响应式组件（`rich`/`genui`/`widget`/`chat`/`board`/`git`/`trajectory` 等） |
| `gui/state/`、`gui/host/{platform,island,updater,workspace,device}/` | 跨端共享 6 切片信号 `Store`；桌面系统集成、灵动岛桥、断点自更新、布局库（唯一消费 `internal/store/client`）与移动设备凭据/触觉 |
| `gui/pages/*` | 横向隔离页面：桌面 14 页（`inbox`/`board`/`sessions`/`channels`/`notes`/`projects`/`agents`/`runtimes`/`media`/`video`/`story`/`farm`/`dashboard`/`settings`，另含 `devtools`）与移动 `mobile/*` |
| `cmd/vibevalley/`、`gui/{desktop,shell/desktop}/`、`cmd/vibevalley-mobile/`、`gui/{mobile,shell/mobile}/`、`apps/island/` | 双端入口、窗口/底部 5 标签外壳（`HostOp` 分发）与 Swift 灵动岛（`IslandCore` + `VibeValleyIsland`） |

## 双端拓扑与数据流

```mermaid
flowchart LR
  subgraph Desktop["cmd/vibevalley (Desktop GPU)"]
    DShell["gui/shell/desktop + gui/desktop (HostOp + PTY)"]
    DPages["gui/pages/* (14 Isolated Pages)"]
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

- **无头内核与单向 UI 分层**：`internal/*` 禁导 `mygo` 或 `gui/*`；`gui/*` 禁直导 `internal/server` 或服务端 `internal/store`（仅 `gui/host/workspace` 可访问客户端库 `internal/store/client`）。`gui/design` 保持零上层依赖；`gui/components/*` 遵守 MyGo Run-Once 响应式纪律（纯组件零 `internal/*` 线协议耦合，渲染体禁同步 I/O）。
- **页面横向硬隔离与双端边界**：`gui/pages/<A>` 严禁导入兄弟页 `gui/pages/<B>`，共享 UI 下沉 `gui/components/*`。移动端与 `cmd/vibevalley-mobile` 严禁导入桌面壳、服务端、SQLite、`pkg/oar`、终端或自更新器（由 `ward guard` 强拦）。
- **`ThemePaper` 令牌与单一层栈**：双端共享 `PaperLight`/`PaperDark`/`PaperPalette` 令牌与矢量图标（禁伪图标字符与散落字重），移动端叠加 `BottomTabs`/`BottomSheet`/`SwipeCard`；全部浮层登记 `gui/design/layer_stack.go`，仅栈顶收外击与 `Esc`。
- **零状态折叠与乐观结算**：视图直读 `gui/state` 6 路切片并经 `bridge` 发命令；乐观写入带 `requestKey`/`sendKey`，待 `slice.seq >= reply.seq` 结算防回弹；桌面系统能力经封闭 `HostOp` 在 `gui/shell/desktop` 分发。
- **灵动岛联动与桌面接管急停**：`gui/host/island/` 以纯 Go 子进程 JSON 行协议驱动 `apps/island`，同步活跃会话、语音与审批；当 `InboxSlice.ComputerTakeover` 处于接管或熔断态时，灵动岛置顶高亮急停/解除行，单击即调 `computer.killSwitch` 毫秒级切断或恢复键鼠注入。终端经 `purego` 加载 `libghostty-vt.dylib`。
- **VDP 回环门与自动化剥离**：UI 树巡检走 MyGo `plugins/automation`（Release 经 `-tags mygo_noinspector` 剥离）；`internal/client/vdp` 提供 11 条领域/PTY/切片调试门，仅设 `VIBEVALLEY_DEBUG_PORT` 时写 `0600` 令牌启用。

## 为什么这样

- **同核异壳（Shared Store, Split Shell）**：桌面重多窗格分屏、内嵌 PTY 与文件预览，移动重单手审批、对话与看板；共享 `internal/client`、`gui/state` 与 `gui/components/*`，不在窄屏硬塞桌面多栏。
- **统一 MyGo GPU 管线 + 独立 Swift 灵动岛**：工作台与 `gui/engine` 3D 农场同跑在单一 GPU 管线零跨引擎帧拷贝；macOS 灵动岛以极薄进程边界隔离 AppKit 窗口细节，保住主仓 `CGO_ENABLED=0`。

## 还没做的

- 真实音频验收与 Developer ID / TestFlight 公证发布：`#54`。
- 看板拖拽显式状态机：`#56`；DevTools V2：`#57`。

## 怎么验证

- `go test ./internal/client/... ./gui/...`
- `make check`、`make build`、`make mobile-build-sim`、`make island-test`
