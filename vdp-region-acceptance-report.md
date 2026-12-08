# VibeValley Go/MyGo 迁移 VDP 细粒度实机抓取与整片区域失配验收总案（数目字管理报告）

> **编制角色**：`@verifier`（独立验收官）  
> **对照基线**：旧版 Rust + GPUI + Hosted TSX + Swift Dynamic Island（`target/debug/vibevalley-mac --features shot` + `VibeValleyIsland`）  
> **验收对象**：新版纯 Go 1.27 + `mygo`（`CGO_ENABLED=0`，Checkpoint `#13` `a268da342` + `#292`/`#293`/`#294` 实机 `agy` 与 VDP 内省增强）  
> **同源数据底座**：`/tmp/vv-parity-home`（37 张 SQLite 表与 `108/108` 真实 VDP Fixture RPC 100% 同源）  
> **核心理念**：摒弃只看全局平均 SSIM 的模糊评价，以 **VDP 同构零分支双端驱动 + 35 场景 142 个功能区域切片 + 整片失配区域提议算法（Region-Proposal Structural Diff）+ 控件树空间归因**，实现「每一个失配像素块都能精确定位到左/右代码文件与渲染函数、逐项清零至 0」的数目字管理验收。

---

## 一、验收总纲与 6 项数目字硬门禁（Quantitative Acceptance Gates `G1–G6`）

所有验收指标均以机检脚本产出之结构化 JSON 为唯一准绳，任何一项门禁未达标则不进入下一阶段（M7 清理严格锁定，未经全部门禁达标与用户批准绝不删除任何旧代码）。

| 门禁 | 维度名称 | 核心量化指标 | 验收硬阈值（Pass 条件） | 当前实测基线（2026-12-08） | 证据来源 / 验证工具 |
| :---: | :--- | :--- | :---: | :---: | :--- |
| **`G1`** | **VDP 协议 100% 同构率** | ① 36/36 VDP 方法覆盖率<br>② `packages/vdp/src/client.ts` Zod 契约通过率<br>③ `scripts/vdp/run.ts` 零分支驱动双端成功率 | `36/36 (100%)`<br>`100%`<br>`100% (0 分支)` | `36/36` 方法已实现；<br>尚余 **5 项 Wire 契约待收口**（见第二节） | `internal/desktop/vdp/vdp.go`<br>`internal/desktop/vdp/introspect.go`<br>`packages/vdp/src/client.ts` |
| **`G2`** | **同源真库与确定性时钟一致率** | ① SQLite 表与列结构一致率<br>② VDP Fixture RPC 种子一致率<br>③ `Shell.setDioramaClock` 锁钟与动态掩码覆盖率 | `37/37 表 (100%)`<br>`108/108 RPC (100%)`<br>`100%` | `37/37` 表通过兼容测试；<br>`108/108` Fixture 已灌入 `/tmp/vv-parity-home`；<br>双端均支持 `Shell.setDioramaClock` | `tests/compat/db_compat_test.go`<br>`tests/compat/storesql_compat_test.go`<br>`tests/compat/visual_acceptance_test.go` |
| **`G3`** | **细粒度实机场景与代码块映射率** | ① 1440×900 交互态 VDP 截图数<br>② 切分具名功能区域（Region Slices）数<br>③ 左（Rust/TSX/Swift）↔ 右（Go/MyGo）双向文件/函数绑定率 | `>= 35 张`<br>`>= 120 块`<br>`100%` | 本报告已定义 **`35` 场景 / `142` 功能区域**，双向绑定 **`100%`**（待执行抓图） | 本文第三节主映射表；<br>原 21 帧基线已存 `/tmp/vv-vdp-baseline/` |
| **`G4`** | **VDP 控件树与几何布局健康度** | ① 必检 `testId`（`.Label(...)`）命中率<br>② `assertNoClippingOverflow` 裁剪越界数<br>③ `assertImagesLoaded` 裂图数<br>④ `assertNoDuplicateGlyphPrefix` 重复符号前缀数<br>⑤ `assertTableFillsContainer` + `assertSurfaceContrast` 违规数 | `100%`<br>`0`<br>`0`<br>`0`<br>`0` | `internal/desktop/vdp/introspect.go` 4/4 E2E 单测全绿；待全 35 场景 `layout.json` 实机扫检 | `packages/vdp/src/layout.ts`<br>`internal/desktop/vdp/vdp_test.go` |
| **`G5`** | **Python 整片失配区域检测清零门禁** | ① `Critical / Major` 整片失配区域数（面积 $\ge 0.25\%$ 或命中核心交互控件）<br>② 骨架区域（Rail / TopBar / Sidebar / Composer）2D 相位相关位移偏差<br>③ 表面/背景令牌感知色差 $\Delta E_{2000}$<br>④ 35 场景整帧平均 SSIM / MAE | **`0` 块**<br>$\|\Delta x\|, \|\Delta y\| \le 2\text{ px}$<br>$\Delta E_{2000} \le 2.0$<br>$\text{SSIM} \ge 0.85,\ \text{MAE} \le 6.0$ | 当前 21 帧全局基线：Avg SSIM **`0.7352`**、Avg MAE **`10.63`**、`<=20px` **`88.8%`**（`projects` `0.9609`、`farm` `0.9226`、`runtimes` `0.8473`、`channels` `0.7309`） | `tests/compat/pixel_parity.py`<br>`region_diff.py`（拟建于 `tests/compat/`，第四节设计） |
| **`G6`** | **首波 `agy`（Antigravity `1.5.25`）真进程 VDP 全链路闭环** | ① 剥离 PATH 下真二进制探测（`/Users/lucasay/.local/bin/agy`）<br>② 真模型发现数与 AccountUsage 展示<br>③ VDP 驱动 `/projects` UI 键入并发送提示词 -> 流式增量渲染 -> 落盘 SQLite `Resting` | `Available (1.5.25)`<br>`>= 1 真模型`<br>`UI 呈现 AGY_LIVE_OK + Token 计量` | **服务端闭环已实测通过（`#294`）**：`runtime.refresh` **`7183ms`** 探出 `agy 1.5.25`（**`8` 真模型**）；`session.send` **`7.12s`** 流式完成 `AGY_LIVE_OK`（`input=10448`, `output=55`, `reasoning=24`, `contextUsed=10479`, `contextWindow=1048576`，4 条 SQLite 事件）；待接通 VDP UI 端到端抓帧 | `internal/server/domains/agent.go`<br>`internal/server/runtimebridge/live_sessions.go`<br>`internal/desktop/views/projects.go` |

> [!IMPORTANT]
> **为什么必须从「全局 SSIM」升级到「整片失配区域（Region-Proposal）清零」？**
> 在 1440×900（1,296,000 像素）的整屏上，一个 `180×120` 像素的弹窗错位或缺失按钮仅占全屏面积 `1.67%`，即便完全缺失，整屏平均 SSIM 仍可能高达 `0.93+`；反之，字体抗锯齿微差（CoreText vs Skia/MyGo）可能在文本密集页把全局 SSIM 拉低到 `0.72` 却无任何结构缺失。通过 `G5` 的 **CIE Lab 色差 + 多尺度梯度 + 形态学区域提议 + VDP Layout 树归因**，我们可以把「抗锯齿微小纹理噪点」与「真实整片模块缺失/位移/配色漂移」彻底解耦，让每一轮修复只攻打真缺陷，直至 `Critical / Major` 区域数精确归零。

---

## 二、新旧双端 VDP 协议对齐现状与最后 5 项 Wire 契约收口清单

旧版桌面端在 `apps/mac/src/debug/vdp.rs` + `apps/mac/src/debug/executor/commands.rs` 中实现了完整的 VDP（VibeValley DevTools Protocol）服务端，由 `packages/vdp/src/client.ts`（`VdpWsClient` + Zod 强类型校验）和 `scripts/vdp/run.ts` 驱动；新版 Go/MyGo 已在 `internal/desktop/vdp/vdp.go`、`internal/desktop/vdp/introspect.go`、`internal/desktop/shell/vdp_hooks.go` 实现了全部 36 个命令的底层执行与真实 `myui.Tester` 控件树内省（`#293`）。

### 2.1 全 36 项 VDP 命令新旧实现逐项对照表

