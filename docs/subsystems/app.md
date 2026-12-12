# 客户端与灵动岛（`app`）

纯 Go + MyGo（`CGO_ENABLED=0`）GPU 客户端含 `internal/client`、`gui/`、桌面 `cmd/vibevalley`、移动 `cmd/vibevalley-mobile` 与 Swift 岛 `apps/island`，无 Web/Electron 壳。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `gui/design` 令牌、层栈、`*Base` 与 `gui/components/*` | 图形/画布/TSX 动效与 `ward`（[地基](foundation.md)） |
| `gui/state` 6 切片仓、乐观收敛与 `internal/client/bridge` | 切片投影、鉴权与 `settings.json`（[核心状态](core.md)） |
| `gui/desktop`（PTY、预览）、`gui/pages/*` 14 页与 `gui/mobile` | 3D Low-Poly 农场 `gui/engine`（[农场](farm.md)） |
| `gui/host/*`、VDP 门（`internal/client/vdp`）与 `apps/island` | 键鼠驱动与 `KillSwitch`（[桌面](computer.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/client/{bridge,vdp}/` | 零 `mygo` 传输核（直调 / `vibevalley://pair` 续传）与 11 端点 VDP |
| `gui/design/`、`gui/widgets/`、`gui/components/*` | `ThemePaper`、层栈、控件与 12 组组件（`rich`/`genui`/`widget`/`chat`/`board`/`git`/`trajectory`） |
| `gui/state/`、`gui/host/{platform,island,updater,workspace,device}/` | `Store`、宿主桥、更新、布局库（`internal/store/client`）与移动设备桥 |
| `gui/pages/*` | 14 页（`inbox`/`board`/`sessions`/`channels`/`notes`/`projects`/`agents`/`runtimes`/`media`/`video`/`story`/`farm`/`dashboard`/`settings`、`devtools`）与 `mobile/*` |
| `cmd/vibevalley/`、`gui/{desktop,shell/desktop}/`、`cmd/vibevalley-mobile/`、`gui/{mobile,shell/mobile}/`、`apps/island/` | 入口、窗口/5 标签壳（`HostOp`）与 Swift 岛（`IslandCore` + `VibeValleyIsland`） |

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

- **单向分层**：`internal/*` 不应导 `mygo` 或 `gui/*`；`gui/*` 不应导 `internal/server` 或 `internal/store`（仅 `gui/host/workspace` 用 `internal/store/client`）。`gui/design` 零上层依赖；`gui/components/*` 守 Run-Once，纯组件不耦协议，渲染不跑同步 I/O。
- **页面与双端隔离**：`gui/pages/<A>` 不应导 `gui/pages/<B>`。移动端与 `cmd/vibevalley-mobile` 不应导桌面壳、服务端、SQLite、`pkg/oar`、终端或更新器（`ward guard` 拦截）。
- **令牌、两级设置与层栈**：共用 `PaperLight`/`PaperDark`/`PaperPalette`、`ProviderLogo` 与矢量图标（不用伪图标与散字重），移动加 `BottomTabs`/`BottomSheet`/`SwipeCard`；`/settings` 收敛为 5 域 12 节两级缩进树与即时/内联保存。浮层入 `gui/design/layer_stack.go`，仅栈顶收外击与 `Esc`。
- **L1→L2→L3 状态机与乐观结算**：视图严守 L1 单源事实 → L2 纯函数状态机（`Projects` `TurnMachine` 支持图文排队与跨重启暂挂点发、`Notes` `DocSaveMachine` 单调版本号保存、`Board` `BoardDragState`、`gui/state.AsyncStatus`）→ L3 单一 `*myui.Signal` 投影（禁 `bool` 双源并存）。乐观写带 `requestKey`/`sendKey` 待 `slice.seq >= reply.seq` 结算；桌面切片订阅与异步 RPC 统一走 `Shell.TrackSlices`/`Shell.RunAsync`/`CallRPC`/`CallRPCAsync`，通用文本截断与字节/Token 格式化收敛在 `gui/design`。
- **灵动岛与急停**：`gui/host/island/` 以 JSONL 驱 `apps/island` 同步执行会话、语音与审批。`InboxSlice.ComputerTakeover` 激活时置顶急停行，单击调 `computer.killSwitch` 切/复键鼠。终端由 `purego` 载 `libghostty-vt.dylib`。
- **VDP 与剥离**：UI 巡检走 `plugins/automation`（Release 加 `-tags mygo_noinspector` 剥离）；设 `VIBEVALLEY_DEBUG_PORT` 时写 `0600` 令牌开 11 门。

## 为什么这样

- **同核异壳**：桌面内嵌服务端重多窗格与 PTY，移动重审批、对话与看板；共用 `internal/client`、`gui/state` 与 `gui/components/*`。
- **单 GPU 管线加薄岛**：工作台与 `gui/engine` 共用 GPU 管线零拷贝；岛以子进程隔 AppKit，保 `CGO_ENABLED=0`。

## 还没做的

- 音频验收与 Developer ID / TestFlight 公证：`#54`。
- 看板拖拽状态机：`#56`；DevTools V2：`#57`。

## 怎么验证

- `go test ./internal/client/... ./gui/...`
- `make check`、`make build`、`make mobile-build-sim`、`make island-test`
