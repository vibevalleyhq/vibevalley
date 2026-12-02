# 客户端

主客户端是原生 macOS 应用 `apps/mac`（`vibevalley-mac`）：GPUI 窗口内置服务端；工作台用 `nsh` 运行 TSX（`apps/mac/ui`），3D Papertrails 纸雕农场与开场由 Rust `wgpu` 渲染（`apps/mac/src/diorama`）。页面只读服务端推送的 6 路域切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`），经进程内桥发命令。独立原生移动端 `apps/mobile`（`nsh/mobile`，iOS 优先、Android 就绪）经 `@vibevalley/protocol/remote` 连接 Mac 受认证远程门。不维护浏览器版或 Electron 壳。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 窗口外壳：项目栏、侧栏（文件/Git）、分栏与标签、终端、文件/diff/Markdown 预览、命令面板、主题与字号 | 核心状态与切片投影（[核心状态](docs/subsystems/core.md)） |
| 进程内起服务端、开回环 HTTP 门、写 `server.json`、挂 `HostDebugBridge` | 服务端内部组装（[地基](docs/subsystems/foundation.md)） |
| 页面与服务端桥：调用、切片推送、事件、订阅与强类型 `Host*` 帧/`HostAction`/`HostOp` | 协议契约（[地基](docs/subsystems/foundation.md#契约规则和数据库)） |
| 工作台路由、外框、乐观意图、本地偏好、浅深主题与 `VIBEVALLEY_DEBUG=1` DevTools | 页面清单与令牌（[桌面架构](docs/design/06-desktop-architecture-and-topology.md)、[设计系统](docs/design/README.md)） |
| 宿主能力（`host.*`）：通知、主题、语言、打开文件/网址、终端、音频 | 3D 纸雕场景（[农场的皮](docs/subsystems/farm.md)）、命令行（[开发](docs/development.md#只用命令行派一个活)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `apps/mac/src/main.rs`、`shell/` | 启动窗口与 `tracing_subscriber`；`Shell` 拆 9 文件、收敛为 `WorkspaceProjects`/`HostChrome`/`NativeOverlays`；按 `SidebarTopics` 推侧栏帧并合并去重文件/Git 刷新；右侧 `inspector` 惰性挂载并在收起 3 分钟后回收（`InspectorRetention`），`palette` 关闭即释放 QuickJS VM；承载快捷键、`host_bridge.rs` 与 DevTools |
| `apps/mac/src/hosted/` | 托管视图：一视图一 nsh 引擎，按 `is_workbench_view` 分载 `App.tsx`（`ui/build`）与 `ShellApp.tsx`（`ui/build-shell`）；`BridgeHub`（并发上限 16）、`Outbox`（同 topic 相邻帧去重）、强类型 `Host*` 帧、`ShellDebugHandle`；`LateServer`/`FailedServer` 承接启动过渡与失败；`connection.rs`/`remote.rs` 支持本地合体与远程控制面切换 |
| `apps/mac/src/{host,audio,command_line,tray,island}.rs`、`audio.m` | 原生系统能力、AVFoundation 音频/PCM 队列、CLI 软链、菜单栏摘要与灵动岛进程 |
| `apps/mac/src/{terminal,viewer,diff,markdown_pane}.rs`、`crates/` | 终端（合并 `TermEvent::Dirty`）、文件/diff、纯 GPUI `MarkdownView`（`native_markdown_root`，零 QuickJS VM，热重载）；桌面独占 crate：`diorama`、`terminal`、`workspace`（布局与 `state.db`） |
| `crates/rich/` | 原生富内容组件：`VvMarkdown`、`VvIcon`（97 枚 reicons，无锁 `OnceLock`）、`VvI18n`（接管 `@vibevalley/i18n`）、`VvCodeBlock`/`VvDiagram`/`VvCanvas`/`VvChart`（`run_offloaded` 离线程 + `LruCache`）、`VvGenUi`、`VvWhiteboard`（Loro 在场）、`VvPinyin` |
| `apps/mac/src/{theme,theme_tokens}.rs`、`debug/`、`applet/`、`apps/shim/` | 主题与 `Settings.motion`；VDP 回环调试门与 35 项 `VdpCommand` 执行器（[vdp.rs](crates/protocol/src/vdp.rs)）；本地轻应用 `AppletHost` + Swift Shim（`apps/shim/`） |
| `apps/mac/ui/{App,ShellApp}.tsx`、`{app,features,design,infra,workspace,farm}/` | 双入口 TSX 包（均调 `installNativeI18n()`）；6 顶级目录；[RemoteAccessPage.tsx](apps/mac/ui/features/setting/RemoteAccessPage.tsx) 管远程访问与控制面切换；令牌由 [tokens.ts](scripts/gen/tokens.ts) 从 [tokens.json](design/tokens.json) 生成 |
| `apps/mobile/`、`apps/island/`、`crates/server/src/gateway/bridge/` | 原生移动端（4 标签、折叠屏自适应、97 枚 reicons `<Canvas>` 回退）；Swift 灵动岛（[apps/island/README.md](apps/island/README.md)）；桥的 Rust 侧 `Hub` 与 `FakeServer` |

## 模型和不变量

### 进程、内置服务端与远程控制面

- **连接模式切换（[connection.rs](apps/mac/src/hosted/connection.rs)）**：从 `$VIBEVALLEY_HOME/desktop-connection.json`（`0o600`，令牌用 `Secret` 脱敏）解析，`VIBEVALLEY_CONTROL_PLANE_{URL,TOKEN,LABEL}` 优先覆盖。
  - **`Mode::Embedded`（默认）**：后台线程起 `vibevalley_server::start`，家目录按通道解析（`~/.vibevalley{,-beta,-alpha,-dev}`，见[设置](docs/subsystems/setting.md#发布通道默认端口与数据目录)），工作根默认 `~/vibevalley-dev`。就绪前由 `LateServer` 异步透传，失败回落 `FailedServer`（返回 `BizCode::ServiceUnavailable`）；退出经 `cx.background_executor()` 异步关机。另开回环 HTTP 门（`release 8787`/`beta 8788`/`alpha 8789`/`dev 8790`，未指定 `VIBEVALLEY_PORT` 且冲突时回落 `127.0.0.1:0`），写 `server.json` 供 CLI 与 `/mcp` 使用。
  - **`Mode::Remote`**：不启本地服务端，挂 [remote.rs](apps/mac/src/hosted/remote.rs) 的 `RemoteServer`（Bearer + `X-VibeValley-Client: remote`，SSE 断线续读）；远端响应、切片帧与事件在 `RemoteServer` 经 `vibevalley_protocol::relay` 强类型解码，异常值绝不入页面。
- **控制面设置**：[hosted/mod.rs](apps/mac/src/hosted/mod.rs) 拦截 `host.connection{State,Save,Reset}`，即使远端不可达也可在 `/settings/remote` 修改或切回本地。
- **外壳独立库**：外壳项目、布局与设置按通道存于 `~/Library/Application Support/VibeValley{,-beta,-alpha,-dev}/state.db`（`VIBEVALLEY_STORE` 覆盖），nsh 存储位于同目录 `nsh/`。

### 工单子任务、终端与工作区对话

- **子任务与核对**：工单详情与会话轨迹读服务端 `SubagentProgress`（[SubagentProgress.tsx](apps/mac/ui/features/session/SubagentProgress.tsx)），日志保留最近 240 步；工作目录核对提示在新轮开始时收起；从看板/列表打开工单按 `Esc` 回原卡片。
- **工单终端**：右击仓库岛开仓库目录，右击地块或工单详情开 worktree 并以工单号命名标签；复用仍在目标目录（或子目录）的原 shell；新建/分屏继承 PTY 前台目录；重启恢复标签、目录与历史输出。终端内运行编码 agent 时，`AgentTurnTracker` 忽略 300 ms 回显，在响铃、3 s 静默或退出时发 `TerminalEvent::AgentTurnFinished`，后台发系统通知（[分栏与通知](apps/mac/src/shell/panes/mod.rs)）。
- **工作区直连对话（`PaneKind::Chat`）**：与 `Terminal`/`File`/`Diff` 同级存入 `Layout` JSON（[layout.rs](apps/mac/crates/workspace/src/layout.rs)），重启按需恢复 `session_id`。`ChatPane` 经 `session.watch`（断线 1 s 起翻倍至 15 s 重连）呈现流式 Markdown、思考块、工具卡、永不自动批准的 `interaction_*` 确认卡、`PlanCard`、压缩标记、花费与图片粘贴；输入 `/` 弹 `SlashMenu`；触发 Swarm 时顶栏显 `Swarm · N/M` 与 [SwarmPanel.tsx](apps/mac/ui/workspace/SwarmPanel.tsx)；点击工具卡在相邻分栏打开文件或 diff。标题同步真实运行时标题；侧栏悬停显 `⋯` 菜单。
- **统一 `44px` 顶栏与原生拖拽**：全工作台与工作区顶栏对齐 `h-11`（`44px`）；`main.rs` 启用 `app_owns_titlebar_drag: true` 支持原生拖拽与双击放大；全局运行态入口收于左栏底部 `rail-runs-status`。工单页 `?` 开 [ShortcutSheet.tsx](apps/mac/ui/design/ShortcutSheet.tsx)，`S` 切状态，命令面板优先列最近打开与当前页上下文动作。冷加载统一 150 ms 防闪烁骨架（[Skeleton.tsx](apps/mac/ui/design/Skeleton.tsx)）。

### 桥

页面经 `host.post("action", …)` 发动作，Rust 经 `HostChannel` 回事件（`crates/server/src/gateway/bridge/mod.rs`）：

| 页面（`apps/mac/ui/infra/bridge.ts`） | 动作 | 回来的事件 |
|---|---|---|
| `call(op, payload)` | `call` | `reply:<id>`，`{ bizCode, message, data?, error? }`（不抛异常） |
| `slice(kind, listener)` | `watch`（`slice:<kind>`）/`unwatch` | `frame:slice:<kind>`，6 路切片，按 `applied` 确认修订号 |
| `frame("live")` / `onLive` | `watch` | `frame:live`，`LiveEvent` |
| `subscribe(name, payload, on, ended)` | `subscribe`/`unsubscribe` | `sub:<id>` |
| `api.host.<op>` / `frame(name)` | `call` / `watch` | `Shell::host_call` 答，类型由 `HOST_ENDPOINTS`/`HostFrameTypes`/`HostEventTypes` 定 |

- 桌面宿主 `apps/mac/src/` 不导入 `vibevalley_server::<domain>::*`（`just audit-boundaries` 拦截）；页面只经生成的 `api.<模块>.<操作>` 与 `trusted(link)` 调接口，测试用 `SliceBundle` 替身。
- 一级导航固定 6 项（频道 `/chat`、工单 `/issues`、项目 `/repos`、笔记 `/library`、队友 `/agents`、设置 `/settings`），设置收拢 5 栏（通用/模型/语音/连接/关于）。`/library` 与 `/notes/*` 共用 `ContentShell`、`PageTree`、`TemplateModal`（66 套双语模板）与 `HistoryPanel`。

### 页面状态与数据流

- **三层边界与单向依赖**：跨视图领域投影由 `vibevalley-core` 随切片下发；单窗口多步瞬态走纯 TS 判别联合 FSM（[closeFlow.ts](apps/mac/ui/features/issue/model/closeFlow.ts)、[draftSubmit.ts](apps/mac/ui/features/issue/model/draftSubmit.ts)、[libraryView.ts](apps/mac/ui/features/media/libraryView.ts)）；目录单向依赖 `infra → design → features → {app, farm, workspace}`（`vibevalley/ui-layer-boundaries` 拦截）。
- **细粒度切片与乐观意图**：`infra/frame.ts` 为 6 路切片建独立信号，按 id 列表用 `<Each>`；状态中间层在 `state/`（`defineAtom`/`defineStored`/`defineIntent`）；乐观意图带 `requestKey`/`sendKey`，待 `slice.seq >= reply.seq` 结算；错误统一为结构化 `UiFault`；一次性读走 `infra/query.ts`；草稿 250 ms 防抖并经合并队列串行落盘。
- **单一可关闭层栈**：弹层、菜单、行内编辑、选区与侧边面板登记至 [layerStack.ts](apps/mac/ui/design/layerStack.ts)，仅栈顶收外部按下与 `Esc`（一次关一层）；[Layer.tsx](apps/mac/ui/design/Layer.tsx) 用锚定 `<Overlay onPressOutside onCancel>` + 透明遮罩吞按下；禁止直接用 `nsh/base` 弹层或在 `onBlur` 提交/关闭（`oxlint` 拦截）；层栈以 `layer-stack` 暴露给 VDP。

### 宿主

- **封闭 `HostOp`**：页面查 `currentHost()` 能力；全部 `host.*` 经 `HostOp::from_wire` 一次解码后穷尽分发（[host.rs](crates/protocol/src/contract/host.rs)）。
- **DevTools 门禁**：仅 `VIBEVALLEY_DEBUG=1` 启用 5 信号悬浮胶囊、`⇧⌥D` 浮层与独立拆窗（`HostedView("devtools")`），关闭态零开销。
- **动效收口**：`Settings.motion`（`off/on/system`）同步至全部视图；`VIBEVALLEY_NO_ANIMATION=1` 强制 `off`（不改落盘设置），跳过开场并暂停光标与农场泵；TSX 动效全走 [motion.ts](apps/mac/ui/design/motion.ts)，`ui-tokens.ts` 拦裸过渡。
- **CLI、音频、附件与字体**：CLI 仅管理 `~/.local/bin/vibevalley` 自有软链；AVFoundation 与 PCM（16-bit LE，8–192 kHz，最多 5 s 队列）按序执行；本地合体模式经 `attachment.importPath` 零 Base64 直写 CAS（远程回落 `attachment.create`）；启动早期注册内存域 `AppleFontSmoothing = 0` 防笔画膨胀；`/farm` 发 `openFarm` 交外壳 `DioramaView`。

### 移动端与远程访问

- **Mac 设置（`/settings/remote`）与双接入**：调用 `remote.{status,enable,disable,pair.create,device.revoke}`，展示二维码与 6 位配对码。默认局域网直连（[lan.rs](crates/server/src/gateway/remote/lan.rs) UDP 探测 LAN IPv4，零依赖）；检测到 Tailscale 在线时可一键重绑切至跨网地址（见[受控远程访问](docs/subsystems/core.md#受控远程访问)）。
- **独立移动壳 `apps/mobile/`**：接入原生 `TabBar`/`Haptics`/`Storage`/`UrlScheme`（`vibevalley://pair`）与 Android `BackHandler`；按 `DUAL_PANE_MIN_WIDTH = 600` 在 `compact`（单栏 + 底栏）与 `dual_pane`（`72px` 左栏 + `<SplitPane>`，适配折叠屏/iPhone Duo）间切换（[layout.ts](apps/mobile/src/design/layout.ts)）。
- **纯 Fetch 传输与共享资产**：[transport.ts](packages/protocol/src/remote/transport.ts) 仅用 Web Fetch + Zod 实现 `HttpRemoteTransport` 与 `Last-Event-ID` 续读，遇 `401`/`403` 立即停连；97 枚 reicons 经 `iconPaths.gen.ts` + `<Canvas>` 回退绘制，令牌与 Mac 同源生成。

## 怎么走

1. **打开**：`main.rs` 建 `Shell` 并盖 `OpeningView`（`VIBEVALLEY_NO_OPENING=1` 或 `motion=off` 跳过），后台读项目、设置并起服务端 → 就绪约 0.9 s 后让开，失败停在错误页。
2. **构建 TSX 双包**：`apps/mac/build.rs` 调 `nsh` 分别打包 `App.tsx`（`ui/build`）与 `ShellApp.tsx`（`ui/build-shell`），均接 `installNativeI18n()` 不打入 JS 词典。调试从磁盘读；发布开 `nsh build --release` 单份嵌入 `bundle.nshc`（`bundle.js` 置 0 字节）。引擎开时读包、执行后即释放；侧栏首次显示才启动（#238）。

### 打包和更新

- **打包**：`scripts/release/package.ts` 将 `vibevalley-mac`、`vibevalley`、灵动岛、过滤 `assets/site/` 后的素材与 `xcrun actool` 编译的 `Assets.car` 打入 `.app`/DMG/ZIP，按通道隔离包标识（`dev.vibevalley.app{,.alpha,.beta,.dev}`）并写 `release.json`（含 SHA-512）。
- **纯 Rust 更新（`apps/mac/src/update`）**：打包版启动与每 30 分钟按通道检查（`Feed::Off` 为 `disabled`）。`UpdateOp::Check` 异步触发，`tokio::sync::watch` 推 9 态 `UpdateState` 与 7 类 `UpdateFailureKind`；支持 HTTP `Range` 续传、`backon` 重试与 `EtagCache`（`304` 复用）；校验大小、SHA-512、包名与同团队 Developer ID 签名后进 `ready`；替换经 `swap.sh` 执行，失败写 `swap-failed.txt` 下次启动上报，旧包留存 `.VibeValley-previous-<pid>.app`。

### 本地轻应用与 VDP 远程调试

- **本地轻应用**：[installer.rs](apps/mac/src/applet/installer.rs) 安装作品至 `~/Applications/VibeValley Apps/<作品名>.app`（ad-hoc 签名）；Swift Shim（`apps/shim/`）经 `applet.sock` NDJSON 连宿主，11 类原生作品走 Plan B2 `CAContext`/`CALayerHost` 跨进程 GPU 合成，`prototype` 走沙箱 `WKWebView`。
- **VDP 调试（`apps/mac/src/debug/`）**：默认关闭；传入 `--remote-debugging-port` 或 `VIBEVALLEY_DEBUG_PORT` 启动回环 HTTP/WS 门，写 `0600` 权限 `debug.json` 与 32 字节随机令牌（请求强校验，`401` 拒绝）。[vdp.rs](crates/protocol/src/vdp.rs) 定义 35 项 `VdpCommand` 与 6 项 `VdpNotification`，交 [executor/mod.rs](apps/mac/src/debug/executor/mod.rs) 执行，配合 [vdpProbe.ts](apps/mac/ui/infra/vdpProbe.ts) 服务 DevTools、`vibevalley debug` 与验收脚本。

## 和谁打交道

- **服务端与运行时**：进程内经 `Server` 调接口与订阅；工作区 `reqwest` 复用系统根证书；异步流共用 `vibevalley_kit::rt`。
- **命令行（`crates/cli`）**：经 `server.json` 连内置服务端；关闭 `collab` 特性脱钩 Loro。

## 为什么这样

- **进程内服务端 + 桥**：省去额外进程与网络序列化；HTTP 门仅留给 CLI 与 `/mcp`。
- **TSX 工作台 + Rust 3D 纸雕**：表单列表用 TSX 省开发成本，离屏 `wgpu` 与射线拾取留 Rust。
- **状态收口 `state/` + 按 `seq` 结算**：消除乐观更新回弹闪烁。
- **Mac 单宿主 + 受控远程门**：无公网中继与 WebView 壳，主回环零认证极简，远程按需开放。
- **纯 Rust 更新替代 Sparkle**：避免 ObjC FFI 与 Appcast 割裂通道，推送替代高频轮询。
- **AppKit Shim + Plan B2**：兼顾独立 Dock 身份与单份原生渲染/Loro 协同，免多进程内存叠加。
- **锚定 `Overlay` + 层栈**：GPUI 根视图捕获不到 `Overlay` 内点击，锚定浮层加透明遮罩实现一次关一层且吞点击。
- **VDP 仅复用传输协议**：非 Chromium 宿主张口即用 `/json/*` 与 WS JSON-RPC 2.0，不强套浏览器 CDP 域。

## 还没做的

- 真实音频验收、Developer ID 公证与签名发布主线：`#54`。
- 移动端真机分发签名与后台提醒：`#60`。
- DevTools V2 画布 `Inspector` 与 Loro 前沿视图：`#57`。
- 看板覆层/拖拽显式状态机：`#56`。
- 桌面轻应用 Stage 3（菜单栏常驻、作品 KV、全局快捷键、便携导出）。

## 怎么验证

- `just check --only rust` / `just check --only mac` / `just check --only mobile` / `just gen-icons-check`。
- `just vdp dismiss-layers --ui-only`（[dismiss-layers.ts](scripts/vdp/scenarios/dismiss-layers.ts)）。
- `vp run ui:gallery`（[ui-gallery.ts](scripts/audit/ui-gallery.ts)）或按 [应用验收](.agents/skills/vv-acceptance/references/app.md) 走 VDP 截图。