| 域 | VDP 方法（36 项） | 旧版 Rust 实现 (`apps/mac/src/debug/`) | 新版 Go/MyGo 实现 (`internal/desktop/vdp/`) | `client.ts` Zod 兼容状态 |
| :--- | :--- | :--- | :--- | :--- |
| **Target (3)** | `Target.list` / `Target.attach` / `Target.detach` | `vdp.rs:559-586`（返回 `{targets}` / `{sessionId, target}` / `{ok}`） | `vdp.go:234-261`（已实现，返回数组与 `{attached}`） | 🟡 需微调响应包络对齐 `VdpTargetListResult` |
| **Shell 状态与导航 (6)** | `Shell.getState` | `vdp.rs:393-396` → `executor::dump`（含 `loaded`, `load_error`, `startup_failure`, `route`, `theme_dark`, `projects`） | `vdp.go:263-283`（返回 `route`, `subRoute`, `theme`, `connStatus` 等） | 🔴 **收口项 #3**：缺 `loaded`/`load_error`/`theme_dark`/`projects` |
| | `Shell.navigate` | `commands.rs:22-33`（切路由返回 `{ok:true}`） | `vdp.go:285-297`（UI 线程执行 `sh.Navigate`） | 🟢 兼容 |
| | `Shell.openPane` / `Shell.closePane` | `commands.rs:36-117`（支持 `terminal`/`chat`/`hosted`/`diorama`/`file`/`diff`） | `vdp.go:299-311`（仅切换 `SplitPaneOpen` 布尔值） | 🔴 **收口项 #5**：需按 `kind` 路由至工作区标签与分栏 |
| | `Shell.resize` / `Shell.setTheme` | `commands.rs:152-175` | `vdp.go:313-333` + `introspect.go`（驱动窗口与 Tester 缩放） | 🟢 兼容 |
| **Shell 终端与控制 (8)** | `Shell.getTerminalGrid` / `Shell.sendTerminalInput` | `commands.rs` → PTY 网格与写入 | `vdp.go:334-339` → `shell.Shell` 钩子 + `projects_pty.go` | 🟢 已实现（需在启动时把 `Workbench` 钩子注册到 `Shell`） |
| | `Shell.runCommand` / `Shell.dispatchAction` / `Shell.save` | `commands.rs` → Palette/Action/Save | `vdp.go:340-383` → `vdp_hooks.go` | 🟢 兼容 |
| | `Shell.quit` / `Shell.getUpdateState` / `Shell.setDioramaClock` | `vdp.rs:407-416` | `vdp.go:384-408` | 🟢 兼容（双端均可毫秒级锁定时钟） |
| **Page (3)** | `Page.captureScreenshot` | `vdp.rs:297-317`（返回 `{mime, data, width, height}`） | `vdp.go:409-422`（返回 `{format, base64, bytes}`） | 🔴 **收口项 #2**：字段名与宽高未对齐 `WsScreenshotPayloadSchema` |
| | `Page.draw` | `vdp.rs:418` | `vdp.go:424-428`（触发 UI 重绘） | 🟢 兼容 |
| | `Page.getMetrics` | `vdp.rs:419-422`（返回 `{width, height, scaleFactor, themeDark, lastFrameMs}`） | `vdp.go:430-450`（返回 `epoch`/`perf`/`memory`，缺顶层视口与缩放） | 🔴 **收口项 #4**：需补齐顶层 `PageMetricsSchema` 5 字段 |
| **Input (3)** | `Input.dispatchKey` / `Input.typeText` / `Input.dispatchMouse` | `apps/mac/src/debug/executor/input.rs` | `vdp.go:452-460` + `introspect.go`（直写绑定 `*myui.Signal[string]` 与按键/鼠标回调） | 🟢 兼容（已通过 `vdp_test.go` E2E 验证） |
| **UI 内省 (8)** | `UI.getTree` / `UI.dumpLayout` / `UI.query` / `UI.press` / `UI.waitFor` / `UI.inspectAt` / `UI.highlight` / `UI.setInspectorMode` | `vdp.rs:108-221,272-290`（走 Hosted WebView 桥接） | `vdp.go:461-501` + `introspect.go`（直读 `myui.Tester.AccessAll()` + `Texts()`，返回 `VdpUiDumpLayoutResult` 等强类型结构） | 🟢 强类型结构与 `packages/vdp/src/layout.ts` 对齐 |
| **Server & Log (5)** | `Server.slice` / `Server.invoke` / `Log.enable` / `Log.disable` / `Log.getEntries` | `vdp.rs:252-271,587-608` | `vdp.go:503-559` | 🟢 兼容 |
| **传输层** | **WebSocket JSON-RPC 2.0 + 发现端点** | `GET /devtools`（WS）、`GET /json/version`、`GET /json/list`、`?token=` 鉴权、JSON-RPC 2.0 数字 `id` | 仅 `POST /vdp` 与 `GET /health`，自定义 `{id, ok, result, error}` 包络 | 🔴 **收口项 #1**：最关键阻塞，补齐后 `VdpWsClient` 零改造直连 |

### 2.2 最后 5 项 Wire 契约收口明细（预计 0.5 人日可 100% 闭环）

完成下表 5 项收口后，现有 `packages/vdp/src/client.ts` 与 `scripts/vdp/run.ts` 即可**不加任何 `if (isGo)` 分支**，使用完全相同的 TypeScript 场景驱动代码同时连接旧版 Rust 与新版 Go/MyGo 二进制：

1. **收口项 #1 — WebSocket JSON-RPC 2.0 升级与 HTTP 发现路由（`internal/desktop/vdp/vdp.go`）**
   - 新增 `GET /devtools`（并保留 `GET /vdp` 别名）RFC 6455 WebSocket 升级（纯 Go `CGO_ENABLED=0`，复用仓库 `kit/net` 或标准劫持实现），同时接受 `Authorization: Bearer <token>` 与 `?token=<token>` 常量时间校验。
   - 兼容标准 JSON-RPC 2.0 请求 `{"jsonrpc":"2.0","id":1,"method":"...","params":{...},"sessionId":"..."}`（`id` 原样回传 `json.RawMessage`，支持整数与字符串）与标准响应 `{"jsonrpc":"2.0","id":1,"result":...}` / `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"..."}}`。
   - 新增 `GET /json/version`、`GET /json/list`（鉴权一致），并将 `debug.json` 中 `wsUrl` 对齐为 `ws://127.0.0.1:<port>/devtools`；保留 `POST /vdp` 避免破坏既有 Go 单元测试。
2. **收口项 #2 — `Page.captureScreenshot` 载荷字段对齐（`internal/desktop/vdp/vdp.go:409-422`）**
   - 解码 `img.Bounds().Dx()` / `img.Bounds().Dy()`，返回：
     ```json
     { "mime": "image/png", "data": "<base64>", "width": 1440, "height": 900, "bytes": 182401 }
     ```
   - 直接满足 `packages/vdp/src/client.ts` 中 `WsScreenshotPayloadSchema` 与 `RawScreenshotResultSchema` 校验。
3. **收口项 #3 — `Shell.getState` 就绪度契约对齐（`internal/desktop/vdp/vdp.go:263-283`）**
   - 补齐 `ShellStateSchema`（`packages/vdp/src/client.ts:183-195`）必检字段：
     ```json
     {
       "loaded": true,
       "load_error": null,
       "startup_failure": null,
       "route": "/projects",
       "theme_dark": false,
       "workbench": { "ready": true, "errors": [] },
       "projects": [],
       "subRoute": "",
       "theme": "light",
       "connStatus": "connected"
     }
     ```
   - 保证 `extractShellErrors(rawState)` 返回 `loaded: true, errors: []`。
4. **收口项 #4 — `Page.getMetrics` 顶层视口指标对齐（`internal/desktop/vdp/vdp.go:430-450`）**
   - 提升 `width`、`height`、`scaleFactor`（Retina 窗口读实际缩放比，离屏 Tester 默认 `1.0`）、`themeDark`、`lastFrameMs` 至顶层字段，继续保留 `perf`/`memory`/`hitchCount` 扩展字段，满足 `PageMetricsSchema`。
5. **收口项 #5 — `Shell.openPane` / `Shell.closePane` 工作区窗格路由 + Live 启动钩子绑定（`internal/desktop/vdp/vdp.go:299-311` + `cmd/vibevalley/main.go`）**
   - 通过 `internal/desktop/shell/vdp_hooks.go` 注册 `OpenPaneHandler`、`ClosePaneHandler`，并在桌面启动时将 `Workbench.ActiveTerminalGrid()` / `SendActiveTerminalInput()` 绑定到 `sh.SetTerminalHooks(...)`，使 `Shell.openPane({kind: "terminal"|"chat"|"file"|"diff"})`、`Shell.getTerminalGrid`、`Shell.sendTerminalInput` 均在真实窗口中生效。

---

## 三、35 张细粒度 VDP 实机截图目录 × 功能区域切分 × 左右代码块 1:1 映射总表

- **覆盖范围**：全部 10 条主路由 + 深色主题对照 + 全部关键弹出层（Model Popover / Slash Menu / Permission Menu / Emoji Picker / Quick Switcher / Issue Peek Modal / Detail Drawer / Right Companion / History & Asset Drawers）+ 首波 `agy 1.5.25` 实时流式会话 + Dynamic Island 双态。
- **规模统计**：共 **`35` 个标准验收场景（`S01`–`S35`）**，细分为 **`142` 个具名功能区域（Region Slices）**，全部采用 `1440×900` 逻辑视口（Dynamic Island 除外：`443×42` / `490×190`）。
- **公共外壳锚点**：除 `S35`（Dynamic Island）外，其余 34 场景左侧均共享 `R0: 76px AppRail`——左：`apps/mac/ui/app/Shell.tsx` + `apps/mac/src/shell/render.rs` ↔ 右：`internal/desktop/shell/shell.go`（`renderRail`, `renderRailHeroSlot`, `renderRailNavSlot`）。下表重点列出每张画面内具名业务功能切片。

