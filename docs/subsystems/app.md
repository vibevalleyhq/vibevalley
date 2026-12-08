# 客户端

主客户端是纯 Go + MyGo（`github.com/egoist/mygo`，`CGO_ENABLED=0`）原生 GPU 桌面应用 `cmd/vibevalley`（内置服务端 + MyGo 声明式工作台 + 纯 Go Pixelcore 像素农场 + `libghostty-vt.dylib` 终端），配套 macOS Swift 刘海灵动岛 `apps/island`。不维护浏览器版或 Electron 壳。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| MyGo GPU 窗口外壳、终端（PTY + Ghostty VT）、文件/diff/Markdown 预览、命令面板、主题与原生宿主能力（`host.*`） | 核心状态投影与业务规则（[核心状态](core.md)） |
| 进程内启动服务端或切远程控制面、`bridge` 双向强类型通信与乐观意图收敛 | 协议契约真源（[地基](foundation.md#契约规则和数据库)） |
| 工作台路由、本地偏好、单一可关闭层栈、VDP 调试门与 macOS 灵动岛联动 | 页面设计令牌与原子组件（[设计系统](../design/README.md)）、像素农场场景规则（[农场的皮](farm.md)） |
| 自更新与轻应用宿主能力 | 命令行客户端（[开发指南](../development.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `cmd/vibevalley/`、`internal/desktop/shell/` | 桌面端入口、窗口外壳、`HostOp` 分发、语音与 VDP 挂载 |
| `internal/desktop/views/`、`internal/workspace/` | MyGo 工作台全部视图（频道、看板、农场、笔记、仓库、设置等）与工作区布局投影 |
| `internal/desktop/bridge/`、`internal/desktop/vdp/` | 进程内/远程服务端桥、乐观意图结算与 VDP 调试服务 |
| `internal/desktop/platform/`、`internal/rich/`、`apps/island/` | 跨平台系统集成（灵动岛、音频、编辑器、自更新）、原生富内容渲染与 Swift 刘海灵动岛 |

## 拓扑与数据流

```mermaid
flowchart LR
  subgraph Desktop["cmd/vibevalley (Go + MyGo GPU)"]
    Shell["Shell + PTY/Ghostty VT + Pixelcore Farm"]
    Views["MyGo Views (internal/desktop/views)"]
    Bridge["Bridge + Optimistic Intent"]
    LocalSrv["Embedded Server (InProc)"]
    Views <-->|"typed call / 6 slices"| Bridge
    Bridge <-->|"in-process"| LocalSrv
    Shell <--> Views
  end
  Island["apps/island (Swift)"] <-->|"local state"| Shell
  Bridge -.->|"Remote Mode"| RemoteGate["Remote Gate (Bearer + SSE)"]
```

## 模型和不变量

- **内嵌 / 远程双模式**：默认进程内起内置服务端（`internal/server/gateway/inproc.go`），零网络序列化；远程模式不起本地服务端，经 `internal/desktop/bridge/remote.go` 带 Bearer + SSE 连接远端受控门；外壳布局与本地状态独立持久化。
- **`paper` 设计系统组件化**：桌面外壳（`internal/desktop/shell/`）与全部工作台视图（`internal/desktop/views/`）统一消费 `kit/ui/components` 导出的 `paper` 主题与组件层（`PaperPalette`、`Dialog`、`Popover`、`Menu`、`Segmented`、`Tabs`、`Switch`、`Checkbox`、`Collapsible`、`Split`/`SplitPercent`、`EllipsisText`、`MiddlePathText`），在 MyGo 原生无头 `*Base` 原语上保持一致的焦点管理、键盘导航与无障碍语义（详见 [基础组件包](kit.md)）。
- **视图零业务状态折叠**：`internal/desktop/views/` 禁止直接导入 `internal/server/domains` 或 `internal/storesql`（由 `cmd/ward` 强拦）；页面只直读 `StateFeed` 6 路不可变切片并经 `bridge` 发命令。
- **乐观意图与单一层栈**：乐观写入带 `requestKey`/`sendKey`，待 `slice.seq >= reply.seq` 结算防回弹；所有弹层/菜单登记到 `kit/ui/components/layer_stack.go`，仅栈顶收外部点击与 `Esc`（一次关一层）。
- **封闭 `HostOp` 与动效收口**：全部 `host.*` 在 `internal/desktop/shell/host_op.go` 强类型分发；`VIBEVALLEY_NO_ANIMATION=1` 强制静默动效；DevTools 仅 `VIBEVALLEY_DEBUG=1` 启用。
- **VDP 调试门**：默认关闭；传入 `VIBEVALLEY_DEBUG_PORT` 启动回环 WS/HTTP 调试门（`internal/desktop/vdp/`）并写 `0600` 权限随机令牌强校验，供实机验收截图与状态检查。

### 灵动岛与系统集成

`internal/desktop/platform/island*.go` 通过纯 Go 桥接与 macOS Swift 进程 `apps/island`（`IslandCore` + `VibeValleyIsland`）同步活跃会话、语音与审批状态，保持 `CGO_ENABLED=0`。终端底层经 `purego` 加载 `libghostty-vt.dylib`。

## 怎么走

1. **启动**：`cmd/vibevalley` 创建 MyGo 窗口与 `Shell` → 后台起内置服务端并订阅 6 路切片 → 首帧就绪后切入工作台。
2. **更新**：`internal/desktop/platform/updater.go` 支持断点续传、哈希校验与原子替换回退。

## 为什么这样

- **纯 Go + MyGo 单进程**：桌面端与服务端同语言同进程，省去 JS 运行时、桥接序列化与跨语言打包复杂度。
- **统一 GPU 管线**：表单工作台与 Pixelcore 像素农场同跑在 MyGo GPU 管线上，零跨引擎帧拷贝。
- **锚定层栈**：统一托管弹层焦点与外击关闭，避免多浮层互相抢焦点。

## 还没做的

- 真实音频验收与 Developer ID 公证发布：`#54`。
- DevTools V2：`#57`；看板拖拽显式状态机：`#56`。

## 怎么验证

- `go test ./internal/desktop/... ./internal/workspace/... ./internal/rich/...`
- `just check`、`just build`、`just island-test`（实机验收见 [应用验收](../../.agents/skills/vv-acceptance/references/app.md)）
