# 客户端

主客户端是 macOS 原生应用 `apps/mac`（GPUI 窗口 + 内置服务端 + `nsh` TSX 工作台 + Rust Pixelcore 像素农场），另提供独立原生移动端 `apps/mobile`（`nsh/mobile`）经受控远程门连 Mac。不维护浏览器版或 Electron 壳。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| GPUI 窗口外壳、终端、文件/diff/Markdown 预览、命令面板、主题与原生宿主能力（`host.*`） | 核心状态投影与业务规则（[核心状态](docs/subsystems/core.md)） |
| 进程内启动服务端或切远程控制面、`nsh` TSX 托管视图与双向强类型桥 | 协议契约真源（[地基](docs/subsystems/foundation.md#契约规则和数据库)） |
| 工作台路由、乐观意图、本地偏好、单一可关闭层栈与 VDP 调试门 | 页面设计令牌与原子组件（[设计系统](docs/design/README.md)）、像素农场场景规则（[农场的皮](docs/subsystems/farm.md)） |
| 纯 Rust 打包更新、AppKit 轻应用 Shim 与移动端远程接入 | 命令行客户端（[开发指南](docs/development.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `apps/mac/src/`、`crates/workspace/` | GPUI 窗口外壳、`hosted/`（`nsh` 引擎与桥）、`update/`、`debug/`（VDP）、`applet/` 与独占支撑 crate（`diorama`/`terminal`/`workspace`） |
| `apps/mac/ui/` | 双入口 TSX（`App.tsx` 工作台、`ShellApp.tsx` 壳面板），单向依赖 `infra → design → features → {app, farm, workspace}` |
| `crates/rich/` | 原生富内容组件（`VvMarkdown`、`VvIcon`、`VvI18n`、离线程代码块/图表/白板） |
| `apps/mobile/`、`apps/island/`、`apps/shim/` | 独立移动端、Swift 灵动岛与轻应用 WebView/GPU 宿主 |

## 拓扑与数据流

```mermaid
flowchart LR
  subgraph Mac["apps/mac (GPUI)"]
    Shell["Shell + Terminal + Diorama (Pixelcore)"]
    UI["nsh TSX (App / ShellApp)"]
    Bridge["Hosted Bridge + Outbox (dedup)"]
    LocalSrv["Embedded Server (Mode::Embedded)"]
    UI <-->|"host.post / frame:slice"| Bridge
    Bridge <-->|"in-process"| LocalSrv
    Shell <--> UI
  end
  Mobile["apps/mobile (nsh/mobile)"] <-->|"Bearer + SSE (HttpRemoteTransport)"| RemoteGate["Mac Remote Gate"]
  RemoteGate <--> LocalSrv
  Bridge -.->|"Mode::Remote"| RemoteGate
```

## 模型和不变量

- **内嵌 / 远程双模式**：默认 `Mode::Embedded` 后台起内置服务端，就绪前由 `LateServer` 透传、失败回落 `FailedServer`；`Mode::Remote` 不起本地服务端，经 `RemoteServer` 强类型解码远端响应；外壳布局独立存在 `state.db`。
- **宿主零业务导入**：`apps/mac/src/` 禁止导入 `vibevalley_server::<domain>::*`（`just audit-boundaries` 拦截）；页面只经生成客户端调接口，不折业务状态。
- **乐观意图与单一层栈**：乐观写入带 `requestKey`/`sendKey`，待 `slice.seq >= reply.seq` 结算防回弹；所有弹层/菜单登记到 `layerStack.ts`，仅栈顶收外部点击与 `Esc`（一次关一层）。
- **封闭 `HostOp` 与动效收口**：全部 `host.*` 经 `HostOp::from_wire` 穷尽分发；`VIBEVALLEY_NO_ANIMATION=1` 强制静默动效；DevTools 仅 `VIBEVALLEY_DEBUG=1` 启用。
- **VDP 调试门**：默认关闭；传入 `VIBEVALLEY_DEBUG_PORT` 启动回环 WS/HTTP 门并写 `0600` 权限 `debug.json` 随机令牌强校验。

### 桥

页面经 `host.post("action", ...)` 发 `call`/`watch`/`subscribe`，Rust `HostChannel` 按 `reply:<id>`、`frame:slice:<kind>`（6 路切片，ACK 修订号）、`frame:live` 与 `sub:<id>` 回推；`Outbox` 按 topic 去重相邻一致帧。

### 移动端与远程访问

Mac 在 `/settings/remote` 开关远程门并生成一次性配对码（默认 LAN 直连，检测 Tailscale 可一键切跨网）；`apps/mobile` 经 `@vibevalley/protocol/remote`（纯 Web Fetch + Zod + `Last-Event-ID` 续读）接入，宽屏 `>= 600` 自动切双栏。

## 怎么走

1. **启动**：`main.rs` 建 `Shell` 并盖 `OpeningView` → 后台读 `state.db` 与设置、起服务端 → 就绪让开；构建时 `apps/mac/build.rs` 调 `nsh` 打出双包并嵌入原生 `VvI18n`。
2. **打包与更新**：`scripts/release/package.ts` 按通道隔离包名打出 `.app`/DMG/ZIP 与 `release.json`；纯 Rust `apps/mac/src/platform/update` 走 HTTP `Range` 续传、SHA-512 + Developer ID 验签后经 `swap.sh` 原子替换并保留回退旧包。

## 为什么这样

- **进程内服务端 + 桥**：省去额外进程与网络序列化；HTTP 门只留给 CLI 与 `/mcp`。
- **TSX 工作台 + Rust 像素引擎**：表单列表用 TSX 降 UI 成本，实时像素农场与开场画留纯 Rust `v-pixel`。
- **纯 Rust 更新替代 Sparkle**：避免 ObjC FFI 与多通道割裂。
- **锚定 `Overlay` + 层栈**：解决 GPUI 根视图捕获不到浮层外点击的问题。

## 还没做的

- 真实音频验收与 Developer ID 公证发布：`#54`；移动端真机签名与后台提醒：`#60`。
- DevTools V2：`#57`；看板拖拽显式状态机：`#56`；桌面轻应用 Stage 3。

## 怎么验证

- `just check --only rust`、`just check --only mac`、`just check --only mobile`、`just vdp all --ui-only`（见 [应用验收](.agents/skills/vv-acceptance/references/app.md)）。