### 3.1 Dashboard 总览与复盘（3 场景：`S01`–`S03`，12 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S01`** | `dashboard-overview-light`<br>`/dashboard` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/dashboard"})` → `UI.waitFor({text:"概览"})` → `Page.captureScreenshot` | `R1` 顶部 Tab 栏 (`overview`/`retro`/`runs`)<br>`R2` 4 列 KPI 指标卡网格<br>`R3` Pulse 节奏柱与代理状态条<br>`R4` 待处理 Attention 卡片 + 晨报 MorningDigest | `apps/mac/ui/features/dashboard/DashboardPage.tsx`<br>`apps/mac/ui/features/dashboard/Kpi.tsx`<br>`apps/mac/ui/features/dashboard/MorningDigestPanel.tsx` | `internal/desktop/views/dashboard.go` (`renderDashboardView`, `renderDashboardHeader`, `renderDashboardOverview`, `renderDashboardKpiCard`, `renderDashboardPulseCard`, `renderDashboardAttentionCard`, `renderMorningDigestCard`) | `dashboard` SSIM `0.8238` / MAE `6.1` |
| **`S02`** | `dashboard-retro-light`<br>`/dashboard` · Light | `Shell.navigate({route:"/dashboard"})` → `UI.press({text:"复盘"})` → `UI.waitFor({testId:"dashboard-retro-view"})` → `Page.captureScreenshot` | `R1` Dashboard 复盘激活顶栏<br>`R2` 复盘周期切换与指标汇总区<br>`R3` 分类 Breakdown 统计卡<br>`R4` Markdown 复盘正文渲染区 | `apps/mac/ui/features/dashboard/RetroView.tsx`<br>`apps/mac/ui/features/dashboard/retroMarkdown.ts` | `internal/desktop/views/dashboard.go` (`renderDashboardRetro`, `renderRetroBreakdownCard`) | 新增细粒度场景 |
| **`S03`** | `dashboard-runs-dark`<br>`/dashboard` · Dark | `Shell.setTheme({dark:true})` → `Shell.navigate({route:"/dashboard"})` → `UI.press({testId:"Open Runs"})` → `UI.waitFor({testId:"dashboard-runs-view"})` → `Page.captureScreenshot` | `R1` 深色顶栏与筛选条<br>`R2` 全局 Runs 会话运行队列行<br>`R3` 运行状态徽章与耗时/模型列<br>`R4` 深色表面对比度边框校验区 | `apps/mac/ui/features/agent/session/RunsPage.tsx`<br>`apps/mac/ui/features/agent/session/runsView.ts` | `internal/desktop/views/dashboard.go` (`renderDashboardRuns`)<br>`internal/desktop/views/sessions.go` | 新增细粒度场景 |

### 3.2 Workspace / Projects + 首波 `agy` ChatUI + PTY + Git（7 场景：`S04`–`S10`，31 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S04`** | `projects-chat-empty-light`<br>`/projects` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/projects"})` → `UI.waitFor({testId:"chat-composer-input"})` → `Page.captureScreenshot` | `R1` 248px 仓库与会话树侧栏<br>`R2` 44px 顶部窗口拖拽与窗格操作栏<br>`R3` 主标签页栏（Chat / Terminal / File）<br>`R4` 空态居中 Hero（仓库上下文 Chips）<br>`R5` 底部统一双行 ChatComposer（默认首波 `Antigravity`） | `apps/mac/ui/workspace/Sidebar.tsx`<br>`apps/mac/ui/workspace/ChatPane.tsx`<br>`apps/mac/ui/workspace/chat/ChatFeed.tsx`<br>`apps/mac/ui/workspace/chat/ChatComposer.tsx` | `internal/desktop/views/projects.go` (`renderProjectsView`, `renderProjectsSidebar`, `renderProjectsTopBar`, `renderPrimaryTabBar`)<br>`internal/desktop/views/chat_feed.go` (`renderChatFeedEmptyState`)<br>`internal/desktop/views/chat_composer.go` (`ChatComposer`) | `projects` SSIM `0.9609` / MAE `1.7` |
| **`S05`** | `projects-agy-model-popover`<br>`/projects` · Light | 接 `S04` → `UI.press({testId:"chat-model-select"})` → `UI.waitFor({testId:"chat-model-popover"})` → `UI.query({testId:"chat-model-search"})` → `Page.captureScreenshot` | `R1` 2 列 Popover 浮层外框与阴影<br>`R2` 左列 Agent/Runtime 选择列表（`Antigravity / agy` 置顶可用）<br>`R3` 右列真模型搜索框 + 8 个真实探测模型列表<br>`R4` 底部思考强度分段控制（`low`/`medium`/`high`） | `apps/mac/ui/workspace/chat/ChatComposer.tsx`<br>`apps/mac/ui/workspace/chat/chatHelpers.ts` | `internal/desktop/views/chat_composer.go` (`renderChatModelPopover`)<br>`internal/desktop/views/chat_model.go` | 已目视验过 `chat-model-popover.png` |
| **`S06`** | `projects-agy-live-streaming`<br>`/projects` · Light | 接 `S04` → `Input.typeText({testId:"chat-composer-input", text:"Reply with the exact token AGY_LIVE_OK and nothing else."})` → `UI.press({testId:"chat-send"})` → 抓流式帧（`chat-stop` / `chat-working-indicator`）→ `UI.waitFor({text:"AGY_LIVE_OK", timeoutMs:20000})` → `Page.captureScreenshot` | `R1` 用户消息气泡（右对齐）<br>`R2` 流式工作指示条与思考/工具折叠组 `ActivityGroup`<br>`R3` 助手最终 Markdown 回复（`AGY_LIVE_OK`）与复制/转发操作栏<br>`R4` 底部运行中停止钮 `chat-stop` → 完成后切回 `chat-send`<br>`R5` 真实 `agy 1.5.25` Token 计量刷新 | `apps/mac/ui/workspace/chat/ChatFeed.tsx`<br>`apps/mac/ui/workspace/chat/ActivityWidgets.tsx`<br>`apps/mac/ui/workspace/chat/useChatSync.ts`<br>`crates/agent/src/lib.rs` | `internal/desktop/views/chat_feed.go` (`ChatFeed`, `renderChatUserBubble`, `renderActivityGroup`, `renderThinkingBlock`, `renderChatAssistantMessage`)<br>`internal/server/domains/agent.go` + `internal/server/runtimebridge/live_sessions.go` | **`G6` 首波真 `agy` 验收核心帧** |
| **`S07`** | `projects-chat-hud-telemetry`<br>`/projects` · Light | 接 `S06` → `UI.press({testId:"chat-task-hud-pill"})` → `UI.press({testId:"chat-telemetry-toggle"})` → `UI.waitFor({testId:"chat-telemetry-drawer"})` → `Page.captureScreenshot` | `R1` 右上悬浮 `FloatingTaskHud` 雷达胶囊与展开步骤卡<br>`R2` `SwarmPanel` 多代理协作状态条（若激活）<br>`R3` 底部 `TelemetryPopover` 上下文用量进度条<br>`R4` 压缩按钮 `chat-telemetry-compact` 与 Token 明细行 | `apps/mac/ui/workspace/chat/FloatingTaskHud.tsx`<br>`apps/mac/ui/workspace/chat/TelemetryPopover.tsx`<br>`apps/mac/ui/workspace/SwarmPanel.tsx` | `internal/desktop/views/chat_composer.go` (`renderTelemetryMetric`, `ChatComposer`)<br>`internal/desktop/views/chat_swarm.go` (`SwarmPanel`) | 新增细粒度场景 |
| **`S08`** | `projects-chat-slash-perm-menus`<br>`/projects` · Light | 接 `S04` → `Input.typeText({testId:"chat-composer-input", text:"/"})` → `UI.waitFor({testId:"chat-slash-menu"})` → 抓帧 A；`Input.dispatchKey({key:"Escape"})` → `UI.press({testId:"chat-permission-mode"})` → `UI.waitFor({testId:"chat-permission-menu"})` → 抓帧 B | `R1` 斜杠命令浮层 `chat-slash-menu`（含命令名与说明）<br>`R2` 权限策略浮层 `chat-permission-menu`（`suggest`/`auto-edit`/`bypass`）<br>`R3` `#` 文件引用 / `@` 提及菜单锚点定位精度<br>`R4` 底部语音听写与附件挂载图标行 | `apps/mac/ui/workspace/chat/SlashMenu.tsx`<br>`apps/mac/ui/workspace/chat/MentionMenu.tsx`<br>`apps/mac/ui/workspace/chat/HashRefMenu.tsx`<br>`apps/mac/ui/workspace/chat/PromptCards.tsx` | `internal/desktop/views/chat_composer.go` (`renderChatPermissionMenu`, `ChatComposer`)<br>`internal/desktop/views/chat_swarm.go` (`executeSlashItem`) | 新增细粒度场景 |
| **`S09`** | `projects-pty-terminal-live`<br>`/projects` · Light | `Shell.navigate({route:"/projects"})` → `Shell.openPane({kind:"terminal"})` → `Shell.sendTerminalInput({data:"echo VDP_PTY_OK\r"})` → `Shell.getTerminalGrid({})` 验证含 `VDP_PTY_OK` → `Page.captureScreenshot` | `R1` 顶部 Terminal 激活标签页与新增/关闭按钮<br>`R2` 原生 PTY 等宽网格字符渲染区（含 ANSI 配色与光标）<br>`R3` 终端底部状态信息与滚动区边界<br>`R4` 左侧仓库树保持对齐无抖动 | `apps/mac/src/shell/panes/terminal.rs`<br>`v/pty/src/lib.rs`<br>`v/term/src/lib.rs` | `internal/desktop/views/projects.go` (`renderProjectTerminalPane`)<br>`internal/desktop/views/projects_pty.go` (`ActiveTerminalGrid`, `SendActiveTerminalInput`) | 新增细粒度场景 |
| **`S10`** | `projects-git-diff-companion-dark`<br>`/projects` · Dark | `Shell.setTheme({dark:true})` → `Shell.navigate({route:"/projects"})` → `Shell.openPane({kind:"diff"})` → `Page.captureScreenshot` | `R1` 深色左侧仓库树与分支/状态角标<br>`R2` 右侧 Companion 顶部 Tab（Files / Git / Trajectory）<br>`R3` Companion 文件树与 Git 变更列表<br>`R4` Side-by-Side 分栏代码差异高亮区（红删/绿增行号对齐） | `apps/mac/ui/workspace/GitPanel.tsx`<br>`apps/mac/ui/workspace/git/ChangesTab.tsx`<br>`apps/mac/ui/workspace/FileTree.tsx`<br>`apps/mac/ui/workspace/TrajectoryPane.tsx` | `internal/desktop/views/projects.go` (`renderCompanionTabBar`, `renderCompanionFileTree`, `renderCompanionGitDiff`, `renderSideBySideDiff`, `renderCompanionTrajectoryMinimap`)<br>`internal/desktop/views/projects_git.go` | 新增细粒度场景 |

