# 客户端

客户端采用「无头传输内核 `internal/client` + 统一前端与宿主收口 `gui/` + 桌面端 `cmd/vibevalley` + 移动端 `cmd/vibevalley-mobile`」的纯 Go + MyGo（`github.com/egoist/mygo`）原生 GPU 架构：`internal/*` 保持 100% 无头零 `mygo` 依赖，所有 MyGo UI、状态信号与原生宿主桥统一收敛在 `gui/`（含 `gui/host/`）；桌面端（`CGO_ENABLED=0`，内置服务端 + MyGo 声明式工作台 + 纯 Go `gui/engine` 3D Low-Poly 农场 + `libghostty-vt.dylib` 终端）配套 macOS Swift 刘海灵动岛 `apps/island`；移动端（iOS / iPadOS / Android）通过受控远程门（`vibevalley://pair` 配对 + Bearer + SSE）直连桌面/服务端 6 路不可变切片。不维护浏览器版或 Electron 壳。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| MyGo GPU 桌面窗口外壳、终端（PTY + Ghostty VT）、文件/diff/Markdown 预览、命令面板、主题与原生宿主能力（`host.*`） | 核心状态投影与业务规则（[核心状态](core.md)） |
| MyGo GPU 移动端触控外壳（收件箱审批、频道对话、工单看板、笔记查阅与江南像素农场）及 `vibevalley://pair` 一次性配对 | 协议契约真源（[地基](foundation.md#契约规则和数据库)） |
| 进程内启动服务端或切远程控制面、`bridge` 双向强类型通信、6 路切片信号仓与乐观意图收敛 | 页面设计令牌与原子组件（[设计系统](../design/README.md)）、像素农场场景规则（[农场的皮](farm.md)） |
| 跨端 VDP 调试门、桌面自更新与 macOS 灵动岛联动 | 命令行客户端（[开发指南](../development.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/client/{bridge,vdp}/` | 无头跨端客户端传输与调试内核（零 `mygo`）：进程内/远程桥与 `vibevalley://pair` 配对、`vdp.Target` 调试门 |
| `gui/{state,components/{rich,genui,widget,blocks}}/` | 跨端共享 6 路切片响应式 `Store`、原生富内容/GenUI/JS 沙箱组件渲染（含 `file://` 代码/图片悬浮预览卡）与共享业务块 |
| `cmd/vibevalley/`、`gui/shell/desktop/`、`gui/desktop/`、`gui/pages/` | 桌面端入口、窗口外壳、`HostOp` 分发与工作台全部视图（含右侧伴生分屏代码/图片预览与全局图片灯箱） |
| `gui/host/{platform,island,updater,workspace,device}/`、`apps/island/` | 唯一原生宿主收口：桌面系统集成（图标、音频、编辑器、断点自更新、多窗格布局持久化、Swift 刘海灵动岛桥接）与移动端设备凭据/触觉反馈 |
| `cmd/vibevalley-mobile/`、`gui/mobile/`、`gui/shell/mobile/`、`gui/pages/mobile/`、`gui/shell/mobile/` | 移动端入口与 `mygo.json`、底部 5 标签触控外壳（`inbox`/`chat`/`board`/`notes`/`farm` + `pairing`）与 Paper 触控原语 |

## 拓扑与数据流

```mermaid
flowchart LR
  subgraph Desktop["cmd/vibevalley (Desktop GPU)"]
    Shell["Desktop Shell + PTY/Ghostty VT"]
    Views["Desktop Views (gui/desktop + gui/pages)"]
    Bridge["internal/client/bridge"]
    LocalSrv["Embedded Server (InProc)"]
    Views <-->|"typed call / 6 slices"| Bridge
    Bridge <-->|"in-process"| LocalSrv
    Shell <--> Views
  end
  subgraph Mobile["cmd/vibevalley-mobile (iOS / Android GPU)"]
    MShell["Mobile Shell + Pages (gui/mobile + gui/pages/mobile)"]
    MBridge["internal/client/bridge (Remote)"]
    MShell <-->|"6 slices + RPC"| MBridge
  end
  Island["apps/island (Swift)"] <-->|"local state"| Shell
  Bridge -.->|"Remote Mode"| RemoteGate["Remote Gate (Bearer + SSE)"]
  MBridge -->|"vibevalley://pair + Bearer + SSE"| RemoteGate
```

## 模型和不变量

- **内嵌 / 远程双模式与移动端严隔离**：桌面默认进程内起内置服务端（`internal/server/gateway/inproc.go`），也可切 `internal/client/bridge/remote.go` 远程模式；移动端（`gui/mobile`、`gui/shell/mobile`、`gui/pages/mobile`、`gui/host/device`、`cmd/vibevalley-mobile`）严禁导入桌面 `gui/{desktop,shell/desktop,host/{platform,island,updater,workspace}}`、`internal/server`、`internal/store`、`kit/oar`、`kit/db`、`mygo/plugins/terminal` 或自更新器（由 `cmd/ward` 静态强拦），仅作为远程控制面连接工作站。
- **`paper` 设计系统组件化**：桌面外壳与视图消费 `gui/design` 导出的 `paper` 主题与组件层；移动端在此基础上叠加 `gui/shell/mobile`（基于 `mygo/ui/mobile` 的 `BottomTabs`、`BottomSheet`、`SwipeCard`、`TapCard`），共享同一套令牌与矢量图标（详见 [基础组件包](kit.md)）。
- **无头 `internal/*` 与视图零业务状态折叠**：`internal/*` 禁止导入 `github.com/egoist/mygo` 或 `gui/*`；全部 `gui/` 与 `internal/client/` 禁止直接导入 `internal/server` 或 `internal/store`；页面只直读 `StateFeed` 6 路不可变切片并经 `bridge` 发命令。
- **L1→L2→L3 状态机与单一层栈**：视图状态严守 L1 单源事实 → L2 纯函数有限状态机（`Projects` `TurnMachine` 支持图文排队与跨重启暂挂点发、`Notes` `DocSaveMachine` 单调版本号保存、`Board` 单一 `BoardDragState`、`gui/state.AsyncStatus`）→ L3 单一 `*myui.Signal` 投影（禁 `bool` 与 `*Signal[bool]` 双源并存）；乐观写入带 `requestKey`/`sendKey` 待 `slice.seq >= reply.seq` 结算；弹层统一登记到 `gui/design/layer_stack.go`。
- **封闭 `HostOp` 与动效收口**：全部桌面 `host.*`（`internal/protocol/host/`）在 `gui/shell/desktop/host_op.go` 强类型分发；`VIBEVALLEY_NO_ANIMATION=1` 强制静默动效；DevTools 仅 `VIBEVALLEY_DEBUG=1` 启用。
- **UI 自动化与 VDP 领域门**：原生 UI 树、动作、输入、菜单与截图收敛到 MyGo 官方 `github.com/egoist/mygo/plugins/automation`（`MYGO_AUTOMATION` 环境变量启用，release 构建通过 `-tags mygo_noinspector` 剥离）；`internal/client/vdp/` 收敛为 11 条领域/PTY/指标/切片 HTTP 回环门，默认关闭，传入 `VIBEVALLEY_DEBUG_PORT` 启用并写 `0600` 随机令牌与 `automationSocket` 描述符。

### 灵动岛与系统集成

`gui/host/island/` 通过纯 Go 桥接与 macOS Swift 进程 `apps/island`（`IslandCore` + `VibeValleyIsland`）同步活跃会话、语音与审批状态，保持 `CGO_ENABLED=0`。终端底层经 `purego` 加载 `libghostty-vt.dylib`。

## 怎么走

1. **桌面启动**：`cmd/vibevalley` 创建 MyGo 窗口与 `Shell` → 后台起内置服务端并订阅 6 路切片 → 首帧就绪后切入工作台；`gui/host/updater/` 支持断点续传、哈希校验与原子替换回退。
2. **移动配对与启动**：桌面/服务端开启远程监听并签发 6 位一次性配对码（`vibevalley://pair?url=...&code=...`） → `cmd/vibevalley-mobile` 扫码/深链或手输兑换 `vv_dev_*` 设备令牌 → 并行拉齐 6 路切片并建立 `Last-Event-ID` 断点续传 SSE。

## 为什么这样

- **共享 `internal/client`、分拆双端 Shell**：桌面重多窗格与内嵌 PTY，移动重拇指可达的审批/对话/看板/农场；共享传输、信号与渲染内核而不在视图层硬塞同一套响应式布局。
- **统一 GPU 管线**：表单工作台与 Pixelcore 像素农场在桌面与移动端同跑在 MyGo GPU 管线上，零跨引擎帧拷贝。
- **锚定层栈**：统一托管弹层焦点与外击关闭，避免多浮层互相抢焦点。

## 还没做的

- 真实音频验收与 Developer ID / TestFlight 公证发布：`#54`。
- DevTools V2：`#57`；看板拖拽显式状态机：`#56`。

## 怎么验证

- `go test ./internal/client/... ./gui/...`
- `make check`、`make build`、`make mobile-build-sim`、`make island-test`（实机验收见 [应用验收](../../.agents/skills/vv-acceptance/references/app.md)）