### 3.3 Channels 协同聊天（5 场景：`S11`–`S15`，21 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S11`** | `channels-timeline-light`<br>`/channels` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/channels"})` → `UI.waitFor({testId:"channel-composer-card"})` → `Page.captureScreenshot` | `R1` 248px 频道/全能主助手/本地队友侧栏<br>`R2` 洁净顶部频道标题与子视图切换条<br>`R3` 消息流（头像、时间戳、Shiki 代码卡、`✓ 全能主助手 已收到`）<br>`R4` 底部全宽平齐就绪条（PresenceStrip）<br>`R5` 底部统一双行频道输入框 | `apps/mac/ui/features/channel/views/ChatPage.tsx`<br>`apps/mac/ui/features/channel/views/ChannelSidebar.tsx`<br>`apps/mac/ui/features/channel/views/MessageList.tsx`<br>`apps/mac/ui/features/channel/views/Composer.tsx` | `internal/desktop/views/channels.go` (`renderChannelsView`, `renderChannelSidebar`, `renderChannelTimelinePane`, `renderChannelMessageRow`)<br>`internal/desktop/views/channels_chatui.go` (`RenderShikiCodeCard`, `RenderChannelPresenceStrip`) | `channels` SSIM `0.7309` / MAE `11.1`（Header `0.793`） |
| **`S12`** | `channels-timeline-dark`<br>`/channels` · Dark | `Shell.setTheme({dark:true})` → `Shell.navigate({route:"/channels"})` → `UI.waitFor({testId:"channel-composer-card"})` → `Page.captureScreenshot` | `R1` 深色侧栏选中态与未读绿标<br>`R2` 深色消息流文字与行内芯片对比度<br>`R3` 深色 Shiki 代码块表面对比度<br>`R4` 深色双行输入框边框与按钮态 | `apps/mac/ui/features/channel/views/ChatPage.tsx`<br>`apps/mac/ui/features/channel/views/MessageParts.tsx` | `internal/desktop/views/channels.go` (`renderChannelsView`, `renderChannelCodeBlock`)<br>`internal/desktop/views/channels_chatui.go` (`RenderShikiCodeCard`) | `channels-dark` SSIM `0.7193` / MAE `12.0` |
| **`S13`** | `channels-thread-search-panel`<br>`/channels` · Light | 接 `S11` → `UI.press({testId:"channel-search-toggle"})` → `Input.typeText({testId:"channel-search-panel-input", text:"验收"})` → `UI.press({testId:"channel-search-panel-submit"})` → 抓帧；再点 `channel-options-toggle` 校验配置抽屉 | `R1` 右侧滑出面板顶栏与关闭钮 `channel-panel-close`<br>`R2` 搜索输入框与命中消息摘要列表<br>`R3` 线程回复输入区 `channel-thread-reply-input`<br>`R4` 频道通知/归档/删除配置表单区 | `apps/mac/ui/features/channel/views/ChannelPanels.tsx`<br>`apps/mac/ui/features/channel/views/Dialogs.tsx` | `internal/desktop/views/channels_chatui.go` (`RenderChannelPanels`)<br>`internal/desktop/views/channels.go` (`renderChannelTimelinePane`) | 新增细粒度场景 |
| **`S14`** | `channels-emoji-quickswitcher`<br>`/channels` · Light | 接 `S11` → `UI.press({testId:"channel-composer-emoji"})` → `UI.waitFor({testId:"emoji-picker-search"})` → 抓帧 A；`Input.dispatchKey({key:"Escape"})` → `Input.dispatchKey({key:"k", modifiers:["cmd"]})` → `UI.waitFor({testId:"switcher-input"})` → 抓帧 B | `R1` 表情选择器弹窗（分类栏 + 搜索 + 网格）<br>`R2` 快捷切换器居中模态框 `RenderQuickSwitcher`<br>`R3` 频道/会话模糊搜索结果高亮行<br>`R4` 浮层遮罩与键盘焦点边界 | `apps/mac/ui/features/channel/views/EmojiPicker.tsx`<br>`apps/mac/ui/features/channel/views/QuickSwitcher.tsx` | `internal/desktop/views/channels_chatui.go` (`RenderEmojiPicker`, `RenderQuickSwitcher`) | 新增细粒度场景 |
| **`S15`** | `channels-issues-crons-tabs`<br>`/channels` · Light | 接 `S11` → `UI.press({testId:"channel-crons-tab"})` → `Page.captureScreenshot`（并校验频道关联 Issues 子标签） | `R1` 频道顶部子视图 Tab 栏（消息 / 议题 / 定时任务）<br>`R2` 频道关联议题卡片与快捷创建条 `channel-issue-quick-create`<br>`R3` 定时巡检 Cron 任务卡片与周期表达式<br>`R4` 空态与状态标签对齐 | `apps/mac/ui/features/channel/views/Tabs.tsx` | `internal/desktop/views/channels.go` (`renderChannelIssuesTab`, `renderChannelCronsTab`) | 新增细粒度场景 |

### 3.4 Issues / Board 看板与多视图（6 场景：`S16`–`S21`，24 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S16`** | `board-kanban-light`<br>`/board` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/board"})` → `UI.waitFor({testId:"board-create-submit"})` → `Page.captureScreenshot` | `R1` 看板顶栏（视图切换 + 仓库/范围筛选 + DisplayMenu）<br>`R2` 5 列状态泳道头与计数徽章<br>`R3` Issue 卡片（编号、标题、优先级色条、指派头像、验收角标）<br>`R4` 底部快捷创建栏 | `apps/mac/ui/features/issue/views/IssuesPage.tsx`<br>`apps/mac/ui/features/issue/views/Board.tsx`<br>`apps/mac/ui/features/issue/views/DisplayMenu.tsx` | `internal/desktop/views/board.go` (`renderBoardView`, `renderBoardFilterBar`, `renderBoardKanban`, `renderBoardIssueCard`, `renderBoardCreateBar`) | `board` SSIM `0.7204` / MAE `10.8` |
| **`S17`** | `board-kanban-dark`<br>`/board` · Dark | `Shell.setTheme({dark:true})` → `Shell.navigate({route:"/board"})` → `UI.waitFor({testId:"board-create-submit"})` → `Page.captureScreenshot` | `R1` 深色顶栏筛选胶囊<br>`R2` 深色泳道背景与分割线层级<br>`R3` 深色 Issue 卡片文字与标签对比度<br>`R4` 深色快捷创建栏输入框 | `apps/mac/ui/features/issue/views/Board.tsx`<br>`apps/mac/ui/features/issue/views/Marks.tsx` | `internal/desktop/views/board.go` (`renderBoardView`, `renderBoardKanban`, `renderBoardIssueCard`) | `board-dark` SSIM `0.6781` / MAE `11.0` |
| **`S18`** | `board-issue-detail-drawer`<br>`/board` · Light | 接 `S16` → 点击首张 Issue 卡片 → `UI.waitFor({testId:"issue-activity-timeline"})` → `Page.captureScreenshot` | `R1` 抽屉顶栏（编号、标题编辑、关闭与删除确认）<br>`R2` 元数据控制区（状态/优先级/代理派发 `issue-dispatch-agent`）<br>`R3` 正文 Markdown + 验收清单 `issue-acceptance-progress` + 交付证据 `issue-delivery-evidence`<br>`R4` 审查操作条（`issue-accept`/`issue-request-changes`）+ 活动时间线与评论框 `issue-comment-form` | `apps/mac/ui/features/issue/views/IssueDetail.tsx`<br>`apps/mac/ui/features/issue/views/IssueDetailParts.tsx`<br>`apps/mac/ui/features/issue/views/IssueMetaControls.tsx`<br>`apps/mac/ui/features/issue/views/IssueActivity.tsx`<br>`apps/mac/ui/features/issue/views/AcceptanceTable.tsx` | `internal/desktop/views/board.go` (`renderIssueDetailDrawer`)<br>`internal/desktop/views/board_fsm.go` | 新增细粒度场景 |
| **`S19`** | `board-issue-peek-modal`<br>`/board` · Light | 接 `S16` → 选中卡片触发快捷预览（Space / Peek 按钮）→ `UI.waitFor({testId:"peek-open-detail"})` → `Page.captureScreenshot` | `R1` 居中模态卡外框与背景暗化遮罩<br>`R2` 议题标题、状态徽章与摘要正文<br>`R3` 底部快捷推进按钮 `peek-move-progress` 与打开详情 `peek-open-detail`<br>`R4` 关闭钮 `peek-close` 几何对齐 | `apps/mac/ui/features/issue/views/IssuePeekModal.tsx` | `internal/desktop/views/board.go` (`renderIssuePeekModal`) | 新增细粒度场景 |
| **`S20`** | `board-list-view`<br>`/board` · Light | 接 `S16` → 切至列表视图（List Tab）→ `Page.captureScreenshot` | `R1` 列表表头（编号 / 标题 / 状态 / 优先级 / 负责人 / 更新时间）<br>`R2` 分组折叠行与高密度数据行<br>`R3` 行内状态胶囊与快速操作悬停区<br>`R4` 列宽对齐与文本省略号边界 | `apps/mac/ui/features/issue/views/IssueList.tsx` | `internal/desktop/views/board.go` (`renderBoardList`) | 新增细粒度场景 |
| **`S21`** | `board-schedule-calendar`<br>`/board` · Light | 接 `S16` → 切至排期甘特（Schedule）抓帧 A → 再切至月历（Calendar）抓帧 B | `R1` 时间轴刻度头与今日竖线<br>`R2` 左侧任务列与右侧甘特进度条（含依赖连线）<br>`R3` 月历 7 列日期网格与多日跨格事件条<br>`R4` 周期前后翻页控制栏 | `apps/mac/ui/features/issue/views/IssueTimeline.tsx`<br>`apps/mac/ui/features/issue/views/IssueCalendar.tsx` | `internal/desktop/views/board.go` (`renderBoardSchedule`, `renderScheduleRow`, `renderBoardCalendar`) | 新增细粒度场景 |

### 3.5 Notes 块文档 / 资料库 / Base / 白板 / 媒体审阅（7 场景：`S22`–`S28`，29 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S22`** | `notes-doc-light`<br>`/notes` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/notes"})` → `Page.captureScreenshot` | `R1` 248px 页面树侧栏（文件夹/图标/展开箭头）<br>`R2` 44px 文档面包屑顶栏与更多菜单<br>`R3` 封面 Banner + 标题 + 富文本块（标题/列表/引用/代码块/公式/表格/图表）<br>`R4` 右侧目录大纲（Outline）与协同建议卡 | `apps/mac/ui/features/note/NotePage.tsx`<br>`apps/mac/ui/features/note/PageTree.tsx`<br>`apps/mac/ui/features/note/doc/BlockDocHeader.tsx`<br>`apps/mac/ui/features/note/doc/BlockContentRenderer.tsx`<br>`apps/mac/ui/features/note/doc/TableBlockView.tsx` | `internal/desktop/views/notes.go` (`renderNotesView`, `renderNotesSidebar`, `renderNotesTopBar`, `renderNotesDocWithOutline`, `renderNotesExtraDocBlock`, `renderNotesSuggestionCard`) | `notes` SSIM `0.7071` / MAE `16.3` |
| **`S23`** | `notes-doc-dark`<br>`/notes` · Dark | `Shell.setTheme({dark:true})` → `Shell.navigate({route:"/notes"})` → `UI.dumpLayout`（校验 `assertSurfaceContrast` + `assertTableFillsContainer`）→ `Page.captureScreenshot` | `R1` 深色页面树与当前选中高亮<br>`R2` 深色正文排版与链接芯片对比度<br>`R3` 深色代码块与公式块背景对比度（$L < 0.65$，对比度 $\ge 3.0$）<br>`R4` 深色表格边框与单元格填充度（$\ge 90\%$ 容器宽） | `apps/mac/ui/features/note/doc/ProseBlockView.tsx`<br>`apps/mac/ui/features/note/doc/MathBlockView.tsx`<br>`apps/mac/ui/features/note/doc/ChartDiagramBlocks.tsx` | `internal/desktop/views/notes.go` (`renderNotesDocWithOutline`, `renderNotesMarkdownPane`, `renderNotesChartPane`) | `notes-dark` SSIM `0.6986` / MAE `16.1` |
| **`S24`** | `notes-doc-slash-drawers`<br>`/notes` · Light | 接 `S22` → 唤出斜杠菜单 / 行内格式条 `notes-inline-format-bar` 抓帧 A → 打开右侧版本历史 / 素材 / 文件抽屉抓帧 B | `R1` 块斜杠插入菜单 `renderNotesSlashMenu`（基础/媒体/嵌入分组）<br>`R2` 浮动行内格式条 `notes-inline-format-bar` + 多选块操作条<br>`R3` 右侧历史版本抽屉 `renderNotesHistoryDrawer`<br>`R4` 素材与关联文件抽屉 `renderNotesAssetDrawer` / `renderNotesFilesDrawer` | `apps/mac/ui/features/note/doc/SlashMenu.tsx`<br>`apps/mac/ui/features/note/doc/WikilinkMenu.tsx`<br>`apps/mac/ui/features/note/HistoryPanel.tsx`<br>`apps/mac/ui/features/note/doc/BlockDocPanels.tsx` | `internal/desktop/views/notes.go` (`renderNotesSlashMenu`, `renderNotesMorePopover`, `renderNotesCoverPicker`, `renderNotesHistoryDrawer`, `renderNotesAssetDrawer`, `renderNotesFilesDrawer`) | 新增细粒度场景 |
| **`S25`** | `notes-library-gallery`<br>`/notes/library` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/notes/library"})` → `UI.waitFor({testId:"notes-lib-repo-filter"})` → `Page.captureScreenshot` | `R1` 资料库顶栏（搜索 + 类型芯片 + 仓库过滤器 `notes-lib-repo-filter`）<br>`R2` 多列卡片网格（封面预览缩略图 + 标题 + 类型图标）<br>`R3` 卡片底部作者/更新时间/标签栏<br>`R4` 网格列间距与等高对齐区 | `apps/mac/ui/features/note/NoteDirectoryView.tsx`<br>`apps/mac/ui/features/note/NoteCard.tsx`<br>`apps/mac/ui/features/note/hub/ContentShell.tsx` | `internal/desktop/views/notes.go` (`renderNotesLibraryTopBar`, `renderNotesLibraryGallery`, `renderNotesLibraryCardPreview`) | `library` SSIM `0.5864` / MAE `16.6`（重点整改目标） |
| **`S26`** | `notes-base-table-views`<br>`/notes` (Base) · Light | `Shell.navigate({route:"/notes"})` → 选中 Base 数据库笔记 → `UI.waitFor({testId:"base-filter-input"})` → 抓 Table 帧并切 Board/Gallery/Calendar 验布局 | `R1` Base 工具栏（视图 Tab + 过滤 `base-filter-input` + 新增列 `base-new-col-name`）<br>`R2` 验收锁定徽章 `base-acceptance-lock-badge` 与列头类型图标<br>`R3` 表格单元格网格（单选标签/复选框/日期/关联芯片，无空 Fixture 单元）<br>`R4` 看板 `base-board-view` / 画廊 `base-gallery-view` / 日历 `base-calendar-view` 切换区 | `apps/mac/ui/features/note/views/BaseView.tsx`<br>`apps/mac/ui/features/note/views/BaseTableGrid.tsx`<br>`apps/mac/ui/features/note/views/BaseBoardView.tsx`<br>`apps/mac/ui/features/note/views/BaseGalleryCard.tsx`<br>`apps/mac/ui/features/note/views/BaseTimelineView.tsx` | `internal/desktop/views/notes_base.go` (`renderNotesBaseView`, `renderBaseTableView`, `renderBaseBoardView`, `renderBaseGalleryView`, `renderBaseCalendarView`) | `note-base` SSIM `0.7326` / MAE `9.4` |
| **`S27`** | `notes-whiteboard-canvas`<br>`/notes` (Whiteboard) · Light | `Shell.navigate({route:"/notes"})` → 选中 Whiteboard 笔记 → 抓主画布帧并点击打开 `wb-template-picker` | `R1` 无限点阵画布与图形/便签/连线/分组框渲染区<br>`R2` 底部浮动工具条（选择/手型/形状/便签/连线/文本）<br>`R3` 右下缩放 HUD 与小地图（Minimap）<br>`R4` 模板选择器浮层 `wb-template-picker` | `apps/mac/ui/features/note/WhiteboardView.tsx`<br>`apps/mac/src/shell/adapters/whiteboard.rs`<br>`v/whiteboard/src/lib.rs` | `internal/desktop/views/notes_whiteboard.go` (`renderNotesWhiteboardView`, `renderWhiteboardHUD`) | `note-whiteboard` SSIM `0.6986` / MAE `16.6` |
| **`S28`** | `notes-media-review-pins`<br>`/notes` (Media) · Light | `Shell.navigate({route:"/notes"})` → 选中 Media 审阅笔记 → `UI.waitFor({testId:"media-pin-1"})` → `Page.captureScreenshot` | `R1` 媒体版本切换顶栏 `renderNotesMediaTopBar`<br>`R2` 主视觉画布与标注锚点图钉 `media-pin-1` / `media-pin-2` 及选框 `media-ann-box`<br>`R3` 底部音视频播放控制条（`media-audio-play`/`media-video-play`）<br>`R4` 右侧批注图例列表（`media-pin-legend-1` + `media-ann-unresolved` 过滤） | `apps/mac/ui/features/note/views/MediaView.tsx`<br>`apps/mac/ui/features/note/doc/MediaAnnotationOverlay.tsx`<br>`apps/mac/ui/features/note/views/CompareReviewer.tsx` | `internal/desktop/views/notes.go` (`renderNotesMediaTopBar`, `renderNotesMediaView`)<br>`internal/desktop/views/media.go` (`renderMediaView`, `renderMediaInspector`) | `note-media` SSIM `0.6993` / MAE `13.8` |

### 3.6 Video / Dolly 动效工坊（2 场景：`S29`–`S30`，8 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S29`** | `video-gallery-light`<br>`/video` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/video"})` → `Page.captureScreenshot` | `R1` 工坊画廊顶栏（标题 + 新建项目 + 打开目录）<br>`R2` 模板快捷新建条 `renderVideoNewProjectBar`<br>`R3` Dolly 项目封面缩略图卡片网格（帧率/分辨率/时长角标）<br>`R4` 底部/侧边空态与操作菜单 | `apps/mac/ui/features/video/VideoPage.tsx`<br>`apps/mac/ui/features/video/DollyGallery.tsx`<br>`apps/mac/ui/features/video/VideoTopBar.tsx` | `internal/desktop/views/video.go` (`renderVideoView`, `renderVideoGalleryTopBar`, `renderVideoNewProjectBar`, `renderDollyGalleryGrid`, `renderDollyProjectCard`) | `video` SSIM `0.6558` / MAE `14.6` |
| **`S30`** | `video-studio-3pane`<br>`/video` (Studio) · Light | 接 `S29` → 点击首个 Dolly 项目进入三栏剪辑工坊 → `UI.waitFor({testId:"video-file-filter"})` → `Page.captureScreenshot` | `R1` 左侧项目文件树与过滤框 `video-file-filter`<br>`R2` 中央 Dolly 预览舞台画布（16:9 / 9:16 帧渲染）<br>`R3` 底部多轨道时间轴与播放头 `renderDollyTimelineBar`<br>`R4` 右侧节点属性/脚本检视器 `renderDollyInspectorPanel` | `apps/mac/ui/features/video/VideoLeftPane.tsx`<br>`apps/mac/ui/features/video/VideoTimeline.tsx`<br>`apps/mac/ui/features/video/DollyInspector.tsx`<br>`apps/mac/src/shell/adapters/dolly.rs` | `internal/desktop/views/video.go` (`renderDollyStudioView`, `renderVideoLeftPane`, `renderDollyTimelineBar`, `renderDollyInspectorPanel`, `renderDollyNodesTab`, `renderDollyScriptTab`) | 新增细粒度场景 |

### 3.7 Farm / Runtimes / Agents / Settings / Dynamic Island（5 场景：`S31`–`S35`，17 个区域切片）

| 编号 | 场景 ID & 主题 | VDP 精确操作序列 | 功能区域切分（Region Slices） | 左：原版 Rust/TSX 代码块 | 右：新版 Go/MyGo 代码块与函数 | 当前 21 帧基线锚点 |
| :---: | :--- | :--- | :--- | :--- | :--- | :--- |
| **`S31`** | `farm-diorama-day-night`<br>`/farm` · Day & Night | `Shell.navigate({route:"/farm"})` → `Shell.setDioramaClock({seconds:43200})` → `Page.draw` → 抓白昼帧；再 `Shell.setDioramaClock({seconds:79200})` → 抓夜色帧 + FarmPhone 面板 | `R1` 全屏 Pixelcore 像素江南农场舞台（河道/农田/建筑/光影）<br>`R2` 顶部农场资源与节气 HUD 栏<br>`R3` 夜晚暖灯照明与水面反射对比区<br>`R4` FarmPhone 交互面板（待补齐 `farm/games` 5 款 LCD 小游戏） | `v/pixel/src/lib.rs`<br>`v/pixel/src/domain.rs`<br>`apps/mac/ui/farm/FarmPhone.tsx`<br>`apps/mac/ui/farm/FarmForm.tsx` | `internal/desktop/views/farm.go` (`renderFarmView`) | `farm` SSIM `0.9226` / MAE `4.4` |
| **`S32`** | `runtimes-antigravity-agy`<br>`/runtimes` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/runtimes"})` → 选中 `Antigravity` → `Page.captureScreenshot` | `R1` 左侧运行时库存列表（`Antigravity` 绿点 Available）<br>`R2` 顶部操作栏与 Hero 详情卡（真实路径 `/Users/lucasay/.local/bin/agy`、`v1.5.25`）<br>`R3` 账号配额卡 `renderRuntimeAccountCard` + 运行统计卡 + `8` 个真模型列表 `renderRuntimeModelsCard`<br>`R4` 右侧配置检视器（默认模型/思考强度/环境变量） | `apps/mac/ui/features/agent/runtime/RuntimesPage.tsx`<br>`apps/mac/ui/features/agent/runtime/RuntimeInventoryCard.tsx`<br>`apps/mac/ui/features/agent/runtime/RuntimeCards.tsx`<br>`apps/mac/ui/features/agent/runtime/RuntimeRunStatsCard.tsx` | `internal/desktop/views/runtimes.go` (`renderRuntimesView`, `renderRuntimesSidebar`, `renderRuntimeHero`, `renderRuntimeAccountCard`, `renderRuntimeRunStatsCard`, `renderRuntimeSettingsCard`, `renderRuntimeModelsCard`, `renderRuntimeInspector`) | `runtimes` SSIM `0.8473` / MAE `4.3` |
| **`S33`** | `agents-orchestrator-templates`<br>`/agents` · Light | `Shell.setTheme({dark:false})` → `Shell.navigate({route:"/agents"})` → `Page.captureScreenshot` | `R1` 顶部角色过滤工具栏（全部 / 主控 / 执行者 + 新建）<br>`R2` 主控 Orchestrator 卡片行与在线就绪徽章<br>`R3` Worker 智能体分组卡片与快捷详情/创建区<br>`R4` 底部模板画廊 `renderTemplatesGallerySection` | `apps/mac/ui/features/agent/AgentsPage.tsx`<br>`apps/mac/ui/features/agent/AgentPage.tsx`<br>`apps/mac/ui/features/agent/TemplatesPage.tsx`<br>`apps/mac/ui/features/agent/TemplateCard.tsx` | `internal/desktop/views/agents.go` (`renderAgentsView`, `renderAgentsToolbar`, `renderOrchestratorRow`, `renderWorkerRow`, `renderAgentQuickDetailCard`, `renderTemplatesGallerySection`, `renderTemplateCard`) | `agents` SSIM `0.8298` / MAE `5.5` |
| **`S34`** | `settings-general-providers-dark`<br>`/settings` · Light / Providers / Dark | `Shell.navigate({route:"/settings"})` → 抓 General 浅色帧 → 切 Providers 抓供应商帧 → `Shell.setTheme({dark:true})` 抓深色帧（并验 `settings-connectors`/`settings-github-panel`/`settings-mcp-panel`） | `R1` 左侧设置导航侧栏（General / Appearance / Providers / Remote / Connectors / GitHub / MCP / Updates）<br>`R2` General 表单行与开关控件对齐<br>`R3` Model Providers 供应商列表与密钥安全掩码配置区<br>`R4` 深色模式表面色板与分割线对比度 | `apps/mac/ui/features/setting/SettingsPage.tsx`<br>`apps/mac/ui/features/setting/GeneralPage.tsx`<br>`apps/mac/ui/features/setting/ModelProvidersPage.tsx`<br>`apps/mac/ui/features/setting/AppearancePage.tsx`<br>`apps/mac/ui/features/setting/RemoteAccessPage.tsx`<br>`apps/mac/ui/features/setting/McpSettingsPage.tsx` | `internal/desktop/views/settings.go` (`renderSettingsView`, `renderSettingsSidebar`, `renderGeneralSettingsPanel`, `renderProvidersPanel`, `renderAppearanceSettingsPanel`, `renderRemotePairingPanel`, `renderConnectorsSettingsPanel`, `renderGitHubSettingsPanel`, `renderMcpSettingsPanel`) | `settings` `0.7808` / `settings-providers` `0.8112` / `settings-dark` `0.7500` |
| **`S35`** | `island-closed-and-open`<br>Dynamic Island · `443×42` & `490×190` | 对比 Swift 原生 `VibeValleyIsland --snapshot` 与 Go `RenderIslandView` / `RenderMyGoFlyout` 收起态（`443×42`）与展开态（`490×190`） | `R1` 顶部刘海凹槽收起胶囊（主控状态灯 + 摘要文案 + 徽章计数）<br>`R2` 展开态飞出窗口圆角外框与毛玻璃背景<br>`R3` 活跃议题/会话 Glance 列表行与跳转点击区 | `apps/island/Sources/VibeValleyIsland/Island.swift`<br>`apps/island/Sources/VibeValleyIsland/IslandVisuals.swift`<br>`apps/island/Sources/IslandCore/Geometry.swift` | `internal/desktop/platform/island.go` (`RenderIslandView`, `RenderMyGoFlyout`, `BuildGlanceFromSlices`)<br>`internal/desktop/platform/island_geometry.go`<br>`internal/desktop/platform/island_visuals.go` | `island-closed` `0.6057` / `island-open` `0.4809`（重点整改目标） |

---

## 四、Python「整片失配区域识别与语义归因」算法设计（`region_diff.py`）

为彻底摆脱「只给一个全局分数、人工肉眼找茬」的低效模式，在现有 `tests/compat/pixel_parity.py` 基础上，于 `tests/compat/` 目录扩展纯 Python + NumPy/Pillow（或零依赖纯 stdlib + Pillow 降级路径）区域级诊断引擎 `region_diff.py`。

### 4.1 六阶段处理流水线（Mermaid 架构图）

```mermaid
flowchart TD
    A["输入对齐: Base PNG (Rust) + Cand PNG (Go)<br/>+ Base/Cand VDP layout.json"] --> B["Stage 1: 分辨率归一 (Lanczos -> 1440x900)<br/>+ 动态元素掩码 (光标/时间戳/滚动条)"]
    B --> C["Stage 2: 感知色差图 + 多尺度结构梯度误差<br/>CIELAB ΔE2000 & Scharr |∇I| 融合能量 E(x,y)"]
    C --> D["Stage 3: 骨架 2D 相位相关位移估计<br/>FFT Phase Correlation -> 全局/分区 (Δx, Δy)"]
    D --> E["Stage 4: 双阈值滞后 + 形态学闭/开运算<br/>8-邻域连通域聚类 -> 整片失配候选框 B_k"]
    E --> F["Stage 5: VDP UI.dumpLayout 空间交集归因<br/>IoU 匹配最近 testId + 映射左/右代码文件与函数"]
    F --> G["Stage 6: 5 类语义缺陷分类 & 严重度评级<br/>输出 region-defects.json + 标注叠加图"]
```

### 4.2 各阶段数学定义与超参数

#### Stage 1 — 尺幅归一与确定性动态掩码（Dynamic Masking）
- **统一逻辑分辨率**：将 Retina 2× 图（`2880×1800`）经 Lanczos-3 降采样至逻辑分辨率 `1440×900`（Dynamic Island 保持 `443×42` / `490×190`）。
- **确定性掩码 $M(x,y) \in \{0,1\}$**：
  - 从 `layout.json` 中剔除带 `focused=true` 文本框末尾 `2×18px` 闪烁光标区域；
  - 忽略极细 `1px` 窗口外框抗锯齿边（距画布边缘 `2px` 内）；
  - 其余全部像素 $M(x,y)=1$ 参与严格计算。

#### Stage 2 — 感知色差与多尺度结构梯度融合误差图 $E(x,y)$
单靠 RGB L1 误差容易被阴影微差误导，单靠 SSIM 又对纯色按钮变色不敏感，因此联合**色彩感知**与**边缘结构**两项：

1. **sRGB $\to$ CIE $L^*a^*b^*$ 感知色差 $\Delta E_{2000}(x,y)$**：按 CIEDE2000 标准计算逐像素色差，定义归一化色彩失配项：
   $$E_{\text{color}}(x,y) = \text{clip}\!\left(\frac{\Delta E_{2000}(x,y)}{20.0},\ 0,\ 1\right)$$
2. **多尺度 Scharr 梯度结构差异 $E_{\text{edge}}(x,y)$**：在尺度 $s \in \{1\text{x}, 0.5\text{x}\}$ 上分别计算亮度通道 $L^*$ 的 Scharr 梯度幅值 $G_B^{(s)}, G_C^{(s)}$ 与方向余弦：
   $$E_{\text{edge}}(x,y) = \sum_{s \in \{1, 0.5\}} w_s \cdot \frac{\left|G_B^{(s)}(x,y) - G_C^{(s)}(x,y)\right| + \lambda_{\text{ang}}\left(1 - \cos\theta^{(s)}(x,y)\right)}{\max\!\left(G_B^{(s)}(x,y),\, G_C^{(s)}(x,y)\right) + \epsilon}$$
   其中 $w_1 = 0.6,\ w_{0.5} = 0.4,\ \lambda_{\text{ang}} = 0.25,\ \epsilon = 12.0$（屏蔽平坦背景极小噪声）。
3. **局部滑窗结构失配 $E_{\text{ssim}}(x,y) = 1 - \text{SSIM}_{11\times 11}(x,y)$**（标准 $C_1=(0.01\cdot 255)^2, C_2=(0.03\cdot 255)^2$）。
4. **融合失配能量图**：
   $$E(x,y) = M(x,y) \cdot \left(0.45\, E_{\text{color}}(x,y) + 0.35\, E_{\text{edge}}(x,y) + 0.20\, E_{\text{ssim}}(x,y)\right)$$

#### Stage 3 — 骨架区域 2D 相位相关位移估计（Phase Correlation）
对四大骨架区域（`Rail [0..76]`、`Sidebar [76..324]`、`TopBar [y:0..44]`、`Composer [bottom 140px]`）及每个候选失配框 $B_k$，在亮度梯度图 $G_B, G_C$ 上做 2D 互功率谱反变换：
$$R(u,v) = \mathcal{F}^{-1}\!\left(\frac{\mathcal{F}(G_B)\cdot \mathcal{F}(G_C)^*}{\left|\mathcal{F}(G_B)\cdot \mathcal{F}(G_C)^*\right| + \epsilon}\right), \qquad (\Delta x, \Delta y) = \arg\max_{(u,v)} R(u,v)$$
- 若峰值相关性 $\rho_{\max} \ge 0.55$ 且 $\max(|\Delta x|, |\Delta y|) > 2\text{ px}$，即可**以亚像素精度定量判定位移缺陷**，精确报出「该区域整体偏移 `(+6px, -3px)`」，而不是笼统报错。

#### Stage 4 — 滞后双阈值 + 形态学整片区域提议（Region Proposal）
为过滤孤立字体抗锯齿毛刺、精准捕获**整片**失配块：
1. **双阈值滞后种子**：强种子 $S_{\text{hi}} = \{E(x,y) \ge 0.35\}$，弱连通支持 $S_{\text{lo}} = \{E(x,y) \ge 0.18\}$，仅保留与 $S_{\text{hi}}$ 连通的 $S_{\text{lo}}$ 像素得二值图 $P_0$。
2. **形态学去毛刺与块融合**：
   - 先做 `3×3` 矩形结构元**开运算**（Opening：$P_1 = (P_0 \ominus K_3) \oplus K_3$）消除 1–2px 字体边缘抗锯齿噪点；
   - 再做 `15×15` 椭圆结构元**闭运算**（Closing：$P_2 = (P_1 \oplus K_{15}) \ominus K_{15}$）把同一控件/卡片内相邻碎块融合成完整「整片区域」。
3. **8-邻域连通域聚类与框合并**：提取全部连通域外接矩形 $B_k = [x_k, y_k, w_k, h_k]$，对 IoU $> 0.15$ 或边缘间距 $< 12\text{ px}$ 的邻近框递归合并，并计算每块面积占比 $\alpha_k = \frac{w_k h_k}{W \cdot H}$、平均 $\Delta E_{2000}$、平均 $E_{\text{edge}}$ 与梯度能量比 $r_k = \frac{\sum_{B_k} G_C}{\sum_{B_k} G_B + \epsilon}$。

#### Stage 5 — VDP `UI.dumpLayout` 空间归因与代码定位
将每个候选框 $B_k$ 与 `base.layout.json` 及 `cand.layout.json` 中所有节点的 `bounds` 求交集：
$$\text{IoU}(B_k, N) = \frac{\text{Area}(B_k \cap N.\text{bounds})}{\text{Area}(B_k \cup N.\text{bounds})}, \qquad \text{Cover}(N, B_k) = \frac{\text{Area}(B_k \cap N.\text{bounds})}{\text{Area}(N.\text{bounds})}$$
- 选取覆盖度最高的最小包裹节点（优先命中具名 `testId`），并按本文第三节场景×区域静态索引表自动映射出：
  - `region_slice`（如 `S11.R5: Unified 2-Row Channel Composer`）
  - `left_source`（如 `apps/mac/ui/features/channel/views/Composer.tsx`）
  - `right_source`（如 `internal/desktop/views/channels.go::renderChannelTimelinePane`）
  - `owner_worker`（自动指派给 `@ui-polish-views` / `@page-projects-video` / `@page-dashboard-agents` 等对应责任人）。

#### Stage 6 — 5 类语义缺陷分类器与严重度分级

| 语义缺陷类别 | 机械判定规则 | 典型成因 | 严重度默认规则 |
| :--- | :--- | :--- | :--- |
| **`MISSING_MODULE`** | 梯度能量比 $r_k < 0.25$（旧版有丰富结构，新版近似空白背景），或 `base.layout` 含必检 `testId` 而 `cand.layout` 缺失 | 按钮、卡片、徽章、抽屉或图钉漏绘 | **Critical**（命中核心控件或 $\alpha_k \ge 1.0\%$）；**Major**（$\alpha_k \ge 0.25\%$） |
| **`EXTRA_MODULE`** | 梯度能量比 $r_k > 3.50$（旧版空白，新版多出整片视觉结构），或 `cand.layout` 出现多余遮挡层 | 多余调试横幅、重复顶栏、未关闭浮层 | **Critical**（遮挡交互区或 $\alpha_k \ge 1.0\%$）；**Major**（$\alpha_k \ge 0.25\%$） |
| **`LAYOUT_SHIFT`** | 相位相关 $\rho_{\max} \ge 0.55$ 且 $\max(|\Delta x|, |\Delta y|) > 2\text{ px}$；或同名 `testId` 几何中心偏移 $> 3\text{ px}$ | 外边距/内边距偏差、侧栏宽度偏差、未垂直居中 | **Critical**（偏移 $> 12\text{ px}$ 或引发重叠）；**Major**（$3\text{–}12\text{ px}$） |
| **`STYLE_TOKEN_DRIFT`** | 结构高度一致（$E_{\text{edge}} < 0.15$）但局部感知色差均值 $\overline{\Delta E_{2000}} > 3.0$（核心表面 $> 2.0$） | 浅/深色背景色令牌、主色高亮、边框灰度偏差 | **Major**（$\overline{\Delta E_{2000}} > 6.0$ 或破坏对比度）；**Minor**（$2.0\text{–}6.0$） |
| **`TYPOGRAPHY_CONTENT_DRIFT`** | 位于有效文本节点内，梯度高度重合但字形/换行/截断宽度不同且无 `LAYOUT_SHIFT` | 字体回退、字号/行高差、文案未对齐或文本被截断 | **Major**（引发截断/换行错位）；**Minor**（纯渲染引擎字形抗锯齿差异） |

### 4.3 结构化缺陷工单输出契约（`region-defects.json` Schema 示例）

```json
{
  "schema_version": "1.0",
  "generated_at": "2026-12-08T12:00:00+08:00",
  "summary": {
    "scenes_total": 35,
    "scenes_passed": 32,
    "regions_checked": 142,
    "critical_count": 1,
    "major_count": 3,
    "minor_count": 8,
    "avg_ssim": 0.8642,
    "avg_mae": 4.91,
    "gate_g5_pass": false
  },
  "defects": [
    {
      "id": "S25-D01",
      "scene": "S25:notes-library-gallery",
      "severity": "critical",
      "category": "LAYOUT_SHIFT",
      "bbox": { "x": 348, "y": 92, "w": 1068, "h": 244 },
      "area_pct": 20.11,
      "metrics": {
        "mean_delta_e2000": 8.42,
        "mean_edge_err": 0.41,
        "local_ssim": 0.531,
        "grad_energy_ratio": 0.94,
        "phase_shift_px": { "dx": 0, "dy": 18, "corr": 0.78 }
      },
      "vdp_attribution": {
        "region_slice": "S25.R2: Library Card Grid",
        "matched_base_test_ids": ["notes-lib-repo-filter", "note-card-0"],
        "matched_cand_test_ids": ["notes-lib-repo-filter"],
        "layout_health_violations": []
      },
      "code_mapping": {
        "left": "apps/mac/ui/features/note/NoteDirectoryView.tsx",
        "right": "internal/desktop/views/notes.go::renderNotesLibraryGallery",
        "overlay_png": "/tmp/vv-region-diff/S25-overlay.png"
      }
    }
  ]
}
```

---

## 五、分步执行与闭环清零流水线（Execution Runbook）

下列步骤构成一套完全可复现、可反复回归的端到端验收闭环，全程在隔离目录 `/tmp/vv-parity-home` 运行，零污染用户真实配置。

### Step 1 — 收口最后 5 项 VDP Wire 契约并编译双端二进制
1. 完成第二节所列 5 项 Wire 契约对齐（`GET /devtools` WebSocket JSON-RPC 2.0、`Page.captureScreenshot` `{mime,data,width,height}`、`Shell.getState` `loaded/load_error/theme_dark/projects`、`Page.getMetrics` 顶层视口指标、`Shell.openPane` 分发 + Live 启动绑定 `SetTerminalHooks`）。
2. 编译并验证门禁：
   ```bash
   CGO_ENABLED=0 go test -race -count=1 ./internal/desktop/vdp/... ./internal/desktop/shell/...
   CGO_ENABLED=0 go build -o /tmp/vv-accept-bin/vibevalley ./cmd/vibevalley
   CGO_ENABLED=0 go run ./cmd/ward guard && CGO_ENABLED=0 go run ./cmd/ward modernize
   ```

### Step 2 — 锁定同源真库底座（`G2`）
确认 `/tmp/vv-parity-home`（37 表 SQLite + 108/108 真实 VDP Fixture RPC + `/tmp/vv-parity-home/work/repos/core-gateway` 样例仓库）处于干净只读基线快照；双端抓取前均先做一次只读目录克隆（如 `/tmp/vv-run-rust` 与 `/tmp/vv-run-go`），确保写入型交互场景（如 `S06` 发送 `agy` 消息）互不污染。

### Step 3 — 同一套 VDP 脚本零分支抓取双端 35 帧 + 35 份 `layout.json`（`G1`, `G3`, `G4`）
1. **抓取旧版 Rust/GPUI + Swift Island 35 帧基线**（输出 `/tmp/vv-vdp-35-base/{S01..S35}.{png,layout.json}`）：
   - 启动 `target/debug/vibevalley-mac`（`VIBEVALLEY_HOME=/tmp/vv-run-rust VIBEVALLEY_DEBUG_PORT=0 VIBEVALLEY_NO_OPENING=1`），由 `packages/vdp/src/client.ts` 读取 `debug.json` 自动执行 `S01`–`S34` 并执行 `packages/vdp/src/layout.ts` 几何健康断言；
   - 运行 `VibeValleyIsland --snapshot` 输出 `S35` 收起/展开双图。
2. **用完全相同的 VDP 驱动脚本抓取新版 Go/MyGo 35 帧候选**（输出 `/tmp/vv-vdp-35-cand/{S01..S35}.{png,layout.json}`）：
   - 启动 `/tmp/vv-accept-bin/vibevalley --home /tmp/vv-run-go --channel dev --port 0 --vdp-port 0`（不加 `--fake`，带真实 `agy 1.5.25` 运行时）；
   - 执行完全相同的 `S01`–`S34` 自动化脚本（零分支！），其中 **`S06` 实机在 `/projects` UI 键入提示词并等待 `AGY_LIVE_OK` 流式渲染与真实 Token 计量落地（`G6`）**；
   - 导出 Go `RenderIslandView` `S35` 收起/展开双图。

### Step 4 — 运行整片区域失配诊断并生成工单（`G5`）
```bash
python3 tests/compat/region_diff.py \
  --base-dir /tmp/vv-vdp-35-base \
  --cand-dir /tmp/vv-vdp-35-cand \
  --out-dir /tmp/vv-region-diff
```
产出三份硬证据：
1. `/tmp/vv-region-diff/region-defects.json`（全部失配块坐标、分类、位移/色差指标与左/右代码定位）；
2. `/tmp/vv-region-diff/region-defects.md`（按严重度排序的中文可读清单与 35 场景健康矩阵）；
3. `/tmp/vv-region-diff/S01..S35-overlay.png`（左：旧版基准 / 中：新版实机 / 右：标注红框编号与类别标签的整片失配叠加图）。

### Step 5 — 迭代清零闭环（`Critical / Major Regions: K -> 0`）
1. 按 `region-defects.json` 中 `code_mapping.right` 将 `Critical` / `Major` 工单并行分派给对应模块作者（零重叠文件边界），优先清零已知高差焦点页（`S25 library` `0.5864`、`S35 island-open` `0.4809`、`S29 video` `0.6558`、`S17 board-dark` `0.6781`、`S27 whiteboard` `0.6986`、`S28 media` `0.6993`）。
2. 每完成一批修复即重跑 Step 3 + Step 4，记录收敛曲线：`Round 0 -> Round 1 -> ... -> Round N`，同时运行 `CGO_ENABLED=0 go test -count=1 ./...`、`ward guard`、`ward modernize` 与 `vpx scripts/docs/doc-links.ts` 防止回退。
3. **最终放行判定**：当且仅当 **`G1`–`G6` 六项门禁全部为 PASS**（`Critical = 0`、`Major = 0`、骨架位移 $\le 2\text{ px}$、核心令牌 $\Delta E_{2000} \le 2.0$、`G4` 几何违规 `0`、`S06` 真 `agy 1.5.25` VDP UI 全链路录屏/截图闭环通过）时，由 `@verifier` 签发终验 `[done]` 报告并呈请用户审阅。
